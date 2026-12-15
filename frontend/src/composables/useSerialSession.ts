import {ref} from 'vue'
import {t} from '../i18n'
import {SerialFailure, serialErrorText, serialMessage, serialService} from '../services/serial'
import {useSerialProfilesStore} from '../stores/serialProfiles'
import {useSessionsStore} from '../stores/sessions'
import type {SerialSessionTab} from '../types'
import {serialBase64} from '../utils/serial'

const chunkSize = 4 * 1024
const inputLimit = 64 * 1024

interface Attempt {
  id: string
  queue: Uint8Array[]
  pending: number
  writing: boolean
  writeError: string
}

export function useSerialSession(tab: SerialSessionTab, writeToScreen: (bytes: Uint8Array) => Promise<void>) {
  const sessions = useSessionsStore()
  const profiles = useSerialProfilesStore()
  const inputNotice = ref('')
  const hasOutput = ref(false)
  let current: Attempt | undefined
  let disposed = false
  let generation = 0

  function abandon() {
    const attempt = current
    current = undefined
    if (!attempt) return Promise.resolve()
    attempt.queue.length = 0
    return serialService.disconnect(attempt.id).then(() => {})
  }

  async function consume(attempt: Attempt) {
    let offset = 0
    while (current === attempt) {
      const batch = await serialService.read(attempt.id, offset)
      if (current !== attempt) return
      if (batch.sessionId !== attempt.id || batch.offset !== offset) throw new Error('Invalid serial batch')
      if (batch.dataBase64) {
        const data = Uint8Array.from(atob(batch.dataBase64), character => character.charCodeAt(0))
        if (batch.nextOffset !== offset + data.length) throw new Error('Invalid serial offset')
        await writeToScreen(data)
        if (current !== attempt) return
        hasOutput.value = true
      } else if (batch.nextOffset !== offset) throw new Error('Invalid serial offset')
      offset = batch.nextOffset
      if (batch.status !== 'connected') {
        attempt.queue.length = 0
        current = undefined
        sessions.setStatus(tab.clientId, batch.status === 'closed' && !attempt.writeError ? 'closed' : 'disconnected',
          attempt.writeError || (batch.errorCode ? serialMessage(batch.errorCode) : ''))
        return
      }
    }
  }

  async function connect(profileId: string | null | undefined = tab.profileId) {
    const revision = ++generation
    const target = {...tab.options, deviceHint: {...tab.options.deviceHint}}
    sessions.setStatus(tab.clientId, 'connecting', '')
    inputNotice.value = ''
    hasOutput.value = false
    let attempt: Attempt | undefined
    try {
      await abandon()
      if (disposed || revision !== generation) return
      attempt = {id: `serial-${crypto.randomUUID()}`, queue: [], pending: 0, writing: false, writeError: ''}
      current = attempt
      sessions.bindSession(tab.clientId, attempt.id)
      const opened = await serialService.connect({sessionId: attempt.id, profileId: profileId ?? undefined, options: target})
      if (current !== attempt) {
        void serialService.disconnect(attempt.id).catch(() => {})
        return
      }
      tab.options = opened.options
      sessions.setStatus(tab.clientId, 'connected', '')
      if (opened.warning) inputNotice.value = serialMessage(opened.warning)
      if (profileId) void profiles.load()
      await consume(attempt)
    } catch (error) {
      if (disposed || revision !== generation || (attempt && current !== attempt)) return
      if (error instanceof SerialFailure && error.detail.ownerSessionId && sessions.openSessionById(error.detail.ownerSessionId)) {
        if (revision === 1) sessions.closeTab(tab.clientId, true)
      }
      const wasConnected = tab.status === 'connected'
      sessions.setStatus(tab.clientId, wasConnected ? 'disconnected' : 'error', attempt?.writeError || serialErrorText(error))
      void abandon().catch(() => {})
    }
  }

  async function drain(attempt: Attempt) {
    if (attempt.writing) return
    attempt.writing = true
    try {
      while (current === attempt && attempt.queue.length) {
        const bytes = attempt.queue.shift()!
        await serialService.write(attempt.id, serialBase64(bytes))
        attempt.pending -= bytes.length
      }
    } catch (error) {
      if (current !== attempt) return
      attempt.queue.length = 0
      attempt.pending = 0
      attempt.writeError = error instanceof SerialFailure ? error.message : serialMessage('write_failed')
      inputNotice.value = attempt.writeError
      // Native I/O failures already stop the port. Close explicitly if the call
      // was interrupted and the actual write outcome is unknown.
      if (!(error instanceof SerialFailure) || !['write_failed', 'write_timeout'].includes(error.detail.code)) {
        void serialService.disconnect(attempt.id).catch(() => {})
      }
    } finally {
      attempt.writing = false
    }
  }

  function send(bytes: Uint8Array) {
    const attempt = current
    if (!bytes.length || !attempt || attempt.writeError || tab.status !== 'connected') return
    if (attempt.pending + bytes.length > inputLimit) {
      inputNotice.value = t('输入队列最多 64 KiB，请分段粘贴')
      return
    }
    attempt.pending += bytes.length
    for (let offset = 0; offset < bytes.length; offset += chunkSize) {
      attempt.queue.push(bytes.subarray(offset, offset + chunkSize))
    }
    void drain(attempt)
  }

  function dispose() {
    disposed = true
    generation++
    void abandon().catch(() => {})
  }

  return {connect, send, dispose, inputNotice, hasOutput}
}
