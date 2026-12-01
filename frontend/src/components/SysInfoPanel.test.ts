import {mount, flushPromises} from '@vue/test-utils'
import {beforeEach, describe, expect, it, vi} from 'vitest'

const mocks = vi.hoisted(() => ({start: vi.fn().mockResolvedValue(undefined), off: vi.fn(), snapshot: null as null | ((s: any) => void)}))
vi.mock('../services/sysinfo', () => ({
  sysInfoService: {start: mocks.start, setIdle: vi.fn()},
  onSysInfoSnapshot: (_id: string, handler: (s: any) => void) => {mocks.snapshot = handler; return mocks.off},
  sysInfoRealtimeFor: (_id: string, fallback: boolean) => fallback,
  setSysInfoRealtime: vi.fn(async () => {}),
}))
vi.mock('../stores/settings', () => ({useSettingsStore: () => ({sysInfoCollectEnabled: true, sysInfoRealtimeEnabled: false})}))
vi.mock('../stores/sessions', () => ({useSessionsStore: () => ({showRightPanel: vi.fn()})}))
import SysInfoPanel from './SysInfoPanel.vue'
import type {SessionTab} from '../types'
const tab = {sessionId:'ssh-1', status:'connected'} as SessionTab

describe('运行状态面板', () => {
  beforeEach(() => {vi.clearAllMocks(); localStorage.clear()})
  it('requests a fresh snapshot every time the panel opens, even without realtime', async () => {
    const first = mount(SysInfoPanel, {props:{tab}})
    await flushPromises()
    expect(mocks.start).toHaveBeenCalledWith('ssh-1')
    first.unmount()
    const second = mount(SysInfoPanel, {props:{tab}})
    await flushPromises()
    expect(mocks.start).toHaveBeenCalledTimes(2)
    expect(mocks.off).toHaveBeenCalledTimes(1)
    second.unmount()
  })
  it('persists custom card order and keeps readable process headers', async () => {
    const wrapper = mount(SysInfoPanel, {props:{tab}})
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text()==='调整卡片顺序')!.trigger('click')
    await wrapper.get('[aria-label="下移CPU"]').trigger('click')
    expect(JSON.parse(localStorage.getItem('sysinfo-card-order')!)[0]).toBe('memory')
    expect(wrapper.get('.process-table').findAll('th').map(th => th.text())).toContain('累计 CPU 时间')
    wrapper.unmount()
    const reopened = mount(SysInfoPanel, {props:{tab}})
    expect(reopened.findAll('.resource-card')[0]!.attributes('style')).toContain('order: 1')
    reopened.unmount()
  })
  it('keeps process identity and sort state accessible while filtering and sorting', async () => {
    const wrapper = mount(SysInfoPanel, {props:{tab}})
    await flushPromises()
    mocks.snapshot?.({
      collectedAt: Date.now(), topAvailable: true, cpuUsage: 8,
      memUsedMb: 200, memTotalMb: 1000,
      processes: [
        {pid: 101, user: 'root', cpu: 3.5, memory: 20, resident: '200m', state: 'S', time: '1:20.00', command: '/usr/bin/worker --name=alpha'},
        {pid: 202, user: 'deploy', cpu: 7.1, memory: 5, resident: '50m', state: 'R', time: '0:10.00', command: '/usr/bin/runner --name=beta'},
      ],
    })
    await flushPromises()
    expect(wrapper.get('.process-scroll').attributes()).toMatchObject({role: 'region', tabindex: '0', 'aria-label': '进程表，可横向滚动'})
    expect(wrapper.findAll('thead th[scope="col"]')).toHaveLength(7)
    expect(wrapper.findAll('tbody th[scope="row"]').map(row => row.text())).toEqual(['202deploy', '101root'])
    expect(wrapper.get('thead th[aria-sort="descending"]').text()).toContain('CPU %')

    await wrapper.findAll('thead button')[1]!.trigger('click')
    expect(wrapper.get('thead th[aria-sort="descending"]').text()).toContain('内存 %')
    expect(wrapper.findAll('tbody th[scope="row"]').map(row => row.text())).toEqual(['101root', '202deploy'])

    await wrapper.get('[aria-label="搜索进程"]').setValue('alpha')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.get('tbody th').text()).toBe('101root')
    expect(wrapper.get('tbody td details summary').attributes('title')).toBe('/usr/bin/worker --name=alpha')
    await wrapper.get('[aria-label="搜索进程"]').setValue('missing')
    expect(wrapper.findAll('tbody tr')).toHaveLength(0)
    expect(wrapper.text()).toContain('暂无匹配进程')
    wrapper.unmount()
  })
})
