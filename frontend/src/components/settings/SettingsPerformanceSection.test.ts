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
  frontendRuntimeStatus: () => ({lastDelayMs: 4, maxDelayMs: 329, terminalCount: 4, webglCount: 4, domCount: 0, pendingOutputBytes: 0, peakOutputBytes: 4665}),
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

  it('shows runtime status details alongside performance metrics', async () => {
    vi.mocked(GetPerformanceSnapshot).mockResolvedValue({
      ...snapshot('unsupported', null),
      backend: {heapBytes: 1024, runtimeBytes: 2048, goroutines: 4, gcCount: 1, sessionCount: 2, uptimeSec: 1476, processPeakRSSBytes: 135 * 1024 * 1024},
      sampledAt: '2026-12-01T02:33:35.000Z',
    })
    const wrapper = mount(SettingsPerformanceSection)
    await flushPromises()
    const runtime = wrapper.get('.neo h4')
    expect(runtime.text()).toBe('应用运行状态')
    expect(wrapper.text()).toContain('已运行')
    expect(wrapper.text()).toContain('1476 秒')
    expect(wrapper.text()).toContain('主进程峰值常驻内存')
    expect(wrapper.text()).toContain('135.0 MiB')
    expect(wrapper.text()).toContain('前端定时器峰值延迟')
    expect(wrapper.text()).toContain('329 ms')
    expect(wrapper.text()).toContain('单终端待解析输出峰值')
    expect(wrapper.text()).toContain('4.6 KB')
    expect(wrapper.text()).toContain('应用桥接')
    expect(wrapper.text()).toContain('性能采样：')
    wrapper.unmount()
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

  it('uses a compact process sort control and reorders by the selected metric', async () => {
    vi.mocked(GetPerformanceSnapshot).mockResolvedValue({
      ...snapshot('unsupported', null),
      processes: [
        {pid: 10, name: 'cpu-heavy', cpuPercent: 8, rssBytes: 1024},
        {pid: 11, name: 'memory-heavy', cpuPercent: 2, rssBytes: 4096},
      ],
    })
    const wrapper = mount(SettingsPerformanceSection)
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text().includes('进程明细'))!.trigger('click')

    const sort = wrapper.get('[role="group"][aria-label="排序"]')
    expect(sort.findAll('button').map(button => button.text())).toEqual(['CPU', '内存'])
    expect(sort.findAll('button')[0]!.attributes('aria-pressed')).toBe('true')
    expect(wrapper.findAll('.process-name').map(name => name.text())).toEqual(['cpu-heavy', 'memory-heavy'])

    await sort.findAll('button')[1]!.trigger('click')
    expect(sort.findAll('button')[1]!.attributes('aria-pressed')).toBe('true')
    expect(wrapper.findAll('.process-name').map(name => name.text())).toEqual(['memory-heavy', 'cpu-heavy'])
    wrapper.unmount()
  })
})
