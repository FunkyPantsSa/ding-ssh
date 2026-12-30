import {securityStatus} from '../composables/securityState'
import {flushPromises, mount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {beforeEach, expect, it, vi} from 'vitest'
import {CleanupResult, Entry, Library, Preview} from '../../bindings/ding-ssh/internal/recording/models'
import RecordingsPage from './RecordingsPage.vue'

const native = vi.hoisted(() => ({
  Library: vi.fn(), Import: vi.fn(), OpenPlayback: vi.fn(), Preview: vi.fn(), Delete: vi.fn(),
}))
vi.mock('../../bindings/ding-ssh/internal/apphost/recordingservice', () => native)
vi.mock('../components/recording/RecordingPlayer.vue', () => ({default: {template: '<div />'}}))

beforeEach(() => { vi.clearAllMocks() })

function sampleLibrary() {
  return new Library({entries:[
    new Entry({id:'live', status:'active', number:1, name:'Live terminal', dates:['2026-12-30']}),
    new Entry({id:'done', status:'complete', number:2, name:'Past terminal', bytes:1024, dates:['2026-12-30']}),
    new Entry({id:'partial', status:'incomplete', number:3, name:'Partial terminal', bytes:2048, dates:['2026-12-30']}),
  ]})
}

it('excludes active captures from history, date counts and filters until they finish', async () => {
  const list = sampleLibrary()
  native.Library.mockResolvedValueOnce(list)
  const wrapper = mount(RecordingsPage, {global:{plugins:[createPinia()]}})
  try {
    await flushPromises()
    expect(wrapper.text()).not.toContain('Live terminal')
    expect(wrapper.find('option[value=active]').exists()).toBe(false)
    expect(wrapper.get('.list-day').text()).toBe('2026-12-30 · 2 条录制')
    expect(wrapper.text()).toContain('Partial terminal')
    const updated = sampleLibrary()
    updated.entries[0]!.status = 'complete'
    native.Library.mockResolvedValueOnce(updated)
    await wrapper.findAll('button').find(button => button.text() === '刷新')!.trigger('click')
    await flushPromises()
    expect(wrapper.get('.list-day').text()).toBe('2026-12-30 · 3 条录制')
    expect(wrapper.get('.record-row').text()).toContain('Live terminal')
  } finally { wrapper.unmount() }
})

it('previews only filtered history by default and requires a new preview before cleaning the full library', async () => {
  const list = sampleLibrary()
  native.Library.mockResolvedValue(list)
  const allPreview = Promise.withResolvers<Preview>()
  native.Preview.mockReset().mockResolvedValueOnce(new Preview({token:'filtered',entries:[list.entries[1]!]}))
    .mockReturnValueOnce(allPreview.promise)
    .mockResolvedValueOnce(new Preview({token:'with-partial',entries:list.entries.slice(1)}))
  native.Delete.mockReset().mockResolvedValue(new CleanupResult())
  const wrapper = mount(RecordingsPage, {global:{plugins:[createPinia()]}})
  const confirm = () => document.querySelector<HTMLButtonElement>('[role=dialog] .ui-button-danger')!
  try {
    await flushPromises()
    await wrapper.get('[aria-label=终端编号]').setValue('2')
    await wrapper.findAll('button').find(button => button.text() === '空间管理')!.trigger('click')
    await flushPromises()
    expect(native.Preview).toHaveBeenLastCalledWith(expect.objectContaining({ids:['done'],allowIncomplete:false}),0,0)
    expect(document.querySelector('[role=dialog]')?.textContent).toContain('当前筛选（1）')
    document.querySelector<HTMLInputElement>('input[value=all]')!.click()
    await flushPromises()
    expect(native.Preview).toHaveBeenLastCalledWith(expect.objectContaining({ids:['done','partial'],allowIncomplete:false}),0,0)
    expect(confirm().disabled).toBe(true)
    expect(native.Delete).not.toHaveBeenCalled()
    allPreview.resolve(new Preview({token:'full',entries:[list.entries[1]!],skipped:[{id:'partial',reason:'incomplete'}]}))
    await flushPromises()
    expect(document.querySelector('[role=dialog]')?.textContent).toContain('Partial terminal · 记录不完整')
    document.querySelector<HTMLInputElement>('[role=dialog] input[type=checkbox]')!.click()
    await flushPromises()
    expect(native.Preview).toHaveBeenLastCalledWith(expect.objectContaining({ids:['done','partial'],allowIncomplete:true}),0,0)
    expect(confirm().textContent).toBe('确认清理 2 条')
    confirm().click()
    await flushPromises()
    expect(native.Delete).toHaveBeenCalledExactlyOnceWith('with-partial')
  } finally { wrapper.unmount() }
})

it('keeps storage accessible for an empty filter without sending an unrestricted cleanup request', async () => {
  native.Library.mockResolvedValueOnce(sampleLibrary())
  native.Preview.mockReset().mockResolvedValue(new Preview())
  const wrapper = mount(RecordingsPage, {global:{plugins:[createPinia()]}})
  try {
    await flushPromises()
    await wrapper.get('[aria-label=终端编号]').setValue('999')
    await wrapper.findAll('button').find(button => button.text() === '空间管理')!.trigger('click')
    await flushPromises()
    expect(document.querySelector('[role=dialog]')?.textContent).toContain('当前筛选（0）')
    expect(native.Preview).not.toHaveBeenCalled()
    document.querySelector<HTMLInputElement>('input[value=all]')!.click()
    await flushPromises()
    expect(native.Preview).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ids:['done','partial']}),0,0)
    expect(document.querySelector<HTMLButtonElement>('[role=dialog] .ui-button-danger')?.disabled).toBe(true)
  } finally { wrapper.unmount() }
})

it('limits single cleanup to the selected recording and offers no scope switch', async () => {
  const list = sampleLibrary()
  list.entries[1]!.format = 'dingrec'
  native.Library.mockResolvedValueOnce(list)
  native.Preview.mockResolvedValueOnce(new Preview({token:'single',entries:[list.entries[1]!]}))
  const wrapper = mount(RecordingsPage, {global:{plugins:[createPinia()]}})
  try {
    await flushPromises()
    await wrapper.get('.record-row').trigger('click')
    document.querySelector<HTMLButtonElement>('.ui-dialog-close')!.click()
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === '清理此录制')!.trigger('click')
    await flushPromises()
    expect(native.Preview).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ids:['done']}),0,0)
    expect(document.querySelector('[role=dialog] input[type=radio]')).toBeNull()
    expect(document.querySelector('[role=dialog]')?.textContent).toContain('Past terminal')
  } finally { wrapper.unmount() }
})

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
    expect(document.querySelector('[role=dialog]')?.textContent).toContain('验证主密码以回放录制')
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

it('keeps encrypted history visible without allowing playback after the master password is disabled', async () => {
  securityStatus.value = {masterPasswordEnabled:false, keyringAvailable:true, unlocked:true, needsUnlock:false}
  const list = sampleLibrary()
  list.entries[1]!.format = 'dingrec'
  native.Library.mockResolvedValueOnce(list)
  const view = mount(RecordingsPage, {global:{plugins:[createPinia()]}})
  try {
    await flushPromises()
    await view.get('.record-row').trigger('click')
    expect(view.text()).toContain('请先开启主密码再回放')
    expect(native.OpenPlayback).not.toHaveBeenCalled()
    expect(document.querySelector('[data-master-check]')).toBeNull()
  } finally { view.unmount(); securityStatus.value = undefined }
})
