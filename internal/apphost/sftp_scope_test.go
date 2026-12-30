package apphost

import (
	"context"
	"ding-ssh/internal/models"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type scopedTestWindow struct {
	application.Window
	name    string
	focused bool
}

func (w scopedTestWindow) Name() string    { return w.name }
func (w scopedTestWindow) IsFocused() bool { return w.focused }
func windowContext(name string) context.Context {
	return context.WithValue(context.Background(), application.WindowKey, scopedTestWindow{name: name})
}

func TestSFTPWindowScopeCannotBeChosenOrBypassedByCaller(t *testing.T) {
	for _, name := range []string{"main", "terminal-one"} {
		root, err := sftpWindowScope(windowContext(name), "one")
		if root != "" || err != nil {
			t.Fatalf("ordinary window restricted: %q %v", root, err)
		}
	}
	root, err := sftpWindowScope(windowContext("sftp-one"), "one")
	if root != "/tmp" || err != nil {
		t.Fatalf("missing scope: %q %v", root, err)
	}
	if _, err := sftpWindowScope(windowContext("sftp-one"), "two"); err == nil {
		t.Fatal("foreign session accepted")
	}
}

func TestEverySFTPEntryPointRejectsEscapeBeforeAccessingSession(t *testing.T) {
	a := &App{}
	ctx := windowContext("sftp-one")
	for _, target := range []string{"/etc", "/tmp-other/file", "/tmp/../etc", "/tmp/sub/../../etc", "relative"} {
		calls := map[string]func() error{
			"list":            func() error { _, e := a.SftpList(ctx, "one", target, true); return e },
			"mkdir":           func() error { return a.SftpMkdir(ctx, "one", target) },
			"remove":          func() error { return a.SftpRemove(ctx, "one", models.SFTPEntry{Path: target}) },
			"rename-source":   func() error { return a.SftpRename(ctx, "one", target, "/tmp/new") },
			"upload":          func() error { return a.SftpUpload(ctx, "one", "local", target, nil) },
			"upload-target":   func() error { _, e := a.SftpUploadTarget(ctx, "one", target); return e },
			"download":        func() error { return a.SftpDownload(ctx, "one", target, "local") },
			"upload-folder":   func() error { _, e := a.SftpUploadFolder(ctx, "one", "local", target); return e },
			"download-folder": func() error { _, e := a.SftpDownloadFolder(ctx, "one", target, "local", false); return e },
		}
		for name, call := range calls {
			t.Run(name+target, func(t *testing.T) {
				if call() == nil {
					t.Fatal("escape accepted")
				}
			})
		}
	}
	for _, call := range []func() error{
		func() error { return a.SftpRemove(ctx, "one", models.SFTPEntry{Path: "/tmp"}) },
		func() error { return a.SftpRename(ctx, "one", "/tmp", "/tmp/renamed") },
		func() error { return a.SftpRename(ctx, "one", "/tmp", "/tmp") },
		func() error { return a.SyncSftpToTerminal(ctx, "one", "/tmp") },
	} {
		if call() == nil {
			t.Fatal("boundary modification accepted")
		}
	}
}

func TestBackgroundWindowCannotResizeSharedTerminal(t *testing.T) {
	// A nil manager would panic if a background resize reached the PTY.
	a := &App{}
	if err := a.ResizeDesktopSession(windowContext("main"), "one", 80, 24); err != nil {
		t.Fatal(err)
	}
}
