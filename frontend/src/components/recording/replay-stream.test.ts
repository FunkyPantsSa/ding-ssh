import {describe, expect, it} from 'vitest'
import {desktopSnapshot, ReplayStream} from './replay-stream'

const b64 = (bytes: Uint8Array) => btoa(String.fromCharCode(...bytes))
const encode = (text: string) => b64(new TextEncoder().encode(text))

describe('read-only replay stream', () => {
  it('preserves color, cursor operations and split UTF-8', () => {
    const stream = new ReplayStream('utf-8')
    const bytes = new TextEncoder().encode('\x1b[31m中文\x1b[0m\x1b[2J\r\n')
    expect(stream.feed(b64(bytes.slice(0, 6)))).toBe('\x1b[31m')
    expect(stream.feed(b64(bytes.slice(6)))).toBe('中文\x1b[0m\x1b[2J\r\n')
    expect(stream.checkpoint).toBe(true)
  })

  it('drops split clipboard, link, graphics and title strings', () => {
    const stream = new ReplayStream('utf-8')
    expect(stream.feed(encode('safe\x1b'))).toBe('safe')
    expect(stream.feed(encode(']52;c;dGVzdA==\x1b'))).toBe('')
    expect(stream.feed(encode('\\\x1b]8;;https://example.com\x07visible\x1b]8;;\x07'))).toBe('visible')
    expect(stream.feed(encode('\x1bPgraphics\x1b\\\x9d0;title\x9c\x1b_Gimage\x1b\\ok'))).toBe('ok')
  })

  it('drops carried control state after a gap', () => {
    const stream = new ReplayStream('utf-8')
    expect(stream.feed(encode('\x1b]52;c;'))).toBe('')
    stream.reset()
    expect(stream.feed(encode('visible again'))).toBe('visible again')
  })
})

it('omits historical Zmodem bytes but keeps the next prompt and its safe formatting', () => {
  const bytes = (data: string) => new TextEncoder().encode(data)
  expect(desktopSnapshot(bytes('previous**\x18B00000000filedata'))).toEqual({text: '', omitted: true})
  expect(desktopSnapshot(bytes('filedata**\x18B0800000000022d\r\nOOprompt> \x1b]52;c;secret\x07'))).toEqual({text: 'prompt> ', omitted: true})
  expect(desktopSnapshot(bytes('普通输出\x1b[0m'))).toEqual({text: '普通输出\x1b[0m', omitted: false})
})

it('completes only one split scalar, even with single-byte live frames', () => {
  const bytes = new TextEncoder().encode('A中😀B')
  for (let i = 1; i < bytes.length; i++) {
    const snapshot = desktopSnapshot(bytes.slice(0, i))
    let output = snapshot.text
    let offset = i
    if (snapshot.continuation) {
      while (offset < bytes.length) {
        const part = snapshot.continuation(bytes.slice(offset, offset + 1))
        output += part.text
        offset += part.consumed
        if (part.done) break
      }
    }
    expect(output + new TextDecoder().decode(bytes.slice(offset))).toBe('A中😀B')
  }
  const bytesFor = (text: string) => new TextEncoder().encode(text).slice(0, -1)
  expect(desktopSnapshot(bytesFor('\x1b]52;c;中')).continuation).toBeUndefined()
  expect(desktopSnapshot(bytesFor('**\x18B00000000中')).continuation).toBeUndefined()
  expect(desktopSnapshot(bytesFor('\u009b')).continuation!(new Uint8Array([0x9b]))).toMatchObject({done: true, text: ''})
  expect(desktopSnapshot(bytesFor('中')).continuation!(new Uint8Array([27]))).toMatchObject({done: true, consumed: 0})
})
