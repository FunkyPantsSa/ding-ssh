package apphost

import (
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

type windowsRecordingMonitor struct {
	window   atomic.Uintptr
	listener func(bool)
}

var recordingMonitor atomic.Pointer[windowsRecordingMonitor]

func watchNativeRecordingLock(a *App, signal func(bool)) func() {
	monitor := &windowsRecordingMonitor{listener: signal}
	recordingMonitor.Store(monitor)
	api := windows.NewLazySystemDLL("wtsapi32.dll")
	register := api.NewProc("WTSRegisterSessionNotification")
	unregister := api.NewProc("WTSUnRegisterSessionNotification")
	bind := func() {
		hwnd := uintptr(a.window.NativeWindow())
		if hwnd == 0 || monitor.window.Load() != 0 || recordingMonitor.Load() != monitor || register.Find() != nil {
			return
		}
		if result, _, _ := register.Call(hwnd, 0); result != 0 {
			monitor.window.Store(hwnd)
		}
	}
	off := a.desktop.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { application.InvokeAsync(bind) })
	a.window.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) { application.InvokeAsync(bind) })
	return func() {
		off()
		recordingMonitor.CompareAndSwap(monitor, nil)
		if hwnd := monitor.window.Swap(0); hwnd != 0 && unregister.Find() == nil {
			_, _, _ = unregister.Call(hwnd)
		}
	}
}

func WithRecordingWindowsOptions(_ *App, options application.WindowsOptions) application.WindowsOptions {
	original := options.WndProcInterceptor
	options.WndProcInterceptor = func(hwnd uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool) {
		const sessionChange = 0x02b1
		if msg == sessionChange {
			if monitor := recordingMonitor.Load(); monitor != nil && monitor.window.Load() == hwnd {
				switch wParam {
				case windows.WTS_SESSION_LOCK:
					monitor.listener(true)
				case windows.WTS_SESSION_UNLOCK:
					monitor.listener(false)
				}
			}
		}
		if original != nil {
			return original(hwnd, msg, wParam, lParam)
		}
		return 0, false
	}
	return options
}
