package apphost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/cryptox"
	"ding-ssh/internal/models"
	"ding-ssh/internal/store"
)

func TestLegacySetupAndRedactedLogins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(appdir.EnvDevConfigDir, dir)
	const master = "test-master-密码"
	const stored = "enc1:literal password"
	const key = "embedded-key-fixture"
	// Simulate upgrading a profile with an automatically unlocked file key.
	legacy, err := cryptox.OpenVault(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(store.DefaultSQLitePath())
	if err != nil {
		t.Fatal(err)
	}
	old := store.NewSQLiteCredentialStore(db)
	old.SetCipher(legacy)
	if err := old.Save(models.Credential{ID: "cred", Name: "test", AuthType: "privateKey", Password: stored, KeyContent: key}); err != nil {
		t.Fatal(err)
	}
	var oldCipher string
	if err := db.QueryRow("SELECT password FROM credentials WHERE id='cred'").Scan(&oldCipher); err != nil || oldCipher == stored {
		t.Fatalf("legacy seal: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	app := NewApp(DebugBoot{})
	app.startup(context.Background())
	defer app.shutdown()
	if status := app.GetSecurityStatus(); status.Unlocked || !status.NeedsUnlock || status.MasterPasswordEnabled || status.InitializationError != "" {
		t.Fatalf("setup not required: %+v", status)
	}
	if len(app.GetCredentials()) != 0 || app.ensureUnlocked() == nil {
		t.Fatal("accessible before setup")
	}
	if _, err := app.SaveServer(models.ServerNode{Host: "localhost"}); err == nil {
		t.Fatal("saved before setup")
	}
	if err := app.EnableMasterPassword("  "); err == nil {
		t.Fatal("blank master password accepted")
	}
	if err := app.EnableMasterPassword(master); err != nil {
		t.Fatal(err)
	}
	if err := app.DisableMasterPassword("incorrect"); err == nil {
		t.Fatal("disabled password without verifying it")
	}
	if _, err := os.Stat(filepath.Join(dir, ".master.key")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy auto-unlock key still present")
	}
	var cipher string
	if err := app.db.QueryRow("SELECT password FROM credentials WHERE id='cred'").Scan(&cipher); err != nil || cipher == oldCipher || cipher == stored || !cryptox.IsEncrypted(cipher) {
		t.Fatalf("not re-encrypted: %v", err)
	}
	if _, err := legacy.DecryptField(cipher); err == nil {
		t.Fatal("former key still reads database")
	}
	creds := app.GetCredentials()
	if len(creds) != 1 || creds[0].SavedLogin == nil || !creds[0].SavedLogin.HasKey || !creds[0].SavedLogin.HasPassword {
		t.Fatal("missing credential metadata")
	}
	cred := creds[0]
	cred.Name = "renamed"
	saved, err := app.SaveCredential(cred)
	if err != nil {
		t.Fatal(err)
	}
	node, err := app.SaveServer(models.ServerNode{Name: "node", Host: "localhost", User: "test", AuthType: "privateKey", SavedLogin: saved.SavedLogin, SSHOptions: models.SSHOptions{CredentialID: "cred"}})
	if err != nil {
		t.Fatal(err)
	}
	if node.SavedLogin == nil || node.SavedLogin.Source != "server" {
		t.Fatal("server lost its login")
	}
	node.Group = "new"
	if _, err := app.SaveServer(node); err != nil {
		t.Fatal(err)
	}
	clone := node
	clone.ID = ""
	clone.Name = "copy"
	if _, err := app.SaveServer(clone); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal([]any{app.GetServers(), node, app.GetCredentials(), saved})
	if strings.Contains(string(data), stored) || strings.Contains(string(data), key) || strings.Contains(string(data), master) {
		t.Fatal("list or save exposed secrets")
	}
	saved.Password = "new-credential-password"
	if _, err := app.SaveCredential(saved); err != nil {
		t.Fatal(err)
	}
	for _, item := range app.GetServers() {
		resolved, err := app.resolveSSHNode(item)
		if err != nil || resolved.Password != stored || resolved.KeyContent != key {
			t.Fatalf("server snapshot lost on edit or clone: %v", err)
		}
	}
	if value, err := app.RevealSecret("server", node.ID, "password", "wrong"); err == nil || value != "" {
		t.Fatal("unauthenticated disclosure")
	}
	if value, err := app.RevealSecret("server", node.ID, "password", master); err != nil || value != stored {
		t.Fatalf("reveal: %v", err)
	}
	if value, err := app.RevealSecret("credential", "cred", "keyContent", ""); err == nil || value != "" {
		t.Fatal("previous verification was reused")
	}
	if value, err := app.RevealSecret("credential", "cred", "keyContent", master); err != nil || value != key {
		t.Fatalf("key reveal: %v", err)
	}
	if _, err := app.ExportConfig("wrong"); err == nil {
		t.Fatal("export skipped reauthentication")
	}
	if _, err := app.ImportConfig("wrong", true, "import-password"); err == nil {
		t.Fatal("overwrite skipped reauthentication")
	}
	if _, err := app.RevealSecret("server", node.ID, "password", "wrong"); err == nil {
		t.Fatal("missing rejection")
	}
	if app.unlockLockedUntil.Before(time.Now()) || app.ChangeMasterPassword(master, "new-password") == nil {
		t.Fatal("attempt limit was not shared")
	}
	app.unlockLockedUntil = time.Time{}
	if err := app.ChangeMasterPassword(master, "new-password"); err != nil {
		t.Fatal(err)
	}
	if err := app.db.Close(); err != nil {
		t.Fatal(err)
	}
	app.db = nil
	reopened := NewApp(DebugBoot{})
	reopened.startup(context.Background())
	defer reopened.shutdown()
	if s := reopened.GetSecurityStatus(); !s.MasterPasswordEnabled || !s.NeedsUnlock || s.Unlocked {
		t.Fatal("startup lock missing")
	}
	if _, err := reopened.RevealSecret("server", node.ID, "password", "new-password"); err == nil {
		t.Fatal("reveal unlocked startup lock")
	}
	if err := reopened.UnlockWithMasterPassword(master); err == nil {
		t.Fatal("old password still works")
	}
	if err := reopened.UnlockWithMasterPassword("new-password"); err != nil {
		t.Fatal(err)
	}
	if value, err := reopened.RevealSecret("server", node.ID, "password", "new-password"); err != nil || value != stored {
		t.Fatalf("reopened credential: %v", err)
	}
}

func TestConfigDownloadAndRevealRequireMasterPassword(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	app := NewApp(DebugBoot{})
	web := NewWebFacade(app, false)
	app.startup(context.Background())
	defer app.shutdown()
	if err := web.EnableMasterPassword("test-master"); err != nil {
		t.Fatal(err)
	}
	c, err := web.SaveCredential(models.Credential{Name: "test", AuthType: "password", Password: "test-secret"})
	if err != nil || c.Password != "" {
		t.Fatalf("credential: %v", err)
	}
	if _, err = web.RevealSecret("credential", c.ID, "password", ""); err == nil {
		t.Fatal("missing reauthentication")
	}
	handler := WebFileHandler(web)
	for _, master := range []string{"", "test-master"} {
		w := httptest.NewRecorder()
		body := strings.NewReader(`{"passphrase":"backup-password","masterPassword":"` + master + `"}`)
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/files/config/export", body))
		if master == "" {
			if w.Code != http.StatusForbidden {
				t.Fatalf("unverified export: %d", w.Code)
			}
			continue
		}
		if _, err := store.ParseDingpack("backup-password", w.Body.Bytes()); !errors.Is(err, cryptox.ErrBadPassword) {
			t.Fatal("export accepted a separate password")
		}
		payload, err := store.ParseDingpack(master, w.Body.Bytes())
		if w.Code != http.StatusOK || err != nil || len(payload.Credentials) != 1 || payload.Credentials[0].Password != "test-secret" {
			t.Fatalf("verified export: %d %v", w.Code, err)
		}
	}
}

func TestConfigImportsVerifyCurrentMasterEvenForLegacyFiles(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	app := NewApp(DebugBoot{})
	web := NewWebFacade(app, false)
	app.startup(context.Background())
	defer app.shutdown()
	const master = "current-master"
	if err := web.EnableMasterPassword(master); err != nil {
		t.Fatal(err)
	}
	handler := WebFileHandler(web)
	legacy, err := store.BuildDingpack("original", nil, []models.Credential{{ID: "old", Name: "previous", Password: "test", AuthType: "password"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.BuildDingpack(master, nil, []models.Credential{{ID: "new", Name: "new", Password: "test", AuthType: "password"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file                          []byte
		password, original, overwrite string
		expected                      int
	}{
		{legacy, "", "original", "false", http.StatusForbidden},
		{legacy, "wrong", "original", "true", http.StatusForbidden},
		{legacy, master, "", "false", http.StatusBadRequest},
		{legacy, master, "original", "false", http.StatusOK},
		{current, master, "", "true", http.StatusOK},
	} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("masterPassword", tc.password)
		_ = form.WriteField("originalPassword", tc.original)
		_ = form.WriteField("overwrite", tc.overwrite)
		file, err := form.CreateFormFile("file", "example.dingpack")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write(tc.file)
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/api/files/config/import", &body)
		r.Header.Set("Content-Type", form.FormDataContentType())
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.expected {
			t.Fatalf("expected %d, got %d: %s", tc.expected, w.Code, w.Body.String())
		}
		if tc.expected != http.StatusOK && len(app.GetCredentials()) != 0 {
			t.Fatal("failed import mutated the vault")
		}
	}
	if len(app.GetCredentials()) != 2 {
		t.Fatal("missing imports")
	}
}
