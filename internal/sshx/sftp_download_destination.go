package sshx

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"ding-ssh/internal/i18n"
	"ding-ssh/internal/models"
)

// FolderDownloadDestination previews where a folder download will be written.
func FolderDownloadDestination(remoteDir, selectedDir string) (models.SFTPFolderDestination, error) {
	var destination models.SFTPFolderDestination
	localPath, err := folderDownloadPath(remoteDir, selectedDir)
	if err != nil {
		return destination, err
	}
	destination.LocalPath = localPath
	info, err := os.Lstat(localPath)
	if errors.Is(err, os.ErrNotExist) {
		return destination, nil
	}
	if err != nil {
		return destination, err
	}
	if !info.IsDir() {
		return destination, invalidFolderDestination(localPath)
	}
	destination.Exists = true
	return destination, nil
}

func folderDownloadPath(remoteDir, selectedDir string) (string, error) {
	if selectedDir == "" {
		return "", os.ErrInvalid
	}
	name, err := folderDownloadName(remoteDir)
	if err != nil {
		return "", err
	}
	selectedDir, err = filepath.Abs(selectedDir)
	if err != nil {
		return "", err
	}
	base := filepath.Base(selectedDir)
	if base == name {
		return selectedDir, nil
	}
	if strings.EqualFold(base, name) {
		// Follow the destination volume's case sensitivity.
		selected, selectedErr := os.Lstat(selectedDir)
		matching, matchingErr := os.Lstat(filepath.Join(filepath.Dir(selectedDir), name))
		if selectedErr == nil && matchingErr == nil && os.SameFile(selected, matching) {
			return selectedDir, nil
		}
	}
	return filepath.Join(selectedDir, name), nil
}

func folderDownloadName(remoteDir string) (string, error) {
	name := path.Base(remoteDir)
	if !filepath.IsLocal(name) || name == "." || filepath.Base(name) != name {
		return "", fmt.Errorf(i18n.T("无法将远端文件夹名用于本地下载: %s"), remoteDir)
	}
	return name, nil
}

func invalidFolderDestination(localPath string) error {
	return fmt.Errorf(i18n.T("本地目标被文件或链接占用: %s"), localPath)
}

func openFolderDownloadDestination(localPath string, overwrite bool) (*os.Root, error) {
	localPath = filepath.Clean(localPath)
	parentDir := filepath.Dir(localPath)
	if !filepath.IsAbs(localPath) || parentDir == localPath {
		return nil, os.ErrInvalid
	}
	parent, err := os.OpenRoot(parentDir)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	name := filepath.Base(localPath)
	info, err := parent.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		if err := parent.Mkdir(name, 0o755); err != nil {
			return nil, fmt.Errorf(i18n.T("创建本地目录失败: %w"), err)
		}
		info, err = parent.Lstat(name)
	} else if err == nil && !overwrite {
		return nil, fmt.Errorf(i18n.T("本地目标已存在，请重新下载并确认覆盖: %s"), localPath)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, invalidFolderDestination(localPath)
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, fmt.Errorf(i18n.T("本地目标已更改，请重新下载: %s"), localPath)
	}
	return root, nil
}
