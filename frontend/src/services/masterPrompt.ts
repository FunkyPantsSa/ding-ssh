import {createApp} from 'vue'
import {securityStatus, withoutMaster} from '../composables/securityState'
import {useToast} from '../composables/useToast'
import {errorText, t} from '../i18n'
import MasterPasswordPrompt from '../components/MasterPasswordPrompt.vue'
import {securityService} from './security'
import type {SavedLogin} from '../types'

// The master password goes directly to this operation. No session-wide grant
// or plaintext is stored in the application state.
export function withMasterPassword<T>(purpose: string, action: (password: string, originalPassword: string) => Promise<T>): Promise<T | null> {
  return new Promise(resolve => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    let settled = false
    function finish(value: T | null) {
      if (settled) return
      settled = true
      app.unmount()
      container.remove()
      resolve(value)
    }
    const app = createApp(MasterPasswordPrompt, {
      purpose,
      run: async (password: string, originalPassword: string) => finish(await action(password, originalPassword)),
      onCancel: () => finish(null),
    })
    app.mount(container)
  })
}

export async function requestSecret(login: SavedLogin, field: 'password' | 'keyContent', purpose: string) {
  if (!withoutMaster.value) {
    return withMasterPassword(purpose, password => securityService.revealSecret(login, field, password))
  }
  if (!securityStatus.value?.deviceAuthAvailable) {
    useToast().error(t('本机验证不可用'), t('请先在「设置 → 安全」开启主密码，再查看或复制密码和私钥。'))
    return null
  }
  try {
    // The native method performs a fresh OS check for this one field.
    return await securityService.revealSecret(login, field, '')
  } catch (cause) {
    useToast().error(t('本机验证失败'), errorText(cause))
    return null
  }
}
