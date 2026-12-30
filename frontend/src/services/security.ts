import {
  ChangeMasterPassword,
  RevealSecret,
  DisableMasterPassword,
  EnableWithRecovery,
  SkipMasterSetup,
  RegenerateRecoveryCode,
  ResetWithRecoveryCode,
  SetQuickUnlock,
  QuickUnlock,
  SaveRecoveryCode,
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
      throw new Error(t('暂时无法打开已保存的数据。'))
    }
    // Only a positively identified, setup-complete desktop profile may skip the password.
    if (!status.masterPasswordEnabled && (isWebMode() || status.serverMode || status.setupRequired !== false)) {
      return {...status, setupRequired: true, unlocked: false, needsUnlock: true}
    }
    return status
  } catch (error) {
    return {unlocked: false, needsUnlock: true, masterPasswordEnabled: false, keyringAvailable: false,
      initializationError: errorText(error) || t('暂时无法打开已保存的数据。')}
  }
}

export const securityService = {
  getStatus: (): Promise<SecurityStatus> => GetSecurityStatus(),
  unlock: (password: string): Promise<void> => UnlockWithMasterPassword(password),
  enableWithRecovery: (password: string): Promise<string> => EnableWithRecovery(password),
  regenerateRecoveryCode: (password: string): Promise<string> => RegenerateRecoveryCode(password),
  resetWithRecoveryCode: (code: string, password: string): Promise<string> => ResetWithRecoveryCode(code, password),
  skipMasterSetup: (): Promise<void> => SkipMasterSetup(),
  disableMasterPassword: (password: string): Promise<void> => DisableMasterPassword(password),
  setQuickUnlock: (password: string, enabled: boolean): Promise<void> => SetQuickUnlock(password, enabled),
  quickUnlock: (): Promise<void> => QuickUnlock(),
  saveRecoveryCode: async (code: string): Promise<boolean> => {
    if (!isWebMode()) return SaveRecoveryCode(code)
    await saveBrowserResponse(new Response(code, {headers: {'Content-Type': 'text/plain'}}), 'ding-ssh-recovery.txt')
    return true
  },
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
