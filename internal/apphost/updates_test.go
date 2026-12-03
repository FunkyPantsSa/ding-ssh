package apphost

import (
	"context"
	"ding-ssh/internal/updater"
	"testing"
)

func TestFailedUpdateCheckClearsPreviousAuthorization(t *testing.T) {
	old := updater.BuildCommit
	t.Cleanup(func() { updater.BuildCommit = old })
	updater.BuildCommit = "91cab483a098436703ae1d6ff6727254b90c669b"
	a := &App{ctx: context.Background()}
	a.updates.manifest = &updater.Manifest{Channel: "dev"}
	// This must fail before any network request, and invalidate an earlier check.
	if _, err := a.CheckUpdateWithProxy("dev", true, "http://invalid.example/"); err == nil {
		t.Fatal("accepted an invalid acceleration source")
	}
	if a.updates.manifest != nil || a.updates.busy {
		t.Fatal("failed check retained a stale authorization or busy state")
	}
	if err := a.DownloadUpdate(false); err == nil {
		t.Fatal("download remained authorized after a failed check")
	}
}

func TestUpdateCheckCannotReplaceActiveDownloadOrPendingInstall(t *testing.T) {
	for _, pending := range []bool{false, true} {
		a := &App{}
		previous := &updater.Manifest{Channel: "dev"}
		a.updates.manifest = previous
		if pending {
			a.updates.source = "pending-package"
		} else {
			a.updates.busy = true
		}
		if _, err := a.CheckUpdateWithProxy("main", true, "https://example.com/"); err == nil {
			t.Fatal("replaced an active update")
		}
		if a.updates.manifest != previous {
			t.Fatal("changed an active update's manifest")
		}
	}
}

func TestUpdateUsesExplicitBuildCommit(t *testing.T) {
	old := updater.BuildCommit
	t.Cleanup(func() { updater.BuildCommit = old })
	updater.BuildCommit = "91cab483a098436703ae1d6ff6727254b90c669b"
	if got := currentUpdateCommit(); got != updater.BuildCommit {
		t.Fatalf("current commit = %q, want injected commit %q", got, updater.BuildCommit)
	}
}
