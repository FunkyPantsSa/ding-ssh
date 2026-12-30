package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"

	"ding-ssh/internal/models"
	"github.com/pkg/sftp"
)

// Both sides operate on immediate children of the selected directory. Nested
// components come only from a fresh directory walk, never checkpoint data.
type resumeFS struct {
	base   string
	local  *os.Root
	remote *sftp.Client
}

type resumeFile interface {
	io.ReadWriteSeeker
	io.Closer
	Stat() (os.FileInfo, error)
}

func (fs resumeFS) stat(name string) (os.FileInfo, error) {
	if fs.local != nil {
		return fs.local.Lstat(filepath.FromSlash(name))
	}
	return fs.remote.Lstat(path.Join(fs.base, name))
}

func (fs resumeFS) list(ctx context.Context, name string) ([]os.FileInfo, error) {
	if fs.remote != nil {
		return fs.remote.ReadDirContext(ctx, path.Join(fs.base, name))
	}
	dir, err := fs.local.Open(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Readdir(-1)
}

func (fs resumeFS) mkdir(name string) error {
	if fs.local != nil {
		return fs.local.Mkdir(filepath.FromSlash(name), 0755)
	}
	return fs.remote.Mkdir(path.Join(fs.base, name))
}

func (fs resumeFS) open(name string, flag int) (resumeFile, error) {
	if fs.local != nil {
		return fs.local.OpenFile(filepath.FromSlash(name), flag, 0666)
	}
	return fs.remote.OpenFile(path.Join(fs.base, name), flag)
}

func (fs resumeFS) remove(name string, dir bool) error {
	if fs.local != nil {
		return fs.local.Remove(filepath.FromSlash(name))
	}
	if dir {
		return fs.remote.RemoveDirectory(path.Join(fs.base, name))
	}
	return fs.remote.Remove(path.Join(fs.base, name))
}

func (fs resumeFS) parentIdentity() (string, error) {
	if fs.local != nil {
		root, err := fs.local.Stat(".")
		if err != nil {
			return "", err
		}
		info, err := os.Stat(fs.base)
		if err != nil {
			return "", err
		}
		if !os.SameFile(root, info) {
			return "", ErrEntryChanged
		}
		return localFileIdentity(root), nil
	}
	return remoteExistingPath(fs.remote, fs.base)
}

// A transfer may survive a network failure. Check the identity of the staged
// root without including fields (size, mtime) changed by copying into it.
func fileIdentity(info os.FileInfo) string {
	if stat, ok := info.Sys().(*sftp.FileStat); ok {
		return fmt.Sprintf("%d:%d:%d", stat.UID, stat.GID, info.Mode().Type())
	}
	return localFileIdentity(info)
}

type resumeEntry struct {
	Rel      string
	Dir      bool
	Size     int64
	Revision string
	Modified int64
}

func describeEntry(rel string, info os.FileInfo) resumeEntry {
	return resumeEntry{Rel: rel, Dir: info.IsDir(), Size: info.Size(), Modified: info.ModTime().Unix(), Revision: listedEntry("", info, "", fileIdentity(info)).Revision}
}

// Scan once, then copy from the resulting plan. Sort by actual names so a
// different READDIR order on reconnect is not mistaken for a changed tree.
func (fs resumeFS) walk(ctx context.Context, root string, skipped *models.SFTPSkips, visit func(resumeEntry) error) error {
	var walk func(string, os.FileInfo) error
	walk = func(rel string, info os.FileInfo) error {
		if err := waitForTransfer(ctx); err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			if skipped != nil && rel != "" {
				skipped.Add(rel)
				return nil
			}
			return fmt.Errorf("%w: %s", ErrEntryChanged, path.Join(root, rel))
		}
		if err := visit(describeEntry(rel, info)); err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		dir := path.Join(root, rel)
		children, err := fs.list(ctx, dir)
		if err != nil {
			return err
		}
		sort.Slice(children, func(i, j int) bool { return children[i].Name() < children[j].Name() })
		for i, child := range children {
			if !ValidTransferName(child.Name()) || (i > 0 && children[i-1].Name() == child.Name()) {
				return os.ErrInvalid
			}
			if fs.local != nil {
				child, err = LocalListingInfo(fs.local, dir, child)
				if err != nil {
					return err
				}
			}
			if err := walk(path.Join(rel, child.Name()), child); err != nil {
				return err
			}
		}
		return nil
	}
	info, err := fs.stat(root)
	if err != nil {
		return err
	}
	return walk("", info)
}

func (r *resumableTransfer) copyFile(e resumeEntry, exists bool) error {
	srcName, dstName := path.Join(r.req.Name, e.Rel), path.Join(r.cp.Stage, e.Rel)
	info, err := r.source.stat(srcName)
	if err != nil {
		return err
	}
	if describeEntry(e.Rel, info) != e {
		return ErrEntryChanged
	}
	src, err := r.source.open(srcName, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer src.Close()
	opened, err := src.Stat()
	if err != nil {
		return err
	}
	if describeEntry(e.Rel, opened) != e {
		return ErrEntryChanged
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if exists {
		// Verify every byte claimed as complete. In particular, never infer
		// successful file transfer from size or modification time alone.
		info, err = r.target.stat(dstName)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > e.Size {
			return ErrEntryChanged
		}
		if info.Size() > 0 {
			if err := r.verifyPrefix(src, dstName, info.Size()); err != nil {
				return err
			}
			if info.Size() == e.Size {
				return r.restoreTime(dstName, opened)
			}
		}
		flags = os.O_WRONLY
	}
	dst, err := r.target.open(dstName, flags)
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			_ = dst.Close()
		}
	}()
	var pos int64
	if exists {
		meta, err := dst.Stat()
		if err != nil {
			return err
		}
		if !meta.Mode().IsRegular() || meta.Size() != info.Size() || fileIdentity(meta) != fileIdentity(info) {
			return ErrEntryChanged
		}
		pos, err = dst.Seek(0, io.SeekEnd)
		if err != nil {
			return err
		}
		if pos != info.Size() {
			return ErrEntryChanged
		}
	}
	for pos < e.Size {
		if err := waitForTransfer(r.ctx); err != nil {
			return err
		}
		buf := r.buf[:min(int64(len(r.buf)), e.Size-pos)]
		if _, err := io.ReadFull(src, buf); err != nil {
			return err
		}
		if err := DefaultTransferPool.Limiter().Wait(r.ctx, len(buf)); err != nil {
			return err
		}
		n, err := dst.Write(buf)
		if err != nil {
			return err
		}
		if n != len(buf) {
			return io.ErrShortWrite
		}
		pos += int64(n)
		r.progress.Transferred += int64(n)
		r.emit(false)
	}
	meta, err := src.Stat()
	if err != nil {
		return err
	}
	if describeEntry(e.Rel, meta) != e {
		return ErrEntryChanged
	}
	closed = true
	if err := dst.Close(); err != nil {
		return err
	}
	return r.restoreTime(dstName, opened)
}

func (r *resumableTransfer) restoreTime(name string, info os.FileInfo) error {
	if r.target.local == nil {
		return nil
	}
	return preserveDownloadMtime(filepath.FromSlash(name), info, r.target.local.Chtimes)
}

func (r *resumableTransfer) verifyPrefix(source io.Reader, name string, n int64) error {
	dst, err := r.target.open(name, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer dst.Close()
	for n > 0 {
		if err := waitForTransfer(r.ctx); err != nil {
			return err
		}
		chunk := min(n, int64(len(r.buf)))
		if _, err := io.ReadFull(source, r.buf[:chunk]); err != nil {
			return err
		}
		if _, err := io.ReadFull(dst, r.check[:chunk]); err != nil {
			return err
		}
		if err := DefaultTransferPool.Limiter().Wait(r.ctx, int(chunk)); err != nil {
			return err
		}
		if !bytes.Equal(r.buf[:chunk], r.check[:chunk]) {
			return errors.New("已传输部分校验失败，请清理后重新传输")
		}
		n -= chunk
		r.progress.Transferred += chunk
		r.emit(false)
	}
	return nil
}
