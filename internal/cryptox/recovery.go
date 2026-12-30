package cryptox

import (
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"strings"
	"unicode"

	"ding-ssh/internal/i18n"
)

// 160 uniformly random bits, formatted in groups of four for offline storage.
// The displayed code is never saved in the profile. Derive a 256-bit wrapping
// key using a domain-separated hash of this high-entropy secret.
const recoverySize = 20

type invalidRecoveryCode struct{}

func (invalidRecoveryCode) Error() string {
	return i18n.T("恢复码不正确，请检查后再试。")
}

func (invalidRecoveryCode) Unwrap() error { return ErrBadPassword }

func recoveryWrappingKey(raw []byte) []byte {
	hash := sha256.New()
	hash.Write([]byte("ding-ssh/recovery-code/v1:"))
	hash.Write(raw)
	return hash.Sum(nil)
}

func newRecovery() (string, []byte, error) {
	raw, err := RandomBytes(recoverySize)
	if err != nil {
		return "", nil, err
	}
	defer clear(raw)
	encoded := base32.StdEncoding.EncodeToString(raw)
	var groups []string
	for len(encoded) != 0 {
		groups = append(groups, encoded[:4])
		encoded = encoded[4:]
	}
	return strings.Join(groups, "-"), recoveryWrappingKey(raw), nil
}

func parseRecovery(code string) ([]byte, error) {
	if len(code) > 256 {
		return nil, invalidRecoveryCode{}
	}
	normalized := strings.Map(func(ch rune) rune {
		switch {
		case unicode.IsSpace(ch), ch == '-':
			return -1
		case ch >= 'a' && ch <= 'z':
			return ch - 'a' + 'A'
		default:
			return ch
		}
	}, code)
	raw, err := base32.StdEncoding.DecodeString(normalized)
	defer clear(raw)
	if err != nil || len(raw) != recoverySize {
		return nil, invalidRecoveryCode{}
	}
	return recoveryWrappingKey(raw), nil
}

func (m *Meta) setRecovery(data, wrapping, recovery []byte) (string, error) {
	var code string
	var err error
	if len(recovery) == 0 {
		code, recovery, err = newRecovery()
		if err != nil {
			return "", err
		}
		defer clear(recovery)
	}
	m.RecoveryKey, err = wrap(recovery, data, purposeRecovery)
	if err != nil {
		return "", err
	}
	m.RecoveryRotation, err = wrap(wrapping, recovery, purposeRotation)
	if err != nil {
		return "", err
	}
	return code, nil
}

func (m Meta) openRecovery(code string) ([]byte, error) {
	if !m.MasterPasswordEnabled || m.RecoveryKey == "" {
		return nil, errors.New(i18n.T("还没有生成恢复码。"))
	}
	recovery, err := parseRecovery(code)
	if err != nil {
		return nil, err
	}
	defer clear(recovery)
	data, err := unwrap(recovery, m.RecoveryKey, purposeRecovery)
	if err != nil || !m.matchesDataKey(data) {
		clear(data)
		return nil, invalidRecoveryCode{}
	}
	return data, nil
}

// VerifyRecoveryCode lets the file exporter accept only the active code.
// It never unlocks the vault or changes the authorization state.
func (v *Vault) VerifyRecoveryCode(code string) error {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.locked {
		return ErrLocked
	}
	key, err := v.meta.openRecovery(code)
	defer clear(key)
	if err != nil {
		return err
	}
	if !EqualKey(key, v.key) {
		return errDamaged
	}
	return nil
}

func (v *Vault) RegenerateRecoveryCode(password string) (string, error) {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	next, wrapping, err := v.beforeEnrollment(password)
	if err != nil {
		return "", err
	}
	defer clear(wrapping)
	code, err := next.setRecovery(v.key, wrapping, nil)
	if err != nil {
		return "", err
	}
	if err := v.persist(next); err != nil {
		return "", err
	}
	return code, nil
}

// ResetWithRecoveryCode is the only password reset path. A fresh data key,
// password wrapper and recovery code are committed as one generation.
// Neither a short-lived unlock nor the current session authorizes a reset.
func (v *Vault) ResetWithRecoveryCode(code, password string, migrate KeyMigration) (string, error) {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	oldKey, err := v.meta.openRecovery(code)
	if err != nil {
		return "", err
	}
	defer clear(oldKey)
	newKey, nextCode, err := v.rotateMaster(oldKey, password, true, nil, migrate)
	clear(newKey)
	return nextCode, err
}
