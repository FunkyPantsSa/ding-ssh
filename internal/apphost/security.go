package apphost

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"regexp"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/cryptox"
	"ding-ssh/internal/deviceauth"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"
	"ding-ssh/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Older SQLite databases have no generation marker. An encrypted field
// means we must locate its existing key before provisioning a new profile.
func openProfileVault(db *sql.DB, dir string) (*cryptox.Vault, error) {
	found, err := store.HasEncryptedSecrets(db)
	if err != nil {
		return nil, err
	}
	if found {
		return cryptox.OpenExistingVault(dir)
	}
	return cryptox.OpenVault(dir)
}

// Native verification can reveal a field without a master password or unlock
// the workspace. It is never an authority for changing the password or codes.
type deviceAuthenticator struct {
	Available      func() bool
	QuickAvailable func() bool
	Verify         func(string) error
	Store          func([]byte) error
	Load           func(string) ([]byte, error)
	Delete         func() error
}

var errVerificationUnavailable = i18n.NewError("这台设备无法验证身份，请先设置主密码再查看密码或私钥")

func (a *App) serverMode() bool { return a.web != nil || appdir.IsServer() }

func (a *App) deviceAuth() *deviceAuthenticator {
	if a.serverMode() {
		return nil
	}
	if a.auth.Available != nil {
		return &a.auth
	}
	if appdir.IsDevOverride() {
		return nil
	}
	return &deviceAuthenticator{deviceauth.Available, deviceauth.QuickAvailable, deviceauth.Verify,
		deviceauth.Store, deviceauth.Load, deviceauth.Delete}
}

func (a *App) requiresSetup(st cryptox.Status) bool {
	return !st.MasterPasswordEnabled && (st.SetupRequired || a.serverMode() || a.legacySecrets && !st.CanStoreSecrets)
}

func (a *App) GetSecurityStatus() models.SecurityStatus {
	out := models.SecurityStatus{ServerMode: a.serverMode(), SerialEnabled: a.serial != nil, NeedsUnlock: true}
	if a.vaultErr != nil || a.vault == nil {
		out.InitializationError = i18n.T("暂时无法打开已保存的数据。")
		return out
	}
	st := a.vault.Status()
	out.SetupRequired = a.requiresSetup(st)
	out.CanSkipSetup = st.CanSkipSetup && !out.ServerMode && !(a.legacySecrets && !st.CanStoreSecrets)
	out.NeedsUnlock = out.SetupRequired || st.NeedsUnlock || !st.Unlocked || a.idleLocked()
	out.Unlocked = !out.NeedsUnlock
	out.MasterPasswordEnabled = st.MasterPasswordEnabled
	out.KeyringAvailable = st.KeyringAvailable
	out.CanStoreSecrets = st.CanStoreSecrets
	out.RecoveryEnabled = st.RecoveryEnabled
	if out.Unlocked {
		out.RecoveryGuideID = st.RecoveryGuideID
	}
	out.DevProfile = st.Isolated && !out.ServerMode
	out.QuickUnlockEnabled = st.QuickUnlockEnabled && !out.ServerMode
	if auth := a.deviceAuth(); auth != nil {
		out.DeviceAuthAvailable = auth.Available()
		out.QuickUnlockAvailable = auth.QuickAvailable()
	}
	return out
}

func (a *App) SkipMasterSetup() error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	st := a.GetSecurityStatus()
	if !st.SetupRequired || !st.CanSkipSetup || a.idleLocked() {
		return cryptox.ErrLocked
	}
	if err := a.vault.SkipMasterSetup(); err != nil {
		return err
	}
	a.emit("security:changed")
	return nil
}

func (a *App) UnlockWithMasterPassword(password string) error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if a.vault == nil || a.vaultErr != nil {
		return cryptox.ErrLocked
	}
	if err := a.checkPassword(func() error { return a.vault.Unlock(password) }); err != nil {
		return err
	}
	a.afterUnlock(password)
	return nil
}

func (a *App) afterUnlock(password string) {
	a.resumeEncryptedRecording(password)
	a.resumeIdleLock()
	if a.db != nil && a.vault.NeedsMigration() {
		if _, err := store.MigratePlaintextSecrets(a.db, a.vault); err == nil {
			_ = a.vault.MarkMigrated()
		} else {
			logx.Warnf("[apphost] 解锁后加密迁移失败: %v", err)
		}
	}
	a.emit("security:changed")
}

// Kept for older clients, which cannot display a recovery code. They will be
// invited to generate one after the next successful login.
func (a *App) EnableMasterPassword(password string) error {
	_, err := a.enableMaster(password, false)
	return err
}

func (a *App) EnableWithRecovery(password string) (string, error) {
	return a.enableMaster(password, true)
}

func (a *App) enableMaster(password string, recovery bool) (string, error) {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if a.vault == nil || a.vaultErr != nil || a.db == nil || a.idleLocked() {
		return "", cryptox.ErrLocked
	}
	var code string
	var err error
	if recovery {
		code, err = a.vault.EnableWithRecovery(password, a.migrateVaultKey)
	} else {
		var old, next []byte
		old, next, err = a.vault.EnableMasterPasswordWithMigration(password, a.migrateVaultKey)
		clear(old)
		clear(next)
	}
	if err != nil {
		return "", err
	}
	a.attachCipher()
	a.invalidateRecordingAccess()
	a.afterUnlock(password)
	return code, nil
}

func (a *App) RegenerateRecoveryCode(password string) (string, error) {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if err := a.ensureUnlocked(); err != nil {
		return "", err
	}
	var code string
	err := a.checkPassword(func() error {
		var err error
		code, err = a.vault.RegenerateRecoveryCode(password)
		return err
	})
	if err != nil {
		return "", err
	}
	a.emit("security:changed")
	return code, nil
}

func (a *App) ResetWithRecoveryCode(code, password string) (string, error) {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if a.vault == nil || a.vaultErr != nil || a.db == nil || !a.vault.Status().RecoveryEnabled {
		return "", i18n.NewError("没有可用的恢复码，请使用主密码解锁")
	}
	hadShortcut := a.vault.Status().QuickUnlockEnabled
	var next string
	err := a.checkPassword(func() error {
		var err error
		next, err = a.vault.ResetWithRecoveryCode(code, password, a.migrateVaultKey)
		return err
	})
	if err != nil {
		return "", err
	}
	a.removeShortcut(hadShortcut)
	a.invalidateRecordingAccess()
	a.afterUnlock(password)
	return next, nil
}

func (a *App) DisableMasterPassword(password string) error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if a.serverMode() {
		return i18n.NewError("Server 版必须使用主密码")
	}
	if a.db == nil || a.ensureUnlocked() != nil {
		return cryptox.ErrLocked
	}
	hadShortcut := a.vault.Status().QuickUnlockEnabled
	commit := func(recordingSettings []byte) error {
		return a.checkPassword(func() error {
			old, next, err := a.vault.DisableMasterPasswordWithMigration(password, func(oldKey, newKey []byte) error {
				return store.ReencryptVault(a.db, oldKey, newKey, recordingSettings)
			})
			clear(old)
			clear(next)
			return err
		})
	}
	var err error
	if a.recordings != nil {
		err = a.recordings.DisableMaster(commit)
	} else {
		err = commit(nil)
	}
	if err != nil {
		return err
	}
	a.removeShortcut(hadShortcut)
	a.resumeIdleLock()
	a.emit("security:changed")
	return nil
}

func (a *App) ChangeMasterPassword(oldPassword, newPassword string) error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if err := a.ensureUnlocked(); err != nil {
		return err
	}
	hadShortcut := a.vault.Status().QuickUnlockEnabled
	err := a.checkPassword(func() error {
		old, next, err := a.vault.ChangeMasterPasswordWithMigration(oldPassword, newPassword, a.migrateVaultKey)
		clear(old)
		clear(next)
		return err
	})
	if err != nil {
		return err
	}
	a.removeShortcut(hadShortcut)
	a.invalidateRecordingAccess()
	a.afterUnlock(newPassword)
	return nil
}

func (a *App) migrateVaultKey(oldKey, newKey []byte) error {
	if a.db == nil {
		return cryptox.ErrLocked
	}
	if err := store.ReencryptAllSecrets(a.db, oldKey, newKey); err != nil {
		return fmt.Errorf(i18n.T("重加密敏感字段失败: %w"), err)
	}
	return nil
}

func (a *App) invalidateRecordingAccess() {
	if a.recordings != nil {
		a.recordings.InvalidateAccess()
	}
}

func (a *App) removeShortcut(enabled bool) {
	// The wrapped key has already been revoked. Removing a leftover system
	// entry is best-effort, even if the device can no longer authenticate.
	if auth := a.deviceAuth(); enabled && auth != nil {
		if err := auth.Delete(); err != nil {
			logx.Warnf("[apphost] 无法清理已失效的快捷解锁密钥")
		}
	}
}

func (a *App) SetQuickUnlock(password string, enabled bool) error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	auth := a.deviceAuth()
	if auth == nil || a.ensureUnlocked() != nil || !a.vault.Status().MasterPasswordEnabled {
		return cryptox.ErrLocked
	}
	if enabled && !auth.QuickAvailable() {
		return i18n.NewError("当前设备无法使用快捷解锁")
	}
	if err := a.checkPassword(func() error {
		return a.vault.SetQuickUnlock(password, enabled, auth.Store)
	}); err != nil {
		return err
	}
	a.removeShortcut(!enabled)
	a.emit("security:changed")
	return nil
}

func (a *App) QuickUnlock() error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	auth := a.deviceAuth()
	if auth == nil || a.vaultErr != nil || a.vault == nil || !a.vault.Status().QuickUnlockEnabled || !auth.QuickAvailable() {
		return cryptox.ErrLocked
	}
	secret, err := auth.Load(i18n.T("请验证身份，解锁 DING-SSH"))
	defer clear(secret)
	if err != nil {
		return err
	}
	if err := a.vault.QuickUnlock(secret); err != nil {
		return err
	}
	a.afterUnlock("")
	return nil
}

var recoveryFileFormat = regexp.MustCompile("^[A-Z2-7]{4}(-[A-Z2-7]{4}){7}$")

// SaveRecoveryCode only accepts the current, canonical code. Never overwrite
// an existing file, even a symlink, or write the code to application logs.
func (a *App) SaveRecoveryCode(code string) (bool, error) {
	if a.serverMode() || a.desktop == nil || !recoveryFileFormat.MatchString(code) || a.ensureUnlocked() != nil {
		return false, cryptox.ErrLocked
	}
	path, err := a.saveFile(application.SaveFileDialogOptions{
		Title:    i18n.T("保存恢复码"),
		Filename: "DING-SSH-recovery.txt",
		Filters:  []application.FileFilter{{DisplayName: "TXT", Pattern: "*.txt"}},
	})
	if err != nil || path == "" {
		return false, err
	}
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if a.ensureUnlocked() != nil || a.vault.VerifyRecoveryCode(code) != nil {
		return false, i18n.NewError("恢复码已失效，请重新生成")
	}
	err = writeRecoveryFile(path, code)
	return err == nil, err
}

func writeRecoveryFile(path, code string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return i18n.NewError("文件已存在，请换一个文件名")
	}
	if err != nil {
		return err
	}
	_, err = file.WriteString(code + "\n")
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		_ = os.Remove(path)
	}
	return err
}
