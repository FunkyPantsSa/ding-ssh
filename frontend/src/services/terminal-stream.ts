import { Stream } from '@wailsio/runtime'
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

/**
 * openTerminalStream 为指定会话打开高效双向 Stream 连接。
 * 在桌面环境下通过 Wails v3 Stream 传输原始二进制数据，彻底去除 Base64 与事件队列开销。
 * 非桌面环境（如测试、浏览器预览）优雅返回 null，自动回退到常规 RPC/事件通信。
 */
export function openTerminalStream(
  sessionId: string,
  onOutput: (data: Uint8Array) => void,
  onStatusChange?: (open: boolean) => void,
): TerminalStreamClient | null {
  if (isWebMode()) return openWebTerminalStream(sessionId, onOutput, onStatusChange)
  if ((!isDesktop() && !isWebMode()) || typeof window === 'undefined') {
    return null
  }

  try {
    const socket = Stream('terminal')
    socket.binaryType = 'arraybuffer'
    let open = false

    socket.addEventListener('open', () => {
      open = true
      onStatusChange?.(true)
      socket.send(JSON.stringify({ action: 'attach', sessionId }))
    })

    socket.addEventListener('message', ((ev: Event) => {
      const messageEvent = ev as MessageEvent
      if (messageEvent.data instanceof ArrayBuffer) {
        onOutput(new Uint8Array(messageEvent.data))
      } else if (messageEvent.data instanceof Uint8Array) {
        onOutput(messageEvent.data)
      } else if (typeof messageEvent.data === 'string') {
        onOutput(new TextEncoder().encode(messageEvent.data))
      }
    }) as EventListener)

    socket.addEventListener('close', () => {
      open = false
      onStatusChange?.(false)
    })

    socket.addEventListener('error', () => {
      open = false
      onStatusChange?.(false)
    })

    return {
      send(data: Uint8Array | string) {
        if (!open) return
        socket.send(data)
      },
      sendInteractive(data: string, command: string) {
        if (!open) return
        socket.send(JSON.stringify({
          action: 'input_interactive',
          sessionId,
          data,
          command,
        }))
      },
      sendResize(cols: number, rows: number) {
        if (!open) return
        socket.send(JSON.stringify({
          action: 'resize',
          sessionId,
          cols,
          rows,
        }))
      },
      close() {
        open = false
        try {
          socket.close()
        } catch {
          // ignore
        }
      },
      isOpen() {
        return open
      },
    }
  } catch (err) {
    console.warn('[terminal-stream] 启动终端 Stream 失败，将使用事件降级通道:', err)
    return null
  }
}

function openWebTerminalStream(sessionId: string, onOutput: (data: Uint8Array) => void, onStatusChange?: (open: boolean) => void): TerminalStreamClient {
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
