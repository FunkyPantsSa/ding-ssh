import type {SerialOptions} from '../services/serial'

export function defaultSerialOptions(): SerialOptions {
  return {portName: '', baudRate: 115200, dataBits: 8, parity: 'none', stopBits: 1, enterMode: 'cr', deviceHint: {}}
}

export function portKey(name: string) {
  return name.replace(/^\/dev\/tty\./, '/dev/cu.').replace(/^com(?=[0-9]+$)/i, 'COM')
}

export function serialLine(options: SerialOptions): string {
  return `${options.baudRate} ${options.dataBits}${options.parity.slice(0, 1).toUpperCase()}${options.stopBits}`
}

export function serialParameters(options: SerialOptions): string {
  return `${options.portName} · ${serialLine(options)} · ${options.enterMode.toUpperCase()}`
}

export function serialText(text: string, enterMode: string, paste = false): Uint8Array {
  const newline = enterMode === 'lf' ? '\n' : enterMode === 'crlf' ? '\r\n' : '\r'
  return new TextEncoder().encode(paste ? text.replace(/\r\n|\r|\n/g, newline) : text)
}

export function serialBase64(bytes: Uint8Array): string {
  return btoa(String.fromCharCode(...bytes))
}
