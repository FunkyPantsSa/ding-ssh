import {createApp} from 'vue'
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

export function requestSecret(login: SavedLogin, field: 'password' | 'keyContent', purpose: string) {
  return withMasterPassword(purpose, password => securityService.revealSecret(login, field, password))
}
