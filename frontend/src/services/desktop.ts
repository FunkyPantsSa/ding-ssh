import {Clipboard, Events, Window} from '@wailsio/runtime'
import {CopyText} from './backend'
import {isWebMode, webEventsOn} from './web-runtime'

export {isDesktop} from './desktop-environment'

export function EventsOn<T>(name: string, callback: (data: T) => void): () => void {
  if (isWebMode()) return webEventsOn(name, callback)
  return Events.On(name, event => callback(event.data as T))
}

export const ClipboardGetText = (): Promise<string> => {
  if (!isWebMode()) return Clipboard.Text()
  if (!navigator.clipboard?.readText) {
    return Promise.reject(new Error('浏览器无法直接读取剪贴板，请按 Ctrl+V / ⌘V 粘贴'))
  }
  return navigator.clipboard.readText()
}

export const ClipboardSetText = async (text: string) => {
  if (!isWebMode()) return CopyText(text)
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return
    } catch {
      // A browser may expose the API but reject it because of permissions.
    }
  }
  // Browsers on an HTTP LAN origin still support copying during a user action.
  const active = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const selection = document.getSelection()
  const ranges = selection ? Array.from({length: selection.rangeCount}, (_, index) => selection.getRangeAt(index).cloneRange()) : []
  const field = active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement ? active : null
  const fieldSelection = field && field.selectionStart !== null && field.selectionEnd !== null
    ? {start: field.selectionStart, end: field.selectionEnd, direction: field.selectionDirection, scrollTop: field.scrollTop, scrollLeft: field.scrollLeft}
    : null
  const input = document.createElement('textarea')
  input.value = text
  input.readOnly = true
  input.tabIndex = -1
  input.setAttribute('aria-hidden', 'true')
  input.style.position = 'fixed'
  input.style.top = '0'
  input.style.left = '0'
  input.style.opacity = '0'
  try {
    document.body.append(input)
    input.focus({preventScroll: true})
    input.select()
    if (!document.execCommand('copy')) throw new Error('复制失败，请使用浏览器复制菜单')
  } finally {
    input.remove()
    if (active?.isConnected) active.focus({preventScroll: true})
    if (selection) {
      selection.removeAllRanges()
      for (const range of ranges) selection.addRange(range)
    }
    if (field?.isConnected && fieldSelection) {
      field.setSelectionRange(fieldSelection.start, fieldSelection.end, fieldSelection.direction ?? undefined)
      field.scrollTop = fieldSelection.scrollTop
      field.scrollLeft = fieldSelection.scrollLeft
    }
  }
}

export const WindowToggleMaximise = () => Window.ToggleMaximise()
export const WindowMinimise = () => Window.Minimise()
export const WindowClose = () => Window.Close()
export const WindowGetPosition = () => Window.Position()
export const WindowGetSize = async () => {
  const {width, height} = await Window.Size()
  return {w: width, h: height}
}
export const WindowIsMaximised = () => Window.IsMaximised()
export const WindowIsMinimised = () => Window.IsMinimised()
export const WindowMaximise = () => Window.Maximise()
export const WindowReload = () => Window.Reload()
export const WindowSetPosition = (x: number, y: number) => Window.SetPosition(x, y)
export const WindowSetSize = (width: number, height: number) => Window.SetSize(width, height)
export const WindowUnmaximise = () => Window.UnMaximise()
export const WindowUnminimise = () => Window.UnMinimise()
