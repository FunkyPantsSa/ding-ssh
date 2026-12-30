package sshx

import (
	"os"
	"strconv"
	"syscall"
)

func localFileIdentity(info os.FileInfo) string {
	if s, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return strconv.FormatInt(s.CreationTime.Nanoseconds(), 10)
	}
	return ""
}
