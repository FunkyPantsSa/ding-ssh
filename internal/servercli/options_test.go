package servercli

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseServerModesAndInitialization(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "server-data")
	opts, err := Parse([]string{"serve", "--model", "web", "--data-dir", dataDir, "-host", "0.0.0.0", "-port", "20090", "--session-ttl", "2h"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Command != "serve" || opts.Host != "0.0.0.0" || opts.Port != 20090 || opts.SessionTTL != 2*time.Hour || !filepath.IsAbs(opts.DataDir) || opts.AllowServerTerminal {
		t.Fatalf("parsed %+v", opts)
	}
	for _, args := range [][]string{{"admin-init", "--data-dir", dataDir, "--password-file", "password.txt"}, {"admin", "init", "--data-dir", dataDir}, {"--init-admin", "--data-dir", dataDir}} {
		if opts, err := Parse(args); err != nil || opts.Command != "admin-init" {
			t.Fatalf("%v => %+v, %v", args, opts, err)
		}
	}
	for _, args := range [][]string{{"admin-reset", "--data-dir", dataDir, "--password-file", "password.txt"}, {"admin", "reset", "--data-dir", dataDir}} {
		if opts, err := Parse(args); err != nil || opts.Command != "admin-reset" {
			t.Fatalf("%v => %+v, %v", args, opts, err)
		}
	}
	if _, err := Parse([]string{"--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatal(err)
	}
}

func TestParseRequiresExplicitWebModelAndDataDirectory(t *testing.T) {
	for _, args := range [][]string{
		{"--model", "web"},
		{"--data-dir", t.TempDir()},
		{"--model", "desktop", "--data-dir", t.TempDir()},
		{"admin", "init"},
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	for _, args := range [][]string{
		{"--model", "web", "--data-dir", t.TempDir()},
		{"admin", "init", "--data-dir", t.TempDir()},
	} {
		if _, err := Parse(args); err != nil {
			t.Errorf("rejected %v: %v", args, err)
		}
	}
}

func TestUsageIsChineseEnglishAndHasShortHelp(t *testing.T) {
	if _, err := Parse([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("-h error = %v", err)
	}
	var usage bytes.Buffer
	Usage(&usage)
	for _, expected := range []string{"Usage:", "浏览器 SSH 工作区", "--model web", "--data-dir DIR"} {
		if !strings.Contains(usage.String(), expected) {
			t.Errorf("help does not contain %q", expected)
		}
	}
}

func TestParseRejectsInvalidServerConfiguration(t *testing.T) {
	for _, args := range [][]string{{"--model", "web", "--data-dir", t.TempDir(), "--port", "0"}, {"--model", "web", "--data-dir", t.TempDir(), "--port", "65536"}, {"--model", "web", "--data-dir", t.TempDir(), "--host", ""}, {"--model", "web", "--data-dir", t.TempDir(), "--tls-cert", "cert.pem"}, {"--model", "desktop", "--data-dir", t.TempDir()}, {"--model", "web", "--data-dir", t.TempDir(), "--password-file", "secret"}, {"--model", "web", "--data-dir", t.TempDir(), "--session-ttl", "0s"}, {"--model", "web", "--data-dir", t.TempDir(), "--session-ttl", "10000h"}, {"--model", "web", "--data-dir", t.TempDir(), "--password", "secret"}, {"--model", "web", "--data-dir", t.TempDir(), "unexpected"}} {
		if _, err := Parse(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestParseCanonicalizesPublicOrigin(t *testing.T) {
	for input, expected := range map[string]string{
		"https://ssh.example:443/": "https://ssh.example",
		"http://ssh.example:80":    "http://ssh.example",
		"https://ssh.example:8443": "https://ssh.example:8443",
	} {
		opts, err := Parse([]string{"--model", "web", "--data-dir", t.TempDir(), "--public-origin", input})
		if err != nil || opts.PublicOrigin != expected {
			t.Errorf("origin %q = %q, %v; want %q", input, opts.PublicOrigin, err, expected)
		}
	}
	for _, input := range []string{"https://ssh.example/workspace", "http://user:password@ssh.example", "ftp://ssh.example"} {
		if _, err := Parse([]string{"--model", "web", "--data-dir", t.TempDir(), "--public-origin", input}); err == nil {
			t.Errorf("accepted invalid public origin %q", input)
		}
	}
}

func TestPasswordInputDoesNotEchoAndRequiresConfirmation(t *testing.T) {
	password := " spaces-are-significant "
	var out bytes.Buffer
	got, err := ReadAdminPassword("", strings.NewReader(password+"\n"+password+"\n"), &out)
	if err != nil || got != password {
		t.Fatalf("password input %q: %v", got, err)
	}
	if strings.Contains(out.String(), password) {
		t.Fatal("password echoed")
	}
	if _, err := ReadAdminPassword("", strings.NewReader(password+"\nwrong-value\n"), &out); err == nil {
		t.Fatal("mismatching confirmation accepted")
	}
}

func TestPasswordFilePermissionsAndContent(t *testing.T) {
	requirePOSIXServerFilesystem(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "password")
	password := "correct-test-password-123"
	if err := os.WriteFile(path, []byte(password+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadAdminPassword(path, nil, nil); err != nil || got != password {
		t.Fatalf("password file %q: %v", got, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAdminPassword(path, nil, nil); err == nil {
		t.Fatal("world-readable password file accepted")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAdminPassword(link, nil, nil); err == nil {
		t.Fatal("password symlink accepted")
	}
	if err := os.WriteFile(path, []byte(password+"\nextra"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAdminPassword(path, nil, nil); err == nil {
		t.Fatal("multiline password file accepted")
	}
}

func TestAcquireLockIsExclusiveAndKeepsLockFile(t *testing.T) {
	requirePOSIXServerFilesystem(t)
	dir := filepath.Join(t.TempDir(), "data")
	release, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(dir); err == nil {
		t.Fatal("second process acquired the same lock")
	}
	lockPath := filepath.Join(dir, ".server.lock")
	before, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode().Perm() != 0o600 {
		t.Fatalf("lock file permissions = %o", before.Mode().Perm())
	}
	release()
	release()
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("release removed lock inode: %v", err)
	}
	nextRelease, err := AcquireLock(dir)
	if err != nil {
		t.Fatalf("lock was not released: %v", err)
	}
	nextRelease()
}

func TestAcquireLockRejectsSymlink(t *testing.T) {
	requirePOSIXServerFilesystem(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, ".server.lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(dir); err == nil {
		t.Fatal("lock file symlink accepted")
	}
}

func requirePOSIXServerFilesystem(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("server data-directory security relies on POSIX permissions and locking")
	}
}

func TestAcquireLockUnsupportedOnOtherPlatforms(t *testing.T) {
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		t.Skip("this test covers platforms without the flock implementation")
	}
	if _, err := AcquireLock(t.TempDir()); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("AcquireLock() error = %v, want unsupported-platform error", err)
	}
}
