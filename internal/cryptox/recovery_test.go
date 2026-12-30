package cryptox

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"ding-ssh/internal/appdir"
	"github.com/zalando/go-keyring"
)

func reopen(t *testing.T, v *Vault) *Vault {
	t.Helper()
	next, err := OpenVault(v.dir)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func TestRecoverySurvivesChangeAndResetsExactlyOnce(t *testing.T) {
	v := auditVault(t)
	code, err := v.EnableWithRecovery("old-password", nil)
	if err != nil || !regexp.MustCompile(`^[A-Z2-7]{4}(-[A-Z2-7]{4}){7}$`).MatchString(code) {
		t.Fatal("missing or malformed recovery code", err)
	}
	meta, err := os.ReadFile(v.metaPath())
	key, keyErr := v.Key()
	if err != nil || keyErr != nil || bytes.Contains(meta, []byte(code)) || bytes.Contains(meta, []byte("old-password")) ||
		bytes.Contains(meta, []byte(base64.StdEncoding.EncodeToString(key))) {
		t.Fatal("sensitive material appeared in the security profile", err, keyErr)
	}
	if _, err := os.Stat(v.fileKeyPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("password setup left a file key", err)
	}
	// Keep an actual encrypted field and recording generation across all rotations.
	sealed, err := v.EncryptField("尚未丢失")
	if err != nil {
		t.Fatal(err)
	}
	migrate := func(old, next []byte) error {
		if EqualKey(old, next) {
			t.Fatal("key did not rotate")
		}
		sealed, err = Reencrypt(old, next, sealed)
		return err
	}
	salt, writer, err := v.RecordingWriterKey("old-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.ChangeMasterPasswordWithMigration("old-password", "new-password", migrate); err != nil {
		t.Fatal(err)
	}
	if err := v.VerifyRecoveryCode(code); err != nil {
		t.Fatal("ordinary password change invalidated recovery", err)
	}
	v = reopen(t, v)
	if !v.Status().NeedsUnlock || !v.Status().RecoveryEnabled || v.VerifyRecoveryCode(code) == nil {
		t.Fatal("a locked profile should not allow recovery file export")
	}
	original := v.meta
	for _, test := range []struct{ input, password string }{
		{"", "next"}, {"new-password", "next"}, {strings.Repeat("!", 39), "next"}, {code, "  "},
	} {
		if got, err := v.ResetWithRecoveryCode(test.input, test.password, migrate); err == nil || got != "" || v.Status().Unlocked || v.meta != original {
			t.Fatal("invalid reset mutated the profile")
		}
	}
	failure := errors.New("synthetic migration failure")
	if _, err := v.ResetWithRecoveryCode(code, "next", func(_, _ []byte) error { return failure }); !errors.Is(err, failure) {
		t.Fatal("unexpected reset migration result", err)
	}
	v = reopen(t, v)
	if v.meta != original || !v.Status().NeedsUnlock {
		t.Fatal("failed reset changed persisted state")
	}
	pasted := strings.ToLower(strings.ReplaceAll(code, "-", " \n"))
	nextCode, err := v.ResetWithRecoveryCode(pasted, "replacement", migrate)
	if err != nil || nextCode == code || v.VerifyRecoveryCode(nextCode) != nil {
		t.Fatal("recovery did not rotate its code", err)
	}
	v = reopen(t, v)
	if _, err := v.ResetWithRecoveryCode(code, "wrong", migrate); !errors.Is(err, ErrBadPassword) {
		t.Fatal("used code accepted", err)
	}
	if err := v.Unlock("new-password"); !errors.Is(err, ErrBadPassword) {
		t.Fatal("former password accepted")
	}
	if err := v.Unlock("replacement"); err != nil {
		t.Fatal(err)
	}
	if got, err := v.DecryptField(sealed); err != nil || got != "尚未丢失" {
		t.Fatal("credential lost after recovery", err)
	}
	if got, err := v.RecordingKey(salt); err != nil || !bytes.Equal(got, writer) {
		t.Fatal("old recording lost after recovery", err)
	}
}

func TestLegacyMasterEnrollsWithoutChangingCredentialsOrWriter(t *testing.T) {
	v := auditVault(t)
	salt, _ := NewSalt()
	originalKey := DeriveKey("legacy", salt)
	verifier, _ := Encrypt(originalKey, "ding-ssh-ok")
	old := Meta{MasterPasswordEnabled: true, SaltB64: base64.StdEncoding.EncodeToString(salt), VerifierB64: verifier}
	if err := v.persist(old); err != nil {
		t.Fatal(err)
	}
	field, _ := Encrypt(originalKey, "legacy-secret")
	v = reopen(t, v)
	if v.Status().RecoveryEnabled || !v.Status().NeedsUnlock || v.Status().RecoveryGuideID != "" ||
		v.Unlock("legacy") != nil || len(v.Status().RecoveryGuideID) != 24 {
		t.Fatal("legacy user did not reach enrollment")
	}
	guide := v.Status().RecoveryGuideID
	recordSalt, writer, err := v.RecordingWriterKey("legacy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.RegenerateRecoveryCode("not-my-password"); !errors.Is(err, ErrBadPassword) {
		t.Fatal("legacy recovery did not authenticate")
	}
	code, err := v.RegenerateRecoveryCode("legacy")
	if err != nil || !v.Status().RecoveryEnabled || v.Status().RecoveryGuideID == guide || v.VerifyRecoveryCode(code) != nil {
		t.Fatal("legacy recovery enrollment failed", err)
	}
	v = reopen(t, v)
	if err := v.Unlock("legacy"); err != nil {
		t.Fatal(err)
	}
	if got, err := v.DecryptField(field); err != nil || got != "legacy-secret" {
		t.Fatal("credential lost during enrollment", err)
	}
	if gotSalt, got, err := v.CurrentRecordingWriterKey(); err != nil || recordSalt != gotSalt || !EqualKey(writer, got) {
		t.Fatal("enrollment broke active recording", err)
	}
	guide = v.Status().RecoveryGuideID
	fresh, err := v.RegenerateRecoveryCode("legacy")
	if err != nil || code == fresh || len(guide) != 24 || v.Status().RecoveryGuideID == guide || v.VerifyRecoveryCode(code) == nil || v.VerifyRecoveryCode(fresh) != nil {
		t.Fatal("regeneration failed to revoke old code", err)
	}
}

func TestQuickUnlockDoesNotAuthorizeSensitiveOperationsOrReset(t *testing.T) {
	v := auditVault(t)
	code, err := v.EnableWithRecovery("secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	var native []byte
	store := func(secret []byte) error {
		native = bytes.Clone(secret)
		return nil
	}
	if err := v.SetQuickUnlock("wrong", true, store); !errors.Is(err, ErrBadPassword) || native != nil {
		t.Fatal("enabled shortcut without a password")
	}
	if err := v.SetQuickUnlock("secret", true, store); err != nil {
		t.Fatal(err)
	}
	v = reopen(t, v)
	if !v.Status().QuickUnlockEnabled || v.QuickUnlock(make([]byte, 32)) == nil || v.Status().Unlocked {
		t.Fatal("shortcut authenticated wrong secret")
	}
	if err := v.QuickUnlock(native); err != nil {
		t.Fatal(err)
	}
	if v.Verify("") == nil || v.Verify(code) == nil || v.Verify("secret") != nil {
		t.Fatal("shortcut did not require master verification")
	}
	if _, err := v.RegenerateRecoveryCode(string(native)); err == nil {
		t.Fatal("shortcut regenerated the recovery code")
	}
	if _, err := v.ResetWithRecoveryCode(base64.StdEncoding.EncodeToString(native), "x", nil); err == nil {
		t.Fatal("shortcut reset the password")
	}
	if _, _, err := v.DisableMasterPassword(string(native)); err == nil {
		t.Fatal("shortcut disabled protection")
	}
	if _, err := v.ResetWithRecoveryCode(code, "strong", nil); err != nil {
		t.Fatal(err)
	}
	v = reopen(t, v)
	if v.Status().QuickUnlockEnabled || v.QuickUnlock(native) == nil || v.Status().Unlocked {
		t.Fatal("shortcut survived password recovery")
	}
}

func TestDisableUsesVerifiedKeyringAndPreservesRecordings(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, "")
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	v, err := OpenVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, err := v.EnableWithRecovery("master", nil)
	if err != nil {
		t.Fatal(err)
	}
	salt, writer, err := v.RecordingWriterKey("master")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.SetIdleLockMinutes(15); err != nil {
		t.Fatal(err)
	}
	before := v.meta
	keyring.MockInitWithError(errors.New("unavailable"))
	if _, _, err := v.DisableMasterPassword("master"); err == nil || before != v.meta {
		t.Fatal("disabled protection despite keyring failure")
	}
	v = reopen(t, v)
	if err := v.Unlock("master"); err != nil || v.VerifyRecoveryCode(code) != nil {
		t.Fatal("lost original protection", err)
	}
	keyring.MockInit()
	if _, _, err := v.DisableMasterPassword("master"); err != nil {
		t.Fatal(err)
	}
	v = reopen(t, v)
	if s := v.Status(); !s.KeyringAvailable || s.MasterPasswordEnabled || s.SetupRequired || s.RecoveryEnabled ||
		s.QuickUnlockEnabled || !s.CanStoreSecrets || v.IdleLockMinutes() != 0 {
		t.Fatalf("unexpected disabled capabilities: %+v", s)
	}
	if _, err := v.RecordingKey(salt); !errors.Is(err, ErrLocked) {
		t.Fatal("recording keys available without master")
	}
	if _, err := v.EnableWithRecovery("replacement", nil); err != nil {
		t.Fatal(err)
	}
	if err := v.VerifyRecoveryCode(code); err == nil {
		t.Fatal("old code accepted after re-enabling")
	}
	if got, err := v.RecordingKey(salt); err != nil || !EqualKey(got, writer) {
		t.Fatal("old recording lost after re-enabling", err)
	}
}

func TestServerVaultCannotUseDesktopPaths(t *testing.T) {
	v := &Vault{dir: t.TempDir(), server: true, isolated: true}
	key, err := v.defaultKey()
	if err != nil {
		t.Fatal(err)
	}
	v.key = key
	if st := v.Status(); !st.SetupRequired || st.CanSkipSetup || st.CanStoreSecrets ||
		st.KeyringAvailable || v.SkipMasterSetup() == nil {
		t.Fatalf("server accepted desktop setup: %+v", st)
	}
	if _, err := os.Stat(v.fileKeyPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created a server file key", err)
	}
	code, err := v.EnableWithRecovery("server", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.SetQuickUnlock("server", true, func([]byte) error { return nil }); err == nil {
		t.Fatal("server accepted shortcut")
	}
	if _, _, err := v.DisableMasterPassword("server"); err == nil {
		t.Fatal("server disabled password")
	}
	if _, err := v.ResetWithRecoveryCode(code, "replacement", nil); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedMigrationFollowsSQLiteCommit(t *testing.T) {
	for _, committed := range []bool{false, true} {
		v := auditVault(t)
		if _, _, err := v.EnableMasterPassword("before"); err != nil {
			t.Fatal(err)
		}
		previous := v.meta
		field, _ := v.EncryptField("before")
		if _, _, err := v.ChangeMasterPassword("before", "after"); err != nil {
			t.Fatal(err)
		}
		data, _ := v.Key()
		v.meta.Generation = MigrationID(data)
		journal := migrationJournal{Previous: previous, Next: v.meta, Target: MigrationID(data)}
		if err := writeJSON(filepath.Join(v.dir, journalFile), journal); err != nil {
			t.Fatal(err)
		}
		password, marker := "before", ""
		if committed {
			password, marker = "after", journal.Target
			field, _ = v.EncryptField(password)
		}
		if _, err := OpenVault(v.dir); err == nil {
			t.Fatal("opened unresolved migration")
		}
		if err := ResolveMigration(v.dir, func() (string, error) { return "", errors.New("I/O error") }); err == nil {
			t.Fatal("discarded journal on read error")
		}
		if err := ResolveMigration(v.dir, func() (string, error) { return marker, nil }); err != nil {
			t.Fatal(err)
		}
		v = reopen(t, v)
		if err := v.Unlock(password); err != nil {
			t.Fatal(err)
		}
		if got, err := v.DecryptField(field); err != nil || got != password {
			t.Fatal("resolved the wrong key generation", err)
		}
	}
}

func TestGenerationMismatchBlocksNewOrWrongKey(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, "")
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	v, err := OpenVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var marker string
	callback := func() (string, error) { return marker, nil }
	migrate := func(_, next []byte) error {
		marker = MigrationID(next)
		return nil
	}
	if _, err := v.EnableWithRecovery("setup", migrate); err != nil {
		t.Fatal(err)
	}
	if err := ResolveMigration(v.dir, callback); err != nil {
		t.Fatal("unexpected generation mismatch", err)
	}
	if _, _, err := v.DisableMasterPasswordWithMigration("setup", migrate); err != nil {
		t.Fatal(err)
	}
	if err := ResolveMigration(v.dir, callback); err != nil {
		t.Fatal("unexpected generation mismatch", err)
	}
	if err := keyring.Set(keyringService, v.meta.keyringUser(), base64.StdEncoding.EncodeToString(make([]byte, 32))); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenVault(v.dir); err == nil {
		t.Fatal("opened a profile after replacing the system key")
	}
	if err := os.Remove(v.metaPath()); err != nil {
		t.Fatal(err)
	}
	if err := ResolveMigration(v.dir, callback); err == nil {
		t.Fatal("accepted a database missing the original profile")
	}
}

func TestNativePromptDoesNotHoldVaultOrOverwriteNewState(t *testing.T) {
	v := auditVault(t)
	if _, err := v.EnableWithRecovery("before", nil); err != nil {
		t.Fatal(err)
	}
	err := v.SetQuickUnlock("before", true, func(_ []byte) error {
		if !v.Status().Unlocked {
			t.Fatal("vault unexpectedly locked")
		}
		_, _, err := v.ChangeMasterPassword("before", "after")
		return err
	})
	if !errors.Is(err, ErrLocked) {
		t.Fatal("accepted a stale shortcut request", err)
	}
	v = reopen(t, v)
	if v.Status().QuickUnlockEnabled || v.Unlock("after") != nil {
		t.Fatal("stale shortcut overwrote a new generation")
	}
}
