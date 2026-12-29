package apphost

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/cryptox"
	"ding-ssh/internal/recording"
	"ding-ssh/internal/store"
)

// A real temporary SQLite profile, without requiring a native desktop window.
func recordingApp(t *testing.T, dir string) (*App, *RecordingService) {
	t.Helper()
	app := NewApp(DebugBoot{})
	app.startup(context.Background())
	st, err := store.NewRecordingStore(app.db, dir)
	if err != nil {
		t.Fatal(err)
	}
	app.recordings, err = recording.NewService(st, filepath.Join(dir, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if app.db != nil {
			app.shutdown()
		}
	})
	return app, NewRecordingService(app)
}

func TestRecordingMasterRotationAndLegacyPlayback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	app, service := recordingApp(t, dir)
	const first, second, original = "first-master", "second-master", "legacy-recording-password"
	if err := app.EnableMasterPassword(first); err != nil {
		t.Fatal(err)
	}
	cfg := app.recordings.Settings().Config
	cfg.Enabled = true
	cfg.Directory = recording.ChooseDirectory(t.TempDir())
	if err := service.Configure(cfg, "", "wrong"); !errors.Is(err, cryptox.ErrBadPassword) {
		t.Fatalf("unverified enable: %v", err)
	}
	if err := service.Configure(cfg, "", first); err != nil {
		t.Fatal(err)
	}
	rec := app.recordings
	term := recording.Terminal{SessionID: "test", Kind: "ssh", Target: "fixture", Name: "fixture"}
	c := rec.Begin(term)
	c.Output([]byte("before change\r\n"))
	before := rec.States()["test"].ID
	if err := app.ChangeMasterPassword(first, second); err != nil {
		t.Fatal(err)
	}
	after := rec.States()["test"].ID
	if before == "" || after == "" || before == after {
		t.Fatal("active recording was not renewed on master change")
	}
	c.Output([]byte("after change\r\n"))
	c.Close(true)
	rec.ScreenLock(true)
	rec.ScreenLock(false)
	if err := service.Unlock(first); !errors.Is(err, cryptox.ErrBadPassword) {
		t.Fatalf("unlocked using old master: %v", err)
	}
	if err := service.Unlock(second); err != nil {
		t.Fatal(err)
	}
	app.shutdown()

	// Produce an independent recording just like older versions did.
	app, service = recordingApp(t, dir)
	rec = app.recordings
	if _, err := service.OpenPlayback(t.Context(), before, second, ""); err == nil {
		t.Fatal("opened while locked")
	}
	if err := app.UnlockWithMasterPassword(second); err != nil || !rec.Settings().Unlocked {
		t.Fatalf("recordings did not resume: %v", err)
	}
	for _, tc := range []struct{ id, password, text string }{
		{before, first, "before change"}, {after, second, "after change"},
	} {
		// Raw portable playback uses the master in effect at capture time.
		raw, err := rec.Open(tc.id, tc.password)
		if err != nil {
			t.Fatal(err)
		}
		rec.ClosePlayer(raw.Token)
		if _, err := service.OpenPlayback(t.Context(), tc.id, "", ""); err == nil {
			t.Fatal("empty master accepted")
		}
		if _, err := service.OpenPlayback(t.Context(), tc.id, first, tc.password); !errors.Is(err, cryptox.ErrBadPassword) {
			t.Fatalf("old master bypassed current verification: %v", err)
		}
		p, err := service.OpenPlayback(t.Context(), tc.id, second, "")
		if err != nil {
			t.Fatal(err)
		}
		page, err := rec.Read(p.Token, false)
		rec.ClosePlayer(p.Token)
		var output []byte
		for _, e := range page.Events {
			output = append(output, e.Data...)
		}
		if err != nil || !bytes.Contains(output, []byte(tc.text)) {
			t.Fatalf("missing playback after restart: %v", err)
		}
	}

	if err := rec.Change(recording.Change{Config: cfg, Password: original, Confirmation: original}); err != nil {
		t.Fatal(err)
	}
	c = rec.Begin(term)
	c.Output([]byte("legacy\r\n"))
	old := rec.States()["test"].ID
	c.Close(true)
	app.shutdown()
	app, service = recordingApp(t, dir)
	if err := app.UnlockWithMasterPassword(second); err != nil {
		t.Fatal(err)
	}
	if _, err := service.OpenPlayback(t.Context(), old, original, ""); err == nil {
		t.Fatal("legacy file password authenticated the user")
	}
	if _, err := service.OpenPlayback(t.Context(), old, second, ""); err == nil {
		t.Fatal("legacy recording should require original key once")
	}
	p, err := service.OpenPlayback(t.Context(), old, second, original)
	if err != nil {
		t.Fatal(err)
	}
	app.recordings.ClosePlayer(p.Token)
	app.shutdown()
	app, service = recordingApp(t, dir)
	if err := app.UnlockWithMasterPassword(second); err != nil {
		t.Fatal(err)
	}
	if _, err := service.OpenPlayback(t.Context(), old, second, ""); err != nil {
		t.Fatalf("legacy key not remembered: %v", err)
	}
	meta, err := os.ReadFile(filepath.Join(dir, "security.json"))
	if err != nil || bytes.Contains(meta, []byte(first)) || bytes.Contains(meta, []byte(second)) || bytes.Contains(meta, []byte(original)) ||
		!bytes.Contains(meta, []byte(`"recordingKeys": "enc1:`)) {
		t.Fatal("recording index must be encrypted")
	}
}
