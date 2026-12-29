import {t} from '../i18n'
import { onMounted, reactive, ref } from 'vue'
import { securityService } from '../services/security'
import type { SecurityStatus } from '../types'

/** Owns master-password state; no SettingsPage lifecycle details leak into the section. */
export function useSettingsSecurity() {
  const security = ref<SecurityStatus | null>(null)
  const form = reactive({ oldPassword: '', newPassword: '', newConfirm: '' })
  const error = ref(''); const message = ref(''); const busy = ref(false)
  const loading = ref(true)
  const statusError = ref('')
  const refresh = async () => {
    if (loading.value && statusRequest) return statusRequest
    loading.value = true; statusError.value = ''
    statusRequest = (async () => {
      try { security.value = await securityService.getStatus() }
      catch (cause) { security.value = null; statusError.value = String(cause) }
      finally { loading.value = false; statusRequest = null }
    })()
    return statusRequest
  }
  let statusRequest: Promise<void> | null = null
  async function changeMaster() {
    if (busy.value || loading.value || !security.value?.masterPasswordEnabled) return
    error.value = ''
    message.value = ''
    if (!form.oldPassword || !form.newPassword.trim() || form.newPassword !== form.newConfirm) {
      error.value = t('请填写旧密码与一致的新密码')
      return
    }
    busy.value = true
    try {
      await securityService.changeMasterPassword(form.oldPassword, form.newPassword)
      form.oldPassword = form.newPassword = form.newConfirm = ''
      message.value = t('主密码已更新')
      await refresh()
    } catch (cause) {
      error.value = String(cause)
    } finally {
      busy.value = false
    }
  }
  onMounted(() => { void refresh() })
  return { security, loading, statusError, form, error, message, busy, refresh, changeMaster }
}
