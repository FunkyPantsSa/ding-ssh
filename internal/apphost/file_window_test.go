package apphost

import (
	"context"
	"os"
	"path/filepath"
	"testing"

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
		if err := s.ChangeLocalEntry(ctx, "a", dir, "test", "mkdir"); err == nil {
			t.Fatalf("%s can change local files", name)
		}
		if _, err := s.TransferFiles(ctx, "a", sshx.FileTransferRequest{}); err == nil {
			t.Fatalf("%s can transfer local files", name)
		}
	}
	ctx := windowContext(fileWindowName("a"))
	if err := a.validateSFTPWindowPath(ctx, "a", "/home/demo", false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SftpList(ctx, "b", "/home"); err == nil {
		t.Fatal("read another session")
	}
	if err := a.SftpRemove(ctx, "a", "/"); err == nil {
		t.Fatal("removed root")
	}
	if err := a.SyncSftpToTerminal(ctx, "a", "/home"); err == nil {
		t.Fatal("changed terminal directory")
	}
	if err := s.ChangeLocalEntry(ctx, "a", dir, "folder", "mkdir"); err != nil {
		t.Fatal(err)
	}
	files, err := s.ListLocalDirectory(ctx, "a", dir)
	if err != nil || len(files.Entries) != 1 || files.Entries[0].Name != "folder" || !files.Entries[0].IsDir {
		t.Fatalf("%+v %v", files, err)
	}
	for _, caller := range []context.Context{ctx, context.Background(), nil} {
		if err := NewSFTPService(&App{}).ChangeLocalEntry(caller, "a", dir, "folder", "remove"); err == nil {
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
	for _, name := range []string{"", ".", "..", "home", "../other", "/absolute", "a/b", "a\\b"} {
		if err := changeLocalEntry(dir, name, "remove"); err == nil {
			t.Fatalf("allowed %q", name)
		}
	}
	if err := changeLocalEntry(parent, "dir", "remove"); err == nil {
		t.Fatal("removed a parent of the home directory")
	}
	if err := os.MkdirAll(filepath.Join(dir, "folder", "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(dir, "folder", "link")); err != nil {
		t.Skip(err)
	}
	if err := changeLocalEntry(dir, "folder", "remove"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatal("followed link on delete", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "folder")); !os.IsNotExist(err) {
		t.Fatal("folder not deleted")
	}
}
