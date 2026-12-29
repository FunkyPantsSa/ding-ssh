import {enableAutoUnmount, mount} from '@vue/test-utils'
import {defineComponent, h} from 'vue'
import {afterEach, describe, expect, it, vi} from 'vitest'
import {useHotkeys} from './useHotkeys'
import {HOTKEYS} from '../hotkeys'
import {webBootstrap} from '../services/web-runtime'
import HotkeysSection from '../components/settings/HotkeysSection.vue'

enableAutoUnmount(afterEach)
afterEach(() => { document.body.replaceChildren(); vi.unstubAllGlobals() })

function fixture() {
  const close = vi.fn(), palette = vi.fn()
  mount(defineComponent({setup() {
    useHotkeys([
      {id: 'close-tab', keys: 'Mod+W', label: 'Close tab', scope: 'workspace', run: close},
      {id: 'command-palette', keys: 'Mod+K', label: 'Command palette', scope: 'global', run: palette},
    ])
    return () => h('button', {id: 'outside'}, 'Workspace')
  }}), {attachTo: document.body})
  return {close, palette, outside: document.getElementById('outside')!}
}

function press(target: HTMLElement, key: string) {
  target.focus()
  const event = new KeyboardEvent('keydown', {key, ctrlKey: true, bubbles: true, cancelable: true})
  target.dispatchEvent(event)
}

describe('application hotkey boundaries', () => {
  it('blocks desktop reload shortcuts even from a modal or the xterm input', () => {
    const {outside} = fixture()
    document.body.insertAdjacentHTML('beforeend', '<div class="xterm"><textarea></textarea></div><dialog open><input></dialog>')
    const terminal = document.querySelector('textarea')!
    const input = document.querySelector('input')!
    const terminalKey = vi.fn()
    terminal.addEventListener('keydown', terminalKey)
    const send = (target: HTMLElement, key: string, options: KeyboardEventInit = {}) =>
      target.dispatchEvent(new KeyboardEvent('keydown', {key, bubbles: true, cancelable: true, ...options}))
    for (const target of [outside, input, terminal]) {
      expect(send(target, 'r', {metaKey: true})).toBe(false)
      expect(send(target, 'R', {metaKey: true, shiftKey: true})).toBe(false)
    }
    expect(terminalKey).not.toHaveBeenCalled()
    expect(send(terminal, 'r', {ctrlKey: true})).toBe(false)
    expect(send(terminal, 'F5')).toBe(false)
    expect(send(terminal, 'r')).toBe(true)
    expect(terminalKey.mock.calls.map(([event]) => event.key)).toEqual(['r', 'F5', 'r'])
  })

  it('leaves reload shortcuts alone in a regular browser', () => {
    webBootstrap.value = {mode: 'web', serverPlatform: 'linux', capabilities: {}}
    try {
      const {outside} = fixture()
      for (const options of [{key: 'r', metaKey: true}, {key: 'r', ctrlKey: true}, {key: 'F5'}]) {
        expect(outside.dispatchEvent(new KeyboardEvent('keydown', {...options, bubbles: true, cancelable: true}))).toBe(true)
      }
    } finally { webBootstrap.value = null }
  })

  it('leaves already handled keys with the focused control', () => {
    const {close, outside} = fixture()
    outside.addEventListener('keydown', event => event.preventDefault())
    press(outside, 'w')
    expect(close).not.toHaveBeenCalled()
  })

  it('does not close tabs or open a palette through a security modal button', () => {
    const {close, palette, outside} = fixture()
    const modal = document.createElement('section')
    modal.setAttribute('aria-modal', 'true')
    modal.innerHTML = '<button>Trust and connect</button><input type="checkbox">'
    document.body.append(modal)
    for (const target of [modal.querySelector('button')!, modal.querySelector('input')!, outside]) {
      press(target, 'w')
      press(target, 'k')
    }
    expect(close).not.toHaveBeenCalled()
    expect(palette).not.toHaveBeenCalled()
  })

  it('allows closing the active palette with its toggle while isolating other workspace hotkeys', () => {
    const {close, palette, outside} = fixture()
    const modal = document.createElement('section')
    modal.setAttribute('aria-modal', 'true')
    modal.setAttribute('data-ui', 'command-palette')
    modal.innerHTML = '<input>'
    document.body.append(modal)
    const input = modal.querySelector('input')!
    press(input, 'w')
    press(input, 'k')
    expect(close).not.toHaveBeenCalled()
    expect(palette).toHaveBeenCalledOnce()
    modal.remove()
    press(outside, 'w')
    expect(close).toHaveBeenCalledOnce()
  })
})

describe('Command+D', () => {
  it('shows Command in the Mac shortcut list and retains Ctrl on Windows', () => {
    vi.stubGlobal('navigator', {platform: 'MacIntel'})
    const mac = mount(HotkeysSection)
    expect(mac.get('[data-testid="hotkey-close-tab"] kbd').text()).toBe('Command + D')
    expect(mac.text()).toContain('Command + Shift + B')
    expect(mac.text()).not.toContain('⌘')
    vi.stubGlobal('navigator', {platform: 'Win32'})
    const windows = mount(HotkeysSection)
    expect(windows.get('[data-testid="hotkey-close-tab"] kbd').text()).toBe('Ctrl + W')
  })

  it('closes once from xterm and leaves Ctrl+D, forms, composition and dialogs alone', () => {
    vi.stubGlobal('navigator', {platform: 'MacIntel'})
    const close = vi.fn()
    const terminal = vi.fn()
    mount(defineComponent({setup() {
      useHotkeys([{...HOTKEYS.find(item => item.id === 'close-tab')!, run: close}])
      return () => h('div', {class: 'xterm'}, [
        h('textarea', {class: 'xterm-helper-textarea', onKeydown: terminal}),
        h('input'),
      ])
    }}), {attachTo: document.body})
    const target = document.querySelector('textarea')!
    const send = (options: KeyboardEventInit = {}, element: HTMLElement = target) => {
      element.focus()
      const event = new KeyboardEvent('keydown', {key: 'd', metaKey: true, bubbles: true, cancelable: true, ...options})
      element.dispatchEvent(event)
      return event.defaultPrevented
    }
    expect(send()).toBe(true)
    expect(send({repeat: true})).toBe(true)
    expect(terminal).not.toHaveBeenCalled()
    expect(send({metaKey: false, ctrlKey: true})).toBe(false)
    expect(terminal).toHaveBeenCalledOnce()
    expect(send({isComposing: true})).toBe(false)
    expect(send({shiftKey: true})).toBe(false)
    expect(send({ctrlKey: true})).toBe(false)
    expect(send({}, document.querySelector('input')!)).toBe(false)
    document.body.insertAdjacentHTML('beforeend', '<dialog open></dialog>')
    expect(send()).toBe(false)
    expect(close).toHaveBeenCalledOnce()
  })
})
