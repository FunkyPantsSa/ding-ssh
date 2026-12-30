import {securityStatus} from '../../composables/securityState'
import {flushPromises, mount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {expect, it, vi} from 'vitest'
import {Library, Settings, type Config} from '../../../bindings/ding-ssh/internal/recording/models'
import SettingsRecordingSection from './SettingsRecordingSection.vue'

const native = vi.hoisted(() => ({
  Settings: vi.fn(),
  Library: vi.fn(),
  States: vi.fn(),
  Configure: vi.fn(),
  AuthorizePlain: vi.fn(),
}))

vi.mock('../../../bindings/ding-ssh/internal/apphost/recordingservice', () => native)

it('keeps the existing password prompt open on failure and submits the retry with the same recording scope', async () => {
  const settings = new Settings({enabled:true, local:true, format:'plain'})
  native.Settings.mockResolvedValue(settings)
  native.Library.mockResolvedValue(new Library())
  native.States.mockResolvedValue({})
  native.Configure.mockRejectedValueOnce(new Error('主密码错误'))
    .mockImplementationOnce(async (config: Config) => {
      native.Settings.mockResolvedValue(new Settings({...settings, ...config, unlocked:true}))
    })
  const wrapper = mount(SettingsRecordingSection, {attachTo:document.body, global:{plugins:[createPinia()]}})
  try {
    await flushPromises()
    expect(wrapper.text()).not.toContain('更改录制密码')
    await wrapper.get('[aria-label="保存格式"]').setValue('encrypted')
    await wrapper.findAll('button').find(button => button.text() === '切换为加密录制')!.trigger('click')
    const password = document.querySelector<HTMLInputElement>('[data-recording-password]')!
    const submit = document.querySelector<HTMLButtonElement>('button[form="recording-change-form"]')!
    expect(submit.form).toBe(password.form)
    expect(submit.disabled).toBe(true)
    const enter = async (value: string) => {
      password.value = value
      password.dispatchEvent(new Event('input', {bubbles:true}))
      await flushPromises()
      submit.click()
      await flushPromises()
    }
    await enter('incorrect-password')
    expect(document.querySelector('[role=dialog] [role=alert]')?.textContent).toBe('主密码错误')
    expect(password.value).toBe('')
    await enter('test-master')
    expect(native.Configure).toHaveBeenLastCalledWith(
      expect.objectContaining({enabled:true, local:true, format:'encrypted'}), '', 'test-master')
    expect(document.querySelector('[role=dialog]')).toBeNull()
  } finally {
    wrapper.unmount()
  }
})

it('explains automatic resume without offering a separate unlock button', async () => {
  native.Settings.mockResolvedValue(new Settings({enabled: true, format: 'encrypted', unlocked: false}))
  native.Library.mockResolvedValue(new Library())
  const wrapper = mount(SettingsRecordingSection, {global: {plugins: [createPinia()]}})
  try {
    await flushPromises()
    expect(wrapper.text()).not.toContain('解锁录制')
    expect(wrapper.text()).toContain('手动暂停的录制保持暂停')
    expect(wrapper.text()).toContain('每次查看加密回放都需验证主密码')
  } finally { wrapper.unmount() }
})

it('never silently downgrades recording and requires explicit consent to save plain text without a master', async () => {
  securityStatus.value = {masterPasswordEnabled:false, keyringAvailable:true, unlocked:true, needsUnlock:false}
  native.Settings.mockResolvedValue(new Settings({enabled:false, local:true, format:'encrypted'}))
  native.Library.mockResolvedValue(new Library())
  native.AuthorizePlain.mockResolvedValue('authorization')
  native.Configure.mockReset().mockResolvedValue(undefined)
  const wrapper = mount(SettingsRecordingSection, {attachTo:document.body, global:{plugins:[createPinia()]}})
  try {
    await flushPromises()
    const format = wrapper.get<HTMLSelectElement>('[aria-label="保存格式"]')
    expect(format.element.value).toBe('encrypted')
    await wrapper.get('[aria-label="启用终端录制"]').trigger('click')
    const save = wrapper.findAll('button').find(button => button.text() === '保存录制设置')!
    expect(save.attributes('disabled')).toBeDefined()
    await format.setValue('plain')
    await save.trigger('click')
    const submit = document.querySelector<HTMLButtonElement>('button[form="recording-change-form"]')!
    expect(submit.disabled).toBe(true)
    expect(native.AuthorizePlain).not.toHaveBeenCalled()
    expect(document.querySelector('[role=dialog] input[type=password]')).toBeNull()
    document.querySelector<HTMLInputElement>('[role=dialog] input[type=checkbox]')!.click()
    await flushPromises()
    submit.click()
    await flushPromises()
    expect(native.AuthorizePlain).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({format:'plain'}), true, '')
    expect(native.Configure).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({format:'plain'}), 'authorization', '')
  } finally { wrapper.unmount(); securityStatus.value = undefined }
})
