package apphost

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/debugsrv"
	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"
	"ding-ssh/internal/recording"
	"ding-ssh/internal/store"
)

func TestRecordingIsIndependentOfLogsAndDiagnostics(t *testing.T) {
	base := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, base)
	logDir := filepath.Join(base, "logs")
	logx.SetLogDirForTest(logDir)
	beforeLevel, beforeConsole, beforeFile := logx.Level(), logx.Enabled(), logx.FileEnabled()
	_ = logx.SetFileEnabled(false)
	t.Cleanup(func() {
		_ = logx.SetFileEnabled(false)
		logx.SetLogDirForTest("")
		logx.SetLevel(beforeLevel)
		logx.SetEnabled(beforeConsole)
		_ = logx.SetFileEnabled(beforeFile)
	})
	logx.SetLevel("debug")
	logx.SetEnabled(false)
	if err := logx.SetFileEnabled(true); err != nil {
		t.Fatal(err)
	}

	db, err := store.OpenSQLite(filepath.Join(base, "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	legacy := store.NewSQLiteSettingsStore(db)
	if err := legacy.Save(models.Settings{LogTraceTabs: []string{"fixture"}, LogToFile: true, LogLevel: "debug"}); err != nil {
		t.Fatal(err)
	}
	prefs, err := store.NewRecordingStore(db, base)
	if err != nil {
		t.Fatal(err)
	}
	s, err := recording.NewService(prefs, logDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Shutdown)
	host := &App{recordings: s, settings: legacy}
	host.setTraceTabs([]string{"fixture"})
	hub := debugsrv.NewHub()
	host.debugEvents.Store(hub)
	publish, release := host.bindTerminalOutput("fixture")
	defer release()
	c := s.Begin(recording.Terminal{SessionID: "fixture", Kind: "local", Name: "Log QA"})
	send := func(text string) {
		c.Output([]byte(text + "\r\n"))
		publish([]byte(text))
	}
	send("before-recording-log-sample")
	if lib, err := s.Library(); err != nil || s.Settings().Enabled || len(lib.Entries) != 0 {
		t.Fatalf("legacy logging enabled recording: %+v %v", lib, err)
	}

	cfg := s.Settings().Config
	cfg.Enabled, cfg.Directory = true, recording.ChooseDirectory(base)
	const pwd = "separate-from-log-fixture"
	if err := s.Change(recording.Change{Config: cfg, Password: pwd, Confirmation: pwd}); err != nil {
		t.Fatal(err)
	}
	send("active-recorded-log-excluded")
	if err := s.Pause([]string{"fixture"}, true); err != nil {
		t.Fatal(err)
	}
	send("paused-excluded-everywhere")
	if events := hub.Recent(10, "ssh.output"); len(events) != 1 {
		t.Fatalf("recording or pause leaked output to debug subscribers: got %d events, want one pre-recording event", len(events))
	}
	if err := s.Pause([]string{"fixture"}, false); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(logDir, "*.log"))
	if err != nil || len(files) == 0 {
		t.Fatalf("missing app log: %v", err)
	}
	var logs bytes.Buffer
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		logs.Write(data)
	}
	for _, secret := range []string{"active-recorded-log-excluded", "paused-excluded-everywhere"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("%q reached runtime logs", secret)
		}
	}
	if !strings.Contains(logs.String(), "before-recording-log-sample") {
		t.Fatal("legacy trace fixture did not write before enabling recording")
	}
	if err := logx.SetFileEnabled(false); err != nil {
		t.Fatal(err)
	}
	send("recorded-with-file-log-off")
	c.Close(true)

	cleared := host.ClearLogs()
	if cleared["error"] != nil || cleared["removed"] == 0 {
		t.Fatalf("clear log fixture: %+v", cleared)
	}
	var blob bytes.Buffer
	archive := zip.NewWriter(&blob)
	if err := host.writeDiagnostics(archive, logDir); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(blob.Bytes()), int64(blob.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range reader.File {
		data, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(data)
		data.Close()
		if err != nil || bytes.Contains(raw, []byte("paused-excluded-everywhere")) || bytes.Contains(raw, []byte("active-recorded-log-excluded")) {
			t.Fatalf("diagnostics includes terminal contents in %s: %v", entry.Name, err)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	var lib recording.Library
	for time.Now().Before(deadline) {
		lib, err = s.Library()
		if err != nil {
			t.Fatal(err)
		}
		if len(lib.Entries) == 1 && lib.Active == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(lib.Entries) != 1 || lib.Active != 0 {
		t.Fatal("recorded data did not seal")
	}
	player, err := s.Open(lib.Entries[0].ID, pwd)
	if err != nil {
		t.Fatal(err)
	}
	defer s.ClosePlayer(player.Token)
	page, err := s.Read(player.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for _, e := range page.Events {
		output.Write(e.Data)
	}
	if !strings.Contains(output.String(), "recorded-with-file-log-off") || strings.Contains(output.String(), "paused-excluded-everywhere") {
		t.Fatalf("recording was not independent of logging: %q", output.String())
	}
}
