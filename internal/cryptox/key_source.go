package cryptox

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"

	"ding-ssh/internal/i18n"
	"github.com/zalando/go-keyring"
)

// An unconfigured desktop can work without a secret store. Its transient key
// is never used for saving secrets; it only satisfies the migration callback
// when the user later sets a password. A missing *existing* key is fatal.
const (
	sourceNone   = "none"
	sourceSystem = "keyring"
	sourceFile   = "file" // existing legacy profiles or isolated dev/test profiles only
)

func (m Meta) keyringUser() string {
	if m.KeyringID == "" {
		return keyringUser // profiles made by previous versions
	}
	return keyringUser + "-" + m.KeyringID
}

func decodeKey(encoded string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != argonKeyLen {
		clear(key)
		return nil, errDamaged
	}
	return key, nil
}

func readKeyringKey(user string) ([]byte, error) {
	secret, err := keyring.Get(keyringService, user)
	if err != nil {
		return nil, err
	}
	key, err := decodeKey(secret)
	if err != nil {
		return nil, errInvalidKeyringKey
	}
	return key, nil
}

func (v *Vault) loadFileKey() ([]byte, error) {
	data, err := os.ReadFile(v.fileKeyPath())
	if err != nil {
		return nil, err
	}
	defer clear(data)
	return decodeKey(string(data))
}

// Only called by explicitly isolated development profiles, never in Server mode.
func (v *Vault) loadOrCreateFileKey() ([]byte, error) {
	key, err := v.loadFileKey()
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	return newMasterKeyForDevFile(v.fileKeyPath())
}

func newMasterKeyForDevFile(path string) ([]byte, error) {
	key, err := NewMasterKey()
	if err != nil {
		return nil, err
	}
	if err := writeAtomic(path, []byte(base64.StdEncoding.EncodeToString(key))); err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

// Provision a distinct keychain entry and read it back before switching any
// metadata. This must never replace a previous key when a migration fails.
func storeSystemKey(meta *Meta, key []byte) error {
	id, err := RandomBytes(16)
	if err != nil {
		return err
	}
	meta.KeyringID = hex.EncodeToString(id)
	meta.KeySource = sourceSystem
	user := meta.keyringUser()
	if err := keyring.Set(keyringService, user, base64.StdEncoding.EncodeToString(key)); err != nil {
		return errKeyringUnavailable
	}
	got, err := readKeyringKey(user)
	defer clear(got)
	if err != nil || !EqualKey(got, key) {
		_ = keyring.Delete(keyringService, user)
		return errKeyringUnavailable
	}
	return nil
}

// After a confirmed rotation only the superseded source can be removed.
// Never remove a real user's key from an isolated profile.
func (v *Vault) discardSource(m Meta) {
	switch m.KeySource {
	case sourceFile:
		_ = os.Remove(v.fileKeyPath())
	case sourceSystem:
		if !v.isolated {
			_ = keyring.Delete(keyringService, m.keyringUser())
		}
	}
}

func (v *Vault) defaultKey() ([]byte, error) {
	switch v.meta.KeySource {
	case sourceFile:
		return v.loadFileKey()
	case sourceSystem:
		if v.isolated {
			return nil, errKeyringUnavailable
		}
		return readKeyringKey(v.meta.keyringUser())
	case sourceNone:
		// No sensitive data can be saved in this mode. Retry provisioning
		// on the next startup if the keychain becomes available.
		return v.provisionKey()
	}

	// A legacy profile can lack a source marker. Never guess if two
	// different keys exist, or provision a replacement for a missing one.
	fileKey, fileErr := v.loadFileKey()
	if fileErr != nil && !errors.Is(fileErr, os.ErrNotExist) {
		return nil, fileErr
	}
	if v.isolated {
		if fileErr == nil || v.hasMeta {
			v.meta.KeySource = sourceFile
			return fileKey, fileErr
		}
		return v.provisionKey()
	}
	key, keyErr := readKeyringKey(keyringUser)
	if fileErr == nil {
		defer clear(key)
		if keyErr == nil && !EqualKey(key, fileKey) {
			clear(fileKey)
			return nil, errDamaged
		}
		v.meta.KeySource = sourceFile
		return fileKey, nil
	}
	if keyErr == nil {
		v.meta.KeySource = sourceSystem
		return key, nil
	}
	if v.hasMeta || errors.Is(keyErr, errInvalidKeyringKey) {
		return nil, keyErr
	}
	if !errors.Is(keyErr, keyring.ErrNotFound) {
		v.meta.KeySource = sourceNone
		return NewMasterKey()
	}
	return v.provisionKey()
}

func (v *Vault) provisionKey() ([]byte, error) {
	if v.isolated && !v.server {
		v.meta.KeySource = sourceFile
		return v.loadOrCreateFileKey()
	}
	key, err := NewMasterKey()
	if err != nil {
		return nil, err
	}
	if v.server || storeSystemKey(&v.meta, key) != nil {
		v.meta.KeyringID = ""
		v.meta.KeySource = sourceNone
	}
	return key, nil
}

func (v *Vault) canStoreSecrets() bool {
	return v.meta.MasterPasswordEnabled || v.meta.KeySource == sourceSystem ||
		(v.isolated && !v.server && v.meta.KeySource == sourceFile)
}

func (v *Vault) canSkipSetup() bool {
	return !v.server && !v.meta.MasterPasswordEnabled &&
		(v.meta.KeySource != sourceFile || v.isolated)
}

func (v *Vault) SkipMasterSetup() error {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.canSkipSetup() || v.locked {
		return errors.New(i18n.T("请先设置主密码"))
	}
	next := v.meta
	next.SetupSkipped = true
	return v.persist(next)
}
