export function isTerminalPasteShortcut(event: KeyboardEvent): boolean {
  if (event.altKey) return false
  if (event.key === 'Insert' && event.shiftKey) return true
  return (event.key === 'v' || event.key === 'V') && (event.ctrlKey || event.metaKey)
}

export function isTerminalCopyShortcut(event: KeyboardEvent): boolean {
  if (event.altKey || !['c', 'C'].includes(event.key)) return false
  return (event.metaKey && !event.ctrlKey) || (event.ctrlKey && event.shiftKey)
}

/** Browser paste needs its default action, including on an HTTP LAN origin.
 * Contain the key so xterm cannot also send Ctrl+V as a control character. */
export function handleTerminalPasteShortcut(event: KeyboardEvent, web: boolean, paste: () => void): boolean {
  if (!isTerminalPasteShortcut(event)) return false
  event.stopPropagation()
  if (!web) {
    event.preventDefault()
    paste()
  }
  return true
}

/** Deliver one clipboard event through xterm.paste, preserving its bracketed
 * paste handling while preventing xterm's own listener from delivering it twice. */
export function handleTerminalPasteEvent(event: ClipboardEvent, paste: (text: string) => void): void {
  const text = event.clipboardData?.getData('text/plain')
  if (!text) return
  event.preventDefault()
  event.stopPropagation()
  paste(text)
}
