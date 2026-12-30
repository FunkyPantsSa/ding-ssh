package sshx

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalListingInfoRefreshesCachedDirectoryTime(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "folder", "sub")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	cached, err := root.Lstat("folder/sub")
	if err != nil {
		t.Fatal(err)
	}
	// Supply a stale enumeration result deterministically, without waiting for
	// the filesystem to refresh its directory index.
	changed := cached.ModTime().Add(-time.Hour)
	if err := os.Chtimes(dir, changed, changed); err != nil {
		t.Fatal(err)
	}
	info, err := LocalListingInfo(root, "folder", cached)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(changed) {
		t.Fatalf("directory time = %s, want %s", info.ModTime(), changed)
	}
}
