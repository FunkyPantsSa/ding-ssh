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

  feed(data: string) {
    const bytes = Uint8Array.from(atob(data), char => char.charCodeAt(0))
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
