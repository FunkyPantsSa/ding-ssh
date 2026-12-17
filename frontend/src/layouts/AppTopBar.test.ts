import {afterEach, describe, expect, it, vi} from 'vitest'
import {nextTick} from 'vue'
import {mount} from '@vue/test-utils'
import type {ServerSessionTab} from '../types'

vi.mock('../services/web-runtime', () => ({isWebMode: () => false, logoutWeb: vi.fn()}))
import AppTopBar from './AppTopBar.vue'

const tab = (clientId: string, host: string, status: ServerSessionTab['status'] = 'connected'): ServerSessionTab => ({
  clientId,
  sessionId: clientId,
  serverName: 'zsh',
  host,
  user: 'root',
  node: {id: clientId, name: 'zsh', host, port: 22, user: 'root'} as ServerSessionTab['node'],
  status,
  createdAt: 0,
  sftpPath: '/',
})

const baseProps = {
  title: '设置', subtitle: '通用', navCollapsed: false, workspace: false,
  onlineCount: 2, contextVisible: false, rightPanel: 'sftp',
}

function mountTopBar(props: Record<string, unknown>) {
  return mount(AppTopBar, {
    props: {...baseProps, sessionTabs: [], ...props},
    global: {mocks: {$t: (value: string) => value}, stubs: {Icon: true, Button: true}},
  })
}

afterEach(() => { document.body.innerHTML = '' })

it('exposes named actions and reflects the tools toggle state', async () => {
  const wrapper = mount(AppTopBar, {props: {
    title: '终端', subtitle: '', navCollapsed: true, workspace: true,
    onlineCount: 2, contextVisible: false, sessionTabs: [],
  }, global: {mocks: {$t: (value: string) => value}, stubs: {Icon: true, Button: true}}})
  expect(wrapper.find('[title="新建会话"]').exists()).toBe(false)
  await wrapper.get('[aria-label="展开导航"]').trigger('click')
  await wrapper.get('[aria-label="打开命令面板"]').trigger('click')
  const tools = wrapper.get('[aria-label="侧栏工具（SFTP / 运行状态）"]')
  expect(tools.attributes('aria-pressed')).toBe('false')
  await tools.trigger('click')
  await wrapper.setProps({contextVisible: true})
  expect(tools.attributes('aria-pressed')).toBe('true')
  for (const event of ['expandNav', 'command', 'toggleContext']) expect(wrapper.emitted(event)).toHaveLength(1)
  await wrapper.setProps({workspace: false})
  expect(wrapper.find('[aria-label="侧栏工具（SFTP / 运行状态）"]').exists()).toBe(false)
  wrapper.unmount()
})

describe('AppTopBar session switcher', () => {
  it('shows the page title instead of duplicating session identity in top-tab workspace mode', () => {
    const active = tab('one', '10.0.0.1')
    const wrapper = mountTopBar({title: '终端', subtitle: '', workspace: true, showSessionContext: false, tab: active, sessionTabs: [active]})

    expect(wrapper.get('h1').text()).toBe('终端')
    expect(wrapper.text()).not.toContain('zsh')
    expect(wrapper.text()).not.toContain('已连接')
    wrapper.unmount()
  })

  it('returns to the active session from another page', async () => {
    const active = tab('one', '10.0.0.1')
    const wrapper = mountTopBar({tab: active, sessionTabs: [active, tab('two', '10.0.0.2')]})

    await wrapper.get('.session-switcher-main').trigger('click')

    expect(wrapper.emitted('selectSession')).toEqual([['one']])
    wrapper.unmount()
  })

  it('lists sessions with host details and selects a requested session', async () => {
    const active = tab('one', '10.0.0.1')
    const other = tab('two', '10.0.0.2', 'connecting')
    const wrapper = mountTopBar({tab: active, sessionTabs: [active, other]})

    await wrapper.get('.session-switcher-toggle').trigger('click')
    await nextTick()
    const menu = document.querySelector<HTMLElement>('[data-ui="session-switcher-menu"]')!
    expect(menu.textContent).toContain('root@10.0.0.1:22')
    expect(menu.textContent).toContain('root@10.0.0.2:22')
    expect(menu.querySelectorAll('[role="menuitemradio"]')).toHaveLength(2)
    expect(menu.querySelector('[aria-checked="true"]')?.textContent).toContain('10.0.0.1')

    await menu.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]')[1].click()
    expect(wrapper.emitted('selectSession')).toEqual([['two']])
    expect(document.querySelector('[data-ui="session-switcher-menu"]')).toBeNull()
    wrapper.unmount()
  })

  it('avoids a duplicate switcher with top tabs and hides remote tools for local sessions', async () => {
    const local = {...tab('one', 'localhost'), kind: 'local' as const}
    const wrapper = mountTopBar({tab: local, sessionTabs: [local], showSessionContext: false})
    expect(wrapper.find('[data-ui="session-switcher"]').exists()).toBe(false)
    await wrapper.setProps({workspace: true})
    expect(wrapper.find('[title="监控看板"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('SFTP')
    wrapper.unmount()
  })

  it('hides the switcher in the workspace and when no sessions are open', () => {
    const active = tab('one', '10.0.0.1')
    const inWorkspace = mountTopBar({workspace: true, tab: active, sessionTabs: [active]})
    expect(inWorkspace.find('[data-ui="session-switcher"]').exists()).toBe(false)
    inWorkspace.unmount()

    const noSessions = mountTopBar({sessionTabs: []})
    expect(noSessions.find('[data-ui="session-switcher"]').exists()).toBe(false)
    noSessions.unmount()
  })
})
