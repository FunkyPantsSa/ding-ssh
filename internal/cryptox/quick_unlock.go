package cryptox

import (
	"errors"

	"ding-ssh/internal/i18n"
)

// Only the native system authorization layer gets the random shortcut key.
// No password or recovery code is disclosed, stored or accepted by it.
func (v *Vault) SetQuickUnlock(password string, enable bool, store func([]byte) error) error {
	v.shortcut.Lock()
	defer v.shortcut.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.server || enable && store == nil {
		return errors.New(i18n.T("当前设备不支持快捷解锁。"))
	}
	next, wrapping, err := v.beforeEnrollment(password)
	clear(wrapping)
	if err != nil {
		return err
	}
	if !enable {
		next.QuickKey = ""
		return v.persist(next)
	}
	if next.QuickKey != "" {
		return nil
	}
	secret, err := NewMasterKey()
	if err != nil {
		return err
	}
	defer clear(secret)
	next.QuickKey, err = wrap(secret, v.key, purposeQuick)
	if err != nil {
		return err
	}
	// A native prompt may stay open for minutes. Neither credential access
	// nor the recording writer should wait for the user's response.
	err = func() error {
		v.mu.Unlock()
		defer v.mu.Lock()
		return store(secret)
	}()
	if err != nil {
		return err
	}
	if v.locked || v.meta.VerifierB64 != next.VerifierB64 {
		// A rotation during the prompt invalidates this authorization.
		return ErrLocked
	}
	// Merge only the enrollment fields. Other metadata (for example,
	// imported recording keys) may have changed during the prompt.
	updated := v.meta
	updated.WrappedKey = next.WrappedKey
	updated.QuickKey = next.QuickKey
	return v.persist(updated)
}

func (v *Vault) QuickUnlock(secret []byte) error {
	v.operations.Lock()
	defer v.operations.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.checkPendingMigration(); err != nil {
		return err
	}
	if v.server || !v.meta.MasterPasswordEnabled || v.meta.QuickKey == "" {
		return ErrLocked
	}
	data, err := unwrap(secret, v.meta.QuickKey, purposeQuick)
	if err != nil {
		return err
	}
	if !v.meta.matchesDataKey(data) {
		clear(data)
		return errDamaged
	}
	clear(v.key)
	v.key = data
	v.locked = false
	return nil
}
