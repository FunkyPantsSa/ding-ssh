import {flushPromises, mount} from '@vue/test-utils'
import {afterEach, describe, expect, it, vi} from 'vitest'
import SettingsPerformanceSection from './SettingsPerformanceSection.vue'
import {GetPerformanceSnapshot, SetPerformanceMonitoring} from '../../services/backend'

vi.mock('../../services/backend', () => ({
  GetPerformanceSnapshot: vi.fn(),
  SetPerformanceMonitoring: vi.fn().mockResolvedValue(undefined),
  ExportPerformanceDiagnostics: vi.fn().mockResolvedValue({}),
}))
vi.mock('../../services/web-runtime', () => ({isWebMode: () => false}))
vi.mock('../../utils/runtime-status', () => ({
  frontendRuntimeStatus: () => ({lastDelayMs: 0, terminalCount: 0, webglCount: 0, domCount: 0, pendingOutputBytes: 0}),
}))

function snapshot(gpuStatus: 'available' | 'unsupported', gpuTime: number | null) {
  return {
    platform: 'darwin',
    sampledAt: new Date().toISOString(),
    intervalMs: 2000,
    capabilities: {processTree: true, directGpu: gpuStatus === 'available', systemGpu: false},
    summary: {
      cpuPercent: 4,
      rssBytes: 8 * 1024 * 1024,
      directGpuTimeMs: gpuTime,
      directGpuPercent: gpuTime === null ? null : gpuTime / 20,
      processCount: 2,
      localTaskCpuPercent: 12,
      localTaskRssBytes: 16 * 1024 * 1024,
      combinedCpuPercent: 16,
      combinedRssBytes: 24 * 1024 * 1024,
    },
    gpu: {status: gpuStatus, directTimeMs: gpuTime, directPercent: gpuTime === null ? null : gpuTime / 20, systemLoad: null},
    processes: [],
    frontend: {},
    backend: {heapBytes: 1024, runtimeBytes: 2048, goroutines: 4, gcCount: 1, sessionCount: 2},
    history: [],
  }
}

afterEach(() => vi.clearAllMocks())

describe('performance settings', () => {
  it('keeps unsupported GPU timing distinct from a measured zero', async () => {
    vi.mocked(GetPerformanceSnapshot).mockResolvedValue(snapshot('unsupported', null))
    const wrapper = mount(SettingsPerformanceSection)
    await flushPromises()
    expect(wrapper.text()).toContain('不支持')
    expect(wrapper.text()).not.toContain('0.0 ms')
    expect(wrapper.text()).toContain('本地终端任务 CPU')
    expect(wrapper.text()).toContain('含本地任务 CPU 总计')
    wrapper.unmount()
  })

  it('displays a real zero GPU counter and stops sampling when unmounted', async () => {
    vi.mocked(GetPerformanceSnapshot).mockResolvedValue(snapshot('available', 0))
    const wrapper = mount(SettingsPerformanceSection)
    await flushPromises()
    expect(wrapper.text()).toContain('0.0 ms')
    wrapper.unmount()
    expect(SetPerformanceMonitoring).toHaveBeenLastCalledWith(false, 2000, false)
  })

  it('identifies executables and keeps unknown app children distinct from terminal tasks', async () => {
    vi.mocked(GetPerformanceSnapshot).mockResolvedValue({
      ...snapshot('unsupported', null),
      processes: [
        {pid: 10, name: '/Applications/ding-ssh.app/Contents/MacOS/ding-ssh', role: 'go-main', appOwned: true},
        {pid: 11, name: '/usr/bin/helper', role: 'app-helper', appOwned: true},
        {pid: 12, name: '/bin/zsh', role: 'local-task', appOwned: false},
        {pid: 13, name: 'unknown', appOwned: false},
      ],
    })
    const wrapper = mount(SettingsPerformanceSection)
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text().includes('进程明细'))!.trigger('click')

    const rows = wrapper.findAll('tbody tr')
    expect(rows.map(row => row.find('.process-name').text())).toEqual(['ding-ssh', 'helper', 'zsh', 'unknown'])
    expect(rows[0]!.text()).toContain('Go 主进程 · 应用自身')
    expect(rows[1]!.text()).toContain('应用子进程（未识别） · 应用自身')
    expect(rows[1]!.text()).not.toContain('本地任务')
    expect(rows[2]!.text()).toContain('本地终端任务 · 本地任务')
    expect(rows[3]!.text()).toContain('归属未确认')
    expect(rows[3]!.text()).not.toContain('本地任务')
    expect(rows[0]!.find('.process-name').attributes('title')).toContain('/Applications/ding-ssh.app')
    expect(wrapper.text()).toContain('进程数不等于终端数量')
    wrapper.unmount()
  })
})
