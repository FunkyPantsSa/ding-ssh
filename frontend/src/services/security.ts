import {
  ChangeMasterPassword,
  DisableMasterPassword,
  EnableMasterPassword,
  ExportConfig,
  GetSecurityStatus,
  ImportConfig,
  UnlockWithMasterPassword,
} from './backend'
import type {ImportConfigResult, SecurityStatus} from '../types'
import {errorText, t} from '../i18n'
import {isWebMode} from './web-runtime'
import {chooseBrowserFiles, requireOK, saveBrowserResponse} from './browser-files'

/** Startup must remain locked when the security boundary cannot be checked. */
export async function getStartupSecurityStatus(): Promise<SecurityStatus> {
  try {
    const status = await securityService.getStatus()
    if (typeof status?.unlocked !== 'boolean' || typeof status?.needsUnlock !== 'boolean') {
      throw new Error(t('保险库未初始化'))
    }
    return status
  } catch (error) {
    return {unlocked: false, needsUnlock: true, masterPasswordEnabled: false, keyringAvailable: false,
      initializationError: errorText(error) || t('保险库未初始化')}
  }
}

export const securityService = {
  getStatus: (): Promise<SecurityStatus> => GetSecurityStatus(),
  unlock: (password: string): Promise<void> => UnlockWithMasterPassword(password),
  enableMasterPassword: (password: string): Promise<void> => EnableMasterPassword(password),
  disableMasterPassword: (password: string): Promise<void> => DisableMasterPassword(password),
  changeMasterPassword: (oldPassword: string, newPassword: string): Promise<void> =>
    ChangeMasterPassword(oldPassword, newPassword),
  exportConfig: async (passphrase: string): Promise<string> => {
    if (!isWebMode()) return ExportConfig(passphrase)
    await saveBrowserResponse(await fetch('/api/files/config/export', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({passphrase})}), 'ding-ssh.dingpack')
    return 'ding-ssh.dingpack'
  },
  importConfig: async (passphrase: string, overwrite: boolean): Promise<ImportConfigResult> => {
    if (!isWebMode()) return ImportConfig(passphrase, overwrite)
    const [file] = await chooseBrowserFiles({accept: '.dingpack'})
    if (!file) return {servers: 0, credentials: 0, groups: 0}
    const form = new FormData()
    form.append('file', file)
    form.append('passphrase', passphrase)
    form.append('overwrite', String(overwrite))
    return (await requireOK(await fetch('/api/files/config/import', {method: 'POST', body: form}))).json()
  },
}
