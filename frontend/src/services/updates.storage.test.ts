import {afterEach, expect, it, vi} from 'vitest'

vi.mock('../../bindings/ding-ssh/internal/apphost/app', () => ({GetUpdateChannel: vi.fn(async () => 'dev'), CheckUpdateWithProxy: vi.fn(), DownloadUpdate: vi.fn(), InstallUpdateNow: vi.fn()}))
vi.mock('./desktop', () => ({EventsOn: vi.fn(() => () => {})}))

afterEach(() => { vi.restoreAllMocks(); localStorage.clear(); vi.resetModules() })

it('restores acceleration preferences on the next session', async () => {
  vi.resetModules()
  localStorage.clear()
  const first = await import('./updates')
  expect(first.updateProxyEnabled.value).toBe(false)
  first.setUpdateProxyEnabled(true)
  first.setUpdateProxyURL('https://mirror.example/base/')
  vi.resetModules()
  const next = await import('./updates')
  expect(next.updateProxyEnabled.value).toBe(true)
  expect(next.updateProxyURL.value).toBe('https://mirror.example/base/')
})

it('keeps startup and settings usable when local storage is unavailable', async () => {
  vi.resetModules()
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new DOMException('blocked', 'SecurityError') })
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new DOMException('full', 'QuotaExceededError') })
  const service = await import('./updates')
  expect(service.updateChannel.value).toBe('main')
  expect(service.updateProxyEnabled.value).toBe(false)
  expect(service.updateProxyURL.value).toBe(service.DEFAULT_UPDATE_PROXY_URL)
  expect(() => service.setUpdateProxyEnabled(true)).not.toThrow()
  expect(() => service.setUpdateProxyURL('https://mirror.example/')).not.toThrow()
  expect(service.updateProxyEnabled.value).toBe(true)
  expect(service.updateProxyURL.value).toBe('https://mirror.example/')
  expect(() => service.setUpdateChannel('dev')).not.toThrow()
  expect(service.updateChannel.value).toBe('dev')
  expect(() => service.setStartupCheck(false)).not.toThrow()
  expect(service.checkUpdatesOnStartup.value).toBe(false)
  await expect(service.startUpdateChecks()).resolves.toBeTypeOf('function')
})
