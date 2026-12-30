package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/cryptox"
	"ding-ssh/internal/models"
	"ding-ssh/internal/recording"
	"ding-ssh/internal/store"
	"github.com/zalando/go-keyring"
)

func testAuth(a *App, allow *bool) {
	var material []byte
	available := func() bool { return true }
	verify := func(string) error {
		if !*allow {
			return cryptox.ErrLocked
		}
		return nil
	}
	a.auth = deviceAuthenticator{
		Available: available, QuickAvailable: available, Verify: verify,
		Store:  func(key []byte) error { material = bytes.Clone(key); return nil },
		Load:   func(reason string) ([]byte, error) { return bytes.Clone(material), verify(reason) },
		Delete: func() error { clear(material); material = nil; return nil },
	}
}

func TestOptionalMasterAndDeviceAuthorization(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	a, service := recordingApp(t, dir)
	if st := a.GetSecurityStatus(); !st.SetupRequired || !st.CanSkipSetup || st.Unlocked {
		t.Fatalf("unexpected first launch: %+v", st)
	}
	if err := a.SkipMasterSetup(); err != nil {
		t.Fatal(err)
	}
	c, err := a.SaveCredential(models.Credential{Name: "local", Password: "saved-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if val, err := a.RevealSecret("credential", c.ID, "password", ""); err == nil || val != "" {
		t.Fatal("no system verification available")
	}
	allow := true
	testAuth(a, &allow)
	if val, err := a.RevealSecret("credential", c.ID, "password", ""); err != nil || val != "saved-secret" {
		t.Fatal("authorized reveal failed", err)
	}
	allow = false
	if _, err := a.RevealSecret("credential", c.ID, "password", ""); err == nil {
		t.Fatal("stale device confirmation reused")
	}
	if _, err := a.SetIdleLockMinutes(1); err == nil {
		t.Fatal("enabled idle lock without password")
	}
	if _, err := a.ExportConfig(""); err == nil {
		t.Fatal("export without master password")
	}
	if _, err := a.ImportConfig("", true, ""); err == nil {
		t.Fatal("import without master password")
	}
	cfg := a.recordings.Settings().Config
	cfg.Enabled, cfg.Directory = true, recording.ChooseDirectory(t.TempDir())
	if err := service.Configure(cfg, "", ""); err == nil {
		t.Fatal("enabled encrypted capture without password")
	}
	cfg.Format = "plain"
	if _, err := service.AuthorizePlain(cfg, false, ""); err == nil {
		t.Fatal("missing risk consent")
	}
	token, err := service.AuthorizePlain(cfg, true, "")
	if err != nil {
		t.Fatal(err)
	}
	a.shutdown()
	a, service = recordingApp(t, dir)
	if st := a.GetSecurityStatus(); st.SetupRequired || st.NeedsUnlock || !st.Unlocked || st.MasterPasswordEnabled {
		t.Fatalf("skipped choice not persisted: %+v", st)
	}
	if err := service.Configure(cfg, token, ""); err == nil {
		t.Fatal("prior approval survived restart")
	}
	token, err = service.AuthorizePlain(cfg, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.EnableWithRecovery("first"); err != nil {
		t.Fatal(err)
	}
	if err := service.Configure(cfg, token, ""); err == nil {
		t.Fatal("approval survived enrollment")
	}
	if _, err := service.AuthorizePlain(cfg, true, ""); err == nil {
		t.Fatal("plain capture no longer verifies password")
	}
	if val, err := a.RevealSecret("credential", c.ID, "password", "first"); err != nil || val != "saved-secret" {
		t.Fatal("lost saved field after enrollment", err)
	}
}

func TestNoKeyringTemporaryConnectionsOnly(t *testing.T) {
	// A normal desktop profile with a simulated unavailable keychain. Never
	// start a real desktop or use the actual config directory in this test.
	t.Setenv(appdir.EnvDevConfigDir, "")
	keyring.MockInitWithError(errors.New("keychain unavailable"))
	t.Cleanup(keyring.MockInit)
	dir := t.TempDir()
	v, err := cryptox.OpenVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &App{db: db, vault: v, store: store.NewSQLiteStore(db), credentials: store.NewSQLiteCredentialStore(db)}
	app.attachCipher()
	allow := false
	testAuth(app, &allow)
	if err := app.SkipMasterSetup(); err != nil {
		t.Fatal(err)
	}
	if app.GetSecurityStatus().CanStoreSecrets {
		t.Fatal("claimed storage without a keyring")
	}
	if _, err := app.SaveServer(models.ServerNode{Host: "localhost", Name: "no password"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCredential(models.Credential{Name: "no", Password: "sensitive"}); err == nil {
		t.Fatal("saved sensitive data")
	}
	if _, err := app.SaveServer(models.ServerNode{Host: "localhost", KeyContent: "sensitive"}); err == nil {
		t.Fatal("saved private key")
	}
	if _, err := app.EnableWithRecovery("secure"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCredential(models.Credential{Name: "yes", Password: "ok"}); err != nil {
		t.Fatal(err)
	}
	if err := app.DisableMasterPassword("secure"); err == nil || !app.GetSecurityStatus().MasterPasswordEnabled {
		t.Fatal("disabled protection without working keychain")
	}
	if _, err := os.Stat(filepath.Join(dir, ".master.key")); !os.IsNotExist(err) {
		t.Fatal("file key was provisioned")
	}
}

func TestRecoveryAndShortcutBoundaries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	a, service := recordingApp(t, dir)
	code, err := a.EnableWithRecovery("initial")
	if err != nil || !recoveryFileFormat.MatchString(code) {
		t.Fatal("no recovery code", err)
	}
	c, err := a.SaveCredential(models.Credential{Name: "user", Password: "credential data"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := a.recordings.Settings().Config
	cfg.Enabled, cfg.Directory = true, recording.ChooseDirectory(t.TempDir())
	if err := service.Configure(cfg, "", "initial"); err != nil {
		t.Fatal(err)
	}
	allow := true
	testAuth(a, &allow)
	if err := a.SetQuickUnlock("initial", true); err != nil {
		t.Fatal(err)
	}
	shortcut := a.auth
	a.shutdown()
	a, service = recordingApp(t, dir)
	a.auth = shortcut
	allow = false
	if a.QuickUnlock() == nil || a.GetSecurityStatus().Unlocked {
		t.Fatal("accepted canceled prompt")
	}
	allow = true
	if err := a.QuickUnlock(); err != nil || !a.recordings.Settings().Unlocked {
		t.Fatal("shortcut failed to resume authorized capture", err)
	}
	if _, err := a.RevealSecret("credential", c.ID, "password", ""); err == nil {
		t.Fatal("quick unlock revealed password")
	}
	if _, err := a.RegenerateRecoveryCode(""); err == nil {
		t.Fatal("quick unlock issued code")
	}
	if _, err := a.RegenerateRecoveryCode("initial"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ResetWithRecoveryCode(code, "new"); err == nil {
		t.Fatal("obsolete code accepted")
	}
	code, err = a.RegenerateRecoveryCode("initial")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DisableMasterPassword(""); err == nil {
		t.Fatal("shortcut disabled password")
	}
	if err := a.ChangeMasterPassword("", "next"); err == nil {
		t.Fatal("shortcut changed password")
	}
	if _, err := a.RevealSecret("credential", c.ID, "password", "initial"); err != nil {
		t.Fatal(err)
	}
	minutes := 1
	a.updateIdleLock(&minutes, false)
	a.idle.mu.Lock()
	a.idle.state.Deadline = time.Now().UnixMilli() - 1
	a.idle.mu.Unlock()
	if !a.idleLocked() {
		t.Fatal("expected idle lock")
	}
	if _, err := a.ResetWithRecoveryCode("initial", "new"); err == nil || !a.idleLocked() {
		t.Fatal("reset without recovery code")
	}
	next, err := a.ResetWithRecoveryCode(strings.ToLower(strings.ReplaceAll(code, "-", " ")), "new")
	if err != nil || next == code || !recoveryFileFormat.MatchString(next) || a.idleLocked() {
		t.Fatal("idle recovery failed", err)
	}
	if a.GetSecurityStatus().QuickUnlockEnabled || a.QuickUnlock() == nil {
		t.Fatal("shortcut survived reset")
	}
	if _, err := a.ResetWithRecoveryCode(code, "another"); err == nil {
		t.Fatal("used code accepted")
	}
	if val, err := a.RevealSecret("credential", c.ID, "password", "new"); err != nil || val != "credential data" {
		t.Fatal("credential lost", err)
	}
	if !a.recordings.Settings().Unlocked {
		t.Fatal("recording was not resumed")
	}
	if _, err := service.AuthorizePlain(cfg, true, ""); err == nil {
		t.Fatal("invalid plain config")
	}
}

func TestDisableRollsBackAndPreservesEncryptedHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	a, service := recordingApp(t, dir)
	code, err := a.EnableWithRecovery("original")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.SetIdleLockMinutes(3); err != nil {
		t.Fatal(err)
	}
	cfg := a.recordings.Settings().Config
	cfg.Enabled, cfg.Directory = true, recording.ChooseDirectory(t.TempDir())
	if err = service.Configure(cfg, "", "original"); err != nil {
		t.Fatal(err)
	}
	rec := a.recordings
	active := rec.Begin(recording.Terminal{SessionID: "active", Kind: "ssh"})
	active.Output([]byte("encrypted history\r\n"))
	id := rec.States()["active"].ID
	if id == "" {
		t.Fatal("no writer")
	}
	if _, err = a.db.Exec("CREATE TRIGGER fail_disable BEFORE UPDATE ON recording_settings BEGIN SELECT RAISE(ABORT, 'fixture'); END"); err != nil {
		t.Fatal(err)
	}
	if err = a.DisableMasterPassword("original"); err == nil {
		t.Fatal("ignored settings write failure")
	}
	if !rec.Settings().Enabled || !rec.Settings().Unlocked || rec.States()["active"].ID != id || a.vault.VerifyRecoveryCode(code) != nil || a.GetIdleLockState().Minutes != 3 {
		t.Fatal("failed migration damaged recording, lock or recovery")
	}
	if _, err = a.db.Exec("DROP TRIGGER fail_disable"); err != nil {
		t.Fatal(err)
	}
	if err = a.DisableMasterPassword("original"); err != nil {
		t.Fatal(err)
	}
	if st := a.GetSecurityStatus(); st.MasterPasswordEnabled || st.RecoveryEnabled || !st.Unlocked || rec.Settings().Enabled || rec.Settings().Unlocked || a.GetIdleLockState().Minutes != 0 {
		t.Fatal("disable left protected operations active")
	}
	active.Output([]byte("after disable"))
	active.Close(true)
	a.shutdown()
	a, service = recordingApp(t, dir)
	if a.recordings.Settings().Enabled {
		t.Fatal("recording silently restarted")
	}
	if _, err := service.OpenPlayback(t.Context(), id, "original", ""); err == nil {
		t.Fatal("unprotected playback")
	}
	if _, err := a.ResetWithRecoveryCode(code, "replacement"); err == nil {
		t.Fatal("disabled master revived")
	}
	if _, err := a.EnableWithRecovery("new"); err != nil {
		t.Fatal(err)
	}
	if a.recordings.Settings().Enabled {
		t.Fatal("reenabling master started recording")
	}
	player, err := service.OpenPlayback(t.Context(), id, "new", "")
	if err != nil {
		t.Fatal(err)
	}
	page, err := service.Read(player.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	var output []byte
	for _, e := range page.Events {
		output = append(output, e.Data...)
	}
	if !bytes.Contains(output, []byte("encrypted history")) || bytes.Contains(output, []byte("after disable")) {
		t.Fatal("wrong recorded data")
	}
	if err := a.DisableMasterPassword("new"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Read(player.Token, true); err == nil {
		t.Fatal("playback survived disabling master")
	}
}

func TestUpgradeFrom125RecoveryAndReopen(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	// v1.2.5 derived the field key directly and did not have any envelopes.
	salt := bytes.Repeat([]byte{5}, 16)
	key := cryptox.DeriveKey("old", salt)
	verifier, err := cryptox.Encrypt(key, "ding-ssh-ok")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"masterPasswordEnabled": true, "saltB64": base64.StdEncoding.EncodeToString(salt), "verifierB64": verifier, "migratedAt": 1})
	if err = os.WriteFile(filepath.Join(dir, "security.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	sealed, err := cryptox.Encrypt(key, "legacy-secret")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(store.DefaultSQLitePath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO servers(id,name,host,password) VALUES ('legacy','old','localhost',?)", sealed); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	a, _ := recordingApp(t, dir)
	if st := a.GetSecurityStatus(); !st.NeedsUnlock || st.RecoveryEnabled || st.SetupRequired || st.CanSkipSetup {
		t.Fatalf("incorrect legacy guide %+v", st)
	}
	if _, err = a.RegenerateRecoveryCode("old"); err == nil {
		t.Fatal("enrollment on locked profile")
	}
	if err = a.UnlockWithMasterPassword("old"); err != nil {
		t.Fatal(err)
	}
	code, err := a.RegenerateRecoveryCode("old")
	if err != nil || !a.GetSecurityStatus().RecoveryEnabled {
		t.Fatal("enrollment failed", err)
	}
	if err = a.ChangeMasterPassword("old", "changed"); err != nil {
		t.Fatal(err)
	}
	a.shutdown()
	a, _ = recordingApp(t, dir)
	next, err := a.ResetWithRecoveryCode(code, "reset")
	if err != nil || next == code {
		t.Fatal("reset failed", err)
	}
	a.shutdown()
	a, _ = recordingApp(t, dir)
	if a.UnlockWithMasterPassword("changed") == nil {
		t.Fatal("old master accepted")
	}
	if err = a.UnlockWithMasterPassword("reset"); err != nil {
		t.Fatal(err)
	}
	if val, err := a.RevealSecret("server", "legacy", "password", "reset"); err != nil || val != "legacy-secret" {
		t.Fatal("lost 1.2.5 data", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "security.json"))
	if err != nil || bytes.Contains(data, []byte(code)) || bytes.Contains(data, []byte(next)) || bytes.Contains(data, []byte("legacy-secret")) {
		t.Fatal("unsafe metadata", err)
	}
}

func TestServerRequiresPasswordAndCodeOnlyRecovery(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	a := NewApp(DebugBoot{})
	web := NewWebFacade(a, false)
	a.startup(context.Background())
	defer a.shutdown()
	st := web.GetSecurityStatus()
	if !st.ServerMode || st.CanSkipSetup || !st.SetupRequired || web.SkipMasterSetup() == nil {
		t.Fatalf("server setup bypass %+v", st)
	}
	code, err := web.EnableWithRecovery("initial")
	if err != nil {
		t.Fatal(err)
	}
	if web.DisableMasterPassword("initial") == nil || web.SetQuickUnlock("initial", true) == nil || web.QuickUnlock() == nil {
		t.Fatal("desktop method succeeded on server")
	}
	if next, err := web.ResetWithRecoveryCode(code, "replacement"); err != nil || next == code {
		t.Fatal("server reset", err)
	}
}

func TestRecoveryFileIsPrivateAndExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code.txt")
	if err := writeRecoveryFile(path, "fixture"); err != nil {
		t.Fatal(err)
	}
	if err := writeRecoveryFile(path, "replacement"); err == nil {
		t.Fatal("overwrote existing file")
	}
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		t.Fatal("insecure permissions", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "fixture\n" {
		t.Fatal("file changed", err)
	}
}

func TestMissingLegacyMetadataDoesNotCreateUnrelatedKey(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	db, err := store.OpenSQLite(store.DefaultSQLitePath())
	if err != nil {
		t.Fatal(err)
	}
	const secret = "enc1:synthetic"
	if _, err := db.Exec("INSERT INTO credentials(id,name,password) VALUES ('old','saved',?)", secret); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	a := NewApp(DebugBoot{})
	a.startup(context.Background())
	defer a.shutdown()
	if a.GetSecurityStatus().InitializationError == "" || a.SkipMasterSetup() == nil {
		t.Fatal("opened a damaged profile")
	}
	if _, err := a.EnableWithRecovery("new"); err == nil {
		t.Fatal("overwrote missing profile")
	}
	for _, name := range []string{"security.json", ".master.key"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected replacement of %s", name)
		}
	}
}

// Leave the real journal on disk at each edge of the SQL commit. The next
// application startup must choose exactly the metadata that opens the rows.
func TestRestartDuringMasterRotation(t *testing.T) {
	for _, committed := range []bool{false, true} {
		name, expected := "before-commit", "original"
		if committed {
			name, expected = "after-commit", "replacement"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv(appdir.EnvDevConfigDir, dir)
			a, _ := recordingApp(t, dir)
			code, err := a.EnableWithRecovery("original")
			if err != nil {
				t.Fatal(err)
			}
			cred, err := a.SaveCredential(models.Credential{Name: "test", Password: "saved-before-rotation"})
			if err != nil {
				t.Fatal(err)
			}
			stop := errors.New("simulated process stop")
			func() {
				defer func() {
					if got := recover(); got != stop {
						t.Fatalf("unexpected interruption: %v", got)
					}
				}()
				_, _, err := a.vault.ChangeMasterPasswordWithMigration("original", "replacement", func(old, next []byte) error {
					if committed {
						if err := a.migrateVaultKey(old, next); err != nil {
							return err
						}
					}
					panic(stop)
				})
				t.Fatalf("missing interruption: %v", err)
			}()
			a.shutdown()
			path := filepath.Join(dir, "security.migration.json")
			if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte(code)) || bytes.Contains(data, []byte("saved-before-rotation")) {
				t.Fatal("missing or unsafe journal", err)
			}
			a, _ = recordingApp(t, dir)
			if err := a.UnlockWithMasterPassword(expected); err != nil {
				t.Fatal(err)
			}
			if got, err := a.RevealSecret("credential", cred.ID, "password", expected); err != nil || got != "saved-before-rotation" {
				t.Fatal("did not restore matching secret", err)
			}
			if err := a.vault.VerifyRecoveryCode(code); err != nil {
				t.Fatal("lost original recovery code", err)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("journal not cleared", err)
			}
		})
	}
}
