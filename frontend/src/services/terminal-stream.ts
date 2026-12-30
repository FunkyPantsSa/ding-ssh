import { Call, Stream } from '@wailsio/runtime'
import { isDesktop } from './desktop-environment'
import {isWebMode, webTerminalSocket} from './web-runtime'

export interface TerminalStreamClient {
  send(data: Uint8Array | string): void
  sendInteractive(data: string, command: string): void
  sendResize(cols: number, rows: number): void
  close(): void
  isOpen(): boolean
  wasTakenOver?(): boolean
}

interface OutputOptions {
  generation?: number
  onGap?: (missing: number) => void
  // The first snapshot of a reattached view predates this renderer. It is
  // display-only. A later reconnect of the transport resumes live parsing.
  onSnapshot?: (data: Uint8Array) => void
}

export function openTerminalStream(
  sessionId: string,
  onOutput: (data: Uint8Array) => void,
  onStatusChange?: (open: boolean) => void,
  options: OutputOptions = {},
): TerminalStreamClient | null {
  if (isWebMode()) return openWebTerminalStream(sessionId, onOutput, onStatusChange, options)
  if (typeof window === 'undefined' || (!isDesktop() && !options.generation)) return null

  const generation = options.generation
  let socket: ReturnType<typeof Stream> | undefined
  let stopped = false
  let ready = false
  let nextOffset = 0
  let initial = true
  let failures = 0
  let timeout: ReturnType<typeof setTimeout> | undefined
  let retry: ReturnType<typeof setTimeout> | undefined
  let poll: ReturnType<typeof setTimeout> | undefined
  let fetching = false

  // Native frames and the temporary RPC fallback both use absolute offsets.
  // A late response cannot duplicate data or rewind the position of a view.
  const accept = (frame: Uint8Array) => {
    if (frame.length < 8) return false
    const start = Number(new DataView(frame.buffer, frame.byteOffset).getBigUint64(0, false))
    if (!Number.isSafeInteger(start)) return false
    const snapshot = initial && options.onSnapshot
    initial = false
    if (start > nextOffset) options.onGap?.(start - nextOffset)
    const bytes = frame.subarray(8 + Math.max(0, nextOffset - start))
    if (bytes.length) (snapshot || onOutput)(bytes)
    nextOffset = Math.max(nextOffset, start + frame.length - 8)
    return true
  }

  const close = () => {
    stopped = true
    ready = false
    clearTimeout(retry)
    clearTimeout(timeout)
    clearTimeout(poll)
    socket?.close()
    socket = undefined
  }

  // Only read Base64 on demand when the binary channel is unavailable.
  // Keep one outstanding call, including across a late attach response.
  const readFallback = async () => {
    if (stopped || ready || fetching) return
    fetching = true
    let delay = 1000
    try {
      const data: string = await Call.ByName('ding-ssh/internal/apphost.App.ReadDesktopOutput', sessionId, generation, nextOffset)
      if (stopped || ready) return
      if (!data) return close()
      const bytes = Uint8Array.from(atob(data), c => c.charCodeAt(0))
      if (accept(bytes)) delay = bytes.length > 8 ? 0 : 60
    } catch {
      // The screen may be locked. Re-check on the next attempt.
    } finally {
      fetching = false
      if (!stopped && !ready) poll = setTimeout(readFallback, delay)
    }
  }

  const reconnect = () => {
    if (stopped) return
    clearTimeout(timeout)
    clearTimeout(poll)
    const failed = socket
    socket = undefined
    failed?.close()
    ready = false
    onStatusChange?.(false)
    void readFallback()
    retry = setTimeout(connect, Math.min(500 * 2 ** failures++, 15_000))
  }

  const connect = () => {
    if (stopped) return
    try {
      const current = socket = Stream('terminal')
      current.binaryType = 'arraybuffer'
      timeout = setTimeout(reconnect, 1500)
      current.addEventListener('open', () => {
        if (stopped || socket !== current) return
        try {
          current.send(JSON.stringify({action: 'attach', sessionId, generation, offset: nextOffset}))
        } catch { reconnect() }
      })
      current.addEventListener('message', event => {
        if (stopped || socket !== current) return
        const payload = (event as MessageEvent).data
        const frame = payload instanceof ArrayBuffer ? new Uint8Array(payload) : payload
        if (!(frame instanceof Uint8Array) || !accept(frame)) return reconnect()
        // Go acknowledges registration with a snapshot, even on a quiet PTY.
        if (!ready) {
          clearTimeout(timeout)
          clearTimeout(poll)
          ready = true
          failures = 0
          onStatusChange?.(true)
        }
      })
      const lost = () => { if (current === socket) reconnect() }
      current.addEventListener('close', lost)
      current.addEventListener('error', lost)
    } catch { reconnect() }
  }

  const send = (frame: string | Uint8Array<ArrayBuffer>) => {
    if (!ready || !socket) return
    // The transport may have accepted this input before failing. Never retry.
    try { socket.send(frame) } catch { reconnect() }
  }
  connect()
  return {
    send(data) {
      const bytes = typeof data === 'string' ? new TextEncoder().encode(data) : data
      const frame = new Uint8Array(1 + bytes.length)
      frame.set(bytes, 1)
      send(frame)
    },
    sendInteractive: (data, command) => send(JSON.stringify({action: 'input_interactive', sessionId, data, command})),
    sendResize: (cols, rows) => send(JSON.stringify({action: 'resize', sessionId, cols, rows})),
    close,
    isOpen: () => ready,
  }
}

function openWebTerminalStream(sessionId: string, onOutput: (data: Uint8Array) => void, onStatusChange: ((open: boolean) => void) | undefined, options: OutputOptions): TerminalStreamClient {
  let socket: WebSocket
  let closed = false
  let takenOver = false
  let open = false
  let nextOffset = 0
  let attempt = 0
  let retry: ReturnType<typeof setTimeout> | undefined
  const send = (data: string | Uint8Array) => { if (open && !takenOver) socket.send(data as string) }
  const connect = () => {
    if (closed || takenOver) return
    socket = webTerminalSocket()
    socket.binaryType = 'arraybuffer'
    socket.addEventListener('open', () => {
      open = true
      attempt = 0
      socket.send(JSON.stringify({action: 'attach', sessionId, offset: nextOffset}))
      onStatusChange?.(true)
    })
    socket.addEventListener('message', (event: MessageEvent) => {
      if (!(event.data instanceof ArrayBuffer) || event.data.byteLength < 8) return
      const view = new DataView(event.data)
      const rawOffset = view.getBigUint64(0, false)
      if (rawOffset === 0xffffffffffffffffn) {
        const control = new TextDecoder().decode(new Uint8Array(event.data, 8))
        if (control.includes('taken-over')) {takenOver = true; open = false; onStatusChange?.(false)}
        return
      }
      if (rawOffset > BigInt(Number.MAX_SAFE_INTEGER)) {socket.close(); return}
      const offset = Number(rawOffset)
      const bytes = new Uint8Array(event.data, 8)
      if (offset > nextOffset) options.onGap?.(offset - nextOffset)
      const skip = Math.max(0, nextOffset - offset)
      if (skip >= bytes.length) return
      onOutput(bytes.subarray(skip))
      nextOffset = offset + bytes.length
    })
    socket.addEventListener('close', () => {
      open = false
      onStatusChange?.(false)
      if (!closed && !takenOver) retry = setTimeout(connect, Math.min(1000 * 2 ** attempt++, 15_000))
    })
    socket.addEventListener('error', () => {open = false; onStatusChange?.(false)})
  }
  connect()
  return {
    send,
    sendInteractive: (data, command) => send(JSON.stringify({action: 'input_interactive', sessionId, data, command})),
    sendResize: (cols, rows) => send(JSON.stringify({action: 'resize', sessionId, cols, rows})),
    close() {closed = true; open = false; clearTimeout(retry); socket.close()},
    isOpen: () => open,
    wasTakenOver: () => takenOver,
  }
}
