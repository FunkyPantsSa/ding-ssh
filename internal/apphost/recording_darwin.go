//go:build darwin && cgo && !server

package apphost

/*
#cgo LDFLAGS: -framework Foundation -framework LocalAuthentication
#include <stdint.h>
#include <stdlib.h>

int dingRecordingAuthenticationAvailable(void);
void dingRecordingAuthenticate(const char *reason, uintptr_t attempt);
void *dingRecordingObserveLock(uintptr_t observer, const char *lockName, const char *unlockName);
void dingRecordingStopObservingLock(void *observer);
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"unsafe"

	"ding-ssh/internal/i18n"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func recordingSystemAuthenticationAvailable() bool {
	return C.dingRecordingAuthenticationAvailable() != 0
}

func authenticateRecordingSystem() error {
	if !recordingSystemAuthenticationAvailable() {
		return errors.New(i18n.T("请先在安全设置中启用应用主密码"))
	}
	result := make(chan bool, 1)
	handle := cgo.NewHandle(result)
	reason := C.CString(i18n.T("确认允许将终端录制保存为明文"))
	C.dingRecordingAuthenticate(reason, C.uintptr_t(handle))
	C.free(unsafe.Pointer(reason))
	if !<-result {
		return errors.New(i18n.T("系统身份验证未完成"))
	}
	return nil
}

//export dingRecordingAuthenticationResult
func dingRecordingAuthenticationResult(attempt C.uintptr_t, success C.int) {
	handle := cgo.Handle(attempt)
	handle.Value().(chan bool) <- success != 0
	handle.Delete()
}

func watchNativeRecordingLock(_ *App, signal func(bool)) func() {
	handle := cgo.NewHandle(signal)
	lockName := C.CString("com.apple.screenIsLocked")
	unlockName := C.CString("com.apple.screenIsUnlocked")
	observer := C.dingRecordingObserveLock(C.uintptr_t(handle), lockName, unlockName)
	C.free(unsafe.Pointer(lockName))
	C.free(unsafe.Pointer(unlockName))
	return func() {
		C.dingRecordingStopObservingLock(observer)
		handle.Delete()
	}
}

//export dingRecordingScreenState
func dingRecordingScreenState(observer C.uintptr_t, locked C.int) {
	cgo.Handle(observer).Value().(func(bool))(locked != 0)
}

func WithRecordingWindowsOptions(_ *App, options application.WindowsOptions) application.WindowsOptions {
	return options
}
