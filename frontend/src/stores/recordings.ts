import {defineStore} from 'pinia'
import type {State} from '../../bindings/ding-ssh/internal/recording/models'
import {isWebMode} from '../services/web-runtime'
import {errorText, t} from '../i18n'
import {useToast} from '../composables/useToast'
import {useUIStore} from './ui'
import type {SessionTab} from '../types'

export const recordingStatus: Record<string, string> = {
  recording: '录制中', paused: '录制已暂停', locked: '录制等待解锁',
  error: '录制异常', transfer: '检测到 Zmodem，录制已暂停',
}

export const useRecordingsStore = defineStore('recordings', {
  state: () => ({states: {} as Record<string, State | undefined>, generation: 0, screenLocked: false}),
  actions: {
    get(tab?: SessionTab | null) {
      return tab?.sessionId ? this.states[tab.sessionId] : undefined
    },
    clear() {
      this.generation++
      this.states = {}
    },
    async refresh() {
      if (isWebMode()) return
      const generation = ++this.generation
      try {
        const {States} = await import('../../bindings/ding-ssh/internal/apphost/recordingservice')
        const states = await States()
        if (this.generation === generation) this.states = states ?? {}
      } catch {
        if (this.generation === generation) this.states = {}
      }
    },
    async pause(tabs: SessionTab[], pause: boolean) {
      const ids = tabs.filter(tab => this.get(tab)).map(tab => tab.sessionId)
      if (!ids.length) return
      if (!pause && tabs.some(tab => this.get(tab)?.status === 'locked')) {
        useUIStore().showSettings('recording')
        return
      }
      try {
        const {Pause} = await import('../../bindings/ding-ssh/internal/apphost/recordingservice')
        await Pause(ids, pause)
        await this.refresh()
      } catch (error) {
        useToast().error(errorText(error))
      }
    },
    open(tab: SessionTab) {
      const state = this.get(tab)
      if (!state?.id) return
      useUIStore().showRecordings(state.id)
    },
    label(tab?: SessionTab | null) {
      const state = this.get(tab)
      return state ? [t(recordingStatus[state.status] ?? '录制异常'), state.detail && t(state.detail)].filter(Boolean).join(' · ') : ''
    },
  },
})
