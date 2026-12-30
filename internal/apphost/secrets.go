package apphost

import (
	"errors"
	"fmt"
	"time"

	"ding-ssh/internal/cryptox"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/models"
)

// All master-password checks share the same retry budget. Caller holds unlockMu.
func (a *App) checkPassword(check func() error) error {
	if time.Now().Before(a.unlockLockedUntil) {
		return fmt.Errorf(i18n.T("尝试过多，请 %d 秒后再试"), int(time.Until(a.unlockLockedUntil).Seconds())+1)
	}
	err := check()
	if errors.Is(err, cryptox.ErrBadPassword) {
		a.unlockFails++
		if a.unlockFails >= 3 {
			a.unlockFails = 0
			a.unlockLockedUntil = time.Now().Add(30 * time.Second)
		}
	} else if err == nil {
		a.unlockFails = 0
	}
	return err
}

// Verifying a sensitive operation must never unlock an idle or startup lock.
func (a *App) verifyMaster(password string) error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	return a.verifyMasterLocked(password)
}

func (a *App) verifyMasterLocked(password string) error {
	if a.vault == nil || a.ensureUnlocked() != nil || !a.vault.Status().MasterPasswordEnabled {
		return cryptox.ErrLocked
	}
	return a.checkPassword(func() error { return a.vault.Verify(password) })
}

func savedLogin(source, id, password, key string) *models.SavedLogin {
	if password == "" && key == "" {
		return nil
	}
	return &models.SavedLogin{Source: source, ID: id, HasPassword: password != "", HasKey: key != ""}
}

func publicServer(n models.ServerNode) models.ServerNode {
	n.SavedLogin = savedLogin("server", n.ID, n.Password, n.KeyContent)
	n.Password, n.KeyContent = "", ""
	return n
}

func publicCredential(c models.Credential) models.Credential {
	c.SavedLogin = savedLogin("credential", c.ID, c.Password, c.KeyContent)
	c.Password, c.KeyContent = "", ""
	return c
}

// The UI can refer to an unchanged field without receiving its plaintext.
// A saved server owns its copy, even when the original credential changes.
func (a *App) loginFields(ref *models.SavedLogin, servers []models.ServerNode) (string, string, error) {
	if ref.ID != "" {
		switch ref.Source {
		case "server":
			if servers == nil {
				var err error
				servers, err = a.store.List()
				if err != nil {
					return "", "", err
				}
			}
			for _, n := range servers {
				if n.ID == ref.ID {
					return n.Password, n.KeyContent, nil
				}
			}
		case "credential":
			creds, err := a.credentials.List()
			if err != nil {
				return "", "", err
			}
			for _, c := range creds {
				if c.ID == ref.ID {
					return c.Password, c.KeyContent, nil
				}
			}
		}
	}
	return "", "", errors.New(i18n.T("保存的登录信息不可用，请重新选择或输入"))
}

func (a *App) restoreLogin(ref *models.SavedLogin, servers []models.ServerNode, password, key *string) error {
	if ref == nil {
		return nil
	}
	pw, k, err := a.loginFields(ref, servers)
	if err != nil {
		return err
	}
	if ref.HasPassword && *password == "" {
		if pw == "" {
			return errors.New(i18n.T("保存的登录信息不可用，请重新选择或输入"))
		}
		*password = pw
	}
	if ref.HasKey && *key == "" {
		if k == "" {
			return errors.New(i18n.T("保存的登录信息不可用，请重新选择或输入"))
		}
		*key = k
	}
	return nil
}

// RevealSecret returns only the requested field after a fresh password check.
func (a *App) RevealSecret(source, id, field, password string) (string, error) {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if err := a.ensureUnlocked(); err != nil {
		return "", err
	}
	if a.vault.Status().MasterPasswordEnabled {
		if err := a.verifyMasterLocked(password); err != nil {
			return "", err
		}
	} else {
		auth := a.deviceAuth()
		if auth == nil || !auth.Available() {
			return "", errVerificationUnavailable
		}
		if err := auth.Verify(i18n.T("请验证身份，查看保存的密码或私钥")); err != nil {
			return "", err
		}
	}
	if err := a.ensureUnlocked(); err != nil {
		return "", err
	}
	pw, key, err := a.loginFields(&models.SavedLogin{Source: source, ID: id}, nil)
	if err != nil {
		return "", err
	}
	switch field {
	case "password":
		return pw, nil
	case "keyContent":
		return key, nil
	default:
		return "", errors.New(i18n.T("保存的登录信息不可用，请重新选择或输入"))
	}
}
