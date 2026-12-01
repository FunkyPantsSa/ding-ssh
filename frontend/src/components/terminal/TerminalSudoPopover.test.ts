import {enableAutoUnmount, flushPromises, mount} from '@vue/test-utils'
import {afterEach, describe, expect, it, vi} from 'vitest'
import TerminalSudoPopover from './TerminalSudoPopover.vue'
import {language} from '../../i18n'

enableAutoUnmount(afterEach)
function popover(automatic = true) {
  return mount(TerminalSudoPopover, {attachTo: document.body, props: {
    prompt: {sequence: 1, requestId: 'prompt', state: 'prompt', user: 'operator', hasSavedPassword: true, retry: !automatic, sensitive: true, expiresAt: Date.now() + 30_000},
    anchor: {left: 240, top: 60, height: 20}, bounds: {width: 900, height: 600}, serverName: 'Test server', automatic, remainingSeconds: 5, submitting: false, error: '', password: '',
  }})
}
describe('terminal sudo popover', () => {
  it('renders a cursor-anchored non-modal dialog with no saved secret in the DOM', async () => {
    const wrapper = popover()
    expect(wrapper.get('[role="dialog"]').attributes('style')).toContain('left: 240px')
    expect(wrapper.find('[aria-modal]').exists()).toBe(false)
    expect(wrapper.find('input').exists()).toBe(false)
    expect(wrapper.text()).toContain('5 秒后自动提交')
    await wrapper.trigger('keydown', {key: 'Escape'})
    expect(wrapper.emitted('cancel')).toHaveLength(1)
    await wrapper.trigger('keydown', {key: 'Enter'})
    expect(wrapper.emitted('submit')).toHaveLength(1)
  })
  it('updates the countdown and shows progress while submitting', async () => {
    const wrapper = popover()
    await wrapper.setProps({remainingSeconds: 12})
    expect(wrapper.get('[role="status"]').text()).toContain('12 秒后自动提交')
    await wrapper.setProps({remainingSeconds: 11})
    expect(wrapper.get('[role="status"]').text()).toContain('11 秒后自动提交')
    await wrapper.setProps({submitting: true, remainingSeconds: 0})
    expect(wrapper.get('[role="status"]').text()).toBe('处理中…')
  })
  it('uses a focused password field for retries and ignores IME Enter', async () => {
    const wrapper = popover(false)
    await flushPromises()
    const input = wrapper.get('input')
    expect(input.attributes('type')).toBe('password')
    expect(document.activeElement).toBe(input.element)
    expect(wrapper.text()).toContain('密码未通过验证')
    await input.trigger('keydown', {key: 'Enter', isComposing: true})
    expect(wrapper.emitted('submit')).toBeUndefined()
    await input.trigger('keydown', {key: 'c', ctrlKey: true})
    expect(wrapper.emitted('interrupt')).toHaveLength(1)
  })
  it('switches to manual entry when typing during the countdown', async () => {
    const wrapper = popover()
    await wrapper.trigger('keydown', {key: 'x'})
    expect(wrapper.emitted('manual')).toEqual([['x']])
  })
  it('does not turn Enter on the Cancel button into a password submission', async () => {
    const wrapper = popover()
    await wrapper.findAll('button').find(button => button.text() === '取消')!.trigger('keydown', {key: 'Enter'})
    expect(wrapper.emitted('submit')).toBeUndefined()
  })
  it('lets unhandled navigation reach the application while containing submitted passwords and cancellation', async () => {
    const wrapper = popover(false)
    const navigation = vi.fn()
    window.addEventListener('keydown', navigation)
    try {
      await wrapper.get('button').trigger('keydown', {key: 'ArrowRight'})
      expect(navigation).toHaveBeenCalledOnce()
      navigation.mockClear()
      await wrapper.get('input').trigger('keydown', {key: 'Enter'})
      await wrapper.trigger('keydown', {key: 'Escape'})
      expect(navigation).not.toHaveBeenCalled()
      expect(wrapper.emitted('submit')).toHaveLength(1)
      expect(wrapper.emitted('cancel')).toHaveLength(1)
    } finally { window.removeEventListener('keydown', navigation) }
  })
  it('localizes the prompt in English', () => {
    language.value = 'en'
    try {
      const wrapper = popover()
      expect(wrapper.text()).toContain('sudo authentication')
      expect(wrapper.get('[role="status"]').text()).toContain('Submitting in 5 seconds.')
    } finally { language.value = 'zh-CN' }
  })
})
