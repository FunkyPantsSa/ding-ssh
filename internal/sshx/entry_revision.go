package sshx

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"

	"ding-ssh/internal/models"
	"github.com/pkg/sftp"
)

var ErrEntryChanged = errors.New("目标或所在目录已变化，请刷新后重新确认")

// A revision binds the selection to metadata available at listing time. SFTP
// v3 doesn't expose portable inode numbers or a conditional unlink operation.
func listedEntry(target string, info os.FileInfo, parent, identity string) models.SFTPEntry {
	tag := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%d", parent, identity, info.Mode(), info.ModTime().UnixNano())))
	return models.SFTPEntry{Name: info.Name(), Path: target, IsDir: info.IsDir(), Size: info.Size(), ModTime: info.ModTime().UnixMilli(), Revision: hex.EncodeToString(tag[:16])}
}

func LocalEntry(dir string, parent, info os.FileInfo) models.SFTPEntry {
	return listedEntry(filepath.ToSlash(filepath.Join(dir, info.Name())), info, localFileIdentity(parent), localFileIdentity(info))
}

// Windows directory enumeration can return a stale LastWriteTime after a child
// was added. Take the directory revision from the same handle-based lookup
// used to check a selection, without following a replacement symlink.
func LocalListingInfo(root *os.Root, dir string, info os.FileInfo) (os.FileInfo, error) {
	if runtime.GOOS == "windows" && info.IsDir() {
		return root.Lstat(filepath.Join(dir, info.Name()))
	}
	return info, nil
}

// Resolve once per directory, not once per file. Some virtual servers do not
// implement REALPATH at all; in that case we can still compare file attributes.
func remoteParent(client *sftp.Client, dir string) string {
	real, _ := client.RealPath(path.Clean(dir))
	return real
}

func remoteEntry(dir, parent string, info os.FileInfo) models.SFTPEntry {
	identity := ""
	if stat, ok := info.Sys().(*sftp.FileStat); ok {
		identity = fmt.Sprintf("%d:%d", stat.UID, stat.GID)
	}
	return listedEntry(path.Join(dir, info.Name()), info, parent, identity)
}

// RemoteEntry captures an already Lstat-verified selection for non-UI callers.
func RemoteEntry(client *sftp.Client, target string, info os.FileInfo) models.SFTPEntry {
	dir := path.Dir(target)
	return remoteEntry(dir, remoteParent(client, dir), info)
}

func checkOverwrite(client *sftp.Client, target string, expected *models.SFTPEntry) error {
	if expected == nil || expected.IsDir {
		return ErrEntryChanged
	}
	if client != nil {
		dir := path.Dir(target)
		parent := remoteParent(client, dir)
		info, err := client.Lstat(target)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || *expected != remoteEntry(dir, parent, info) {
			return ErrEntryChanged
		}
	} else {
		dir := filepath.Dir(target)
		parent, err := os.Stat(dir)
		if err != nil {
			return err
		}
		info, err := os.Lstat(target)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || *expected != LocalEntry(dir, parent, info) {
			return ErrEntryChanged
		}
	}
	return nil
}
