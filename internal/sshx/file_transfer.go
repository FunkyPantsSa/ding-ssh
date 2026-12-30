package sshx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"ding-ssh/internal/i18n"
	"ding-ssh/internal/models"

	"github.com/google/uuid"
	"github.com/pkg/sftp"
)

// The file window always copies one immediate child to the opposite directory.
// Neither side accepts a filename supplied by the other as a relative path.
type FileTransferRequest struct {
	Expected  *models.SFTPEntry `json:"expected,omitempty"`
	ID        string            `json:"id"`
	Direction string            `json:"direction"`
	Name      string            `json:"name"`
	LocalDir  string            `json:"localDir"`
	RemoteDir string            `json:"remoteDir"`
	IsDir     bool              `json:"isDir"`
	Overwrite bool              `json:"overwrite"`
}

func ValidTransferName(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.Base(name) == name &&
		!strings.ContainsAny(name, "/\\\x00")
}

type fileJob struct {
	request FileTransferRequest
	size    int64
	mu      sync.Mutex
	resume  chan struct{}
}

type fileJobKey struct{}

func (j *fileJob) pause(paused bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if paused && j.resume == nil {
		j.resume = make(chan struct{})
	} else if !paused && j.resume != nil {
		close(j.resume)
		j.resume = nil
	}
}

func waitForTransfer(ctx context.Context) error {
	j, _ := ctx.Value(fileJobKey{}).(*fileJob)
	if j != nil {
		j.mu.Lock()
		resume := j.resume
		j.mu.Unlock()
		if resume != nil {
			select {
			case <-resume:
			case <-ctx.Done():
			}
		}
	}
	return ctx.Err()
}

func (m *Manager) PauseFileTransfer(sessionID, id string, paused bool) error {
	m.transfersMu.Lock()
	defer m.transfersMu.Unlock()
	for _, tr := range m.transfers[sessionID] {
		if tr.id == id && tr.job != nil {
			tr.job.pause(paused)
			return nil
		}
	}
	return errors.New("传输任务不存在或已结束")
}

func (m *Manager) HasFileTransfers(sessionID string) bool {
	m.transfersMu.Lock()
	defer m.transfersMu.Unlock()
	for _, tr := range m.transfers[sessionID] {
		if tr.job != nil {
			return true
		}
	}
	return false
}

// Validate performs the same basic checks before queuing and on every attempt.
func (req FileTransferRequest) Validate() error {
	if _, err := uuid.Parse(req.ID); err != nil || !ValidTransferName(req.Name) ||
		!filepath.IsAbs(req.LocalDir) || !path.IsAbs(req.RemoteDir) || path.Clean(req.RemoteDir) != req.RemoteDir ||
		strings.ContainsRune(req.RemoteDir, 0) || (req.Direction != "upload" && req.Direction != "download") {
		return errors.New("无效的传输路径或任务")
	}
	if req.Overwrite && (req.IsDir || req.Expected == nil || req.Expected.IsDir || req.Expected.Name != req.Name || req.Expected.Revision == "") {
		return ErrEntryChanged
	}
	return nil
}

func (m *Manager) TransferFiles(sessionID string, req FileTransferRequest) (int64, error) {
	if err := req.Validate(); err != nil {
		return 0, err
	}
	local := filepath.Join(req.LocalDir, req.Name)
	remote := path.Join(req.RemoteDir, req.Name)
	job := &fileJob{request: req}
	var err error
	switch {
	case req.Direction == "upload" && req.IsDir:
		err = m.sftpUploadFolder(sessionID, local, req.RemoteDir, job, &models.SFTPSkips{}, remote)
	case req.Direction == "upload":
		err = m.sftpUpload(sessionID, local, remote, job, nil)
	case req.IsDir:
		err = m.sftpDownloadFolder(sessionID, remote, local, false, job, &models.SFTPSkips{})
	default:
		err = m.sftpDownload(sessionID, remote, local, job)
	}
	return job.size, err
}

func (j *fileJob) check(client *sftp.Client) error {
	req := j.request
	sourcePath := filepath.Join(req.LocalDir, req.Name)
	targetPath := path.Join(req.RemoteDir, req.Name)
	sourceStat, targetStat := os.Lstat, client.Lstat
	if req.Direction == "download" {
		sourceStat, targetStat = targetStat, sourceStat
		sourcePath, targetPath = targetPath, sourcePath
	}
	info, err := sourceStat(sourcePath)
	if err != nil {
		return err
	}
	if info.IsDir() != req.IsDir || (!req.IsDir && !info.Mode().IsRegular()) {
		return errors.New("来源已改变或不支持传输此类型的文件")
	}
	j.size = info.Size()
	if req.Overwrite {
		if req.IsDir {
			return ErrEntryChanged
		}
		if req.Direction == "download" {
			return checkOverwrite(nil, targetPath, req.Expected)
		}
		return checkOverwrite(client, targetPath, req.Expected)
	}
	_, err = targetStat(targetPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("目标已存在，请刷新目录后重试")
}

// Both the drawer and the desktop window use the same session lifetime,
// progress events and cancellation registry.
type fileCopy struct {
	ctx    context.Context
	client *sftp.Client
	tr     *activeTransfer
}

func (m *Manager) startFileCopy(sessionID, direction, name string, job *fileJob) (*fileCopy, error) {
	s, err := m.get(sessionID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(s.terminalContext())
	ctx, tr, err := m.beginTransfer(ctx, sessionID, direction, name, cancel, job)
	if err != nil {
		cancel()
		return nil, err
	}
	client, err := s.SftpClient()
	if err != nil {
		err = fmt.Errorf(i18n.T("建立 SFTP 连接失败: %w"), err)
	} else if job != nil {
		err = job.check(client)
	}
	if err != nil {
		cancel()
		m.unregisterTransfer(tr)
		return nil, err
	}
	return &fileCopy{ctx, client, tr}, nil
}

func (m *Manager) endFileCopy(c *fileCopy) {
	c.tr.cancel()
	m.unregisterTransfer(c.tr)
}

// Register before scanning folders so cancellation also applies to preparation.
func (m *Manager) beginTransfer(ctx context.Context, sessionID, direction, name string, cancel context.CancelFunc, job *fileJob) (context.Context, *activeTransfer, error) {
	var tr *activeTransfer
	if job == nil {
		tr = m.registerTransfer(sessionID, direction, name, cancel)
	} else {
		tr = &activeTransfer{id: job.request.ID, sessionID: sessionID, direction: direction, name: name, cancel: cancel, job: job}
		m.transfersMu.Lock()
		defer m.transfersMu.Unlock()
		for _, other := range m.transfers[sessionID] {
			if tr.id == other.id {
				return nil, nil, errors.New("传输任务已存在")
			}
		}
		m.transfers[sessionID] = append(m.transfers[sessionID], tr)
		ctx = context.WithValue(ctx, fileJobKey{}, job)
	}
	return context.WithValue(ctx, transferContextKey{}, tr.id), tr, nil
}

func (j *fileJob) publishLocal(temp, target string) error {
	if j != nil && j.request.Overwrite {
		if err := checkOverwrite(nil, target, j.request.Expected); err != nil {
			return err
		}
	}
	if j == nil || j.request.Overwrite {
		return replaceLocalFile(temp, target)
	}
	// Exclusive rename works on volumes without hard links. Never fall back
	// to os.Rename, which can overwrite a late arrival on Unix.
	err := renameExclusive(temp, target)
	if err == nil || j.request.IsDir || errors.Is(err, os.ErrExist) {
		return err
	}
	if linkErr := os.Link(temp, target); linkErr != nil {
		return errors.Join(err, linkErr)
	}
	return os.Remove(temp)
}

func (j *fileJob) publishRemote(client *sftp.Client, temp, target string) error {
	var expected *models.SFTPEntry
	if j != nil && j.request.Overwrite {
		expected = j.request.Expected
	}
	return publishUpload(client, temp, target, expected)
}

// Only a freshly confirmed regular file may be replaced. Repeat the check
// after staging, as another writer may have arrived during a long upload.
func checkUploadTarget(client *sftp.Client, target string, expected *models.SFTPEntry) error {
	if expected != nil {
		return checkOverwrite(client, target, expected)
	}
	_, err := client.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		return errors.New("目标已存在，请刷新目录后重试")
	}
	return err
}

func publishUpload(client *sftp.Client, temp, target string, expected *models.SFTPEntry) error {
	if err := checkUploadTarget(client, target, expected); err != nil {
		return err
	}
	if expected != nil {
		return replaceRemoteFile(client, temp, target)
	}
	return client.Rename(temp, target)
}

func (m *Manager) SftpUploadTarget(sessionID, target string) (*models.SFTPEntry, error) {
	client, err := m.SftpClient(sessionID)
	if err != nil {
		return nil, err
	}
	info, err := client.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("存在同名文件夹或类型冲突，请更换目标目录")
	}
	entry := RemoteEntry(client, target, info)
	return &entry, nil
}
