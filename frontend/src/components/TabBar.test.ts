import {DOMWrapper, flushPromises, mount} from '@vue/test-utils'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {nextTick, reactive} from 'vue'
import {createPinia, setActivePinia} from 'pinia'
import type {ServerSessionTab} from '../types'

const sessions = reactive({
  draggingTabId: '', draggingSplitGroup: false, paneZoomed: false, paneViewport: {width: 1200, height: 800},
  planSplit: vi.fn(() => ({})),
  leafByTabId: vi.fn(), detachTabFromSplit: vi.fn(), moveTabToEnd: vi.fn(), reorientSplit: vi.fn(), equalizeSplit: vi.fn(), togglePaneFocus: vi.fn(),
  tabs: [] as ServerSessionTab[], activeId: 'one', panes: null as unknown, splitShown: false,
  collectLeaves: vi.fn(() => [{paneActiveId: 'one'}, {paneActiveId: 'two'}]),
  activateTab: vi.fn(), closeTab: vi.fn(), showSplit: vi.fn(), closeSplitGroup: vi.fn(), cancelSplit: vi.fn(),
})
const ui = {view: 'workspace', showWorkspace: vi.fn(), showServers: vi.fn(), requestEditServer: vi.fn(), openTerminalSidebar: vi.fn()}
const servers = {servers: [{id: 'saved-two'}]}
vi.mock('../stores/sessions', () => ({useSessionsStore: () => sessions}))
vi.mock('../stores/servers', () => ({useServersStore: () => servers}))
vi.mock('../stores/ui', () => ({useUIStore: () => ui}))
const {showError} = vi.hoisted(() => ({showError: vi.fn()}))
vi.mock('../composables/useToast', () => ({useToast: () => ({error: showError})}))
vi.mock('../services/backend', () => ({OpenTerminalWindow: vi.fn().mockResolvedValue(undefined), OpenSFTPWindow: vi.fn().mockResolvedValue(undefined)}))
vi.mock('../utils/clipboard', () => ({copyText: vi.fn().mockResolvedValue(undefined)}))
import {copyText} from '../utils/clipboard'
import {OpenSFTPWindow, OpenTerminalWindow} from '../services/backend'
import TabBar from './TabBar.vue'

beforeEach(() => {
  setActivePinia(createPinia())
  ui.view = 'workspace'
  sessions.draggingTabId = ''
  sessions.draggingSplitGroup = false
  sessions.paneZoomed = false
  sessions.paneViewport = {width: 1200, height: 800}
  sessions.leafByTabId.mockReturnValue(null)
  sessions.activeId = 'one'
  sessions.tabs = [
    {clientId: 'one', serverName: '第一台', status: 'connected', node: {host: 'one'}},
    {clientId: 'two', serverName: '第二台', status: 'connected', node: {host: 'two', id: 'saved-two'}},
  ] as ServerSessionTab[]
  sessions.panes = null
  sessions.splitShown = false
  vi.clearAllMocks()
})
afterEach(() => {
  window.getSelection()?.removeAllRanges()
  document.body.innerHTML = ''
})

it.each([false, true])('edits the saved server and reconnects the targeted tab, side=%s', async side => {
  const wrapper = mount(TabBar, {props: {side}, global: {stubs: {Icon: true}}})
  const target = wrapper.get('[data-tab-id="two"]')
  const menuButton = (label: string) => new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
    .findAll('button').find(button => button.text() === label)!

  await target.trigger('contextmenu')
  await menuButton('编辑连接配置').trigger('click')
  expect(ui.showServers).toHaveBeenCalledOnce()
  expect(ui.requestEditServer).toHaveBeenCalledExactlyOnceWith('saved-two')

  const listener = vi.fn()
  window.addEventListener('terminal:reconnect-active', listener, {once: true})
  await target.trigger('contextmenu')
  await menuButton('重新连接').trigger('click')
  expect(listener.mock.calls[0]?.[0].detail).toBe('two')
  expect(sessions.activateTab).toHaveBeenCalledExactlyOnceWith('two')
  expect(sessions.tabs.map(tab => tab.clientId)).toEqual(['one', 'two'])
  window.removeEventListener('terminal:reconnect-active', listener)
  wrapper.unmount()
})

describe('session tab copy actions', () => {
  it.each([
    {side: false, local: false},
    {side: true, local: false},
    {side: false, local: true},
    {side: true, local: true},
  ])('copies the displayed name for side=$side, local=$local', async ({side, local}) => {
    sessions.tabs[0]!.node.name = '原始配置名称'
    if (local) {
      sessions.tabs[0]!.kind = 'local'
      sessions.tabs[0]!.serverName = '本地终端'
    }
    const wrapper = mount(TabBar, {props: {side}, global: {stubs: {Icon: true}}})
    await wrapper.get('[data-tab-id="one"]').trigger('contextmenu')
    const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
    const copyName = menu.findAll('button').find(button => button.text() === '复制名称')!
    expect(copyName.attributes('disabled')).toBeUndefined()

    await copyName.trigger('click')
    await flushPromises()

    expect(copyText).toHaveBeenCalledOnce()
    expect(copyText).toHaveBeenCalledWith(local ? '本地终端' : '第一台')
    expect(document.querySelector('[data-ui="context-menu"]')).toBeNull()
    expect(sessions.activateTab).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('continues copying the host from the IP action', async () => {
    const wrapper = mount(TabBar, {global: {stubs: {Icon: true}}})
    await wrapper.get('[data-tab-id="one"]').trigger('contextmenu')
    const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
    await menu.findAll('button').find(button => button.text() === '复制IP')!.trigger('click')
    await flushPromises()
    expect(copyText).toHaveBeenCalledWith('one')
    wrapper.unmount()
  })
})

describe('session tab context-menu selection', () => {
  it.each([false, true])('clears a selection contained in the right-clicked tab, side=%s', async side => {
    const wrapper = mount(TabBar, {props: {side}, attachTo: document.body, global: {stubs: {Icon: true}}})
    const trigger = wrapper.get('[data-tab-id="one"] .tab-main')
    const range = document.createRange()
    range.selectNodeContents(trigger.element)
    const selection = window.getSelection()!
    selection.addRange(range)
    expect(selection.toString()).toContain('第一台')

    await trigger.trigger('contextmenu')

    expect(selection.toString()).toBe('')
    expect(selection.isCollapsed).toBe(true)
    expect(document.querySelector('[data-ui="context-menu"]')).not.toBeNull()
    expect(sessions.activateTab).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each([
    {side: false, target: 'terminal'},
    {side: true, target: 'terminal'},
    {side: false, target: 'another-tab'},
    {side: true, target: 'another-tab'},
    {side: false, target: 'spanning-regions'},
    {side: true, target: 'spanning-regions'},
  ])('preserves a $target selection when opening a tab menu, side=$side', async ({side, target}) => {
    const wrapper = mount(TabBar, {props: {side}, attachTo: document.body, global: {stubs: {Icon: true}}})
    const terminal = document.createElement('pre')
    terminal.textContent = 'selected terminal output'
    document.body.append(terminal)
    const trigger = wrapper.get('[data-tab-id="one"] .tab-main')
    const range = document.createRange()
    if (target === 'spanning-regions') {
      range.setStart(trigger.element, 0)
      range.setEnd(terminal.firstChild!, terminal.textContent!.length)
    } else {
      range.selectNodeContents(target === 'terminal' ? terminal : wrapper.get('[data-tab-id="two"] .tab-main').element)
    }
    const selection = window.getSelection()!
    selection.addRange(range)
    const selectedText = selection.toString()
    expect(selectedText).not.toBe('')

    await trigger.trigger('contextmenu')

    expect(selection.rangeCount).toBe(1)
    if (target === 'spanning-regions') {
      // Teleport inserts the menu between these endpoints, adding its text to the range.
      expect(selection.toString()).toContain('第一台')
      expect(selection.toString()).toContain('selected terminal output')
    } else {
      expect(selection.toString()).toBe(selectedText)
    }
    expect(selection.getRangeAt(0).startContainer).toBe(range.startContainer)
    expect(selection.getRangeAt(0).endContainer).toBe(range.endContainer)
    wrapper.unmount()
  })

  it.each([false, true])('requires choosing a group member instead of silently copying the focused pane, side=%s', async side => {
    sessions.panes = {}
    sessions.activeId = 'two'
    const wrapper = mount(TabBar, {props: {side}, attachTo: document.body, global: {stubs: {Icon: true}}})
    const trigger = wrapper.get('.tab-main')
    const range = document.createRange()
    range.selectNodeContents(trigger.element)
    const selection = window.getSelection()!
    selection.addRange(range)
    expect(selection.toString()).toContain('第一台')

    await trigger.trigger('contextmenu')

    expect(selection.toString()).toBe('')
    const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
    expect(menu.text()).toContain('复制终端')
    expect(menu.text()).toContain('复制 IP')
    expect(menu.text()).toContain('左右排列')
    await menu.findAll('button').find(button => button.text() === '复制 IP')!.trigger('click')
    await flushPromises()
    expect(copyText).not.toHaveBeenCalled()
    const submenu = new DOMWrapper(document.querySelector<HTMLElement>('.split-submenu')!)
    expect(menu.element.contains(submenu.element)).toBe(false)
    await submenu.findAll('button')[0]!.trigger('click')
    await flushPromises()
    expect(copyText).toHaveBeenCalledWith('one')
    wrapper.unmount()
  })

  it('cancels the split when the merged tab is dropped in the empty sidebar area', async () => {
    sessions.panes = {}
    const wrapper = mount(TabBar, {props: {side: true}, global: {stubs: {Icon: true}}})

    await wrapper.get('.side-tabs > .side-tab').trigger('dragstart')
    await wrapper.get('.side-tabs-fill').trigger('drop')

    expect(sessions.cancelSplit).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it.each([false, true])('prevents right-button selection without blocking left-button activation, side=%s', async side => {
    const wrapper = mount(TabBar, {props: {side}, global: {stubs: {Icon: true}}})
    const trigger = wrapper.get('[data-tab-id="one"] .tab-main')
    for (const eventType of ['pointerdown', 'mousedown']) {
      const right = new MouseEvent(eventType, {button: 2, bubbles: true, cancelable: true})
      trigger.element.dispatchEvent(right)
      expect(right.defaultPrevented).toBe(true)
      const left = new MouseEvent(eventType, {button: 0, bubbles: true, cancelable: true})
      trigger.element.dispatchEvent(left)
      expect(left.defaultPrevented).toBe(false)
    }

    await trigger.trigger('click')

    expect(sessions.activateTab).toHaveBeenCalledWith('one')
    wrapper.unmount()
  })
})

describe('session tab keyboard controls', () => {
  it.each([false, true])('uses separate native activate and close buttons, side=%s', async side => {
    const wrapper = mount(TabBar, {props: {side}, global: {stubs: {Icon: true}}})
    expect(wrapper.get('[data-ui="tabbar"]').attributes('data-keyboard-nav')).toBe(side ? 'vertical' : 'horizontal')
    const row = wrapper.get('[data-tab-id="one"]')
    expect(row.element.tagName).toBe('DIV')
    expect(row.get('.tab-main').element.tagName).toBe('BUTTON')
    expect(row.get('.tab-main').attributes('aria-pressed')).toBe('true')
    expect(row.get('.tab-close').element.tagName).toBe('BUTTON')
    expect(row.get('.tab-close').attributes('aria-label')).toContain('第一台')
    expect(wrapper.find('button button').exists()).toBe(false)
    await row.get('.tab-main').trigger('click')
    expect(sessions.activateTab).toHaveBeenCalledWith('one')
    sessions.activateTab.mockClear()
    await row.get('.tab-close').trigger('click')
    expect(sessions.closeTab).toHaveBeenCalledWith('one')
    expect(sessions.activateTab).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('returns to the workspace when a top tab is clicked from another page', async () => {
    ui.view = 'settings'
    const wrapper = mount(TabBar, {props: {side: false}, global: {stubs: {Icon: true}}})
    expect(wrapper.get('[data-tab-id="one"] .tab-main').attributes('aria-pressed')).toBe('false')

    await wrapper.get('[data-tab-id="one"] .tab-main').trigger('click')

    expect(ui.showWorkspace).toHaveBeenCalledOnce()
    expect(sessions.activateTab).toHaveBeenCalledWith('one')
    wrapper.unmount()
  })

  it('opens the tab menu with Shift+F10, focuses its actions and restores focus on Escape', async () => {
    const wrapper = mount(TabBar, {attachTo: document.body, global: {stubs: {Icon: true}}})
    const trigger = wrapper.get<HTMLButtonElement>('[data-tab-id="one"] .tab-main')
    trigger.element.focus()
    expect(document.activeElement).toBe(trigger.element)
    await trigger.trigger('keydown', {key: 'F10', shiftKey: true})
    await nextTick()
    const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
    expect(menu.attributes('data-keyboard-nav')).toBe('vertical')
    expect(document.activeElement).toBe(menu.get('button').element)
    const split = menu.findAll('button').find(button => button.attributes('aria-haspopup') === 'true')!
    await split.trigger('keydown', {key: 'ArrowRight'})
    await nextTick()
    const submenu = new DOMWrapper(document.querySelector<HTMLElement>('.split-submenu')!)
    expect(document.activeElement).toBe(submenu.get('button').element)
    await submenu.trigger('keydown', {key: 'ArrowLeft'})
    expect(document.activeElement).toBe(split.element)
    await menu.trigger('keydown', {key: 'Escape'})
    expect(document.querySelector('[data-ui="context-menu"]')).toBeNull()
    expect(document.activeElement).toBe(trigger.element)
    wrapper.unmount()
  })

  it.each([false, true])('keeps split-group activate and close keyboard controls separate, side=%s', async side => {
    sessions.panes = {}
    sessions.splitShown = true
    const wrapper = mount(TabBar, {props: {side}, global: {stubs: {Icon: true}}})
    expect(wrapper.get('.tab-main').attributes('aria-pressed')).toBe('true')
    await wrapper.get('.tab-main').trigger('click')
    expect(sessions.showSplit).toHaveBeenCalledOnce()
    await wrapper.get('.tab-close').trigger('click')
    expect(sessions.closeSplitGroup).toHaveBeenCalledOnce()
    expect(sessions.showSplit).toHaveBeenCalledOnce()
    wrapper.unmount()
  })
})


it.each([false, true])('offers cancel split in the group keyboard menu, side=%s', async side => {
  sessions.panes = {}
  const wrapper = mount(TabBar, {props: {side}, attachTo: document.body, global: {stubs: {Icon: true}}})
  await wrapper.get('.tab-main').trigger('keydown', {key: 'F10', shiftKey: true})
  const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
  expect(menu.text()).toContain('关闭分屏组')
  await menu.findAll('button').find(button => button.text() === '取消分屏（保留终端）')!.trigger('click')
  expect(sessions.cancelSplit).toHaveBeenCalledOnce()
  expect(sessions.closeSplitGroup).not.toHaveBeenCalled()
  wrapper.unmount()
})


it.each([false, true])('detaches a pane-header drag in the empty tab bar without cancelling the whole group, side=%s', async side => {
  sessions.panes = {}
  sessions.draggingTabId = 'two'
  sessions.leafByTabId.mockReturnValue({id: 'pane-two'})
  const wrapper = mount(TabBar, {props: {side}, global: {stubs: {Icon: true}}})
  await wrapper.get(side ? '.side-tabs-fill' : '[data-ui="tabbar"] > .flex-1').trigger('drop')
  expect(sessions.detachTabFromSplit).toHaveBeenCalledWith('two')
  expect(sessions.moveTabToEnd).toHaveBeenCalledWith('two')
  expect(sessions.cancelSplit).not.toHaveBeenCalled()
  wrapper.unmount()
})

it('keeps whole-group rearrangement as explicit menu actions', async () => {
  sessions.panes = {}
  const wrapper = mount(TabBar, {props: {side: true}, global: {stubs: {Icon: true}}})
  for (const [label, action] of [['左右排列', 'row'], ['上下排列', 'column'], ['均分面板', 'equal']] as const) {
    await wrapper.get('.tab-main').trigger('contextmenu')
    const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
    await menu.findAll('button').find(button => button.text() === label)!.trigger('click')
    if (action === 'equal') expect(sessions.equalizeSplit).toHaveBeenCalledOnce()
    else expect(sessions.reorientSplit).toHaveBeenCalledWith(action)
  }
  wrapper.unmount()
})


it('disables a layout that cannot fit and explains the required dimensions', async () => {
  sessions.panes = {}
  sessions.paneViewport = {width: 500, height: 400}
  const wrapper = mount(TabBar, {props: {side: true}, global: {stubs: {Icon: true}}})
  await wrapper.get('.tab-main').trigger('contextmenu')
  const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
  const row = menu.findAll('button').find(button => button.text().includes('左右排列'))!
  expect(row.attributes('disabled')).toBeDefined()
  expect(row.attributes('title')).toContain('565')
  expect(menu.findAll('button').find(button => button.text() === '上下排列')!.attributes('disabled')).toBeUndefined()
  wrapper.unmount()
})

it('returns from settings to the split workspace when rearranging', async () => {
  sessions.panes = {}
  ui.view = 'settings'
  const wrapper = mount(TabBar, {props: {side: true}, global: {stubs: {Icon: true}}})
  await wrapper.get('.tab-main').trigger('contextmenu')
  const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
  await menu.findAll('button').find(button => button.text() === '上下排列')!.trigger('click')
  expect(ui.showWorkspace).toHaveBeenCalledOnce()
  expect(sessions.showSplit).toHaveBeenCalledOnce()
  wrapper.unmount()
})

it.each([false, true])('disables detached windows for a disconnected tab, side=%s', async side => {
  sessions.tabs[0]!.sessionId = 'existing'
  sessions.tabs[0]!.status = 'disconnected'
  const wrapper = mount(TabBar, {props: {side}, global: {stubs: {Icon: true}}})
  await wrapper.get('[data-tab-id="one"]').trigger('contextmenu')
  const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
  for (const label of ['独立窗口终端', '独立窗口 SFTP']) {
    expect(menu.findAll('button').find(button => button.text() === label)!.attributes('disabled')).toBeDefined()
  }
  expect(OpenTerminalWindow).not.toHaveBeenCalled()
  expect(OpenSFTPWindow).not.toHaveBeenCalled()
  wrapper.unmount()
})

it('reports a detached-window failure instead of leaving an unhandled rejection', async () => {
  sessions.tabs[0]!.sessionId = 'existing'
  vi.mocked(OpenTerminalWindow).mockRejectedValueOnce(new Error('window unavailable'))
  const wrapper = mount(TabBar, {global: {stubs: {Icon: true}}})
  await wrapper.get('[data-tab-id="one"]').trigger('contextmenu')
  const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
  await menu.findAll('button').find(button => button.text() === '独立窗口终端')!.trigger('click')
  await flushPromises()
  expect(OpenTerminalWindow).toHaveBeenCalledExactlyOnceWith('existing', '第一台')
  expect(showError).toHaveBeenCalledWith('Error: window unavailable')
  expect(document.querySelector('[data-ui="context-menu"]')).toBeNull()
  wrapper.unmount()
})

it('opens the selected split member using its existing session', async () => {
  sessions.panes = {}
  sessions.tabs[0]!.sessionId = 'first-session'
  sessions.tabs[1]!.sessionId = 'second-session'
  const wrapper = mount(TabBar, {global: {stubs: {Icon: true}}})
  await wrapper.get('.tab-main').trigger('contextmenu')
  const menu = new DOMWrapper(document.querySelector<HTMLElement>('[data-ui="context-menu"]')!)
  await menu.findAll('button').find(button => button.text() === '独立窗口 SFTP')!.trigger('click')
  const submenu = new DOMWrapper(document.querySelector<HTMLElement>('.split-submenu')!)
  await submenu.findAll('button')[1]!.trigger('click')
  await flushPromises()
  expect(OpenSFTPWindow).toHaveBeenCalledExactlyOnceWith('second-session', '第二台 - SFTP')
  expect(sessions.activateTab).not.toHaveBeenCalled()
  wrapper.unmount()
})
