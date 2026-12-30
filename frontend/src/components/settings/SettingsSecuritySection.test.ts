import {DOMWrapper, enableAutoUnmount, flushPromises, mount} from '@vue/test-utils'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {securityStatus} from '../../composables/securityState'
import SettingsSecuritySection from './SettingsSecuritySection.vue'

const mocks = vi.hoisted(() => ({
  status: vi.fn(), change: vi.fn(), timeout: vi.fn(), disable: vi.fn(),
  enable: vi.fn(), regenerate: vi.fn(), quick: vi.fn(),
}))
vi.mock('../../../bindings/ding-ssh/internal/apphost/app', () => ({SetIdleLockMinutes: mocks.timeout}))
vi.mock('../../services/security', () => ({securityService: {
  getStatus: mocks.status, changeMasterPassword: mocks.change, disableMasterPassword: mocks.disable,
  enableWithRecovery: mocks.enable, regenerateRecoveryCode: mocks.regenerate, setQuickUnlock: mocks.quick,
}}))
vi.mock('./HostTrustSection.vue', () => ({default: {template: '<div />'}}))
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  securityStatus.value = undefined
  document.body.innerHTML = ''
})
const status = {unlocked: true, masterPasswordEnabled: true, keyringAvailable: false, needsUnlock: false, canStoreSecrets: true}
const skipped = {...status, masterPasswordEnabled: false, keyringAvailable: true}
const dialog = () => new DOMWrapper(document.querySelector<HTMLElement>('[role=dialog]')!)
const submit = () => dialog().get('form').trigger('submit')

it('waits for a real status and does not invent a password or restriction', async () => {
  let resolve!: (v: unknown) => void
  mocks.status.mockReturnValue(new Promise(r => { resolve = r }))
  const view = mount(SettingsSecuritySection)
  expect(view.text()).toContain('正在读取安全状态')
  expect(view.find('input').exists()).toBe(false)
  expect(view.find('[role=switch]').exists()).toBe(false)
  resolve(skipped)
  await flushPromises()
  expect(view.text()).toContain('由系统保管')
  expect(view.text()).toContain('不支持身份验证')
  expect(view.get('#master-protection').attributes('aria-checked')).toBe('false')
  expect(view.find('#idle-timeout').exists()).toBe(false)
  expect(view.find('input').exists()).toBe(false)
})

it('reports failed status and allows retry without showing password forms', async () => {
  mocks.status.mockRejectedValueOnce(new Error('unavailable')).mockResolvedValueOnce({...status, unlocked: false, needsUnlock: true})
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  expect(view.text()).toContain('无法读取安全状态')
  expect(view.find('input').exists()).toBe(false)
  await view.get('button').trigger('click')
  await flushPromises()
  expect(view.text()).toContain('等待主密码解锁')
  expect(mocks.status).toHaveBeenCalledTimes(2)
})

it('explains recovery and submits a password change only once', async () => {
  mocks.status.mockResolvedValue(status)
  let finish!: () => void
  mocks.change.mockReturnValue(new Promise<void>(r => { finish = r }))
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  expect(view.get('[role=note]').text()).toContain('只能用恢复码重设')
  await view.get('[data-change-master]').trigger('click')
  await dialog().get('#settings-old-master').setValue('current')
  await dialog().get('#settings-change-master').setValue('next')
  await dialog().get('#settings-change-confirm').setValue('next')
  await submit()
  await submit()
  expect(mocks.change).toHaveBeenCalledExactlyOnceWith('current', 'next')
  finish()
  await flushPromises()
  expect(view.text()).toContain('主密码已更新')
})

it('does not switch off before verification and keeps the original state on migration failure', async () => {
  mocks.status.mockResolvedValue(status)
  mocks.disable.mockRejectedValueOnce(new Error('迁移失败')).mockResolvedValueOnce(undefined)
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  await view.get('#master-protection').trigger('click')
  expect(dialog().text()).toContain('恢复码作废')
  expect(dialog().text()).toContain('不会改成明文录制')
  await submit()
  expect(mocks.disable).not.toHaveBeenCalled()
  await dialog().get('#settings-old-master').setValue('current')
  await submit()
  await flushPromises()
  expect(dialog().get('[role=alert]').text()).toContain('迁移失败')
  expect(view.get('#master-protection').attributes('aria-checked')).toBe('true')
  expect(dialog().get<HTMLInputElement>('#settings-old-master').element.value).toBe('')
  mocks.status.mockResolvedValue(skipped)
  await dialog().get('#settings-old-master').setValue('current')
  await submit()
  await flushPromises()
  expect(mocks.disable).toHaveBeenCalledTimes(2)
  expect(view.get('#master-protection').attributes('aria-checked')).toBe('false')
  expect(view.find('#idle-timeout').exists()).toBe(false)
})

it('shows new recovery codes after enabling a password and requires acknowledgement', async () => {
  mocks.status.mockResolvedValueOnce(skipped).mockResolvedValue({...status, recoveryEnabled: true})
  mocks.enable.mockResolvedValue('ABCD-EFGH')
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  await view.get('#master-protection').trigger('click')
  await dialog().get('#settings-change-master').setValue('new password')
  await dialog().get('#settings-change-confirm').setValue('new password')
  await submit()
  await flushPromises()
  expect(mocks.enable).toHaveBeenCalledExactlyOnceWith('new password')
  expect(dialog().get('code[data-sensitive]').text()).toBe('ABCD-EFGH')
  expect(dialog().get('footer button').attributes('disabled')).toBeDefined()
  await dialog().get('input[type=checkbox]').setValue(true)
  await dialog().get('footer button').trigger('click')
  expect(document.body.textContent).not.toContain('ABCD-EFGH')
})

it('authenticates recovery code replacement with the current master password only', async () => {
  mocks.status.mockResolvedValue({...status, recoveryEnabled: true, quickUnlockAvailable: true})
  mocks.regenerate.mockResolvedValue('ZYXW-VUTS')
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  await view.get('[data-regenerate-code]').trigger('click')
  expect(dialog().text()).toContain('旧恢复码立即失效')
  await submit()
  expect(mocks.regenerate).not.toHaveBeenCalled()
  await dialog().get('#settings-old-master').setValue('current')
  await submit()
  await flushPromises()
  expect(mocks.regenerate).toHaveBeenCalledExactlyOnceWith('current')
  expect(dialog().get('code').text()).toBe('ZYXW-VUTS')
  expect(mocks.quick).not.toHaveBeenCalled()
})

it('never offers disable, quick unlock or idle lock on the server', async () => {
  mocks.status.mockResolvedValue({...status, serverMode: true, quickUnlockAvailable: true})
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  expect(view.text()).toContain('服务器版必须使用主密码')
  expect(view.find('[role=switch]').exists()).toBe(false)
  expect(view.find('#idle-timeout').exists()).toBe(false)
  expect(view.find('[data-regenerate-code]').exists()).toBe(true)
})

it('requires the master password to enable quick unlock', async () => {
  mocks.status.mockResolvedValue({...status, quickUnlockAvailable: true})
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  await view.get('#quick-unlock').trigger('click')
  await submit()
  expect(mocks.quick).not.toHaveBeenCalled()
  await dialog().get('#settings-old-master').setValue('current')
  await submit()
  await flushPromises()
  expect(mocks.quick).toHaveBeenCalledExactlyOnceWith('current', true)
})

it('persists idle timeout and restores the last saved value when saving fails', async () => {
  mocks.status.mockResolvedValue(status)
  mocks.timeout.mockResolvedValueOnce({minutes:5, deadline:Date.now()+300000, revision:1, locked:false})
    .mockRejectedValueOnce(new Error('save failed'))
  const view = mount(SettingsSecuritySection)
  await flushPromises()
  const select = view.get<HTMLSelectElement>('#idle-timeout')
  await select.setValue('5')
  await flushPromises()
  expect(mocks.timeout).toHaveBeenCalledWith(5)
  await select.setValue('0')
  await flushPromises()
  expect(select.element.value).toBe('5')
  expect(view.text()).toContain('save failed')
})
