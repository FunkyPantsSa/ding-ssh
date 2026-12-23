import {mount} from '@vue/test-utils'
import {createPinia} from 'pinia'
import {expect, it, vi} from 'vitest'
import {State} from '../../../bindings/ding-ssh/internal/recording/models'
import {useRecordingsStore} from '../../stores/recordings'
import type {SessionTab} from '../../types'
import RecordingActions from './RecordingActions.vue'

it('changes only the sessions that can take the selected group action', async () => {
  const pinia = createPinia()
  const recordings = useRecordingsStore(pinia)
  const pause = vi.spyOn(recordings, 'pause').mockResolvedValue(undefined)
  const tabs = ['active', 'paused', 'transfer', 'locked'].map(sessionId => ({sessionId} as SessionTab))
  recordings.states = {
    active: new State({status: 'recording'}),
    paused: new State({status: 'paused'}),
    transfer: new State({status: 'transfer'}),
    locked: new State({status: 'locked'}),
  }
  const wrapper = mount(RecordingActions, {props: {tabs}, global: {plugins: [pinia]}})
  try {
    expect(wrapper.get('button').text()).toBe('暂停录制（1 个终端）')
    await wrapper.get('button').trigger('click')
    expect(pause).toHaveBeenLastCalledWith([tabs[0]], true)

    recordings.states.active = new State({status: 'paused'})
    await wrapper.vm.$nextTick()
    expect(wrapper.get('button').text()).toBe('继续录制（2 个终端）')
    await wrapper.get('button').trigger('click')
    expect(pause).toHaveBeenLastCalledWith([tabs[0], tabs[1]], false)
  } finally {
    wrapper.unmount()
  }
})
