import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {Clipboard} from '@wailsio/runtime'
import {CopyText} from './backend'
import {ClipboardGetText, ClipboardSetText} from './desktop'
import {isWebMode} from './web-runtime'

vi.mock('@wailsio/runtime', () => ({Clipboard: {Text: vi.fn()}, Events: {On: vi.fn()}, Window: {}}))
vi.mock('./backend', () => ({CopyText: vi.fn()}))
vi.mock('./web-runtime', () => ({isWebMode: vi.fn()}))

const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
const originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand')
const execCommand = vi.fn<(...args: unknown[]) => boolean>()

function setClipboard(value: Partial<Clipboard> | undefined) {
  Object.defineProperty(navigator, 'clipboard', {configurable: true, value})
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(isWebMode).mockReturnValue(true)
  setClipboard(undefined)
  execCommand.mockReturnValue(true)
  Object.defineProperty(document, 'execCommand', {configurable: true, value: execCommand})
})

afterEach(() => {
  vi.restoreAllMocks()
  document.body.replaceChildren()
  document.getSelection()?.removeAllRanges()
  if (originalClipboard) Object.defineProperty(navigator, 'clipboard', originalClipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
  if (originalExecCommand) Object.defineProperty(document, 'execCommand', originalExecCommand)
  else Reflect.deleteProperty(document, 'execCommand')
})

it('uses the native desktop clipboard without accessing browser clipboard APIs', async () => {
  vi.mocked(isWebMode).mockReturnValue(false)
  vi.mocked(Clipboard.Text).mockResolvedValue('native clipboard')
  await expect(ClipboardGetText()).resolves.toBe('native clipboard')
  await ClipboardSetText('native copy')
  expect(CopyText).toHaveBeenCalledWith('native copy')
  expect(execCommand).not.toHaveBeenCalled()
})

it('reports how to paste when an HTTP browser has no Clipboard API', async () => {
  await expect(ClipboardGetText()).rejects.toThrow('Ctrl+V / ⌘V')
  expect(Clipboard.Text).not.toHaveBeenCalled()
})

it('uses the browser clipboard when available', async () => {
  const readText = vi.fn(async () => 'browser clipboard')
  const writeText = vi.fn(async () => {})
  setClipboard({readText, writeText})
  await expect(ClipboardGetText()).resolves.toBe('browser clipboard')
  await ClipboardSetText('browser copy')
  expect(writeText).toHaveBeenCalledWith('browser copy')
  expect(execCommand).not.toHaveBeenCalled()
})

it('copies on HTTP and restores focused input selection without scrolling', async () => {
  const field = document.createElement('textarea')
  field.value = 'keep this input'
  document.body.append(field)
  field.focus()
  field.setSelectionRange(2, 6, 'backward')
  field.scrollTop = 12
  field.scrollLeft = 7
  const focus = vi.spyOn(field, 'focus')
  execCommand.mockImplementation(() => {
    const copying = document.activeElement as HTMLTextAreaElement
    expect(copying).not.toBe(field)
    expect(copying.value).toBe('copied value')
    expect(copying.selectionStart).toBe(0)
    expect(copying.selectionEnd).toBe('copied value'.length)
    return true
  })

  await ClipboardSetText('copied value')

  expect(execCommand).toHaveBeenCalledWith('copy')
  expect(document.activeElement).toBe(field)
  expect([field.selectionStart, field.selectionEnd, field.selectionDirection]).toEqual([2, 6, 'backward'])
  expect([field.scrollTop, field.scrollLeft]).toEqual([12, 7])
  expect(focus).toHaveBeenCalledWith({preventScroll: true})
  expect(document.querySelectorAll('textarea')).toHaveLength(1)
})

it('falls back after a rejected browser write and preserves the DOM selection', async () => {
  setClipboard({writeText: vi.fn(async () => {throw new Error('NotAllowedError')})})
  const element = document.createElement('p')
  element.textContent = 'selected terminal text'
  document.body.append(element)
  const range = document.createRange()
  range.setStart(element.firstChild!, 2)
  range.setEnd(element.firstChild!, 10)
  document.getSelection()!.addRange(range)
  execCommand.mockImplementation(() => {
    document.getSelection()!.removeAllRanges()
    return true
  })

  await ClipboardSetText('copied')

  expect(execCommand).toHaveBeenCalledWith('copy')
  expect(document.getSelection()!.toString()).toBe('lected t')
  expect(document.querySelector('textarea')).toBeNull()
})

it.each(['returns false', 'throws'])('cleans up and restores focus when legacy copy %s', async (failure) => {
  const field = document.createElement('input')
  field.value = 'keep selection'
  document.body.append(field)
  field.focus()
  field.setSelectionRange(1, 5)
  execCommand.mockImplementation(() => {
    if (failure === 'throws') throw new Error('copy unavailable')
    return false
  })

  await expect(ClipboardSetText('failed copy')).rejects.toThrow()

  expect(document.activeElement).toBe(field)
  expect([field.selectionStart, field.selectionEnd]).toEqual([1, 5])
  expect(document.querySelector('textarea')).toBeNull()
})
