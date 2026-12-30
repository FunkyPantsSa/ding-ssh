package apphost

import (
	"context"
	"runtime"
	"testing"

	"ding-ssh/internal/localterm"
	"ding-ssh/internal/sshx"
)

func TestWorkspaceIgnoresLateWrites(t *testing.T) {
	var w desktopWorkspace
	first := w.acquire()
	if err := w.save(first.Epoch, 2, `{"tabs":[]}`); err != nil {
		t.Fatal(err)
	}
	w.save(first.Epoch, 1, `{"stale":true}`)
	second := w.acquire()
	if second.Layout != `{"tabs":[]}` {
		t.Fatal(second)
	}
	w.save(first.Epoch, 3, `{"stale":true}`)
	if w.acquire().Layout != second.Layout {
		t.Fatal("prior document replaced workspace")
	}
}

func TestLiveDesktopWorkspace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PTY")
	}
	notify := func(string, any) {}
	a := &App{manager: sshx.NewManager(notify), local: localterm.NewManager(notify)}
	ctx := windowContext("main")
	if _, err := a.OpenDesktopWorkspace(ctx); err == nil {
		t.Fatal("workspace opened without unlock")
	}
	a.vault = unlockedTestVault(t)
	for _, caller := range []context.Context{windowContext("terminal-stable"), windowContext("files-stable"), context.Background()} {
		if _, err := a.OpenDesktopWorkspace(caller); err == nil {
			t.Fatal("non-main window acquired workspace")
		}
	}
	defer a.local.CloseAll()
	if err := a.local.Connect("stable", "/bin/sh", 80, 24); err != nil {
		t.Fatal(err)
	}
	first, err := a.OpenDesktopWorkspace(ctx)
	if err != nil || len(first.Sessions) != 1 {
		t.Fatal(first, err)
	}
	pids := a.local.RootPIDs()
	if err := a.SaveDesktopWorkspace(ctx, first.Epoch, 1, `{"activeId":"stable"}`); err != nil {
		t.Fatal(err)
	}
	reloaded, err := a.OpenDesktopWorkspace(ctx)
	if err != nil || reloaded.Layout != `{"activeId":"stable"}` || len(reloaded.Sessions) != 1 || reloaded.Sessions[0].CreatedAt != first.Sessions[0].CreatedAt {
		t.Fatal(reloaded, err)
	}
	if _, err := a.AttachDesktopSession("stable"); err != nil {
		t.Fatal(err)
	}
	created := first.Sessions[0].CreatedAt
	if status, err := a.DesktopRecoveryStatus(ctx, "stable", "local", created); err != nil || status != "connected" {
		t.Fatal(status, err)
	}
	if _, err := a.DesktopRecoveryStatus(ctx, "stable", "local", created+1); err == nil {
		t.Fatal("accepted a reused session ID")
	}
	if _, err := a.DesktopRecoveryStatus(windowContext("terminal-stable"), "stable", "local", created); err == nil {
		t.Fatal("non-owner allowed to recover")
	}
	if next := a.local.RootPIDs(); len(next) != 1 || len(pids) != 1 || next[0] != pids[0] {
		t.Fatal("different shell", next, pids)
	}
	if err := a.local.Disconnect("stable"); err != nil {
		t.Fatal(err)
	}
	if status, err := a.DesktopRecoveryStatus(ctx, "stable", "local", created); err != nil || status != "closed" {
		t.Fatal(status, err)
	}
	vault := a.vault
	a.vault = nil
	if status, err := a.DesktopRecoveryStatus(ctx, "stable", "local", created); err == nil || status == "closed" {
		t.Fatal("lock misidentified as a closed session")
	}
	a.vault = vault
	if ended, err := a.OpenDesktopWorkspace(ctx); err != nil || len(ended.Sessions) != 0 {
		t.Fatal("resurrected a closed tab", err)
	}
}
