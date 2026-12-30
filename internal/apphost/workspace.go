package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"

	"ding-ssh/internal/models"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The layout only lives as long as the owning Go process. An epoch prevents a
// late message from the document being replaced from rolling back a new view.
type desktopWorkspace struct {
	mu              sync.Mutex
	epoch, sequence uint64
	layout          string
}

type WorkspaceSnapshot struct {
	Epoch    uint64           `json:"epoch"`
	Layout   string           `json:"layout"`
	Sessions []DesktopSession `json:"sessions"`
}

func (a *App) checkWorkspace(ctx context.Context) error {
	win, _ := ctx.Value(application.WindowKey).(application.Window)
	if a.web != nil || win == nil || win.Name() != "main" {
		return errors.New("只有主窗口可以恢复工作区")
	}
	return a.ensureUnlocked()
}

func (w *desktopWorkspace) acquire() WorkspaceSnapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.epoch++
	w.sequence = 0
	return WorkspaceSnapshot{Epoch: w.epoch, Layout: w.layout}
}

func (w *desktopWorkspace) save(epoch, sequence uint64, layout string) error {
	if len(layout) > 1<<20 || !json.Valid([]byte(layout)) {
		return errors.New("工作区布局无效")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if epoch == w.epoch && sequence > w.sequence {
		w.sequence = sequence
		w.layout = layout
	}
	return nil
}

// Only an explicit retry by the owning workspace can turn a missing PTY
// into a fresh login. A locked vault or a reused ID is not a missing PTY.
func (a *App) DesktopRecoveryStatus(ctx context.Context, sessionID, kind string, createdAt int64) (models.SessionStatus, error) {
	if err := a.checkWorkspace(ctx); err != nil {
		return "", err
	}
	info, err := a.GetDesktopSession(sessionID)
	if errors.Is(err, errDesktopSessionGone) {
		return models.StatusClosed, nil
	}
	if err != nil {
		return "", err
	}
	if info.Kind != kind || info.CreatedAt != createdAt {
		return "", errors.New("会话已变化，请重新打开终端")
	}
	return info.Status, nil
}

func (a *App) SaveDesktopWorkspace(ctx context.Context, epoch, sequence uint64, layout string) error {
	if err := a.checkWorkspace(ctx); err != nil {
		return err
	}
	return a.workspace.save(epoch, sequence, layout)
}

func (a *App) OpenDesktopWorkspace(ctx context.Context) (WorkspaceSnapshot, error) {
	if err := a.checkWorkspace(ctx); err != nil {
		return WorkspaceSnapshot{}, err
	}
	snapshot := a.workspace.acquire()
	// Consult the managers even without a saved layout. The WebView can die
	// after a successful connect but before the first layout save arrives.
	sessions := append(a.manager.List(), a.local.List()...)
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].CreatedAt < sessions[j].CreatedAt })
	for _, info := range sessions {
		if info.Status != models.StatusConnected {
			continue
		}
		view, err := a.GetDesktopSession(info.SessionID)
		if err != nil || view.Status != models.StatusConnected || view.CreatedAt != info.CreatedAt {
			continue
		}
		view.Node.EnvVars = nil
		view.Node.SavedLogin = nil
		view.Node.RuntimePassphrases = nil
		view.Node.ResolvedJumps = nil
		snapshot.Sessions = append(snapshot.Sessions, view)
	}
	if err := a.ensureUnlocked(); err != nil {
		return WorkspaceSnapshot{}, err
	}
	return snapshot, nil
}
