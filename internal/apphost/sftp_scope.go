package apphost

import (
	"context"
	"errors"
	"path"
	"strings"

	"ding-ssh/internal/sshx"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Scope is derived from the native caller, never from a root flag supplied by JS.
func sftpWindowScope(ctx context.Context, sessionID string) (string, error) {
	if ctx == nil {
		return "", nil
	}
	window, _ := ctx.Value(application.WindowKey).(application.Window)
	if window != nil && strings.HasPrefix(window.Name(), fileWindowName("")) && !isFileWindow(ctx, sessionID) {
		return "", errors.New("SFTP 窗口会话不匹配")
	}
	if window == nil || !strings.HasPrefix(window.Name(), "sftp-") {
		return "", nil
	}
	if window.Name() != "sftp-"+sessionID {
		return "", errors.New("SFTP 窗口会话不匹配")
	}
	return "/tmp", nil
}

func scopedSFTPRoot(ctx context.Context, id string) []string {
	root, _ := sftpWindowScope(ctx, id)
	if root == "" {
		return nil
	}
	return []string{root}
}

func (a *App) validateSFTPWindowPath(ctx context.Context, id, target string, write, protectRoot bool) error {
	root, err := sftpWindowScope(ctx, id)
	if isFileWindow(ctx, id) {
		if !path.IsAbs(target) || path.Clean(target) != target || strings.ContainsRune(target, 0) || (protectRoot && target == "/") {
			return errors.New("无效的远端路径")
		}
		return a.ensureUnlocked()
	}
	if err != nil || root == "" {
		return err
	}
	if !path.IsAbs(target) || strings.ContainsRune(target, 0) {
		return errors.New("独立 SFTP 仅允许操作 /tmp")
	}
	clean := path.Clean(target)
	if target != clean {
		return errors.New("远端路径必须规范化，且仅允许操作 /tmp")
	}
	if clean != root && !strings.HasPrefix(clean, root+"/") {
		return errors.New("独立 SFTP 仅允许操作 /tmp")
	}
	if protectRoot && clean == root {
		return errors.New("不能修改 /tmp 边界目录本身")
	}
	client, err := a.manager.SftpClient(id)
	if err != nil {
		return err
	}
	if write {
		return sshx.ValidateRemoteWritePath(client, []string{root}, clean, false)
	}
	return sshx.ValidateRemoteReadPath(client, []string{root}, clean)
}
