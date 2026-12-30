// Package deviceauth requests fresh local authentication for one operation.
// It can hold a random shortcut key, never a password or recovery code.
package deviceauth

import (
	"strings"
	"sync"
	"unicode/utf8"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/i18n"
)

const shortcutSize = 32

var (
	errUnavailable = i18n.NewError("此设备不能进行系统验证")
	errVerify      = i18n.NewError("系统验证未通过，请重试")
	errStore       = i18n.NewError("无法保存快捷解锁，请检查系统安全设置")
	operation      sync.Mutex
)

func isolated() bool { return appdir.IsDevOverride() || appdir.IsServer() }

func Available() bool      { return !isolated() && available() }
func QuickAvailable() bool { return !isolated() && quickAvailable() }

func validReason(reason string) bool {
	return utf8.ValidString(reason) && !strings.ContainsRune(reason, 0) && strings.TrimSpace(reason) != ""
}

// Verify requires a new, foreground OS prompt for every invocation. Never
// queue a second prompt behind an existing operation from another window.
func Verify(reason string) error {
	if !validReason(reason) || isolated() || !operation.TryLock() {
		return errUnavailable
	}
	defer operation.Unlock()
	if !verify(reason) {
		return errVerify
	}
	return nil
}

func Store(secret []byte) error {
	if len(secret) != shortcutSize || isolated() || !operation.TryLock() {
		return errUnavailable
	}
	defer operation.Unlock()
	if !store(secret, i18n.T("为 DING-SSH 开启快捷解锁")) {
		return errStore
	}
	return nil
}

// Load only releases the shortcut key after native verification. The caller
// must clear its result after the vault has consumed it.
func Load(reason string) ([]byte, error) {
	if !validReason(reason) || isolated() || !operation.TryLock() {
		return nil, errUnavailable
	}
	defer operation.Unlock()
	secret := make([]byte, shortcutSize)
	if !load(secret, reason) {
		clear(secret)
		return nil, errVerify
	}
	return secret, nil
}

// Delete is also allowed after an authenticator has been disconnected.
func Delete() error {
	if isolated() {
		return errUnavailable
	}
	operation.Lock()
	defer operation.Unlock()
	if !remove() {
		return errUnavailable
	}
	return nil
}
