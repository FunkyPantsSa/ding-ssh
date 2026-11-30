import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {language} from '../i18n'

vi.mock('../../bindings/ding-ssh/internal/apphost/app', () => ({GetUpdateChannel: vi.fn(), CheckUpdate: vi.fn(), DownloadUpdate: vi.fn(), InstallUpdateNow: vi.fn()}))
vi.mock('./desktop', () => ({EventsOn: vi.fn(() => () => {})}))
import {CheckUpdate, DownloadUpdate, GetUpdateChannel, InstallUpdateNow} from '../../bindings/ding-ssh/internal/apphost/app'
import {EventsOn} from './desktop'
import {checkUpdates, checkUpdatesOnStartup, updateInfo, updateBusy, updateReady, updateVisible, updateMessage, updateProgress, updatePresentation, dismissUpdate, downloadUpdate, setUpdateChannel, updateChannel, startUpdateChecks} from './updates'

function result(available: boolean, commit = 'new') {
  return {available, current: 'old', manifest: {commit, channel: 'dev', builtAt: '', assets: {}}} as Awaited<ReturnType<typeof CheckUpdate>>
}

beforeEach(() => {
  vi.clearAllMocks()
  updateBusy.value = false
  updateReady.value = false
  updateInfo.value = undefined
  updateVisible.value = false
  updateProgress.value = ''
  updatePresentation.value = 'floating'
  vi.mocked(CheckUpdate).mockResolvedValue(result(false))
  vi.mocked(GetUpdateChannel).mockResolvedValue('dev')
  vi.mocked(DownloadUpdate).mockResolvedValue(undefined)
  vi.mocked(InstallUpdateNow).mockResolvedValue(undefined)
})
afterEach(() => {
  language.value = 'zh-CN'
  checkUpdatesOnStartup.value = true
})

it('enables startup checks by default', () => {
  expect(checkUpdatesOnStartup.value).toBe(true)
})

it('keeps up-to-date manual results in About without showing a result panel', async () => {
  await checkUpdates(true, 'about')
  expect(updateVisible.value).toBe(false)
  expect(updatePresentation.value).toBe('about')
  expect(updateMessage.value).toBe('当前已是最新版本')
})

it('shows an available update inline after a manual About check', async () => {
  vi.mocked(CheckUpdate).mockResolvedValue(result(true, 'about-update'))
  await checkUpdates(true, 'about')
  expect(updateVisible.value).toBe(true)
  expect(updatePresentation.value).toBe('about')
  expect(updateInfo.value?.manifest.commit).toBe('about-update')
})

it('uses the floating notification for an automatic check after an About check', async () => {
  await checkUpdates(true, 'about')
  vi.mocked(CheckUpdate).mockResolvedValue(result(true, 'automatic-update'))
  await checkUpdates()
  expect(updateVisible.value).toBe(true)
  expect(updatePresentation.value).toBe('floating')
})

it('keeps manual menu checks in the floating notification', async () => {
  vi.mocked(CheckUpdate).mockResolvedValue(result(true, 'menu-update'))
  await checkUpdates(true)
  expect(updateVisible.value).toBe(true)
  expect(updatePresentation.value).toBe('floating')
})

it('suppresses dismissed automatic reminders while allowing manual About checks', async () => {
  vi.mocked(CheckUpdate).mockResolvedValue(result(true, 'dismissed-update'))
  await checkUpdates()
  expect(updateVisible.value).toBe(true)
  dismissUpdate()
  await checkUpdates()
  expect(updateVisible.value).toBe(false)
  expect(updatePresentation.value).toBe('floating')
  await checkUpdates(true, 'about')
  expect(updateVisible.value).toBe(true)
  expect(updatePresentation.value).toBe('about')
})

it.each(['about', 'floating'] as const)('keeps download progress and the ready state in the %s presentation', async presentation => {
  checkUpdatesOnStartup.value = false
  const stopChecks = await startUpdateChecks()
  const onProgress = vi.mocked(EventsOn).mock.calls.find(([name]) => name === 'update:progress')![1] as (progress: {received: number; total: number}) => void
  vi.mocked(CheckUpdate).mockResolvedValue(result(true))
  await checkUpdates(true, presentation)

  let finishDownload: () => void = () => {}
  vi.mocked(DownloadUpdate).mockReturnValueOnce(new Promise<void>(resolve => { finishDownload = resolve }) as ReturnType<typeof DownloadUpdate>)
  const downloading = downloadUpdate(false)
  onProgress({received: 5, total: 10})
  expect(updateBusy.value).toBe(true)
  expect(updateProgress.value).toBe('50%')
  expect(updateVisible.value).toBe(true)
  expect(updatePresentation.value).toBe(presentation)

  finishDownload()
  await downloading
  expect(updateBusy.value).toBe(false)
  expect(updateReady.value).toBe(true)
  expect(updateVisible.value).toBe(true)
  expect(updatePresentation.value).toBe(presentation)
  expect(InstallUpdateNow).not.toHaveBeenCalled()
  stopChecks()
})

it.each(['about', 'floating'] as const)('keeps a failed download in the %s presentation so it can be retried', async presentation => {
  vi.mocked(CheckUpdate).mockResolvedValue(result(true))
  await checkUpdates(true, presentation)
  vi.mocked(DownloadUpdate).mockRejectedValueOnce(new Error('download failed'))
  await downloadUpdate(false)
  expect(updateBusy.value).toBe(false)
  expect(updateReady.value).toBe(false)
  expect(updateMessage.value).toContain('download failed')
  expect(updateVisible.value).toBe(true)
  expect(updatePresentation.value).toBe(presentation)
})

it('persists channel selection and clears stale prompts', () => {
  updateVisible.value = true
  setUpdateChannel('dev')
  expect(updateChannel.value).toBe('dev')
  expect(localStorage.getItem('update-channel')).toBe('dev')
  expect(updateVisible.value).toBe(false)
})

it('translates existing update status when the interface language changes', async () => {
  language.value = 'zh-CN'
  await checkUpdates(true, 'about')
  expect(updateMessage.value).toBe('当前已是最新版本')
  language.value = 'en'
  expect(updateMessage.value).toBe('You are up to date')
  language.value = 'zh-CN'
  expect(updateMessage.value).toBe('当前已是最新版本')
})
