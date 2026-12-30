package cryptox

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
)

const (
	keyringService = "ding-ssh"
	keyringUser    = "master-key"
	metaFileName   = "security.json"
)

var (
	errInvalidKeyringKey  = i18n.NewError("Keyring 中的主密钥无效")
	errDamaged            = i18n.NewError("安全元数据损坏")
	errKeyringUnavailable = i18n.NewError("无法使用系统钥匙串，请检查系统设置后再试。")
	errNoStorage          = i18n.NewError("系统无法安全保存密码或私钥，请先设置主密码。")
)

// Meta holds only public parameters and authenticated ciphertexts.
// With a password, WrappedKey, RecoveryKey and QuickKey each protect
// the same data key under a different, independently authorized key.
type Meta struct {
	RecordingKeys         string `json:"recordingKeys,omitempty"`
	IdleLockMinutes       int    `json:"idleLockMinutes,omitempty"`
	MasterPasswordEnabled bool   `json:"masterPasswordEnabled"`
	SetupSkipped          bool   `json:"setupSkipped,omitempty"`
	KeySource             string `json:"keySource,omitempty"`
	KeyringID             string `json:"keyringID,omitempty"`
	Generation            string `json:"generation,omitempty"`
	SaltB64               string `json:"saltB64,omitempty"`
	VerifierB64           string `json:"verifierB64,omitempty"`
	WrappedKey            string `json:"wrappedKey,omitempty"`
	RecoveryKey           string `json:"recoveryKey,omitempty"`
	RecoveryRotation      string `json:"recoveryRotation,omitempty"`
	QuickKey              string `json:"quickKey,omitempty"`
	MigratedAt            int64  `json:"migratedAt,omitempty"`
}

// Status contains no key material.
type Status struct {
	Unlocked              bool   `json:"unlocked"`
	MasterPasswordEnabled bool   `json:"masterPasswordEnabled"`
	KeyringAvailable      bool   `json:"keyringAvailable"`
	NeedsUnlock           bool   `json:"needsUnlock"`
	SetupRequired         bool   `json:"setupRequired"`
	CanSkipSetup          bool   `json:"canSkipSetup"`
	CanStoreSecrets       bool   `json:"canStoreSecrets"`
	RecoveryEnabled       bool   `json:"recoveryEnabled"`
	RecoveryGuideID       string `json:"recoveryGuideID,omitempty"`
	QuickUnlockEnabled    bool   `json:"quickUnlockEnabled"`
	Isolated              bool   `json:"isolated"`
}

// Vault 管理主密钥生命周期与字段加解密。
type Vault struct {
	operations sync.RWMutex // Complete storage operations versus key rotation.
	shortcut   sync.Mutex   // A native key slot can only be provisioned by one caller at a time.
	mu         sync.RWMutex
	key        []byte
	meta       Meta
	dir        string
	locked     bool // true 表示需要主密码解锁
	isolated   bool // Captured at open; isolated instances never access the real keychain.
	server     bool
	hasMeta    bool
}

func OpenVault(configDir string) (*Vault, error) {
	return openVault(configDir, false)
}

// OpenExistingVault is used when SQLite already contains encrypted values.
// A pre-metadata profile may still use its original keyring or legacy file
// key, but cannot be silently replaced with an empty or freshly generated key.
func OpenExistingVault(configDir string) (*Vault, error) {
	return openVault(configDir, true)
}

func openVault(configDir string, requireExisting bool) (*Vault, error) {
	if configDir == "" {
		configDir = appdir.ConfigDir()
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, err
	}
	v := &Vault{dir: configDir, server: appdir.IsServer(), isolated: appdir.IsDevOverride() || appdir.IsServer()}
	if err := v.checkPendingMigration(); err != nil {
		return nil, err
	}
	if err := v.loadMeta(); err != nil {
		return nil, err
	}
	if v.meta.MasterPasswordEnabled {
		v.locked = true
		return v, nil
	}
	if requireExisting {
		if v.meta.KeySource == sourceNone {
			return nil, errDamaged
		}
		v.hasMeta = true // forbid provisioning a replacement for legacy data
	}
	old := v.meta
	key, err := v.defaultKey()
	if err != nil {
		return nil, err
	}
	if v.meta.Generation != "" && v.meta.Generation != MigrationID(key) {
		clear(key)
		return nil, errDamaged
	}
	if old != v.meta {
		if err := v.saveMeta(); err != nil {
			clear(key)
			if v.meta.KeyringID != "" && old.KeyringID != v.meta.KeyringID {
				v.discardSource(v.meta)
			}
			return nil, err
		}
	}
	v.key = key
	return v, nil
}

func (v *Vault) metaPath() string {
	return filepath.Join(v.dir, metaFileName)
}

func (v *Vault) fileKeyPath() string {
	return filepath.Join(v.dir, ".master.key")
}

func (m Meta) validate() error {
	if m.Generation != "" {
		digest, err := hex.DecodeString(m.Generation)
		if err != nil || len(digest) != 32 || m.KeySource == sourceNone {
			return errDamaged
		}
	}
	if !m.MasterPasswordEnabled {
		if m.WrappedKey != "" || m.SaltB64 != "" || m.VerifierB64 != "" || m.QuickKey != "" ||
			m.RecoveryKey != "" || m.RecoveryRotation != "" {
			return errDamaged
		}
		switch m.KeySource {
		case sourceNone:
			if m.RecordingKeys != "" {
				return errDamaged
			}
		case "", sourceSystem, sourceFile:
		default:
			return errDamaged
		}
		if m.KeyringID != "" {
			id, err := hex.DecodeString(m.KeyringID)
			if m.KeySource != sourceSystem || err != nil || len(id) != 16 {
				return errDamaged
			}
		}
		return nil
	}
	salt, err := base64.StdEncoding.DecodeString(m.SaltB64)
	if err != nil || len(salt) != saltLen || !IsEncrypted(m.VerifierB64) ||
		m.KeySource != "" || m.KeyringID != "" || m.SetupSkipped ||
		(m.RecoveryKey == "") != (m.RecoveryRotation == "") ||
		(m.WrappedKey == "" && (m.QuickKey != "" || m.RecoveryKey != "")) {
		return errDamaged
	}
	return nil
}

func (v *Vault) loadMeta() error {
	data, err := os.ReadFile(v.metaPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &v.meta); err != nil {
		return errDamaged
	}
	v.hasMeta = true
	return v.meta.validate()
}

// persist publishes metadata only once the replacement is durable.
func (v *Vault) persist(next Meta) error {
	if err := writeJSON(v.metaPath(), next); err != nil {
		return err
	}
	v.meta = next
	v.hasMeta = true
	return nil
}

func (v *Vault) saveMeta() error {
	return v.persist(v.meta)
}

func (v *Vault) Status() Status {
	v.mu.RLock()
	defer v.mu.RUnlock()
	status := Status{
		Unlocked:              !v.locked && len(v.key) == argonKeyLen,
		MasterPasswordEnabled: v.meta.MasterPasswordEnabled,
		KeyringAvailable:      v.meta.KeySource == sourceSystem,
		NeedsUnlock:           v.locked,
		SetupRequired:         !v.meta.MasterPasswordEnabled && (!v.meta.SetupSkipped || !v.canSkipSetup()),
		CanSkipSetup:          v.canSkipSetup(),
		CanStoreSecrets:       v.canStoreSecrets(),
		RecoveryEnabled:       v.meta.RecoveryKey != "",
		QuickUnlockEnabled:    !v.server && v.meta.QuickKey != "",
		Isolated:              v.isolated && !v.server,
	}
	if status.Unlocked && status.MasterPasswordEnabled {
		digest := sha256.Sum256([]byte("ding-ssh/recovery-guide:" + v.meta.SaltB64 + ":" + v.meta.RecoveryKey))
		status.RecoveryGuideID = hex.EncodeToString(digest[:12])
	}
	return status
}

// EncryptField 的输入是明文，包括恰好以 enc1: 开头的密码。
func (v *Vault) EncryptField(plain string) (string, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if plain == "" {
		return "", nil
	}
	if !v.canStoreSecrets() {
		return "", errNoStorage
	}
	if v.key == nil || v.locked {
		logx.Warnf("[cryptox] 加密字段失败: 保险库未解锁")
		return "", ErrLocked
	}
	logx.Debugf("[cryptox] 加密敏感字段: plaintextLen=%d", len(plain))
	return Encrypt(v.key, plain)
}

// DecryptField 解密敏感字段；明文原样返回（兼容迁移前数据）。
func (v *Vault) DecryptField(value string) (string, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if value == "" {
		return "", nil
	}
	if !IsEncrypted(value) {
		logx.Debugf("[cryptox] 字段为明文（迁移前数据），解密跳过: valueLen=%d", len(value))
		return value, nil
	}
	if v.key == nil || v.locked {
		logx.Warnf("[cryptox] 解密字段失败: 保险库未解锁")
		return "", ErrLocked
	}
	out, err := Decrypt(v.key, value)
	if err != nil {
		logx.Warnf("[cryptox] 解密敏感字段失败: valueLen=%d err=%v", len(value), err)
		return "", err
	}
	logx.Debugf("[cryptox] 解密敏感字段完成: plaintextLen=%d", len(out))
	return out, nil
}

// MustDecrypt 解密失败时返回空串（列表展示用）。
func (v *Vault) MustDecrypt(value string) string {
	out, err := v.DecryptField(value)
	if err != nil {
		// 展示路径静默降级为空串，属于数据不可读的降级，需要留下可排查的 WARN。
		logx.Warnf("[cryptox] 展示用解密失败，回落空串: valueLen=%d err=%v", len(value), err)
		return ""
	}
	return out
}

// Key 返回当前主密钥副本（仅供字段重加密迁移）。
func (v *Vault) Key() ([]byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.key == nil || v.locked {
		logx.Warnf("[cryptox] 读取主密钥失败: 保险库未解锁")
		return nil, ErrLocked
	}
	logx.Debugf("[cryptox] 已导出主密钥副本: keyLen=%d", len(v.key))
	return append([]byte(nil), v.key...), nil
}

// MarkMigrated 记录完成明文迁移时间。
func (v *Vault) MarkMigrated() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	next := v.meta
	next.MigratedAt = time.Now().UnixMilli()
	if err := v.persist(next); err != nil {
		logx.Errorf("[cryptox] 记录迁移完成时间失败: err=%v", err)
		return err
	}
	logx.Infof("[cryptox] 已记录明文迁移完成时间: migratedAt=%d", v.meta.MigratedAt)
	return nil
}

// NeedsMigration 是否尚未完成明文→密文迁移。
func (v *Vault) NeedsMigration() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	need := v.meta.MigratedAt == 0
	logx.Debugf("[cryptox] 查询明文迁移状态: needsMigration=%v", need)
	return need
}

// IdleLockMinutes is a local desktop preference, tied to the master password.
func (v *Vault) IdleLockMinutes() int {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if !v.meta.MasterPasswordEnabled {
		return 0
	}
	return v.meta.IdleLockMinutes
}

func (v *Vault) SetIdleLockMinutes(minutes int) error {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.meta.MasterPasswordEnabled || v.locked {
		return ErrLocked
	}
	if minutes < 0 || minutes > 1440 {
		return errors.New(i18n.T("锁屏时间无效"))
	}
	previous := v.meta.IdleLockMinutes
	v.meta.IdleLockMinutes = minutes
	if err := v.saveMeta(); err != nil {
		v.meta.IdleLockMinutes = previous
		return err
	}
	return nil
}
