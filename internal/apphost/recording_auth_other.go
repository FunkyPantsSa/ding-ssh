//go:build !darwin || !cgo || server

package apphost

import (
	"errors"

	"ding-ssh/internal/i18n"
)

func recordingSystemAuthenticationAvailable() bool { return false }

func authenticateRecordingSystem() error {
	return errors.New(i18n.T("请先在安全设置中启用应用主密码"))
}
