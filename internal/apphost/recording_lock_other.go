//go:build (!darwin && !linux && !windows) || (darwin && (!cgo || server))

package apphost

import "github.com/wailsapp/wails/v3/pkg/application"

func watchNativeRecordingLock(_ *App, _ func(bool)) func() { return func() {} }

func WithRecordingWindowsOptions(_ *App, options application.WindowsOptions) application.WindowsOptions {
	return options
}
