//go:build darwin && cgo && !server

package apphost

/*
#cgo LDFLAGS: -framework Foundation
#include <stdint.h>
#include <stdlib.h>

void *dingRecordingObserveLock(uintptr_t observer, const char *lockName, const char *unlockName);
void dingRecordingStopObservingLock(void *observer);
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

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
