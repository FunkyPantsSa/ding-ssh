//go:build !windows

package recording

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func documents() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = filepath.Join(home, ".config")
	}
	if raw, err := os.ReadFile(filepath.Join(xdg, "user-dirs.dirs")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			value, ok := strings.CutPrefix(strings.TrimSpace(line), "XDG_DOCUMENTS_DIR=")
			if !ok {
				continue
			}
			value = strings.Trim(strings.TrimSpace(value), `"`)
			if suffix, ok := strings.CutPrefix(value, "$HOME/"); ok {
				return filepath.Join(home, suffix), nil
			}
			if filepath.IsAbs(value) {
				return filepath.Clean(value), nil
			}
		}
	}
	return filepath.Join(home, "Documents"), nil
}

func privateDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return errors.New("录制目录必须仅允许当前用户访问")
	}
	return nil
}

func diskFree(path string) (uint64, error) {
	var stat unix.Statfs_t
	err := unix.Statfs(path, &stat)
	return uint64(stat.Bavail) * uint64(stat.Bsize), err
}

func isDiskFull(err error) bool {
	return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT)
}
