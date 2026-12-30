import {computed, onMounted, reactive, ref, watch} from 'vue'
import {t, errorText} from '../i18n'
import {securityService} from '../services/security'
import {protectionRevision, securityStatus as security} from './securityState'
import {idleLocked} from './idleState'
import {useRecoveryCode} from './useRecoveryCode'

type Action = 'enable' | 'disable' | 'change' | 'regenerate' | 'quick-on' | 'quick-off'

/** Sensitive input stays local to the confirmation form. */
export function useSettingsSecurity() {
  const form = reactive({oldPassword: '', newPassword: '', newConfirm: ''})
  const action = ref<Action>()
  const recoveryCode = useRecoveryCode()
  const error = ref('')
  const message = ref('')
  const busy = ref(false)
  const loading = ref(true)
  const statusError = ref('')
  const creating = computed(() => action.value === 'enable' || action.value === 'change')
  const valid = computed(() => !busy.value && !loading.value && !!action.value &&
    (action.value === 'enable' || !!form.oldPassword) &&
    (!creating.value || (!!form.newPassword.trim() && form.newPassword === form.newConfirm)))
  const title = computed(() => {
    switch (action.value) {
      case 'enable': return t('开启主密码')
      case 'disable': return t('关闭主密码')
      case 'change': return t('更换主密码')
      case 'regenerate': return security.value?.recoveryEnabled ? t('重新生成恢复码') : t('生成恢复码')
      case 'quick-on': return t('开启快捷解锁')
      case 'quick-off': return t('关闭快捷解锁')
      default: return ''
    }
  })

  async function refresh() {
    loading.value = true
    statusError.value = ''
    try { security.value = await securityService.getStatus() }
    catch (cause) { statusError.value = errorText(cause) }
    finally { loading.value = false }
  }

  function clearForm() {
    form.oldPassword = form.newPassword = form.newConfirm = ''
    error.value = ''
    action.value = undefined
  }
  function begin(next: Action) {
    if (busy.value || loading.value || idleLocked.value) return
    clearForm()
    message.value = ''
    action.value = next
  }
  async function submit() {
    if (!valid.value || idleLocked.value) return
    busy.value = true
    error.value = message.value = ''
    try {
      let issued = ''
      switch (action.value) {
        case 'enable':
          issued = await securityService.enableWithRecovery(form.newPassword)
          message.value = t('主密码已开启')
          break
        case 'disable':
          await securityService.disableMasterPassword(form.oldPassword)
          message.value = t('主密码已关闭，原来的连接和凭据已保留。')
          break
        case 'change':
          await securityService.changeMasterPassword(form.oldPassword, form.newPassword)
          message.value = t('主密码已更新')
          break
        case 'regenerate':
          issued = await securityService.regenerateRecoveryCode(form.oldPassword)
          message.value = t('恢复码已生成')
          break
        case 'quick-on':
        case 'quick-off': {
          const enable = action.value === 'quick-on'
          await securityService.setQuickUnlock(form.oldPassword, enable)
          message.value = enable ? t('快捷解锁已开启') : t('快捷解锁已关闭')
          break
        }
      }
      clearForm()
      await refresh()
      if (!idleLocked.value) recoveryCode.value = issued
    } catch (cause) {
      form.oldPassword = ''
      error.value = errorText(cause)
    } finally {
      busy.value = false
    }
  }
  watch(idleLocked, locked => { if (locked) clearForm() })
  watch(protectionRevision, () => { if (!busy.value) clearForm() })
  onMounted(refresh)
  return {security, loading, statusError, refresh, form, error, message, busy, action, title, creating, valid, begin, clearForm, submit, recoveryCode}
}
