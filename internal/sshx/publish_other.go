//go:build !windows && !linux && !darwin

package sshx

import "errors"

func renameExclusive(from, to string) error {
	return errors.New("无法安全提交目标，已保留原文件")
}
