import {beforeEach, expect, it, vi} from 'vitest'
import {Call} from '@wailsio/runtime'
import * as Native from '../../bindings/ding-ssh/internal/apphost/app'
import {ExportPerformanceDiagnostics, GetPerformanceSnapshot, GetSecurityStatus, SetPerformanceMonitoring} from './backend'
import {isWebMode} from './web-runtime'

vi.mock('@wailsio/runtime', () => ({Call: {ByName: vi.fn()}}))
vi.mock('../../bindings/ding-ssh/internal/apphost/app', () => ({
  GetSecurityStatus: vi.fn(),
  GetPerformanceSnapshot: vi.fn(),
  SetPerformanceMonitoring: vi.fn(),
  ExportPerformanceDiagnostics: vi.fn(),
}))
vi.mock('./web-runtime', () => ({isWebMode: vi.fn()}))

beforeEach(() => vi.clearAllMocks())

it('preserves the generated desktop bindings', async () => {
  vi.mocked(isWebMode).mockReturnValue(false)
  await GetSecurityStatus()
  expect(Native.GetSecurityStatus).toHaveBeenCalledOnce()
  expect(Call.ByName).not.toHaveBeenCalled()
})

it('addresses the explicit Web facade instead of reusing desktop method IDs', async () => {
  vi.mocked(isWebMode).mockReturnValue(true)
  await GetSecurityStatus()
  expect(Call.ByName).toHaveBeenCalledWith('ding-ssh/internal/apphost.WebFacade.GetSecurityStatus')
  expect(Native.GetSecurityStatus).not.toHaveBeenCalled()
})

const performanceCalls = [
  {
    name: 'GetPerformanceSnapshot',
    native: Native.GetPerformanceSnapshot,
    invoke: () => GetPerformanceSnapshot(),
    args: [],
    result: {platform: 'darwin', summary: {cpuPercent: 4, rssBytes: 1024}},
  },
  {
    name: 'SetPerformanceMonitoring',
    native: Native.SetPerformanceMonitoring,
    invoke: () => SetPerformanceMonitoring(true, 1000, false),
    args: [true, 1000, false],
    result: undefined,
  },
  {
    name: 'ExportPerformanceDiagnostics',
    native: Native.ExportPerformanceDiagnostics,
    invoke: () => ExportPerformanceDiagnostics(),
    args: [],
    result: {path: '/tmp/performance-test.json'},
  },
]

it.each(performanceCalls)('uses the generated desktop binding for $name', async ({native, invoke, args, result}) => {
  vi.mocked(isWebMode).mockReturnValue(false)
  vi.mocked(native).mockResolvedValueOnce(result as never)

  await expect(invoke()).resolves.toEqual(result)

  expect(native).toHaveBeenCalledExactlyOnceWith(...args)
  expect(Call.ByName).not.toHaveBeenCalled()
})

it.each(performanceCalls)('addresses the Web facade for $name', async ({name, native, invoke, args, result}) => {
  vi.mocked(isWebMode).mockReturnValue(true)
  vi.mocked(Call.ByName).mockResolvedValueOnce(result)

  await expect(invoke()).resolves.toEqual(result)

  expect(Call.ByName).toHaveBeenCalledExactlyOnceWith(`ding-ssh/internal/apphost.WebFacade.${name}`, ...args)
  expect(native).not.toHaveBeenCalled()
})
