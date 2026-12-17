import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, expect, it, vi} from 'vitest'
import {useSerialProfilesStore} from '../stores/serialProfiles'
import {defaultSerialOptions} from '../utils/serial'
import QuickConnectPanel from './QuickConnectPanel.vue'
import {useServersStore} from '../stores/servers'
import {useSessionsStore} from '../stores/sessions'
import {useUIStore} from '../stores/ui'
import {useGroupsStore} from '../stores/groups'
import type {ServerNode} from '../types'

vi.mock('../services/ssh', () => ({sshService: {getServers: vi.fn(async () => [])}}))
vi.mock('../services/groups', () => ({groupService: {list: vi.fn(async () => [])}}))
vi.mock('../services/desktop', () => ({EventsOn: vi.fn(() => () => {}), EventsOff: vi.fn()}))

afterEach(() => { document.body.innerHTML = ''; localStorage.clear(); vi.unstubAllGlobals() })

it('focuses search, moves to results, protects IME Enter, and restores focus after Escape', async () => {
  const pinia = createPinia(); setActivePinia(pinia)
  const servers = useServersStore(); const ui = useUIStore(); const sessions = useSessionsStore(); const groups = useGroupsStore()
  servers.loadedOnce = true
  servers.servers = ['Alpha', 'Beta'].map((name, i) => ({id: String(i), name, group: 'Prod', host: `10.0.0.${i}`, user: 'root', port: 22, authType: 'password', envVars: {}} as ServerNode))
  groups.list = ['Prod']
  const openTab = vi.spyOn(sessions, 'openTab').mockImplementation(() => ({clientId: 'opened'} as any))
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => { callback(0); return 1 })
  const trigger = document.createElement('button'); document.body.append(trigger); trigger.focus()
  const wrapper = mount(QuickConnectPanel, {attachTo: document.body, global: {plugins: [pinia], stubs: {Transition: false}}})
  try {
    ui.showServers()
    ui.toggleQuickConnect()
    expect(ui.view).toBe('servers')
    await flushPromises()
    const panel = document.querySelector<HTMLElement>('[data-ui="quick-connect"]')!
    const input = panel.querySelector<HTMLInputElement>('input')!
    expect(document.activeElement).toBe(input)
    const press = async (key: string, extras: KeyboardEventInit = {}) => {
      const event = new KeyboardEvent('keydown', {key, bubbles: true, cancelable: true, ...extras})
      document.activeElement!.dispatchEvent(event); await flushPromises(); return event
    }
    await press('ArrowDown')
    expect(document.activeElement?.getAttribute('data-quick-row')).toBe('server-0')
    await press('End')
    expect(document.activeElement?.getAttribute('data-quick-row')).toBe('server-1')
    expect((await press('Enter', {isComposing: true})).defaultPrevented).toBe(false)
    expect(openTab).not.toHaveBeenCalled()
    await press('Escape')
    expect(ui.terminalSidebarOpen).toBe(false)
    expect(document.activeElement).toBe(trigger)
    expect(ui.view).toBe('servers')
    ui.openTerminalSidebar(); await flushPromises()
    input.value = 'Beta'; input.dispatchEvent(new Event('input', {bubbles: true})); await flushPromises()
    await press('Enter')
    expect(openTab).toHaveBeenCalledTimes(1)
    expect(ui.view).toBe('workspace')
    expect(openTab).toHaveBeenCalledWith(expect.objectContaining({name: 'Beta'}))
    expect(ui.terminalSidebarOpen).toBe(false)
  } finally { wrapper.unmount() }
})

it('searches a mixed group by baud rate and focuses the existing serial session', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const servers = useServersStore()
  const serial = useSerialProfilesStore()
  const sessions = useSessionsStore()
  const ui = useUIStore()
  const options = {...defaultSerialOptions(), portName: 'COM10', baudRate: 460800}
  servers.loadedOnce = true
  servers.servers = [{id: 'same', name: 'SSH host', group: 'Rack', host: 'localhost', user: 'root', port: 22, authType: 'agent', envVars: {}, bgImage: '', blurAmount: 0}]
  serial.enabled = true
  serial.profiles = [{id: 'same', name: 'Rack console', group: 'Rack', options, createdAt: 0, updatedAt: 0, lastOpenedAt: 0}]
  const current = sessions.openSerialTab('Rack console', options, 'same')
  sessions.setStatus(current.clientId, 'connected')
  sessions.openTab(servers.servers[0])
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => { callback(0); return 1 })
  const wrapper = mount(QuickConnectPanel, {attachTo: document.body, global: {plugins: [pinia], stubs: {Transition: false}}})
  try {
    ui.openTerminalSidebar()
    await flushPromises()
    const panel = document.querySelector<HTMLElement>('[data-ui="quick-connect"]')!
    expect(panel.querySelectorAll('[data-quick-row^="server-"]')).toHaveLength(2)
    const input = panel.querySelector<HTMLInputElement>('input')!
    input.value = '460800'
    input.dispatchEvent(new Event('input', {bubbles: true}))
    await flushPromises()
    expect(panel.querySelectorAll('[data-quick-row^="server-"]')).toHaveLength(1)
    input.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true}))
    await flushPromises()
    expect(sessions.tabs).toHaveLength(2)
    expect(sessions.activeId).toBe(current.clientId)
  } finally {
    wrapper.unmount()
  }
})
