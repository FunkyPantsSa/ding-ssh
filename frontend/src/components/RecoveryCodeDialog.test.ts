import {DOMWrapper, enableAutoUnmount, flushPromises, mount} from '@vue/test-utils'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import RecoveryCodeDialog from './RecoveryCodeDialog.vue'
import RecoveryGuide from './RecoveryGuide.vue'
import {securityStatus} from '../composables/securityState'

const api = vi.hoisted(() => ({regenerateRecoveryCode: vi.fn(), saveRecoveryCode: vi.fn(), copy: vi.fn()}))
vi.mock('../services/security', () => ({securityService: api}))
vi.mock('../utils/clipboard', () => ({copyText: api.copy}))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  securityStatus.value = undefined
  document.body.innerHTML = ''
})
const dialog = () => new DOMWrapper(document.querySelector<HTMLElement>('[role=dialog]')!)

it('requires the current master password for existing users, allows deferral and clears rejected input', async () => {
  const wrapper = mount(RecoveryGuide)
  expect(dialog().text()).toContain('升级后')
  await dialog().get('form').trigger('submit')
  expect(api.regenerateRecoveryCode).not.toHaveBeenCalled()
  api.regenerateRecoveryCode.mockRejectedValueOnce(new Error('wrong')).mockResolvedValueOnce('new-code')
  await dialog().get('input').setValue('incorrect')
  await dialog().get('form').trigger('submit')
  await flushPromises()
  expect(dialog().get<HTMLInputElement>('input').element.value).toBe('')
  expect(dialog().get('[role=alert]').text()).toContain('wrong')
  await dialog().get('input').setValue('correct')
  await dialog().get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.emitted('done')).toEqual([['new-code']])
})

it('lets users postpone recovery setup without issuing a code', async () => {
  const wrapper = mount(RecoveryGuide)
  await dialog().get('footer button').trigger('click')
  expect(wrapper.emitted('done')).toHaveLength(1)
  expect(api.regenerateRecoveryCode).not.toHaveBeenCalled()
})

it('offers copy and file save, never exposing the code through error messages', async () => {
  const code = 'TEST-CODE'
  const view = mount(RecoveryCodeDialog, {props:{code}})
  expect(dialog().get('code[data-sensitive]').text()).toBe(code)
  expect(dialog().find('.ui-dialog-close').exists()).toBe(false)
  expect(dialog().get('footer button').attributes('disabled')).toBeDefined()
  await dialog().get('[data-copy-code]').trigger('click')
  await flushPromises()
  expect(api.copy).toHaveBeenCalledExactlyOnceWith(code)
  api.saveRecoveryCode.mockRejectedValueOnce(new Error('rejected ' + code))
  await dialog().findAll('button').find(button => button.text() === '保存到文件')!.trigger('click')
  await flushPromises()
  expect(api.saveRecoveryCode).toHaveBeenCalledExactlyOnceWith(code)
  expect(dialog().get('[role=alert]').text()).not.toContain(code)
  expect(view.emitted('done')).toBeUndefined()
  await dialog().get('input[type=checkbox]').setValue(true)
  await dialog().get('footer button').trigger('click')
  expect(view.emitted('done')).toHaveLength(1)
})

it('dismisses a stale upgrade guide when another window has already issued a code', async () => {
  const view = mount(RecoveryGuide)
  securityStatus.value = {masterPasswordEnabled: true, recoveryEnabled: true, unlocked: true, keyringAvailable: false, needsUnlock: false}
  await flushPromises()
  expect(view.emitted('done')).toHaveLength(1)
  expect(api.regenerateRecoveryCode).not.toHaveBeenCalled()
})
