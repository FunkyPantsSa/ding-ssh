package apphost

import (
	"testing"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/cryptox"
)

func TestDesktopIdleLock(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	vault, err := cryptox.OpenVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{vault: vault}
	defer a.idle.stop()
	if _, err = a.SetIdleLockMinutes(1); err == nil {
		t.Fatal("missing master password")
	}
	const password = "test-only-pass"
	if _, _, err = vault.EnableMasterPassword(password); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{-1, 1441} {
		if _, err = a.SetIdleLockMinutes(n); err == nil {
			t.Fatalf("accepted %d", n)
		}
	}
	initial, err := a.SetIdleLockMinutes(1)
	if err != nil || initial.Deadline <= time.Now().UnixMilli() {
		t.Fatalf("%+v %v", initial, err)
	}
	a.idle.mu.Lock()
	a.idle.state.Deadline = time.Now().UnixMilli() - 1
	a.idle.mu.Unlock()
	locked := a.ReportWorkspaceActivity()
	if !locked.Locked || locked.Revision <= initial.Revision {
		t.Fatal("late input bypassed lock")
	}
	if _, err = a.SetIdleLockMinutes(0); err == nil {
		t.Fatal("disabled while locked")
	}
	if err = a.UnlockWithMasterPassword("wrong"); err == nil || !a.idleLocked() {
		t.Fatal("bad password accepted")
	}
	if err = a.UnlockWithMasterPassword(password); err != nil || a.idleLocked() {
		t.Fatalf("unlock: %v", err)
	}
	reopened, err := cryptox.OpenVault(dir)
	if err != nil || reopened.IdleLockMinutes() != 1 {
		t.Fatalf("preference not persisted: %v", err)
	}
	if _, _, err = vault.DisableMasterPassword(password); err != nil {
		t.Fatal(err)
	}
	a.resumeIdleLock()
	if state := a.ReportWorkspaceActivity(); state.Minutes != 0 || state.Deadline != 0 {
		t.Fatal(state)
	}
}
