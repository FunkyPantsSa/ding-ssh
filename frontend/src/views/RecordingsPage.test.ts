import {flushPromises, mount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {expect, it, vi} from 'vitest'
import {Entry, Library} from '../../bindings/ding-ssh/internal/recording/models'
import RecordingsPage from './RecordingsPage.vue'

const native = vi.hoisted(() => ({Library: vi.fn(), Import: vi.fn(), OpenPlayback: vi.fn()}))
vi.mock('../../bindings/ding-ssh/internal/apphost/recordingservice', () => native)
vi.mock('../components/recording/RecordingPlayer.vue', () => ({default: {template: '<div />'}}))

it('rescans for an imported recording after an older library request completes', async () => {
  const oldScan = Promise.withResolvers<Library>()
  native.Library.mockReturnValueOnce(oldScan.promise).mockResolvedValueOnce(new Library({
    entries: [new Entry({id: 'new-entry', format: 'dingrec', name: 'Imported recording'})],
  }))
  native.Import.mockResolvedValue(['new-entry'])
  const wrapper = mount(RecordingsPage, {global: {plugins: [createPinia()]}})
  try {
    await wrapper.findAll('button').find(button => button.text() === '导入录制')!.trigger('click')
    await flushPromises()
    expect(native.Library).toHaveBeenCalledTimes(1)

    oldScan.resolve(new Library())
    await flushPromises()
    expect(native.Library).toHaveBeenCalledTimes(2)
    expect(wrapper.get('.record-row').attributes('aria-pressed')).toBe('true')
    expect(wrapper.get('.record-row').text()).toContain('Imported recording')
  } finally {
    wrapper.unmount()
  }
})

it('starts encrypted playback with master verification and only asks for a legacy password on file errors', async () => {
  native.Library.mockResolvedValueOnce(new Library({
    entries: [new Entry({id: 'recording', format: 'dingrec', name: 'Recorded'})],
  }))
  native.OpenPlayback.mockRejectedValueOnce(new Error('主密码错误'))
    .mockRejectedValueOnce(new Error('文件解密失败，请检查文件是否完整，旧文件需提供原文件密码'))
    .mockResolvedValueOnce({token:'opened', metadata:{name:'Recorded'}})
  const wrapper = mount(RecordingsPage, {global: {plugins: [createPinia()]}})
  const field = (name: string) => document.querySelector<HTMLInputElement>(`[data-${name}]`)
  const enter = async (name: string, value: string) => {
    const input = field(name)!
    input.value = value
    input.dispatchEvent(new Event('input', {bubbles:true}))
    await flushPromises()
  }
  const submit = async () => {
    document.querySelector('[role=dialog] form')!.dispatchEvent(new Event('submit', {bubbles:true, cancelable:true}))
    await flushPromises()
  }
  try {
    await flushPromises()
    await wrapper.get('.record-row').trigger('click')
    expect(field('original-password')).toBeNull()
    await enter('master-check', 'wrong')
    await submit()
    expect(field('master-check')?.value).toBe('')
    expect(field('original-password')).toBeNull()
    await enter('master-check', 'master')
    await submit()
    expect(native.OpenPlayback).toHaveBeenLastCalledWith('recording', 'master', '')
    await enter('master-check', 'master')
    await enter('original-password', 'original')
    await submit()
    expect(native.OpenPlayback).toHaveBeenLastCalledWith('recording', 'master', 'original')
    expect(field('master-check')).toBeNull()
  } finally { wrapper.unmount() }
})
