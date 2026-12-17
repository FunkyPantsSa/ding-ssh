import {mount} from '@vue/test-utils'
import {expect, it, vi} from 'vitest'
import ServerStatusBar from './ServerStatusBar.vue'

const holder = vi.hoisted(() => ({state: null as unknown as {
  sysInfoCollectEnabled: boolean
  sysInfoRealtimeEnabled: boolean
  setSysInfoRealtimeEnabled: ReturnType<typeof vi.fn>
}}))
const service = vi.hoisted(() => ({
  start: vi.fn(async () => {}),
  stop: vi.fn(async () => {}),
  setIdle: vi.fn(async () => {}),
}))
const snapshots = vi.hoisted(() => ({handlers: {} as Record<string, (snapshot: any) => void>}))
const realtime = vi.hoisted(() => ({set: vi.fn()}))

vi.mock('../stores/settings', async () => {
  const {reactive} = await import('vue')
  const state = reactive({
    sysInfoCollectEnabled: true,
    sysInfoRealtimeEnabled: false,
    setSysInfoRealtimeEnabled: vi.fn(async () => {}),
  })
  holder.state = state
  return {useSettingsStore: () => state}
})
vi.mock('../services/sysinfo', async () => {
  const {reactive} = await import('vue')
  const overrides = reactive<Record<string, boolean>>({})
  realtime.set = vi.fn(async (id: string, enabled: boolean) => {
    overrides[id] = enabled
  })
  return {
    onSysInfoSnapshot: (id: string, handler: (snapshot: any) => void) => {
      snapshots.handlers[id] = handler
      return () => { if (snapshots.handlers[id] === handler) delete snapshots.handlers[id] }
    },
    sysInfoService: service,
    sysInfoRealtimeFor: (id: string | undefined, fallback: boolean) =>
      id && id in overrides ? overrides[id] : fallback,
    setSysInfoRealtime: realtime.set,
    forgetSysInfoRealtime: vi.fn(),
  }
})
vi.mock('../utils/clipboard', () => ({copyText: vi.fn(async () => {})}))

it('toggles between single snapshot and live refresh from one button', async () => {
  const wrapper = mount(ServerStatusBar, {
    props: {tab: {status: 'connected', sessionId: 'sess-1', node: {id: 'node-1'}} as never},
  })
  await wrapper.vm.$nextTick()

  const toggle = wrapper.get('.statusbar-live')
  expect(toggle.text()).toBe('单次')
  expect(toggle.attributes('aria-pressed')).toBe('false')
  expect(wrapper.get('[role="tooltip"]').text()).toContain('单次快照')

  await toggle.trigger('click')
  await wrapper.vm.$nextTick()
  expect(realtime.set).toHaveBeenCalledWith('sess-1', true)
  expect(holder.state.setSysInfoRealtimeEnabled).not.toHaveBeenCalled()
  expect(service.start).toHaveBeenCalledWith('sess-1')
  expect(toggle.text()).toBe('实时')
  expect(toggle.attributes('aria-pressed')).toBe('true')
  expect(wrapper.get('[role="tooltip"]').text()).toContain('实时刷新')

  await toggle.trigger('click')
  await wrapper.vm.$nextTick()
  expect(realtime.set).toHaveBeenCalledWith('sess-1', false)
  expect(toggle.text()).toBe('单次')
  expect(toggle.attributes('aria-pressed')).toBe('false')
  wrapper.unmount()
})

it('shows only the current remote snapshot and skips local and connecting sessions', async () => {
  const wrapper = mount(ServerStatusBar, {
    props: {tab: {status: 'connected', sessionId: 'sess-1', node: {id: 'node-1'}} as never},
  })
  await wrapper.vm.$nextTick()

  snapshots.handlers['sess-1']!({sessionId: 'sess-1', cpuUsage: 23, memUsedMb: 250, memTotalMb: 1000, diskUsage: [], netIfaces: [], uptime: '', collectedAt: 1})
  await wrapper.vm.$nextTick()
  expect(wrapper.findAll('.metric strong')[0]!.text()).toBe('23%')

  service.start.mockClear()
  await wrapper.setProps({tab: {kind: 'local', serverName: 'zsh', status: 'connected', sessionId: 'local'} as never})
  expect(wrapper.text()).toContain('zsh')
  expect(wrapper.find('.metric').exists()).toBe(false)
  expect(snapshots.handlers['sess-1']).toBeUndefined()
  expect(snapshots.handlers.local).toBeUndefined()
  await wrapper.setProps({tab: {status: 'connecting', sessionId: 'sess-2', node: {id: 'node-2'}} as never})
  expect(service.start).not.toHaveBeenCalled()
  await wrapper.setProps({tab: {status: 'connected', sessionId: 'sess-2', node: {id: 'node-2'}} as never})
  expect(service.start).toHaveBeenCalledExactlyOnceWith('sess-2')
  expect(wrapper.findAll('.metric strong')[0]!.text()).toBe('—')

  snapshots.handlers['sess-2']!({sessionId: 'sess-2', cpuUsage: 61, memUsedMb: 900, memTotalMb: 2000, diskUsage: [], netIfaces: [], uptime: '', collectedAt: 2})
  await wrapper.vm.$nextTick()
  expect(wrapper.findAll('.metric strong')[0]!.text()).toBe('61%')
  expect(wrapper.findAll('.metric strong')[1]!.text()).toBe('45%')

  await wrapper.setProps({tab: {status: 'connected', sessionId: 'sess-1', node: {id: 'node-1'}} as never})
  expect(wrapper.findAll('.metric strong')[0]!.text()).toBe('23%')
  expect(wrapper.findAll('.metric strong')[1]!.text()).toBe('25%')
  wrapper.unmount()
})
