import {enableAutoUnmount, flushPromises, mount} from '@vue/test-utils'
import {afterEach, expect, it} from 'vitest'
import AppUnlock from './AppUnlock.vue'

enableAutoUnmount(afterEach)
afterEach(() => { document.body.innerHTML = '' })

const props = {setupRequired: true, modelValue: 'test-password', error: '', unlocking: false}

it('requires matching passwords and an explicit acknowledgement before setup', async () => {
  const view = mount(AppUnlock, {props, attachTo: document.body})
  const confirm = view.get('#confirmMasterPwd')
  await confirm.setValue('other')
  expect(view.get('button[type=submit]').attributes('disabled')).toBeDefined()
  await view.get('form').trigger('submit')
  expect(document.querySelector('[role=dialog]')).toBeNull()
  await confirm.setValue(props.modelValue)
  await view.get('form').trigger('submit')
  await flushPromises()
  const dialog = () => document.querySelector<HTMLElement>('[role=dialog]')!
  expect(dialog().textContent).toContain('只能用恢复码重设')
  dialog().querySelector<HTMLButtonElement>('[data-back]')!.click()
  await flushPromises()
  expect(view.emitted('submit')).toBeUndefined()
  await view.get('form').trigger('submit')
  await flushPromises()
  Array.from(dialog().querySelectorAll('button')).find(button => button.textContent?.includes('我已牢记'))!.click()
  await flushPromises()
  expect(view.emitted('submit')).toHaveLength(1)
})

it('shows an initialization error without offering an ineffective password form', () => {
  const wrapper = mount(AppUnlock, {props: {modelValue: '', unlocking: false, error: '', initializationError: 'vault unavailable'}})
  expect(wrapper.get('[role="alert"]').text()).toContain('vault unavailable')
  expect(wrapper.find('form').exists()).toBe(false)
  expect(wrapper.find('input[type="password"]').exists()).toBe(false)
  wrapper.unmount()
})

it('retains password unlocking for a normally locked vault', () => {
  const wrapper = mount(AppUnlock, {props: {modelValue: '', unlocking: false, error: ''}})
  expect(wrapper.find('form').exists()).toBe(true)
  expect(wrapper.text()).not.toContain('流光玻璃工作区')
  expect(wrapper.find('input[type="password"]').exists()).toBe(true)
  wrapper.unmount()
})

const locked = {masterPasswordEnabled: true, unlocked: false, needsUnlock: true, keyringAvailable: false}

it('offers an explicit skip only for desktop users allowed to skip, with a warning about temporary connections', async () => {
  const status = {...locked, masterPasswordEnabled: false, canSkipSetup: true, canStoreSecrets: false}
  const view = mount(AppUnlock, {props: {...props, status}})
  expect(view.text()).toContain('临时连接')
  await view.get('[data-skip-master]').trigger('click')
  expect(view.emitted('skip')).toHaveLength(1)
  expect(view.emitted('submit')).toBeUndefined()
  await view.setProps({status: {...status, serverMode: true}})
  expect(view.text()).toContain('服务器版')
  expect(view.find('[data-skip-master]').exists()).toBe(false)
  await view.setProps({status: {...status, canSkipSetup: false}})
  expect(view.text()).toContain('原有连接和分组会保留')
  expect(view.find('[data-skip-master]').exists()).toBe(false)
})

it('resets only with a recovery code and matching password, never offering device auth during reset', async () => {
  const status = {...locked, recoveryEnabled: true, quickUnlockAvailable: true, quickUnlockEnabled: true}
  const view = mount(AppUnlock, {props: {...props, setupRequired: false, status}})
  await view.get('[data-quick-unlock]').trigger('click')
  expect(view.emitted('quick')).toHaveLength(1)
  await view.get('details button').trigger('click')
  await view.get('#masterPwd').setValue(props.modelValue)
  expect(view.find('[data-quick-unlock]').exists()).toBe(false)
  await view.get('#confirmMasterPwd').setValue(props.modelValue)
  await view.get('form').trigger('submit')
  expect(view.emitted('reset')).toBeUndefined()
  await view.get('#recoveryCode').setValue('ABCD-EFGH')
  await view.get('#confirmMasterPwd').setValue('wrong')
  await view.get('form').trigger('submit')
  expect(view.emitted('reset')).toBeUndefined()
  await view.get('#confirmMasterPwd').setValue(props.modelValue)
  await view.get('form').trigger('submit')
  expect(view.emitted('reset')).toEqual([['ABCD-EFGH', props.modelValue]])
  expect(view.get<HTMLInputElement>('#recoveryCode').element.value).toBe('')
  expect(view.emitted('quick')).toHaveLength(1)
  expect(view.emitted('submit')).toBeUndefined()
})

it('explains missing recovery codes without offering a reset or device auth on the server', () => {
  const status = {...locked, serverMode: true, quickUnlockAvailable: true, quickUnlockEnabled: true}
  const view = mount(AppUnlock, {props: {...props, setupRequired: false, status}})
  expect(view.get('details').text()).toContain('还没有生成恢复码')
  expect(view.find('details button').exists()).toBe(false)
  expect(view.find('[data-quick-unlock]').exists()).toBe(false)
})
