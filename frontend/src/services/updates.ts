import {computed, ref} from 'vue'
import {errorText, t} from '../i18n'
import {GetUpdateChannel, CheckUpdateWithProxy, DownloadUpdate, InstallUpdateNow} from './backend'
import {EventsOn} from './desktop'

function readPreference(key: string): string | null {
  try { return localStorage.getItem(key) } catch { return null }
}
function savePreference(key: string, value: string) {
  try { localStorage.setItem(key, value) } catch { /* Keep this session usable if storage is blocked or full. */ }
}

export const DEFAULT_UPDATE_PROXY_URL = 'https://gh-proxy.org/'
export const updateChannel = ref(readPreference('update-channel') === 'dev' ? 'dev' : 'main')
export const checkUpdatesOnStartup = ref(readPreference('update-auto') !== 'false')
export const updateProxyEnabled = ref(readPreference('update-proxy-enabled') === 'true')
export const updateProxyURL = ref(readPreference('update-proxy-url') || DEFAULT_UPDATE_PROXY_URL)
export const updateInfo = ref<Awaited<ReturnType<typeof CheckUpdateWithProxy>>>()
export const updateSource = ref('')
export const updateFallback = ref(false)
export const updateSourceLabel = computed(() => !updateSource.value ? '' : updateFallback.value
  ? t('加速源不可用，已回退 GitHub')
  : t('当前更新来源：{0}', [updateSource.value]))
export const updateBusy = ref(false)
export const updateReady = ref(false)
const updateMessageSource = ref('')
export const updateMessage = computed(() => errorText(updateMessageSource.value))
export const updateProgress = ref('')
export const updateVisible = ref(false)
export const updatePresentation = ref<'floating' | 'about'>('floating')
let dismissedCommit = ''

function clearUpdateResult() {
  updateInfo.value = undefined
  updateMessageSource.value = ''
  updateVisible.value = false
  updateSource.value = ''
  updateFallback.value = false
  updateProgress.value = ''
}
export function setUpdateChannel(channel: string) {
  if (updateBusy.value || updateReady.value || (channel !== 'dev' && channel !== 'main')) return
  updateChannel.value = channel
  savePreference('update-channel', channel)
  clearUpdateResult()
}
export function setUpdateProxyEnabled(enabled: boolean) {
  if (updateBusy.value || updateReady.value) return
  updateProxyEnabled.value = enabled
  savePreference('update-proxy-enabled', String(enabled))
  clearUpdateResult()
}
export function setUpdateProxyURL(value: string) {
  if (updateBusy.value || updateReady.value) return
  updateProxyURL.value = value.trim()
  savePreference('update-proxy-url', updateProxyURL.value)
  clearUpdateResult()
}
export function setStartupCheck(enabled: boolean) {
  checkUpdatesOnStartup.value = enabled
  savePreference('update-auto', String(enabled))
}
export function dismissUpdate() {
  dismissedCommit = updateInfo.value?.manifest.commit ?? ''
  updateVisible.value = false
}
export async function checkUpdates(manual = false, presentation: 'floating' | 'about' = 'floating') {
  if (updateBusy.value || updateReady.value) return
  clearUpdateResult()
  updateBusy.value = true
  updatePresentation.value = presentation
  updateMessageSource.value = '正在检查更新…'
  try {
    const result = await CheckUpdateWithProxy(updateChannel.value, updateProxyEnabled.value, updateProxyURL.value)
    updateInfo.value = result
    updateSource.value = result.source || ''
    updateFallback.value = result.fallback || false
    updateMessageSource.value = result.available ? '发现新版本' : '当前已是最新版本'
    updateVisible.value = result.available && (manual || result.manifest.commit !== dismissedCommit)
  } catch (e) {
	    updateMessageSource.value = e instanceof Error ? e.message : String(e)
  } finally {
    updateBusy.value = false
  }
}
export async function downloadUpdate(now: boolean) {
  if (updateBusy.value || updateReady.value || !updateInfo.value?.available) return
  updateBusy.value = true
  updateProgress.value = ''
  updateMessageSource.value = '正在后台下载并校验…'
  try {
    await DownloadUpdate(now)
    updateReady.value = true
    updateMessageSource.value = '已下载并校验，正常退出后自动安装'
    if (now) await installUpdateNow()
  } catch (e) {
    updateMessageSource.value = String(e)
  } finally {
    updateBusy.value = false
  }
}
export async function installUpdateNow() {
  try { await InstallUpdateNow() } catch (e) { updateMessageSource.value = String(e) }
}
export async function startUpdateChecks() {
  if (!readPreference('update-channel')) {
    try { updateChannel.value = await GetUpdateChannel() } catch { /* preview */ }
  }
  const offProgress = EventsOn('update:progress', (p: {received: number; total: number}) => {
    updateProgress.value = p.total > 0 ? `${Math.round(p.received / p.total * 100)}%` : `${(p.received / 1048576).toFixed(1)} MB`
  })
  const offSource = EventsOn('update:source', (p: {source: string; fallback: boolean}) => {
    updateSource.value = p.source
    updateFallback.value = p.fallback
  })
  if (checkUpdatesOnStartup.value) void checkUpdates()
  return () => { offProgress(); offSource() }
}
