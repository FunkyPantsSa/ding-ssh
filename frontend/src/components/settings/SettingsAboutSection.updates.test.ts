import {flushPromises, mount} from '@vue/test-utils'
import {defineComponent, nextTick} from 'vue'
import {beforeEach, expect, it, vi} from 'vitest'
import {CheckUpdateWithProxy, DownloadUpdate, InstallUpdateNow} from '../../../bindings/ding-ssh/internal/apphost/app'
import {EventsOn} from '../../services/desktop'
import {DEFAULT_UPDATE_PROXY_URL, setUpdateProxyEnabled, setUpdateProxyURL, updateProxyURL, setStartupCheck, setUpdateChannel, updateBusy, updateProgress, updateReady, updateVisible} from '../../services/updates'
import UpdatePanel from '../UpdatePanel.vue'
import SettingsAboutSection from './SettingsAboutSection.vue'

vi.mock('../../../bindings/ding-ssh/internal/apphost/app', () => ({
  GetUpdateChannel: vi.fn().mockResolvedValue('dev'),
  CheckUpdateWithProxy: vi.fn(),
  DownloadUpdate: vi.fn(),
  InstallUpdateNow: vi.fn(),
}))
vi.mock('../../services/desktop', () => ({EventsOn: vi.fn(() => () => {})}))
vi.mock('../../services/ssh', () => ({sshService: {getPlatform: vi.fn().mockResolvedValue('darwin')}}))

const host = defineComponent({
  components: {SettingsAboutSection, UpdatePanel},
  template: '<SettingsAboutSection /><UpdatePanel />',
})
const result = {
  available: true,
  current: 'old',
  manifest: {commit: 'about-update-commit', channel: 'dev', builtAt: '2026-11-29T12:00:00Z', assets: {}},
}

beforeEach(() => {
  vi.clearAllMocks()
  updateBusy.value = false
  updateReady.value = false
  setUpdateProxyEnabled(false)
  setUpdateProxyURL(DEFAULT_UPDATE_PROXY_URL)
  updateProgress.value = ''
  updateVisible.value = false
  setUpdateChannel('dev')
  setStartupCheck(false)
  vi.mocked(CheckUpdateWithProxy).mockResolvedValue(result as any)
})

it('keeps an About check, download progress and installation actions inside application updates', async () => {
  const wrapper = mount(host)
  let finishDownload!: () => void
  vi.mocked(DownloadUpdate).mockImplementation(() => new Promise<void>(resolve => { finishDownload = resolve }) as any)
  try {
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === '检查更新')!.trigger('click')
    await flushPromises()

    const inline = wrapper.get('[data-ui="about-update-prompt"]')
    expect(inline.element.closest('.neo')?.querySelector('h4')?.textContent).toBe('应用更新')
    expect(inline.text()).toContain('发现新版本')
    expect(inline.text()).toContain(result.manifest.commit.slice(0, 12))
    expect(wrapper.find('.update-panel').exists()).toBe(false)
    expect(CheckUpdateWithProxy).toHaveBeenCalledTimes(1)
    expect(EventsOn).toHaveBeenCalledTimes(2)

    await inline.findAll('button').find(button => button.text() === '退出时更新')!.trigger('click')
    const progressHandler = vi.mocked(EventsOn).mock.calls.find(([name]) => name === 'update:progress')![1]
    progressHandler({received: 50, total: 100})
    await nextTick()
    expect(DownloadUpdate).toHaveBeenCalledWith(false)
    expect(inline.text()).toContain('50%')
    expect(inline.findAll('button').find(button => button.text() === '立即更新')!.attributes('disabled')).toBeDefined()
    expect(wrapper.find('.update-panel').exists()).toBe(false)

    finishDownload()
    await flushPromises()
    expect(inline.text()).toContain('已下载并校验，正常退出后自动安装')
    await inline.findAll('button').find(button => button.text() === '立即重启安装')!.trigger('click')
    expect(InstallUpdateNow).toHaveBeenCalledOnce()
    await inline.get('button[aria-label="关闭更新提示"]').trigger('click')
    expect(wrapper.find('[data-ui="about-update-prompt"]').exists()).toBe(false)
  } finally {
    wrapper.unmount()
  }
})

it('keeps startup update reminders in the bottom-right panel', async () => {
  setStartupCheck(true)
  vi.mocked(CheckUpdateWithProxy).mockResolvedValue({...result, manifest: {...result.manifest, commit: 'startup-update-commit'}} as any)
  const wrapper = mount(host)
  try {
    await flushPromises()
    const floating = wrapper.get('.update-panel')
    expect(floating.classes()).toEqual(expect.arrayContaining(['fixed', 'bottom-5', 'right-5']))
    expect(floating.text()).toContain('发现新版本')
    expect(wrapper.find('[data-ui="about-update-prompt"]').exists()).toBe(false)
    expect(CheckUpdateWithProxy).toHaveBeenCalledTimes(1)
  } finally {
    wrapper.unmount()
  }
})

it('offers an opt-in source setting, connection check and restore action', async () => {
  const wrapper = mount(host)
  try {
    await flushPromises()
    expect(wrapper.find('[data-ui="update-proxy-settings"]').exists()).toBe(false)
    await wrapper.get('[role="switch"][aria-labelledby="update-proxy-label"]').trigger('click')
    const settings = wrapper.get('[data-ui="update-proxy-settings"]')
    await settings.get('input').setValue('https://mirror.example/proxy/')
    await settings.findAll('button').find(button => button.text() === '测试连接')!.trigger('click')
    await flushPromises()
    expect(CheckUpdateWithProxy).toHaveBeenCalledWith('dev', true, 'https://mirror.example/proxy/')
    await settings.findAll('button').find(button => button.text() === '恢复默认源')!.trigger('click')
    expect(updateProxyURL.value).toBe(DEFAULT_UPDATE_PROXY_URL)
    expect(wrapper.find('[data-ui="about-update-prompt"]').exists()).toBe(false)
    updateBusy.value = true
    await nextTick()
    expect(settings.get('input').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[aria-labelledby="update-proxy-label"]').attributes('disabled')).toBeDefined()
  } finally {
    updateBusy.value = false
    wrapper.unmount()
  }
})

it('shows an up-to-date About result without either update prompt', async () => {
  vi.mocked(CheckUpdateWithProxy).mockResolvedValue({...result, available: false, manifest: {...result.manifest, commit: 'latest-update-commit'}} as any)
  const wrapper = mount(host)
  try {
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === '检查更新')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('当前已是最新版本')
    expect(wrapper.find('[data-ui="about-update-prompt"]').exists()).toBe(false)
    expect(wrapper.find('.update-panel').exists()).toBe(false)
  } finally {
    wrapper.unmount()
  }
})

it('defers a floating result until unlock without repeating the check', async () => {
  setStartupCheck(true)
  vi.mocked(CheckUpdateWithProxy).mockResolvedValue({...result, manifest: {...result.manifest, commit: 'locked-update-commit'}} as any)
  const wrapper = mount(UpdatePanel, {props: {suppressed: true}})
  try {
    await flushPromises()
    expect(wrapper.find('.update-panel').exists()).toBe(false)
    await wrapper.setProps({suppressed: false})
    expect(wrapper.get('.update-panel').text()).toContain('发现新版本')
    await wrapper.setProps({suppressed: true})
    expect(wrapper.find('.update-panel').exists()).toBe(false)
    expect(CheckUpdateWithProxy).toHaveBeenCalledTimes(1)
  } finally {
    wrapper.unmount()
  }
})
