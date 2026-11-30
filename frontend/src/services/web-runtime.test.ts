import {afterEach, expect, it, vi} from 'vitest'

afterEach(() => {vi.unstubAllGlobals(); vi.resetModules()})

it('adds the CSRF header only to authenticated same-origin mutations', async () => {
  const origin = window.location.origin
  const transport = vi.fn(async (_input?: RequestInfo | URL) => new Response(JSON.stringify({mode: 'web', csrfToken: 'test-csrf', serverPlatform: 'linux', capabilities: {serverTerminal: false}}), {headers: {'Content-Type': 'application/json'}}))
  vi.stubGlobal('fetch', transport)
  const runtime = await import('./web-runtime')
  await runtime.initializeWebRuntime()
  expect(runtime.isWebMode()).toBe(true)
  expect(runtime.serverTerminalEnabled()).toBe(false)
  expect(runtime.localTerminalLabel()).toBe('服务端终端')

  await fetch(`${origin}/wails/runtime`, {method: 'POST', body: '{}'})
  const mutation = transport.mock.calls.at(-1)![0] as unknown as Request
  expect(mutation.headers.get('X-Ding-CSRF')).toBe('test-csrf')
  expect(mutation.credentials).toBe('same-origin')

  await fetch(`${origin}/api/files/download?sessionId=test&path=/a`)
  const read = transport.mock.calls.at(-1)![0] as unknown as Request
  expect(read.headers.has('X-Ding-CSRF')).toBe(false)

  await fetch('https://example.com/api/foreign', {method: 'POST', body: '{}'})
  expect(transport.mock.calls.at(-1)![0]).toBe('https://example.com/api/foreign')
})

it('keeps desktop startup available when the native asset host has no bootstrap route', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('', {status: 404})))
  const runtime = await import('./web-runtime')
  await runtime.initializeWebRuntime()
  expect(runtime.isWebMode()).toBe(false)
  expect(runtime.serverTerminalEnabled()).toBe(true)
})

it('routes authenticated Web events to subscribers and closes the socket when unsubscribed', async () => {
  class FakeWebSocket {
    static instances: FakeWebSocket[] = []
    readonly url: string
    readonly listeners = new Map<string, ((event: any) => void)[]>()
    close = vi.fn(() => this.emit('close', {}))
    constructor(url: string) { this.url = url; FakeWebSocket.instances.push(this) }
    addEventListener(name: string, callback: (event: any) => void) {
      this.listeners.set(name, [...(this.listeners.get(name) ?? []), callback])
    }
    emit(name: string, event: any) { for (const callback of this.listeners.get(name) ?? []) callback(event) }
  }
  vi.stubGlobal('WebSocket', FakeWebSocket)
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({mode: 'web', csrfToken: 'test-csrf', serverPlatform: 'linux', capabilities: {}}), {headers: {'Content-Type': 'application/json'}})))
  const runtime = await import('./web-runtime')
  await runtime.initializeWebRuntime()
  const handler = vi.fn()
  const off = runtime.webEventsOn('ssh:status:session', handler)
  const socket = FakeWebSocket.instances[0]
  expect(socket.url).toContain('/wails/events')
  socket.emit('message', {data: JSON.stringify({name: 'ssh:status:session', data: {status: 'connected'}})})
  expect(handler).toHaveBeenCalledWith({status: 'connected'})
  off()
  expect(socket.close).toHaveBeenCalledOnce()
})
