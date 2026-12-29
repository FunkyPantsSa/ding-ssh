import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {nextTick} from 'vue'
import {useServersStore} from '../stores/servers'
import {useSettingsStore} from '../stores/settings'
import {useSessionsStore} from '../stores/sessions'
import type {ServerNode} from '../types'
import GroupedTerminalBar from './GroupedTerminalBar.vue'
import TerminalGroupMenu from './TerminalGroupMenu.vue'
import TerminalGroupList from './TerminalGroupList.vue'

const node: ServerNode = {
  id: 'profile', name: 'Profile', host: 'localhost', port: 22, user: 'user',
  group: '', authType: 'password', bgImage: '', blurAmount: 0, envVars: {},
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    disconnect() {}
  })
})
afterEach(() => vi.unstubAllGlobals())

it('adds a local shell to the existing sidebar group even after the shell label changes', async () => {
  const sessions = useSessionsStore()
  const first = sessions.openLocalTab()
  sessions.bindSession(first.clientId, 'local-session', 'zsh')
  const remote = sessions.openTab(node)
  sessions.setMergeTerminals(true)
  sessions.activateTab(first.clientId)
  const menu = mount(TerminalGroupMenu)
  const list = mount(TerminalGroupList, {global: {stubs: {transition: false}}})
  const bar = mount(GroupedTerminalBar, {
    props: {tab: first, tabs: sessions.activeGroup!.tabs, navCollapsed: false, onAdd: menu.vm.addTerminal},
    global: {stubs: {GroupedTerminalTools: true, Icon: true}},
  })
  try {
    await bar.get('[data-ui=add-group-terminal]').trigger('click')
    const second = sessions.activeTab!
    expect(second.clientId).not.toBe(first.clientId)
    expect(second.kind).toBe('local')
    sessions.bindSession(second.clientId, 'other-session', 'bash')
    await bar.setProps({tab: second, tabs: sessions.activeGroup!.tabs})
    expect(list.findAll('[data-ui=terminal-group]').map(row => row.attributes('data-count'))).toEqual(['2', '1'])
    expect(bar.findAll('[role=tab]').map(tab => tab.attributes('aria-label'))).toEqual(['终端 1 · 连接中…', '终端 2 · 连接中…'])
    expect(sessions.canGroupSplit(second.clientId, first.clientId)).toBe(true)
    expect(sessions.canGroupSplit(second.clientId, remote.clientId)).toBe(false)
    sessions.closeTab(second.clientId, true)
    expect(sessions.activeId).toBe(first.clientId)
    expect(first.sessionId).toBe('local-session')
  } finally {
    bar.unmount()
    list.unmount()
    menu.unmount()
  }
})

it('folds just the panes into one draggable tab and restores their individual tabs after splitting apart', async () => {
  const sessions = useSessionsStore()
  sessions.setMergeTerminals(true)
  const [one, two, three] = [sessions.openTab(node), sessions.openTab(node), sessions.openTab(node)]
  sessions.activateTab(one.clientId)
  sessions.mergeTabsForSplit(two.clientId, one.clientId, 'right')
  const wrapper = mount(GroupedTerminalBar, {
    props: {tab: one, tabs: sessions.activeGroup!.tabs, navCollapsed: false},
    global: {stubs: {GroupedTerminalTools: true, Icon: true}},
  })
  const names = () => wrapper.findAll('[role=tab]').map(tab => tab.attributes('aria-label'))
  expect(names()).toEqual(['分屏 · 2', '终端 3 · 连接中…'])
  expect(wrapper.get('[data-ui=split-group-tab] [role=tab]').attributes('aria-selected')).toBe('true')

  sessions.activateTab(three.clientId)
  await wrapper.setProps({tab: three})
  expect(wrapper.get('[data-ui=split-group-tab] [role=tab]').attributes('aria-selected')).toBe('false')
  await wrapper.get('[data-ui=split-group-tab] [role=tab]').trigger('click')
  expect(sessions.splitShown).toBe(true)
  expect(sessions.activeId).toBe(one.clientId)

  const transfer = {setData: vi.fn(), effectAllowed: ''}
  await wrapper.get('[data-ui=split-group-tab] [role=tab]').trigger('dragstart', {dataTransfer: transfer})
  expect(sessions.draggingSplitGroup).toBe(true)
  expect(sessions.draggingTabId).toBe('')
  await wrapper.get('[data-ui=split-group-tab] [role=tab]').trigger('dragend')
  expect(sessions.draggingSplitGroup).toBe(false)

  sessions.detachTabFromSplit(two.clientId)
  await wrapper.setProps({tab: two})
  await nextTick()
  expect(names()).toEqual(['终端 1 · 连接中…', '终端 2 · 连接中…', '终端 3 · 连接中…'])
  expect(sessions.tabs.map(tab => tab.clientId)).toEqual([one.clientId, two.clientId, three.clientId])
  wrapper.unmount()
})

it('always confirms the sidebar group snapshot and keeps other and newly opened tabs', async () => {
  const sessions = useSessionsStore()
  Object.assign(useSettingsStore(), {loaded: true, confirmCloseTab: false})
  sessions.setMergeTerminals(true)
  sessions.openTab(node)
  sessions.openTab(node)
  const other = sessions.openLocalTab()
  const list = mount(TerminalGroupList, {global: {stubs: {transition: false}}})
  const click = async (text: string) => {
    const button = Array.from(document.querySelectorAll<HTMLButtonElement>('[role=dialog] button')).find(el => el.textContent === text)!
    button.click()
    await vi.waitFor(() => expect(document.querySelector('[role=dialog]')).toBeNull())
    await flushPromises()
  }
  try {
    const close = list.findAll('[data-ui=close-terminal-group]')[0]!
    await close.trigger('click')
    await flushPromises()
    expect(document.body.textContent).toContain('「Profile」中的全部 2 个终端')
    await click('取消')
    expect(sessions.tabs).toHaveLength(3)
    expect(sessions.activeId).toBe(other.clientId)
    await close.trigger('click')
    await flushPromises()
    const added = sessions.openTab(node)
    await vi.waitFor(() => expect(document.querySelector('[role=dialog]')).not.toBeNull())
    await click('确认关闭')
    expect(sessions.tabs.map(tab => tab.clientId)).toEqual([other.clientId, added.clientId])
  } finally { list.unmount() }
})

it('always confirms closing a split tab and preserves non-split terminals in the same group', async () => {
  const sessions = useSessionsStore()
  Object.assign(useSettingsStore(), {loaded: true, confirmCloseTab: false})
  sessions.setMergeTerminals(true)
  const [one, two, other] = [sessions.openTab(node), sessions.openTab(node), sessions.openTab(node)]
  sessions.mergeTabsForSplit(two.clientId, one.clientId, 'right')
  const bar = mount(GroupedTerminalBar, {
    props: {tab: one, tabs: sessions.activeGroup!.tabs, navCollapsed: false},
    global: {stubs: {transition: false, GroupedTerminalTools: true, Icon: true}},
  })
  try {
    await bar.get('[data-ui=split-group-tab] [aria-label="关闭分屏组"]').trigger('click')
    await flushPromises()
    expect(document.body.textContent).toContain('「分屏组」中的全部 2 个终端')
    expect(sessions.tabs).toHaveLength(3)
    Array.from(document.querySelectorAll<HTMLButtonElement>('[role=dialog] button')).find(b => b.textContent === '确认关闭')!.click()
    await vi.waitFor(() => expect(sessions.tabs.map(t => t.clientId)).toEqual([other.clientId]))
  } finally { bar.unmount() }
})

it('offers the focused terminal actions directly on both single and merged groups', async () => {
  useServersStore().servers = [node]
  const sessions = useSessionsStore()
  sessions.setMergeTerminals(true)
  const list = mount(TerminalGroupList, {global: {stubs: {transition: false}}})
  const menu = mount(TerminalGroupMenu)
  try {
    for (let count = 1; count <= 2; count++) {
      const selected = sessions.openTab(node)
      sessions.activateTab(selected.clientId)
      await nextTick()
      await list.get('[data-ui=terminal-group]').trigger('contextmenu')
      await flushPromises()
      const el = document.querySelector('[data-ui=group-terminal-menu]')!
      const actions = Array.from(el.querySelectorAll<HTMLButtonElement>('button:not(:disabled)'))
      for (const text of ['编辑连接配置','重命名','复制地址']) expect(actions.some(button => button.textContent === text)).toBe(true)
      actions.find(button => button.textContent === '重命名')!.click()
      expect(menu.emitted('rename')?.at(-1)).toEqual([selected.clientId])
    }
  } finally { menu.unmount(); list.unmount() }
})
