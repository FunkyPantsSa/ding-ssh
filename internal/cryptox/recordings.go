package cryptox

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
)

// The index is itself a vault field. It contains only per-salt recording keys,
// never the user's passwords or the vault encryption key.
func (v *Vault) recordingKeysLocked() (map[string][]byte, error) {
	if v.locked || len(v.key) == 0 || !v.meta.MasterPasswordEnabled {
		return nil, ErrLocked
	}
	keys := make(map[string][]byte)
	if v.meta.RecordingKeys == "" {
		return keys, nil
	}
	plain, err := Decrypt(v.key, v.meta.RecordingKeys)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(plain), &keys); err != nil || keys == nil {
		return nil, errors.New("invalid recording key index")
	}
	return keys, nil
}

func clearRecordingKeys(keys map[string][]byte) {
	for _, key := range keys {
		clear(key)
	}
}

func (v *Vault) RecordingKey(salt [16]byte) ([]byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	keys, err := v.recordingKeysLocked()
	if err != nil {
		return nil, err
	}
	defer clearRecordingKeys(keys)
	return bytes.Clone(keys[base64.StdEncoding.EncodeToString(salt[:])]), nil
}

// RememberRecordingKey is only called for a new recording generation or after
// successfully authenticating an existing recording's header and metadata.
func (v *Vault) RememberRecordingKey(salt [16]byte, key []byte) error {
	if len(key) != 32 {
		return ErrBadPassword
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	keys, err := v.recordingKeysLocked()
	if err != nil {
		return err
	}
	defer clearRecordingKeys(keys)
	id := base64.StdEncoding.EncodeToString(salt[:])
	if existing := keys[id]; existing != nil {
		if !EqualKey(existing, key) {
			return ErrBadPassword
		}
		return nil
	}
	keys[id] = bytes.Clone(key)
	data, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	defer clear(data)
	sealed, err := Encrypt(v.key, string(data))
	if err != nil {
		return err
	}
	previous := v.meta.RecordingKeys
	v.meta.RecordingKeys = sealed
	if err := v.saveMeta(); err != nil {
		v.meta.RecordingKeys = previous
		return err
	}
	return nil
}

// RecordingWriterKey is called under the app's password lock after successful
// authentication. Each master-password generation has a distinct recording
// salt. Files remain portable using the password in effect when recorded.
func (v *Vault) RecordingWriterKey(verifiedPassword string) ([16]byte, []byte, error) {
	v.mu.RLock()
	digest := sha256.Sum256([]byte("ding-ssh/recording/salt/v1:" + v.meta.SaltB64))
	v.mu.RUnlock()
	salt := [16]byte(digest[:16])
	// Derive from the authenticated password even if an imported recording
	// already populated this salt. An imported key must never select a writer key.
	key := DeriveKey(verifiedPassword, salt[:])
	if err := v.RememberRecordingKey(salt, key); err != nil {
		clear(key)
		return salt, nil, err
	}
	return salt, key, nil
}

// CurrentRecordingWriterKey reuses the current generation after a native
// shortcut. Only a verified master password may start a new generation.
func (v *Vault) CurrentRecordingWriterKey() ([16]byte, []byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	digest := sha256.Sum256([]byte("ding-ssh/recording/salt/v1:" + v.meta.SaltB64))
	salt := [16]byte(digest[:16])
	keys, err := v.recordingKeysLocked()
	if err != nil {
		return salt, nil, err
	}
	defer clearRecordingKeys(keys)
	key := keys[base64.StdEncoding.EncodeToString(salt[:])]
	if len(key) != 32 {
		return salt, nil, ErrLocked
	}
	return salt, bytes.Clone(key), nil
}
