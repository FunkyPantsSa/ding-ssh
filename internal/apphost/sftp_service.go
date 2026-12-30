package apphost

import (
	"context"
	"ding-ssh/internal/models"
)

// SFTPService 负责远程与本地文件管理、SFTP 目录同步及传输进度。
type SFTPService struct {
	app *App
}

func NewSFTPService(app *App) *SFTPService {
	return &SFTPService{app: app}
}

func (s *SFTPService) SftpList(ctx context.Context, sessionID, path string, force bool) ([]models.SFTPEntry, error) {
	return s.app.SftpList(ctx, sessionID, path, force)
}

func (s *SFTPService) SftpMkdir(ctx context.Context, sessionID, path string) error {
	return s.app.SftpMkdir(ctx, sessionID, path)
}

func (s *SFTPService) SftpRemove(ctx context.Context, sessionID string, expected models.SFTPEntry) error {
	return s.app.SftpRemove(ctx, sessionID, expected)
}

func (s *SFTPService) SftpRename(ctx context.Context, sessionID, oldPath, newPath string) error {
	return s.app.SftpRename(ctx, sessionID, oldPath, newPath)
}

func (s *SFTPService) SftpUpload(ctx context.Context, sessionID, localPath, remotePath string, expected *models.SFTPEntry) error {
	return s.app.SftpUpload(ctx, sessionID, localPath, remotePath, expected)
}

func (s *SFTPService) SftpUploadFolder(ctx context.Context, sessionID, localDir, remoteDir string) (models.SFTPSkips, error) {
	return s.app.SftpUploadFolder(ctx, sessionID, localDir, remoteDir)
}

func (s *SFTPService) SftpDownload(ctx context.Context, sessionID, remotePath, localPath string) error {
	return s.app.SftpDownload(ctx, sessionID, remotePath, localPath)
}

func (s *SFTPService) SftpDownloadFolder(ctx context.Context, sessionID, remoteDir, localPath string, overwrite bool) (models.SFTPSkips, error) {
	return s.app.SftpDownloadFolder(ctx, sessionID, remoteDir, localPath, overwrite)
}

func (s *SFTPService) SftpFolderDownloadDestination(remoteDir, localDir string) (models.SFTPFolderDestination, error) {
	return s.app.SftpFolderDownloadDestination(remoteDir, localDir)
}

func (s *SFTPService) SftpCancelTransfer(sessionID, direction, name string) error {
	return s.app.SftpCancelTransfer(sessionID, direction, name)
}

func (s *SFTPService) SetSftpPathFromTerminal(sessionID, path string) error {
	return s.app.SetSftpPathFromTerminal(sessionID, path)
}

func (s *SFTPService) SyncSftpToTerminal(ctx context.Context, sessionID, path string) error {
	return s.app.SyncSftpToTerminal(ctx, sessionID, path)
}

func (s *SFTPService) LocalPathIsDir(path string) (bool, error) {
	return s.app.LocalPathIsDir(path)
}

func (s *SFTPService) RevealLocalPath(path string) error {
	return s.app.RevealLocalPath(path)
}

func (s *SFTPService) ReadLocalFileBase64(path string) (string, error) {
	return s.app.ReadLocalFileBase64(path)
}

func (s *SFTPService) WriteLocalFileBase64(path string, dataBase64 string) error {
	return s.app.WriteLocalFileBase64(path, dataBase64)
}

func (s *SFTPService) OpenSFTPWindow(sessionID, title string) error {
	return s.app.OpenSFTPWindow(sessionID, title)
}
