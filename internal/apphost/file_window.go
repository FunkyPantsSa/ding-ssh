package apphost

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"ding-ssh/internal/models"
	"ding-ssh/internal/sshx"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func fileWindowName(id string) string { return "files-" + id }

func isFileWindow(ctx context.Context, id string) bool {
	if ctx == nil || id == "" {
		return false
	}
	win, _ := ctx.Value(application.WindowKey).(application.Window)
	return win != nil && win.Name() == fileWindowName(id)
}

// Local file access is only bound on the desktop. Never trust the WebView URL
// or a JS-supplied flag to grant it, including in the legacy /tmp-only window.
func (s *SFTPService) checkFileWindow(ctx context.Context, id string) error {
	if !isFileWindow(ctx, id) || s.app.web != nil {
		return errors.New("SFTP 窗口会话不匹配")
	}
	return s.app.ensureUnlocked()
}

type LocalDirectory struct {
	Path    string             `json:"path"`
	Entries []models.SFTPEntry `json:"entries"`
}

func (s *SFTPService) ListLocalDirectory(ctx context.Context, id, dir string) (LocalDirectory, error) {
	if err := s.checkFileWindow(ctx, id); err != nil {
		return LocalDirectory{}, err
	}
	return listLocalDirectory(dir)
}

func listLocalDirectory(dir string) (LocalDirectory, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return LocalDirectory{}, err
		}
		dir = home
	}
	if !filepath.IsAbs(dir) {
		return LocalDirectory{}, errors.New("请输入绝对路径")
	}
	dir = filepath.Clean(dir)
	parent, err := os.Stat(dir)
	if err != nil {
		return LocalDirectory{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return LocalDirectory{}, err
	}
	result := LocalDirectory{Path: filepath.ToSlash(dir), Entries: make([]models.SFTPEntry, 0, len(entries))}
	for _, item := range entries {
		info, err := item.Info()
		if err != nil {
			continue
		}
		result.Entries = append(result.Entries, sshx.LocalEntry(dir, parent, info))
	}
	return result, nil
}

func (s *SFTPService) ChangeLocalEntry(ctx context.Context, id, dir, name, action string, expected *models.SFTPEntry) error {
	if err := s.checkFileWindow(ctx, id); err != nil {
		return err
	}
	return changeLocalEntry(dir, name, action, expected)
}

func changeLocalEntry(dir, name, action string, expected *models.SFTPEntry) error {
	if !filepath.IsAbs(dir) || !sshx.ValidTransferName(name) {
		return errors.New("无效的本地路径")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	switch action {
	case "mkdir":
		return root.Mkdir(name, 0755)
	case "remove":
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		parent, err := root.Stat(".")
		if err != nil {
			return err
		}
		if expected == nil || *expected != sshx.LocalEntry(dir, parent, info) {
			return sshx.ErrEntryChanged
		}
		if !info.IsDir() {
			return root.Remove(name)
		}
		// Protect the user's home and its ancestors, even via an aliased parent.
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		home, err = filepath.EvalSymlinks(home)
		if err != nil {
			return err
		}
		for p := home; ; p = filepath.Dir(p) {
			ancestor, err := os.Stat(p)
			if err != nil {
				return err
			}
			if os.SameFile(ancestor, info) {
				return errors.New("不能删除主目录或其上级目录")
			}
			if filepath.Dir(p) == p {
				break
			}
		}
		return root.RemoveAll(name)
	}
	return os.ErrInvalid
}

func (s *SFTPService) TransferFiles(ctx context.Context, id string, request sshx.FileTransferRequest) (int64, error) {
	if err := s.checkFileWindow(ctx, id); err != nil {
		return 0, err
	}
	return s.app.manager.TransferFiles(id, request)
}

func (s *SFTPService) PauseFileTransfer(ctx context.Context, id, transferID string, paused bool) error {
	if err := s.checkFileWindow(ctx, id); err != nil {
		return err
	}
	return s.app.manager.PauseFileTransfer(id, transferID, paused)
}

func (s *SFTPService) FocusWorkspace(ctx context.Context, id string, settings bool) error {
	if err := s.checkFileWindow(ctx, id); err != nil {
		return err
	}
	if !s.app.focusMainWindow() {
		return errors.New("桌面环境未就绪")
	}
	w := s.app.window
	if settings {
		w.EmitEvent("settings:file-transfer")
	} else {
		w.EmitEvent("tray:open-session", id)
	}
	return nil
}
