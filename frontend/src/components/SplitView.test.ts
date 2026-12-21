import {mount} from '@vue/test-utils'
import {describe, expect, it, vi} from 'vitest'
import {reactive} from 'vue'
import type {PaneLayout} from '../panes/layout'
import {TAB_CONTEXT_MENU_REQUEST} from '../utils/tab-context-menu'

const sessions = reactive({
  draggingTabId: '', draggingSplitGroup: false, paneZoomed: false, togglePaneFocus: vi.fn(), detachTabFromSplit: vi.fn(),
  focusedPaneId: 'left',
  tabs: [{clientId: 'one', serverName: '生产', status: 'connected'}, {clientId: 'two', serverName: '测试', status: 'connected'}],
  findPane: (id: string) => ({paneActiveId: id === 'left' ? 'one' : 'two'}),
  setFocusedPane: vi.fn((id: string) => { sessions.focusedPaneId = id }),
})
vi.mock('../stores/sessions', () => ({useSessionsStore: () => sessions}))
import SplitView from './SplitView.vue'

describe('split pane selection', () => {
  it('exposes each pane header as a native keyboard button with current selection', async () => {
    const layout: PaneLayout = {
      leafRects: new Map([
        ['left', {left: 0, top: 0, width: 400, height: 600, paneId: 'left'}],
        ['right', {left: 405, top: 0, width: 400, height: 600, paneId: 'right'}],
      ]),
      dividers: [],
    }
    const wrapper = mount(SplitView, {props: {layout}})
    expect(wrapper.attributes('data-keyboard-nav')).toBe('grid')
    const headers = wrapper.findAll('.split-pane-header')
    expect(headers.every(header => header.element.tagName === 'BUTTON' && header.attributes('type') === 'button')).toBe(true)
    expect(headers.map(header => header.attributes('aria-pressed'))).toEqual(['true', 'false'])
    await headers[1].trigger('click')
    expect(sessions.setFocusedPane).toHaveBeenCalledWith('right')
    expect(headers.map(header => header.attributes('aria-pressed'))).toEqual(['false', 'true'])
    wrapper.unmount()
  })

  it('opens the standard tab context menu for the session shown in a pane', async () => {
    const layout: PaneLayout = {
      leafRects: new Map([['left', {left: 0, top: 0, width: 400, height: 600, paneId: 'left'}]]),
      dividers: [],
    }
    const request = vi.fn()
    window.addEventListener(TAB_CONTEXT_MENU_REQUEST, request)
    const wrapper = mount(SplitView, {props: {layout}})

    await wrapper.get('.split-pane-header').trigger('contextmenu', {clientX: 120, clientY: 40})

    expect(request).toHaveBeenCalledOnce()
    expect(request.mock.calls[0]![0].detail.clientId).toBe('one')
    expect(request.mock.calls[0]![0].detail.x).toBe(120)
    window.removeEventListener(TAB_CONTEXT_MENU_REQUEST, request)
    wrapper.unmount()
  })
})


it('drags only the terminal in the selected header and exposes a separate focus action', async () => {
  const layout: PaneLayout = {leafRects: new Map([['left', {left: 0, top: 0, width: 400, height: 600, paneId: 'left'}]]), dividers: []}
  const wrapper = mount(SplitView, {props: {layout}})
  const transfer = {setData: vi.fn(), effectAllowed: ''}
  await wrapper.get('.split-pane-header').trigger('dragstart', {dataTransfer: transfer})
  expect(sessions.draggingTabId).toBe('one')
  expect(sessions.draggingSplitGroup).toBe(false)
  expect(transfer.setData).toHaveBeenCalledWith('text/plain', 'one')
  await wrapper.get('.split-pane-focus').trigger('click')
  expect(sessions.togglePaneFocus).toHaveBeenCalledWith('one')
  await wrapper.get('.split-pane-header').trigger('dragend')
  expect(sessions.draggingTabId).toBe('')
  wrapper.unmount()
})


it('offers to remove a single grouped pane through its toolbar', async () => {
  const layout: PaneLayout = {
    leafRects: new Map([['right', {left: 400, top: 0, width: 400, height: 600, paneId: 'right'}]]),
    dividers: [],
  }
  const wrapper = mount(SplitView, {props: {layout, floating: true, hoveredTab: 'two'}})
  expect(wrapper.find('.split-pane-focus').exists()).toBe(false)
  await wrapper.get('button[aria-label="移出分屏 · 保留终端"]').trigger('click')
  expect(sessions.detachTabFromSplit).toHaveBeenCalledExactlyOnceWith('two')
  wrapper.unmount()
})
