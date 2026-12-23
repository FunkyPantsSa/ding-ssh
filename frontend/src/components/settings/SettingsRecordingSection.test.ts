import {flushPromises, mount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {expect, it, vi} from 'vitest'
import {Library, Settings, type Change} from '../../../bindings/ding-ssh/internal/recording/models'
import SettingsRecordingSection from './SettingsRecordingSection.vue'

const native = vi.hoisted(() => ({
  Settings: vi.fn(),
  Library: vi.fn(),
  States: vi.fn(),
  Configure: vi.fn(),
}))

vi.mock('../../../bindings/ding-ssh/internal/apphost/recordingservice', () => native)

it('keeps the existing password prompt open on failure and submits the retry with the same recording scope', async () => {
  const settings = new Settings({enabled:true, local:true, format:'plain', hasPassword:true})
  native.Settings.mockResolvedValue(settings)
  native.Library.mockResolvedValue(new Library())
  native.States.mockResolvedValue({})
  native.Configure.mockRejectedValueOnce(new Error('录制密码不正确'))
    .mockImplementationOnce(async (change: Change) => {
      native.Settings.mockResolvedValue(new Settings({...settings, ...change.config, unlocked:true}))
    })
  const wrapper = mount(SettingsRecordingSection, {attachTo:document.body, global:{plugins:[createPinia()]}})
  try {
    await flushPromises()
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
    expect(document.querySelector('[role=dialog] [role=alert]')?.textContent).toBe('录制密码不正确')
    await enter('recording-fixture-password')
    expect(native.Configure).toHaveBeenLastCalledWith(expect.objectContaining({
      config:expect.objectContaining({enabled:true, local:true, format:'encrypted'}),
      password:'',
      unlockPassword:'recording-fixture-password',
    }))
    expect(document.querySelector('[role=dialog]')).toBeNull()
  } finally {
    wrapper.unmount()
  }
})
