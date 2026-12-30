package sshx

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestScopedFolderUploadRejectsExistingRemoteSymlink(t *testing.T) {
	local := t.TempDir()
	writeFile(t, filepath.Join(local, "sub", "secret"), []byte("must stay inside"))
	remote := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(remote, "sub")); err != nil {
		t.Skip(err)
	}
	client := startInProcessSFTP(t, remote)
	manager := NewManager(nil)
	ctx := context.WithValue(context.Background(), sftpScopeKey{}, []string{remoteTestPath(remote)})
	var transferred atomic.Int64
	if err := manager.uploadFolderTree(ctx, client, local, remoteTestPath(remote), &transferred, nil); err == nil {
		t.Fatal("recursive upload escaped through existing symlink")
	}
	if _, err := os.Stat(filepath.Join(outside, "secret")); !os.IsNotExist(err) {
		t.Fatalf("outside target touched: %v", err)
	}
}

func TestScopedRemoteTraversalRejectsSymlinkRootAndSkipsNestedLinks(t *testing.T) {
	remote := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret"), []byte("secret"))
	if err := os.Symlink(outside, filepath.Join(remote, "escape")); err != nil {
		t.Skip(err)
	}
	client := startInProcessSFTP(t, remote)
	roots := []string{remoteTestPath(remote)}
	if err := walkRemote(client, remoteTestPath(filepath.Join(remote, "escape")), func(string, os.FileInfo) error { return nil }, nil, nil, roots...); err == nil {
		t.Fatal("download traversal followed out-of-scope root")
	}
	visited := 0
	if err := walkRemote(client, remoteTestPath(remote), func(string, os.FileInfo) error { visited++; return nil }, nil, nil, roots...); err != nil {
		t.Fatal(err)
	}
	if visited != 1 {
		t.Fatalf("nested symlink was followed: %d", visited)
	}
}
