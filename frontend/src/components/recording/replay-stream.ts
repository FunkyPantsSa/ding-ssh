// Replay has no live terminal handlers. Strip terminal strings that can carry
// clipboard, hyperlink, title, device and graphics commands before xterm sees them.
export class ReplayStream {
  private decoder: TextDecoder
  private state: 'ground' | 'escape' | 'string' | 'terminator' = 'ground'
  checkpoint = false

  constructor(private encoding: string) {
    this.decoder = this.makeDecoder()
  }

  private makeDecoder() {
    try { return new TextDecoder(this.encoding || 'utf-8') }
    catch { return new TextDecoder() }
  }

  reset() {
    this.decoder = this.makeDecoder()
    this.state = 'ground'
    this.checkpoint = false
  }

  // Complete only the final UTF-8 scalar through the display-only decoder.
  // Never hand historical bytes to the live protocol or input handlers.
  continuation(bytes: Uint8Array) {
    if (this.state !== 'ground') return
    let i = bytes.length - 1
    while (i >= 0 && bytes.length - i <= 3 && (bytes[i]! & 0xc0) === 0x80) i--
    const lead = bytes[i] ?? 0
    if (lead < 0xc2 || lead > 0xf4) return
    let remaining = (lead < 0xe0 ? 2 : lead < 0xf0 ? 3 : 4) - (bytes.length - i)
    if (remaining <= 0) return
    return (next: Uint8Array) => {
      let consumed = 0
      while (consumed < next.length && remaining && (next[consumed]! & 0xc0) === 0x80) {
        consumed++
        remaining--
      }
      const scalar = this.feedBytes(next.subarray(0, consumed))
      // A split C1 control must not start an escape sequence in live output.
      const text = scalar.charCodeAt(0) >= 0xa0 ? scalar : ''
      return {text, consumed, done: !remaining || consumed < next.length}
    }
  }

  feed(data: string) {
    return this.feedBytes(Uint8Array.from(atob(data), char => char.charCodeAt(0)))
  }

  feedBytes(bytes: Uint8Array) {
    const source = this.decoder.decode(bytes, {stream: true})
    let safe = ''
    for (const char of source) {
      if (this.state === 'string') {
        if (char === '\x07' || char === '\x9c') this.state = 'ground'
        else if (char === '\x1b') this.state = 'terminator'
        continue
      }
      if (this.state === 'terminator') {
        this.state = char === '\\' ? 'ground' : 'string'
        continue
      }
      if (this.state === 'escape') {
        this.state = 'ground'
        if (']P^_X'.includes(char)) {
          this.state = 'string'
          continue
        }
        safe += '\x1b'
      }
      if (char === '\x1b') this.state = 'escape'
      else if ('\x90\x98\x9d\x9e\x9f'.includes(char)) this.state = 'string'
      else safe += char
    }
    this.checkpoint = this.decoder.encoding === 'utf-8' && this.state === 'ground' && bytes.at(-1) === 10
    return safe
  }
}

// A reattached desktop terminal gets a single bounded historical snapshot,
// which may begin inside a file transfer. Never display a Zmodem payload or
// submit it to the live Sentry. Preserve the prompt after a complete ZFIN.
export function desktopSnapshot(bytes: Uint8Array) {
  let omitted = false
  if (bytes.includes(0x18)) {
    // Single-byte decoding preserves the offsets of binary protocol markers.
    const raw = new TextDecoder('latin1').decode(bytes)
    const zfin = '**\x18B0800000000022d'
    const end = raw.lastIndexOf(zfin)
    const tail = end < 0 ? raw : raw.slice(end + zfin.length).replace(/^[\r\n\x11\x13\u0160]*(?:OO)?/, '')
    const unfinished = /\*\x18[ABC]|\x18{5}/.test(tail)
    omitted = end >= 0 || unfinished
    if (omitted) bytes = bytes.subarray(unfinished ? bytes.length : bytes.length - tail.length)
  }
  const stream = new ReplayStream('utf-8')
  const text = stream.feedBytes(bytes)
  return {text, omitted, continuation: stream.continuation(bytes)}
}
