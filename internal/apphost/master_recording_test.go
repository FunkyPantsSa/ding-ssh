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
	rec.SystemLock(8, true)
	rec.SystemLock(8, false)
	if !rec.Settings().Unlocked {
		t.Fatal("rotated recording key was not restored")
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

func TestEncryptedRecordingResumesAfterWake(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	app, service := recordingApp(t, dir)
	const master = "wake-master"
	if err := app.EnableMasterPassword(master); err != nil {
		t.Fatal(err)
	}
	rec := app.recordings
	cfg := rec.Settings().Config
	cfg.Enabled, cfg.Directory = true, recording.ChooseDirectory(t.TempDir())
	if err := service.Configure(cfg, "", master); err != nil {
		t.Fatal(err)
	}
	active := rec.Begin(recording.Terminal{SessionID: "active", Kind: "ssh"})
	paused := rec.Begin(recording.Terminal{SessionID: "paused", Kind: "local"})
	if err := service.Pause([]string{"paused"}, true); err != nil {
		t.Fatal(err)
	}
	active.Output([]byte("before sleep\r\n"))
	before := rec.States()["active"].ID
	rec.SystemLock(1, true)
	rec.SystemLock(8, true)
	active.Output([]byte("private during sleep"))
	rec.SystemLock(1, false)
	if rec.Settings().Unlocked || rec.States()["active"].Status != "locked" {
		t.Fatal("resumed while screen was still locked")
	}
	rec.SystemLock(8, false)
	after := rec.States()["active"]
	if !rec.Settings().Unlocked || after.Status != "recording" || after.ID == before || rec.States()["paused"].Status != "paused" {
		t.Fatalf("wrong states after wake: %+v", rec.States())
	}
	active.Output([]byte("after wake\r\n"))
	active.Close(true)
	paused.Close(true)
	// Reopen the actual files after all asynchronous writers have drained.
	app.shutdown()
	app, service = recordingApp(t, dir)
	rec = app.recordings
	rec.SystemLock(1, true)
	rec.SystemLock(1, false)
	if rec.Settings().Unlocked {
		t.Fatal("wake bypassed startup authentication")
	}
	rec.SystemLock(2, true)
	if err := app.UnlockWithMasterPassword(master); err != nil {
		t.Fatal(err)
	}
	if rec.Settings().Unlocked {
		t.Fatal("writer resumed before system unlock")
	}
	rec.SystemLock(2, false)
	if !rec.Settings().Unlocked {
		t.Fatal("lost workspace authentication while screen was locked")
	}
	for id, expected := range map[string]string{before: "before sleep", after.ID: "after wake"} {
		if _, err := service.OpenPlayback(t.Context(), id, "", ""); err == nil {
			t.Fatal("automatic writer recovery bypassed playback authentication")
		}
		if _, err := service.OpenPlayback(t.Context(), id, "wrong", ""); !errors.Is(err, cryptox.ErrBadPassword) {
			t.Fatalf("wrong master password: %v", err)
		}
		player, err := service.OpenPlayback(t.Context(), id, master, "")
		if err != nil {
			t.Fatal(err)
		}
		if id == after.ID && player.Metadata.Previous != before {
			t.Fatal("resumed capture lost the previous recording")
		}
		page, err := rec.Read(player.Token, false)
		if err != nil {
			t.Fatal(err)
		}
		var out []byte
		for _, event := range page.Events {
			out = append(out, event.Data...)
		}
		if !bytes.Contains(out, []byte(expected)) || bytes.Contains(out, []byte("private")) {
			t.Fatalf("bad capture: %q", out)
		}
		rec.SystemLock(4, true)
		rec.SystemLock(4, false)
		if _, err := rec.Read(player.Token, false); !errors.Is(err, recording.ErrLocked) {
			t.Fatalf("old playback token survived wake: %v", err)
		}
	}
}
