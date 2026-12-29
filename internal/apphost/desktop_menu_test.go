package apphost

import (
	"testing"

	"ding-ssh/internal/i18n"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestDesktopMenuProtectsTerminalSessions(t *testing.T) {
	menu := application.NewMenu()
	defer menu.Destroy()
	addSessionAndViewMenus(&App{}, menu)

	for _, role := range []application.Role{application.Reload, application.ForceReload} {
		if item := menu.FindByRole(role); item != nil {
			t.Errorf("%s (%s) would discard all terminal tabs", item.Label(), item.GetAccelerator())
		}
	}
	reconnect := menu.FindByLabel(i18n.T("重连当前会话"))
	if reconnect == nil {
		t.Fatal("manual reconnect must remain available")
	}
	if key := reconnect.GetAccelerator(); key != "" {
		t.Errorf("%s can silently restart a live terminal", key)
	}
	for _, role := range []application.Role{application.ResetZoom, application.ZoomIn, application.ZoomOut, application.ToggleFullscreen} {
		if menu.FindByRole(role) == nil {
			t.Errorf("missing view action %d", role)
		}
	}
}
