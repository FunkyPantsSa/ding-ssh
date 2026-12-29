import {
  ChangeMasterPassword,
  RevealSecret,
  EnableMasterPassword,
  ExportConfig,
  GetSecurityStatus,
  ImportConfig,
  UnlockWithMasterPassword,
} from './backend'
import type {ImportConfigResult, SecurityStatus, SavedLogin} from '../types'
import {errorText, t} from '../i18n'
import {isWebMode} from './web-runtime'
import {chooseBrowserFiles, requireOK, saveBrowserResponse} from './browser-files'

/** Startup must remain locked when the security boundary cannot be checked. */
export async function getStartupSecurityStatus(): Promise<SecurityStatus> {
  try {
    const status = await securityService.getStatus()
    if (typeof status?.unlocked !== 'boolean' || typeof status?.needsUnlock !== 'boolean' ||
        typeof status?.masterPasswordEnabled !== 'boolean') {
      throw new Error(t('保险库未初始化'))
    }
    return status.masterPasswordEnabled ? status : {...status, unlocked: false, needsUnlock: true}
  } catch (error) {
    return {unlocked: false, needsUnlock: true, masterPasswordEnabled: false, keyringAvailable: false,
      initializationError: errorText(error) || t('保险库未初始化')}
  }
}

export const securityService = {
  getStatus: (): Promise<SecurityStatus> => GetSecurityStatus(),
  unlock: (password: string): Promise<void> => UnlockWithMasterPassword(password),
  enableMasterPassword: (password: string): Promise<void> => EnableMasterPassword(password),
  revealSecret: (login: SavedLogin, field: 'password' | 'keyContent', password: string): Promise<string> =>
    RevealSecret(login.source, login.id, field, password),
  changeMasterPassword: (oldPassword: string, newPassword: string): Promise<void> =>
    ChangeMasterPassword(oldPassword, newPassword),
  exportConfig: async (masterPassword: string): Promise<string> => {
    if (!isWebMode()) return ExportConfig(masterPassword)
    await saveBrowserResponse(await fetch('/api/files/config/export', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({masterPassword})}), 'ding-ssh.dingpack')
    return 'ding-ssh.dingpack'
  },
  importConfig: async (masterPassword: string, overwrite: boolean, originalPassword = ''): Promise<ImportConfigResult> => {
    if (!isWebMode()) return ImportConfig(masterPassword, overwrite, originalPassword)
    const [file] = await chooseBrowserFiles({accept: '.dingpack'})
    if (!file) return {servers: 0, credentials: 0, groups: 0}
    const form = new FormData()
    form.append('file', file)
    form.append('masterPassword', masterPassword)
    if (originalPassword) form.append('originalPassword', originalPassword)
    form.append('overwrite', String(overwrite))
    return (await requireOK(await fetch('/api/files/config/import', {method: 'POST', body: form}))).json()
  },
}
