import {ref, watch} from 'vue'
import {t} from '../i18n'
import {idleLocked} from './idleState'
import {securityStatus} from './securityState'
import {useToast} from './useToast'

/** Never re-display a code after a lock or a different window has rotated it. */
export function useRecoveryCode(onDismiss?: () => void) {
  const code = ref('')
  const revision = () => securityStatus.value?.recoveryGuideId
  const dismiss = () => {
    code.value = ''
    useToast().show(t('已隐藏恢复码。如果还没保存，请到「设置 → 安全」重新生成。'))
    onDismiss?.()
  }
  watch(idleLocked, locked => {
    if (locked && code.value) dismiss()
  }, {flush: 'sync'})
  watch(revision, () => {
    if (code.value) dismiss()
  }, {flush: 'sync'})
  return code
}

// A profile ID is opaque and changes when recovery is configured. No secret
// or account name is written to browser storage.
function guideFlag(profile?: string) {
  return ['ding-ssh:recovery-guide:v1', profile || 'session'].join(':')
}
export function guideDismissed(profile?: string) {
  try { return (profile ? localStorage : sessionStorage).getItem(guideFlag(profile)) === 'seen' }
  catch { return false }
}
export function dismissGuide(profile?: string) {
  try { (profile ? localStorage : sessionStorage).setItem(guideFlag(profile), 'seen') }
  catch { /* The guide remains optional when browser storage is unavailable. */ }
}
