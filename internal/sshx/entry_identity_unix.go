//go:build !windows

package sshx

import (
	"fmt"
	"os"
	"syscall"
)

func localFileIdentity(info os.FileInfo) string {
	if s, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", s.Dev, s.Ino)
	}
	return ""
}
