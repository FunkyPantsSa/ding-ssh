/** xterm 会在输入法按键（229）产生字符之前滚到底部。Command、复制和查找无需进入该流程。 */
export function shouldBypassXtermKey(event: KeyboardEvent): boolean {
  if (event.key === 'Meta' || event.code === 'MetaLeft' || event.code === 'MetaRight') return true
  return event.metaKey && (event.keyCode === 229 || /^[cf]$/i.test(event.key))
}

/** Text from xterm is Unicode; base64 debug input is already a binary string. */
export function encodeTerminalInput(data: string, binary = false): string {
  if (binary) return btoa(data)
  const bytes = new TextEncoder().encode(data)
  let raw = ''
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    raw += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000))
  }
  return btoa(raw)
}
