import {onBeforeUnmount, ref, watch} from 'vue'
import {copyText} from '../utils/clipboard'
import {useCredentialsStore} from '../stores/credentials'
import {t} from '../i18n'
import {requestSecret} from '../services/masterPrompt'
import {idleLocked} from './idleState'
import {protectionRevision} from './securityState'
import type {Credential} from '../types'

/** Keep verified values short-lived and out of the credential store. */
export function useSettingsCredentials() {
  const credentials = useCredentialsStore()
  const showDialog = ref(false)
  const confirmId = ref('')
  const editing = ref<Credential | null>(null)
  const revealId = ref('')
  const revealPassword = ref('')
  const revealKey = ref<Credential | null>(null)
  const copiedId = ref('')
  let revision = 0
  let copiedTimer: number | undefined
  let hideTimer: number | undefined

  function hide() {
    revision++
    window.clearTimeout(hideTimer)
    revealKey.value = null
    revealId.value = ''
    revealPassword.value = ''
  }

  const openNew = () => { hide(); editing.value = null; showDialog.value = true }
  const openEdit = (credential: Credential) => { hide(); editing.value = credential; showDialog.value = true }
  async function toggleReveal(credential: Credential) {
    const closing = revealId.value === credential.id
    hide()
    if (closing || !credential.savedLogin) return
    const current = revision
    const key = credential.authType === 'privateKey'
    const text = await requestSecret(credential.savedLogin, key ? 'keyContent' : 'password',
      key ? t('查看私钥') : t('查看密码'))
    if (!text || revision !== current) return
    if (key) revealKey.value = {...credential, keyContent: text}
    else {
      revealId.value = credential.id
      revealPassword.value = text
    }
    hideTimer = window.setTimeout(hide, 30000)
  }

  async function copy(credential: Credential) {
    if (!credential.savedLogin) return
    const key = credential.authType === 'privateKey'
    hide()
    const current = revision
    const text = await requestSecret(credential.savedLogin, key ? 'keyContent' : 'password',
      key ? t('复制私钥') : t('复制密码'))
    if (!text || revision !== current) return
    try {
      await copyText(text)
      copiedId.value = credential.id
      window.clearTimeout(copiedTimer)
      copiedTimer = window.setTimeout(() => { copiedId.value = '' }, 1600)
    } catch { /* clipboard unavailable */ }
  }

  async function remove(id: string) {
    hide()
    confirmId.value = ''
    await credentials.remove(id)
  }
  watch([idleLocked, protectionRevision], hide)
  onBeforeUnmount(() => { hide(); window.clearTimeout(copiedTimer) })
  return {credentials, showDialog, confirmId, editing, revealId, revealPassword, revealKey, copiedId, openNew, openEdit, toggleReveal, copy, remove, hide}
}
