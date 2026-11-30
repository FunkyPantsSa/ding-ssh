//go:build darwin && cgo && !server

package apphost

/*
#cgo LDFLAGS: -framework Cocoa
void dingSetAppearance(void *window, int tone, int glassEnabled);
*/
import "C"

import (
	"ding-ssh/internal/logx"
	"unsafe"
)

func syncNativeWindowAppearance(window unsafe.Pointer, tone string, glassEnabled bool) {
	if window == nil {
		return
	}
	value := 0
	if tone == "light" {
		value = 1
	}
	if tone == "dark" {
		value = 2
	}
	glass := 0
	if glassEnabled {
		glass = 1
	}
	C.dingSetAppearance(window, C.int(value), C.int(glass))
	logx.Debugf("[apphost] 同步 macOS 原生外观: tone=%s glass=%v", tone, glassEnabled)
}
