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
  expect(dialog().textContent).toContain('主密码无法找回')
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
