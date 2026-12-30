package apphost

import (
	"context"
	"errors"
	"strings"

	"ding-ssh/internal/models"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// DesktopSession describes an existing connection; obtaining it never connects.
type DesktopSession struct {
	models.SessionInfo
	Kind string            `json:"kind"`
	Node models.ServerNode `json:"node"`
}

var errDesktopSessionGone = errors.New("会话不存在或已关闭")

func (a *App) GetDesktopSession(sessionID string) (DesktopSession, error) {
	if err := a.ensureUnlocked(); err != nil {
		return DesktopSession{}, err
	}
	if a.local != nil {
		if info, ok := a.local.SessionInfo(sessionID); ok {
			return DesktopSession{SessionInfo: info, Kind: "local", Node: models.ServerNode{ID: "__local__", Name: info.ServerName, Host: "localhost"}}, nil
		}
	}
	if a.manager != nil {
		info, node, err := a.manager.DescribeSession(sessionID)
		if err == nil {
			return DesktopSession{SessionInfo: info, Kind: "ssh", Node: node}, nil
		}
	}
	return DesktopSession{}, errDesktopSessionGone
}

func (a *App) AttachDesktopSession(sessionID string) (models.ConnectResult, error) {
	info, err := a.GetDesktopSession(sessionID)
	if err != nil {
		return models.ConnectResult{}, err
	}
	if info.Status != models.StatusConnected {
		return models.ConnectResult{}, errors.New("会话未连接，请在主窗口重连")
	}
	return models.ConnectResult{TerminalGeneration: a.outputs.generation(sessionID), SessionID: sessionID, Server: info.ServerName}, nil
}

// ResizeDesktopSession applies view resize requests only when the native caller
// is focused and belongs to the matching terminal or the main workspace.
func (a *App) ResizeDesktopSession(ctx context.Context, sessionID string, cols, rows int) error {
	window, _ := ctx.Value(application.WindowKey).(application.Window)
	if window == nil || !window.IsFocused() {
		return nil
	}
	if strings.HasPrefix(window.Name(), "terminal-") && window.Name() != "terminal-"+sessionID {
		return errors.New("终端窗口会话不匹配")
	}
	if window.Name() != "main" && window.Name() != "terminal-"+sessionID {
		return errors.New("此窗口不能控制终端尺寸")
	}
	return a.Resize(sessionID, cols, rows)
}

func (a *App) setupDetachedReturn(win *application.WebviewWindow, sessionID string) {
	win.OnWindowEvent(events.Common.WindowClosing, func(event *application.WindowEvent) {
		// Closing a view must never disconnect the shared connection.
		if a.quitting.Load() || a.window == nil {
			return
		}
		a.window.Show()
		a.window.Focus()
		a.window.EmitEvent("tray:open-session", sessionID)
	})
}
