import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { openTerminalStream } from './terminal-stream'

vi.mock('@wailsio/runtime', () => ({
  Stream: vi.fn(),
  Call: {ByName: vi.fn()},
}))

vi.mock('./desktop-environment', () => ({
  isDesktop: vi.fn(),
}))
vi.mock('./web-runtime', () => ({isWebMode: vi.fn(), webTerminalSocket: vi.fn()}))

import { Call, Stream } from '@wailsio/runtime'
import { isDesktop } from './desktop-environment'
import {isWebMode, webTerminalSocket} from './web-runtime'

describe('terminal-stream', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    vi.mocked(isWebMode).mockReturnValue(false)
  })

  it('returns null in non-desktop environments', () => {
    vi.mocked(isDesktop).mockReturnValue(false)
    const client = openTerminalStream('test-sid', () => {})
    expect(client).toBeNull()
  })

  afterEach(() => vi.useRealTimers())

  function frame(offset: number, text: string) {
    const bytes = new TextEncoder().encode(text)
    const result = new Uint8Array(8 + bytes.length)
    new DataView(result.buffer).setBigUint64(0, BigInt(offset), false)
    result.set(bytes, 8)
    return result
  }

  function nativeSocket() {
    vi.mocked(isDesktop).mockReturnValue(true)
    const socket = Object.assign(new EventTarget(), {send: vi.fn(), close: vi.fn()})
    vi.mocked(Stream).mockReturnValueOnce(socket as any)
    return {
      socket,
      open: () => socket.dispatchEvent(new Event('open')),
      message: (offset: number, text: string) => socket.dispatchEvent(new MessageEvent('message', {data: frame(offset, text).buffer})),
      fail: () => socket.dispatchEvent(new Event('error')),
    }
  }

  it('waits for a subscription snapshot before marking input ready and frames literal input', () => {
    const view = nativeSocket()
    const output = vi.fn()
    const status = vi.fn()
    const client = openTerminalStream('s123', output, status, {generation: 12})!
    view.open()
    expect(status).not.toHaveBeenCalled()
    expect(client.isOpen()).toBe(false)
    expect(view.socket.send).toHaveBeenCalledWith(JSON.stringify({ action: 'attach', sessionId: 's123', generation: 12, offset: 0 }))
    view.message(0, 'hello')
    expect(status).toHaveBeenCalledWith(true)
    expect(client.isOpen()).toBe(true)
    expect(output).toHaveBeenCalledOnce()
    expect(new TextDecoder().decode(output.mock.calls[0][0])).toBe('hello')
    view.message(2, 'llo!')
    expect(new TextDecoder().decode(output.mock.calls.at(-1)![0])).toBe('!')
    client.send('{"action":"attach"}')
    expect(new TextDecoder().decode(view.socket.send.mock.calls.at(-1)![0])).toBe('\0{"action":"attach"}')
    client.sendInteractive('\r', 'sudo apt update')
    expect(view.socket.send).toHaveBeenLastCalledWith(JSON.stringify({action: 'input_interactive', sessionId: 's123', data: '\r', command: 'sudo apt update'}))
    client.sendResize(120, 40)
    expect(view.socket.send).toHaveBeenLastCalledWith(JSON.stringify({action: 'resize', sessionId: 's123', cols: 120, rows: 40}))
    expect(Call.ByName).not.toHaveBeenCalled()
    client.close()
    expect(view.socket.close).toHaveBeenCalledOnce()
    expect(client.isOpen()).toBe(false)
  })

  it('uses display-only history once, reports holes, and resumes live output through RPC and binary without replaying input', async () => {
    vi.useFakeTimers()
    const first = nativeSocket()
    const second = nativeSocket()
    const output = vi.fn()
    const onSnapshot = vi.fn()
    const onGap = vi.fn()
    const client = openTerminalStream('s', output, undefined, {generation: 4, onSnapshot, onGap})!
    first.open()
    first.message(10, 'abc')
    expect(new TextDecoder().decode(onSnapshot.mock.calls[0][0])).toBe('abc')
    expect(onGap).toHaveBeenCalledExactlyOnceWith(10)
    expect(output).not.toHaveBeenCalled()
    client.send('sensitive user input')
    const fallback = vi.mocked(Call.ByName)
    fallback.mockResolvedValueOnce(btoa(String.fromCharCode(...frame(13, 'def'))))
    fallback.mockResolvedValue(btoa(String.fromCharCode(...frame(16, ''))))
    first.fail()
    expect(client.isOpen()).toBe(false)
    await vi.advanceTimersByTimeAsync(500)
    expect(fallback).toHaveBeenCalledWith('ding-ssh/internal/apphost.App.ReadDesktopOutput', 's', 4, 13)
    second.open()
    expect(second.socket.send).toHaveBeenCalledExactlyOnceWith(JSON.stringify({action: 'attach', sessionId: 's', generation: 4, offset: 16}))
    second.message(14, 'efghi')
    first.message(19, 'stale')
    expect(output.mock.calls.map(([bytes]) => new TextDecoder().decode(bytes))).toEqual(['def', 'ghi'])
    expect(onSnapshot).toHaveBeenCalledOnce()
    expect(client.isOpen()).toBe(true)
    client.close()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('falls back after a failed startup and ignores a late response after close', async () => {
    vi.useFakeTimers()
    vi.mocked(isDesktop).mockReturnValue(true)
    vi.mocked(Stream).mockImplementationOnce(() => { throw Error('unavailable') })
    vi.mocked(Call.ByName).mockResolvedValueOnce(btoa(String.fromCharCode(...frame(0, 'banner'))))
    const output = vi.fn()
    const client = openTerminalStream('s', output, undefined, {generation: 1})!
    await Promise.resolve()
    expect(output).toHaveBeenCalledOnce()
    expect(new TextDecoder().decode(output.mock.calls[0][0])).toBe('banner')
    client.close()
    await vi.runAllTimersAsync()
    expect(Call.ByName).toHaveBeenCalledOnce()
  })

  it('uses fallback for a stalled attach and discards a late result after recovery', async () => {
    vi.useFakeTimers()
    const stalled = nativeSocket()
    const next = nativeSocket()
    const output = vi.fn()
    let finish!: (data: string) => void
    vi.mocked(Call.ByName).mockImplementationOnce(() => new Promise<string>(resolve => {finish = resolve}) as any)
    const client = openTerminalStream('s', output, undefined, {generation: 1})!
    stalled.open()
    await vi.advanceTimersByTimeAsync(2000)
    expect(stalled.socket.close).toHaveBeenCalledOnce()
    next.open()
    next.message(0, '')
    expect(client.isOpen()).toBe(true)
    finish(btoa(String.fromCharCode(...frame(0, 'stale RPC'))))
    await Promise.resolve()
    expect(output).not.toHaveBeenCalled()
    client.close()
  })

  it('resumes browser streams from the next output offset and ignores replayed bytes', () => {
    vi.mocked(isDesktop).mockReturnValue(false)
    vi.mocked(isWebMode).mockReturnValue(true)
    const listeners: Record<string, ((ev?: any) => void)[]> = {}
    const socket = {
      binaryType: '',
      addEventListener: vi.fn((event: string, fn: (ev?: any) => void) => {listeners[event] = [...(listeners[event] ?? []), fn]}),
      send: vi.fn(), close: vi.fn(),
    }
    vi.mocked(webTerminalSocket).mockReturnValue(socket as any)
    const output = vi.fn()
    const client = openTerminalStream('web-sid', output)!
    listeners.open?.forEach(fn => fn())
    expect(socket.send).toHaveBeenCalledWith(JSON.stringify({action: 'attach', sessionId: 'web-sid', offset: 0}))

    const frame = (offset: bigint, payload: string) => {
      const bytes = new TextEncoder().encode(payload)
      const buffer = new ArrayBuffer(8 + bytes.length)
      new DataView(buffer).setBigUint64(0, offset, false)
      new Uint8Array(buffer, 8).set(bytes)
      listeners.message?.forEach(fn => fn({data: buffer}))
    }
    frame(0n, 'abc')
    frame(1n, 'bcde')
    expect(output.mock.calls.map(([value]) => new TextDecoder().decode(value))).toEqual(['abc', 'de'])

    client.close()
    expect(socket.close).toHaveBeenCalledOnce()
  })

  it('stops reconnecting when another browser page takes over the stream', () => {
    vi.useFakeTimers()
    vi.mocked(isDesktop).mockReturnValue(false)
    vi.mocked(isWebMode).mockReturnValue(true)
    const listeners: Record<string, ((ev?: any) => void)[]> = {}
    const socket = {
      binaryType: '',
      addEventListener: vi.fn((event: string, fn: (ev?: any) => void) => {listeners[event] = [...(listeners[event] ?? []), fn]}),
      send: vi.fn(), close: vi.fn(),
    }
    vi.mocked(webTerminalSocket).mockReturnValue(socket as any)
    const client = openTerminalStream('web-sid', () => {})!
    listeners.open?.forEach(fn => fn())
    const control = new TextEncoder().encode('{"action":"taken-over"}')
    const buffer = new ArrayBuffer(8 + control.length)
    new DataView(buffer).setBigUint64(0, 0xffffffffffffffffn, false)
    new Uint8Array(buffer, 8).set(control)
    listeners.message?.forEach(fn => fn({data: buffer}))
    listeners.close?.forEach(fn => fn())
    vi.runOnlyPendingTimers()
    expect(client.wasTakenOver?.()).toBe(true)
    expect(webTerminalSocket).toHaveBeenCalledOnce()
    vi.useRealTimers()
  })
})
