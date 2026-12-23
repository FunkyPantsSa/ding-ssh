package apphost

import (
	"sync"
	"time"

	"ding-ssh/internal/cryptox"
)

// IdleLockState is shared by the main window and detached desktop windows.
// The screen lock keeps live transports running without reinitializing the vault.
type IdleLockState struct {
	Minutes  int   `json:"minutes"`
	Deadline int64 `json:"deadline"`
	Locked   bool  `json:"locked"`
	Revision int64 `json:"revision"`
}

type desktopIdleLock struct {
	mu      sync.Mutex
	state   IdleLockState
	timer   *time.Timer
	stopped bool
}

func (l *desktopIdleLock) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	if l.timer != nil {
		l.timer.Stop()
	}
}

// Use a wall-clock deadline so sleep counts even on platforms whose monotonic
// clock pauses during suspend. Check expiry before accepting any new input.
func (a *App) updateIdleLock(minutes *int, activity bool) IdleLockState {
	l := &a.idle
	l.mu.Lock()
	if l.stopped {
		l.mu.Unlock()
		return IdleLockState{}
	}
	before := l.state
	now := time.Now().UnixMilli()
	if minutes != nil {
		l.state.Minutes = *minutes
		l.state.Locked = false
		l.state.Deadline = 0
		activity = true
	} else if l.state.Deadline > 0 && now >= l.state.Deadline {
		l.state.Locked = true
		l.state.Deadline = 0
	}
	if activity && !l.state.Locked && l.state.Minutes > 0 {
		l.state.Deadline = now + int64(l.state.Minutes)*time.Minute.Milliseconds()
	}
	if before == l.state {
		state := l.state
		l.mu.Unlock()
		return state
	}
	l.state.Revision++
	state := l.state
	if l.timer != nil {
		l.timer.Stop()
	}
	if state.Deadline > 0 {
		l.timer = time.AfterFunc(time.Until(time.UnixMilli(state.Deadline)), func() {
			a.GetIdleLockState()
		})
	}
	if before.Locked != state.Locked && a.recordings != nil {
		a.recordings.ScreenLock(state.Locked)
	}
	l.mu.Unlock()
	a.emit("security:idle-lock", state)
	return state
}

func (a *App) GetIdleLockState() IdleLockState {
	return a.updateIdleLock(nil, false)
}

func (a *App) ReportWorkspaceActivity() IdleLockState {
	return a.updateIdleLock(nil, true)
}

func (a *App) idleLocked() bool {
	return a.GetIdleLockState().Locked
}

func (a *App) resumeIdleLock() {
	if a.web != nil {
		return
	}
	minutes := a.vault.IdleLockMinutes()
	a.updateIdleLock(&minutes, false)
}

func (a *App) SetIdleLockMinutes(minutes int) (IdleLockState, error) {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if a.web != nil || a.vault == nil || a.idleLocked() {
		return IdleLockState{}, cryptox.ErrLocked
	}
	if err := a.vault.SetIdleLockMinutes(minutes); err != nil {
		return IdleLockState{}, err
	}
	return a.updateIdleLock(&minutes, false), nil
}
