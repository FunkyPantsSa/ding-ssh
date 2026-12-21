import {mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {nextTick} from 'vue'
import {useSessionsStore} from '../stores/sessions'
import type {ServerNode} from '../types'
import GroupedTerminalBar from './GroupedTerminalBar.vue'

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
