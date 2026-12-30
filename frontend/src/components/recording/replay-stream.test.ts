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
