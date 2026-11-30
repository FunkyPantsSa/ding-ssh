package apphost

import (
	"ding-ssh/internal/models"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Explicit material modes take precedence over the legacy glassEnabled field.
func nativeGlassEnabled(appearance models.UIAppearance) bool {
	switch appearance.MaterialMode {
	case "solid":
		return false
	case "soft", "clear":
		return true
	default:
		return appearance.GlassEnabled
	}
}

func (a *App) syncNativeAppearance(appearance models.UIAppearance) {
	if a.desktop == nil || a.web != nil {
		return
	}
	application.InvokeAsync(func() {
		for _, window := range a.desktop.Window.GetAll() {
			if webview, ok := window.(*application.WebviewWindow); ok {
				syncNativeWindowAppearance(webview.NativeWindow(), appearance.BaseTone, nativeGlassEnabled(appearance))
			}
		}
	})
}

// Window creation is deferred by Wails. Apply the saved material again once
// its native view exists, including detached terminal and SFTP windows.
func (a *App) setupNativeAppearance(window *application.WebviewWindow) {
	window.OnWindowEvent(events.Common.WindowRuntimeReady, func(event *application.WindowEvent) {
		if a.settings == nil {
			return
		}
		settings, err := a.settings.Get()
		if err == nil {
			a.syncNativeAppearance(settings.Appearance)
		}
	})
}
