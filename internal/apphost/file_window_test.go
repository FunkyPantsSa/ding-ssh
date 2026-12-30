package apphost

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ding-ssh/internal/models"
	"ding-ssh/internal/sshx"
)

func TestFileWindowScope(t *testing.T) {
	a := &App{vault: unlockedTestVault(t)}
	s := NewSFTPService(a)
	dir := t.TempDir()
	for _, name := range []string{"main", "terminal-a", "sftp-a", fileWindowName("b")} {
		ctx := windowContext(name)
		if _, err := s.ListLocalDirectory(ctx, "a", dir); err == nil {
			t.Fatalf("%s can list local directories", name)
		}
		if err := s.ChangeLocalEntry(ctx, "a", dir, "test", "mkdir", nil); err == nil {
			t.Fatalf("%s can change local files", name)
		}
		if err := s.QueueFileTransfer(ctx, "a", sshx.FileTransferRequest{}, 0); err == nil {
			t.Fatalf("%s can transfer local files", name)
		}
	}
	ctx := windowContext(fileWindowName("a"))
	if err := a.validateSFTPWindowPath(ctx, "a", "/home/demo", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SftpList(ctx, "b", "/home", false); err == nil {
		t.Fatal("read another session")
	}
	if err := a.SftpRemove(ctx, "a", models.SFTPEntry{Path: "/"}); err == nil {
		t.Fatal("removed root")
	}
	if err := a.SyncSftpToTerminal(ctx, "a", "/home"); err == nil {
		t.Fatal("changed terminal directory")
	}
	if err := s.ChangeLocalEntry(ctx, "a", dir, "folder", "mkdir", nil); err != nil {
		t.Fatal(err)
	}
	files, err := s.ListLocalDirectory(ctx, "a", dir)
	if err != nil || len(files.Entries) != 1 || files.Entries[0].Name != "folder" || !files.Entries[0].IsDir {
		t.Fatalf("%+v %v", files, err)
	}
	for _, caller := range []context.Context{ctx, context.Background(), nil} {
		if err := NewSFTPService(&App{}).ChangeLocalEntry(caller, "a", dir, "folder", "remove", nil); err == nil {
			t.Fatal("locked vault allowed deletion")
		}
	}
}

func TestChangeLocalEntryOnlyDeletesSelectedChild(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "dir")
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	selected := func(dir, name string) *models.SFTPEntry {
		files, err := listLocalDirectory(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range files.Entries {
			if e.Name == name {
				return &e
			}
		}
		return nil
	}
	for _, name := range []string{"", ".", "..", "home", "../other", "/absolute", "a/b", "a\\b"} {
		if err := changeLocalEntry(dir, name, "remove", selected(dir, name)); err == nil {
			t.Fatalf("allowed %q", name)
		}
	}
	if err := changeLocalEntry(parent, "dir", "remove", selected(parent, "dir")); err == nil {
		t.Fatal("removed a parent of the home directory")
	}
	if err := os.MkdirAll(filepath.Join(dir, "folder", "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(dir, "folder", "link")); err != nil {
		t.Skip(err)
	}
	if err := changeLocalEntry(dir, "folder", "remove", selected(dir, "folder")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatal("followed link on delete", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "folder")); !os.IsNotExist(err) {
		t.Fatal("folder not deleted")
	}
}

func TestLocalDeletionRejectsChangedDirectory(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "folder")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	list, err := listLocalDirectory(dir)
	if err != nil || len(list.Entries) != 1 {
		t.Fatalf("listing = %+v, err = %v", list, err)
	}
	changed := time.UnixMilli(list.Entries[0].ModTime).Add(-time.Hour)
	if err := os.Chtimes(target, changed, changed); err != nil {
		t.Fatal(err)
	}
	if err := changeLocalEntry(dir, "folder", "remove", &list.Entries[0]); err != sshx.ErrEntryChanged {
		t.Fatalf("expected stale selection to be rejected, got %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
}

func TestLocalDeletionRejectsChangedEntry(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "item")
	if err := os.WriteFile(target, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := listLocalDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(target, "keep"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = changeLocalEntry(dir, "item", "remove", &list.Entries[0]); err != sshx.ErrEntryChanged {
		t.Fatal("accepted changed target", err)
	}
	if _, err = os.Stat(filepath.Join(target, "keep")); err != nil {
		t.Fatal("deleted replacement directory", err)
	}
}
