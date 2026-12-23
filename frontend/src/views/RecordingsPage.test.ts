import {flushPromises, mount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {expect, it, vi} from 'vitest'
import {Entry, Library} from '../../bindings/ding-ssh/internal/recording/models'
import RecordingsPage from './RecordingsPage.vue'

const native = vi.hoisted(() => ({Library: vi.fn(), Import: vi.fn()}))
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
