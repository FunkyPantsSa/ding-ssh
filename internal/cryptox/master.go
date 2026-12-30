package cryptox

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"

	"ding-ssh/internal/i18n"
)

// Separate authenticated purposes prevent a shortcut or recovery envelope
// from being mistaken for a master-password envelope.
const (
	purposeMaster   = "ding-ssh/v2/master"
	purposeQuick    = "ding-ssh/v2/quick"
	purposeRecovery = "ding-ssh/v2/recovery"
	purposeRotation = "ding-ssh/v2/rotate-recovery"
)

func wrappingCipher(key []byte) (cipher.AEAD, error) {
	if len(key) != argonKeyLen {
		return nil, ErrBadPassword
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func wrap(key, secret []byte, purpose string) (string, error) {
	aead, err := wrappingCipher(key)
	if err != nil {
		return "", err
	}
	encrypted := aead.Seal(nil, nil, secret, []byte(purpose))
	return base64.StdEncoding.EncodeToString(encrypted), nil
}

func unwrap(key []byte, value, purpose string) ([]byte, error) {
	aead, err := wrappingCipher(key)
	if err != nil {
		return nil, err
	}
	encrypted, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(encrypted) != aead.Overhead()+argonKeyLen {
		return nil, errDamaged
	}
	secret, err := aead.Open(nil, nil, encrypted, []byte(purpose))
	if err != nil {
		return nil, ErrBadPassword
	}
	return secret, nil
}

// Leave the recording salt stable when an existing v1.2.5 user enrolls
// recovery or quick unlock. A distinct KDF salt prevents the original field
// key from doubling as the new master-password wrapping key.
func masterWrappingKey(password string, salt []byte) []byte {
	digest := sha256.Sum256(append([]byte("ding-ssh/master-kek/v2:"), salt...))
	return DeriveKey(password, digest[:saltLen])
}

func (m Meta) matchesDataKey(key []byte) bool {
	plain, err := Decrypt(key, m.VerifierB64)
	return err == nil && plain == "ding-ssh-ok" && (m.Generation == "" || m.Generation == MigrationID(key))
}

func (m Meta) passwordKeys(password string) (data, wrapping []byte, err error) {
	if !m.MasterPasswordEnabled {
		return nil, nil, ErrLocked
	}
	if password == "" {
		return nil, nil, ErrBadPassword
	}
	if err := m.validate(); err != nil {
		return nil, nil, err
	}
	salt, _ := base64.StdEncoding.DecodeString(m.SaltB64)
	if m.WrappedKey == "" {
		data = DeriveKey(password, salt) // v1.2.5 and earlier
	} else {
		wrapping = masterWrappingKey(password, salt)
		data, err = unwrap(wrapping, m.WrappedKey, purposeMaster)
		if err != nil {
			clear(wrapping)
			return nil, nil, err
		}
	}
	if !m.matchesDataKey(data) {
		clear(data)
		clear(wrapping)
		return nil, nil, ErrBadPassword
	}
	return data, wrapping, nil
}

// Verify never changes the active key or lock state, even after quick unlock.
func (v *Vault) Verify(password string) error {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.locked || len(v.key) == 0 {
		return ErrLocked
	}
	data, wrapping, err := v.meta.passwordKeys(password)
	defer clear(data)
	defer clear(wrapping)
	if err != nil {
		return err
	}
	if !EqualKey(data, v.key) {
		return errDamaged
	}
	return nil
}

func (v *Vault) Unlock(password string) error {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.checkPendingMigration(); err != nil {
		return err
	}
	data, wrapping, err := v.meta.passwordKeys(password)
	defer clear(wrapping)
	if err != nil {
		return err
	}
	clear(v.key)
	v.key = data
	v.locked = false
	return nil
}

// beforeEnrollment authenticates the current password even when the workspace
// was opened with a biometric. It upgrades legacy metadata without rewriting
// the database or changing the recording salt.
func (v *Vault) beforeEnrollment(password string) (Meta, []byte, error) {
	if v.locked || len(v.key) == 0 {
		return Meta{}, nil, ErrLocked
	}
	next := v.meta
	data, wrapping, err := next.passwordKeys(password)
	defer clear(data)
	if err != nil {
		return Meta{}, nil, err
	}
	if !EqualKey(data, v.key) {
		clear(wrapping)
		return Meta{}, nil, errDamaged
	}
	if next.WrappedKey == "" {
		salt, _ := base64.StdEncoding.DecodeString(next.SaltB64)
		wrapping = masterWrappingKey(password, salt)
		next.WrappedKey, err = wrap(wrapping, data, purposeMaster)
		if err != nil {
			clear(wrapping)
			return Meta{}, nil, err
		}
	}
	return next, wrapping, nil
}

// A password change keeps the user's existing recovery code. Only the
// password-derived key (never the quick unlock secret) can move this
// recovery wrapping key to the next generation.
func (v *Vault) rotateMaster(oldKey []byte, password string, issueCode bool, keepRecovery []byte, migrate KeyMigration) (newKey []byte, code string, err error) {
	if strings.TrimSpace(password) == "" {
		return nil, "", errors.New(i18n.T("主密码不能为空"))
	}
	salt, err := NewSalt()
	if err != nil {
		return nil, "", err
	}
	data, err := NewMasterKey()
	if err != nil {
		return nil, "", err
	}
	defer clear(data)
	wrapping := masterWrappingKey(password, salt)
	defer clear(wrapping)
	next := Meta{
		MasterPasswordEnabled: true,
		SaltB64:               base64.StdEncoding.EncodeToString(salt),
		IdleLockMinutes:       v.meta.IdleLockMinutes,
		MigratedAt:            v.meta.MigratedAt,
	}
	next.WrappedKey, err = wrap(wrapping, data, purposeMaster)
	if err != nil {
		return nil, "", err
	}
	next.VerifierB64, err = Encrypt(data, "ding-ssh-ok")
	if err != nil {
		return nil, "", err
	}
	if issueCode || len(keepRecovery) > 0 {
		code, err = next.setRecovery(data, wrapping, keepRecovery)
		if err != nil {
			return nil, "", err
		}
	}
	if err := v.commitKeyChange(next, oldKey, data, migrate); err != nil {
		return nil, "", err
	}
	return bytes.Clone(data), code, nil
}

func (v *Vault) enable(password string, issueCode bool, migrate KeyMigration) ([]byte, []byte, string, error) {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.meta.MasterPasswordEnabled {
		return nil, nil, "", errors.New(i18n.T("主密码已启用"))
	}
	if v.locked || len(v.key) == 0 {
		return nil, nil, "", ErrLocked
	}
	previous := v.meta
	oldKey := bytes.Clone(v.key)
	newKey, code, err := v.rotateMaster(oldKey, password, issueCode, nil, migrate)
	if err != nil {
		clear(oldKey)
		return nil, nil, "", err
	}
	v.discardSource(previous)
	return oldKey, newKey, code, nil
}

func (v *Vault) EnableWithRecovery(password string, migrate KeyMigration) (string, error) {
	oldKey, newKey, code, err := v.enable(password, true, migrate)
	clear(oldKey)
	clear(newKey)
	return code, err
}

func (v *Vault) EnableMasterPassword(password string) ([]byte, []byte, error) {
	return v.EnableMasterPasswordWithMigration(password, nil)
}

func (v *Vault) EnableMasterPasswordWithMigration(password string, migrate KeyMigration) ([]byte, []byte, error) {
	oldKey, newKey, _, err := v.enable(password, false, migrate)
	return oldKey, newKey, err
}

func (v *Vault) ChangeMasterPassword(oldPass, newPass string) ([]byte, []byte, error) {
	return v.ChangeMasterPasswordWithMigration(oldPass, newPass, nil)
}

func (v *Vault) ChangeMasterPasswordWithMigration(oldPass, newPass string, migrate KeyMigration) ([]byte, []byte, error) {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	oldKey, wrapping, err := v.meta.passwordKeys(oldPass)
	defer clear(wrapping)
	if err != nil {
		return nil, nil, err
	}
	var keepRecovery []byte
	if v.meta.RecoveryRotation != "" {
		keepRecovery, err = unwrap(wrapping, v.meta.RecoveryRotation, purposeRotation)
		if err != nil {
			clear(oldKey)
			return nil, nil, errDamaged
		}
		defer clear(keepRecovery)
	}
	newKey, _, err := v.rotateMaster(oldKey, newPass, false, keepRecovery, migrate)
	if err != nil {
		clear(oldKey)
		return nil, nil, err
	}
	return oldKey, newKey, nil
}

func (v *Vault) DisableMasterPassword(password string) ([]byte, []byte, error) {
	return v.DisableMasterPasswordWithMigration(password, nil)
}

func (v *Vault) DisableMasterPasswordWithMigration(password string, migrate KeyMigration) ([]byte, []byte, error) {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.server {
		return nil, nil, errors.New(i18n.T("服务端必须设置主密码。"))
	}
	oldKey, wrapping, err := v.meta.passwordKeys(password)
	clear(wrapping)
	if err != nil {
		return nil, nil, err
	}
	next := Meta{SetupSkipped: true, MigratedAt: v.meta.MigratedAt}
	var newKey []byte
	if v.isolated {
		next.KeySource = sourceFile
		newKey, err = newMasterKeyForDevFile(v.fileKeyPath())
	} else {
		newKey, err = NewMasterKey()
		if err == nil {
			err = storeSystemKey(&next, newKey)
		}
	}
	if err == nil {
		err = v.commitKeyChange(next, oldKey, newKey, migrate)
		if err != nil && v.meta.MasterPasswordEnabled {
			v.discardSource(next)
		}
	}
	if err != nil {
		clear(oldKey)
		clear(newKey)
		return nil, nil, err
	}
	return oldKey, newKey, nil
}
