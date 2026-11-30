//go:build windows && !server

package apphost

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
)

func syncNativeWindowAppearance(window unsafe.Pointer, tone string, glassEnabled bool) {
	if window == nil {
		return
	}
	hwnd := uintptr(window)
	if w32.SupportsBackdropTypes() {
		backdrop := application.None
		if glassEnabled {
			backdrop = application.Acrylic
		}
		w32.EnableTranslucency(hwnd, uint32(backdrop))
	} else {
		accent := w32.ACCENT_POLICY{AccentState: w32.ACCENT_DISABLED}
		if glassEnabled {
			accent.AccentState = w32.ACCENT_ENABLE_BLURBEHIND
		}
		data := w32.WINDOWCOMPOSITIONATTRIBDATA{
			Attrib: w32.WCA_ACCENT_POLICY,
			PvData: w32.PVOID(&accent),
			CbData: unsafe.Sizeof(accent),
		}
		w32.SetWindowCompositionAttribute(hwnd, &data)
	}
}
