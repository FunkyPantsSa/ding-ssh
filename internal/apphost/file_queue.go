package apphost

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"
	"ding-ssh/internal/sshx"
	"ding-ssh/internal/store"
)

// The window owns a view. The process owns the workers. A checkpoint never
// crosses the Wails boundary, including on a retry or cleanup request.
type FileTask struct {
	models.SFTPSkips
	Request     sshx.FileTransferRequest `json:"request"`
	State       string                   `json:"state"`
	StartedAt   int64                    `json:"startedAt"`
	Transferred int64                    `json:"transferred"`
	Size        int64                    `json:"size"`
	Scanning    bool                     `json:"scanning"`
	Scanned     int64                    `json:"scanned"`
	Error       string                   `json:"error"`
}

type queuedFile struct {
	FileTask
	session       string
	endpoint      string
	server        string
	host          string
	created       int64
	hasCheckpoint bool
	cancel        context.CancelFunc
}

// A finished row has no resumable checkpoint. It survives a failed history
// transaction, and only the database write may be retried after a restart.
type persistedFile struct {
	FileTask
	Finished *store.TransferRecord `json:"finished,omitempty"`
}

type fileQueue struct {
	pending  []store.TransferRecord
	mu       sync.Mutex
	tasks    []*queuedFile
	stopping bool
	loaded   bool
	workers  sync.WaitGroup
}

func fileEndpoint(info DesktopSession) string {
	// Keep the existing JS endpoint format, including literal <, >, &.
	var buf strings.Builder
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode([]any{info.Node.ID, info.User, info.Host, info.Node.Port})
	return strings.TrimSpace(buf.String())
}

func (s *SFTPService) fileSession(ctx context.Context, id string) (DesktopSession, error) {
	if err := s.checkFileWindow(ctx, id); err != nil {
		return DesktopSession{}, err
	}
	info, err := s.app.GetDesktopSession(id)
	if err != nil || info.Kind != "ssh" {
		return DesktopSession{}, errors.New("SFTP 需要已连接的远端会话")
	}
	if s.app.db == nil {
		return DesktopSession{}, errors.New("本地传输历史不可用")
	}
	return info, nil
}

func (q *fileQueue) load(db *sql.DB) error {
	if q.loaded {
		return nil
	}
	rows, err := db.Query("SELECT task_id, endpoint, task, checkpoint IS NOT NULL FROM file_jobs ORDER BY rowid")
	if err != nil {
		return err
	}
	defer rows.Close()
	var tasks []*queuedFile
	var pending []store.TransferRecord
	for rows.Next() {
		var raw []byte
		t := &queuedFile{}
		var id string
		if err := rows.Scan(&id, &t.endpoint, &raw, &t.hasCheckpoint); err != nil {
			return err
		}
		var row persistedFile
		if err := json.Unmarshal(raw, &row); err != nil {
			return err
		}
		if id != row.Request.ID {
			return errors.New("无效的传输记录")
		}
		if r := row.Finished; r != nil {
			if r.ID != id || r.Endpoint != t.endpoint {
				return errors.New("无效的传输记录")
			}
			pending = append(pending, *r)
			continue
		}
		t.FileTask = row.FileTask
		// Never start a transfer merely because a server was reconnected.
		t.State = "interrupted"
		t.Scanning = false
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	q.loaded = true
	q.tasks = tasks
	q.pending = pending
	return nil
}

// Called under q.mu on history/queue reads, including the first read after a
// restart. Stop on failure instead of spinning or rescheduling file transfers.
func (a *App) flushPendingHistoryLocked() error {
	q := &a.fileQueue
	for len(q.pending) != 0 {
		rev, err := store.FinishFileJob(a.db, q.pending[0])
		if err != nil {
			return err
		}
		q.pending = q.pending[1:]
		a.emit("sftp:history", rev)
	}
	return nil
}

func (s *SFTPService) FileTransferQueue(ctx context.Context, id string) ([]FileTask, error) {
	info, err := s.fileSession(ctx, id)
	if err != nil {
		return nil, err
	}
	q := &s.app.fileQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	if err = q.load(s.app.db); err != nil {
		return nil, err
	}
	if err := s.app.flushPendingHistoryLocked(); err != nil {
		s.app.emit("sftp:history-error:"+id, err.Error())
	}
	endpoint := fileEndpoint(info)
	list := []FileTask{}
	for _, t := range q.tasks {
		if t.endpoint == endpoint && (t.session == id || t.State == "interrupted") {
			list = append(list, t.FileTask)
		}
	}
	return list, nil
}

func overlaps(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func localTaskPath(req sshx.FileTransferRequest) string {
	p := filepath.ToSlash(filepath.Join(req.LocalDir, req.Name))
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p = strings.ToLower(p)
	}
	return p
}

func (q *fileQueue) conflict(req sshx.FileTransferRequest, endpoint string, skip *queuedFile) bool {
	for _, t := range q.tasks {
		if t == skip {
			continue
		}
		other := t.Request
		if req.ID == other.ID || ((other.Direction == "download" || req.Direction == "download") &&
			(t.State != "interrupted" || t.endpoint == endpoint) && overlaps(localTaskPath(req), localTaskPath(other))) ||
			(t.endpoint == endpoint && overlaps(path.Join(req.RemoteDir, req.Name), path.Join(other.RemoteDir, other.Name))) {
			return true
		}
	}
	return false
}

func (s *SFTPService) QueueFileTransfer(ctx context.Context, id string, req sshx.FileTransferRequest, size int64) error {
	info, err := s.fileSession(ctx, id)
	if err != nil {
		return err
	}
	if info.Status != models.StatusConnected {
		return errors.New("SFTP 需要已连接的远端会话")
	}
	if err := req.Validate(); err != nil {
		return err
	}
	return s.app.enqueueFile(info, req, size)
}

func (a *App) enqueueFile(info DesktopSession, req sshx.FileTransferRequest, size int64) error {
	q := &a.fileQueue
	task := &queuedFile{
		FileTask: FileTask{Request: req, Size: max(size, 0), State: "waiting"},
		endpoint: fileEndpoint(info), session: info.SessionID, created: info.CreatedAt,
		server: info.ServerName, host: info.Host,
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := q.load(a.db); err != nil {
		return err
	}
	if q.stopping || q.conflict(req, task.endpoint, nil) {
		return errors.New("该路径正在传输中")
	}
	raw, err := json.Marshal(task.FileTask)
	if err != nil {
		return err
	}
	if _, err = a.db.Exec("INSERT INTO file_jobs(task_id,endpoint,task) VALUES(?,?,?)", req.ID, task.endpoint, raw); err != nil {
		return err
	}
	q.tasks = append(q.tasks, task)
	a.startFilesLocked(task.session)
	return nil
}

func (q *fileQueue) active(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.ContainsFunc(q.tasks, func(t *queuedFile) bool { return t.session == id && t.State != "interrupted" })
}

func (a *App) startFilesLocked(session string) {
	q := &a.fileQueue
	if q.stopping {
		return
	}
	slots := 2
	for _, task := range q.tasks {
		if task.session == session && task.cancel != nil {
			slots--
		}
	}
	for _, task := range q.tasks {
		if slots <= 0 {
			break
		}
		if task.session != session || task.State != "waiting" {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		task.cancel = cancel
		task.State = "running"
		if task.StartedAt == 0 {
			task.StartedAt = time.Now().UnixMilli()
		}
		slots--
		q.workers.Go(func() { a.runFile(ctx, task) })
	}
	a.emit("sftp:queue:"+session, true)
}

func (q *fileQueue) progress(evt models.SFTPTransferEvent) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, t := range q.tasks {
		if t.Request.ID == evt.TransferID && t.session == evt.SessionID && t.cancel != nil {
			t.Transferred = evt.Transferred
			t.Size = evt.Total
			t.Scanning, t.Scanned = evt.Scanning, evt.Scanned
			t.SFTPSkips = evt.SFTPSkips
			return
		}
	}
}

// Folder manifests can be large. Read only when a worker needs the manifest,
// not when opening the queue or inspecting other endpoints' tasks.
func (t *queuedFile) checkpoint(db *sql.DB) ([]byte, error) {
	if !t.hasCheckpoint {
		return nil, nil
	}
	var data []byte
	if err := db.QueryRow("SELECT checkpoint FROM file_jobs WHERE task_id=?", t.Request.ID).Scan(&data); err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("断点数据不可用")
	}
	return data, nil
}

func (a *App) runFile(ctx context.Context, t *queuedFile) {
	q := &a.fileQueue
	// Validate the actual connection again after waiting for a slot.
	info, node, err := a.manager.DescribeSession(t.session)
	if err != nil || info.Status != models.StatusConnected || info.CreatedAt != t.created || fileEndpoint(DesktopSession{SessionInfo: info, Node: node}) != t.endpoint {
		a.finishFile(t, 0, errors.New("会话已变化，请重新确认传输"), true)
		return
	}
	data, err := t.checkpoint(a.db)
	if err != nil {
		a.finishFile(t, 0, err, true)
		return
	}
	save := func(checkpoint []byte) error {
		// Empty checkpoints are retired atomically with the history write.
		if len(checkpoint) == 0 {
			return nil
		}
		if _, err := a.db.Exec("UPDATE file_jobs SET checkpoint=? WHERE task_id=?", checkpoint, t.Request.ID); err != nil {
			return err
		}
		q.mu.Lock()
		t.hasCheckpoint = true
		q.mu.Unlock()
		return nil
	}
	size, err := a.manager.TransferFilesResumable(ctx, t.session, t.Request, data, save)
	a.finishFile(t, size, err, false)
}

func (a *App) finishFile(t *queuedFile, size int64, err error, detached bool) {
	q := &a.fileQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	session := t.session
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.Scanning = false
	t.Error = ""
	status := "done"
	switch {
	case err == nil:
		t.Size = size
		t.Transferred = size
	case errors.Is(err, sshx.ErrTransferCancelled) || (t.State == "cancelling" && !t.hasCheckpoint):
		status = "cancelled"
	default:
		t.Error = err.Error()
		status = "error"
	}
	if status == "error" && (t.hasCheckpoint || detached) {
		t.State = "interrupted"
		raw, _ := json.Marshal(t.FileTask)
		if _, saveErr := a.db.Exec("UPDATE file_jobs SET task=? WHERE task_id=?", raw, t.Request.ID); saveErr != nil {
			logx.Warnf("save interrupted transfer: %v", saveErr)
		}
		a.emit("sftp:queue-recovery", true)
	} else {
		finished := time.Now().UnixMilli()
		started := t.StartedAt
		if started == 0 {
			started = finished
		}
		duration := max(int64(1), finished-started)
		r := t.Request
		record := store.TransferRecord{SFTPSkips: t.SFTPSkips, ID: r.ID, Endpoint: t.endpoint, IsDir: r.IsDir, Direction: r.Direction, Name: r.Name, Size: t.Size, Transferred: t.Transferred,
			StartedAt: started, FinishedAt: finished, DurationMS: duration, AvgBytesPerSec: float64(t.Transferred) * 1000 / float64(duration),
			ServerName: t.server, Host: t.host, RemotePath: path.Join(r.RemoteDir, r.Name), LocalPath: filepath.ToSlash(filepath.Join(r.LocalDir, r.Name)), Status: status, Error: t.Error}
		// Mark the job terminal before writing history. If even that write
		// fails, still attempt the atomic finish and keep a retry in memory.
		raw, saveErr := json.Marshal(persistedFile{FileTask: t.FileTask, Finished: &record})
		if saveErr == nil {
			_, saveErr = a.db.Exec("UPDATE file_jobs SET task=?, checkpoint=NULL WHERE task_id=?", raw, r.ID)
		}
		if rev, dbErr := store.FinishFileJob(a.db, record); dbErr == nil {
			a.emit("sftp:history", rev)
		} else {
			q.pending = append(q.pending, record)
			failure := errors.Join(saveErr, dbErr)
			logx.Errorf("finish transfer history: %v", failure)
			a.emit("sftp:history-error:"+session, failure.Error())
		}
		q.tasks = slices.DeleteFunc(q.tasks, func(task *queuedFile) bool { return task == t })
		a.emit("sftp:queue-done:"+session, record)
		if t.State == "cancelling" {
			a.emit("sftp:queue-recovery", true)
		}
	}
	a.startFilesLocked(session)
}

// A waiting retry already has a partial file. Cancel it using the same
// verified cleanup as an interrupted task, never by deleting its final path.
func (a *App) discardFileLocked(t *queuedFile) {
	t.State = "cancelling"
	a.fileQueue.workers.Go(func() {
		data, err := t.checkpoint(a.db)
		if err == nil && len(data) > 0 {
			err = a.manager.DiscardFileTransfer(t.session, t.Request, data)
		}
		if err == nil {
			err = sshx.ErrTransferCancelled
		}
		a.finishFile(t, 0, err, false)
	})
}

func (s *SFTPService) ControlFileTransfer(ctx context.Context, id, taskID, action string) error {
	info, err := s.fileSession(ctx, id)
	if err != nil {
		return err
	}
	return s.app.controlFileTransfer(info, taskID, action)
}

func (a *App) controlFileTransfer(info DesktopSession, taskID, action string) error {
	id := info.SessionID
	q := &a.fileQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopping {
		return errors.New("应用正在退出")
	}
	for _, t := range q.tasks {
		if t.Request.ID != taskID || t.endpoint != fileEndpoint(info) {
			continue
		}
		if t.State == "interrupted" {
			if action == "forget" && t.cancel == nil {
				// No remote or filesystem access. Only the scoped interrupted
				// record is removed, even if the original path has been reused.
				result, err := a.db.Exec("DELETE FROM file_jobs WHERE task_id=? AND endpoint=?", taskID, t.endpoint)
				if err != nil {
					return err
				}
				if n, err := result.RowsAffected(); err != nil || n != 1 {
					return errors.New("传输任务不存在或已结束")
				}
				q.tasks = slices.DeleteFunc(q.tasks, func(task *queuedFile) bool { return task == t })
				a.emit("sftp:queue-recovery", true)
				return nil
			}
			if info.Status != models.StatusConnected {
				return errors.New("SFTP 需要已连接的远端会话")
			}
			t.session, t.server, t.host, t.created = id, info.ServerName, info.Host, info.CreatedAt
			switch action {
			case "retry":
				if q.conflict(t.Request, t.endpoint, t) {
					return errors.New("该路径正在传输中")
				}
				t.State = "waiting"
				t.Error = ""
				a.startFilesLocked(id)
			case "discard":
				a.discardFileLocked(t)
			default:
				return errors.New("请确认恢复或清理任务")
			}
			a.emit("sftp:queue-recovery", true)
			return nil
		}
		if t.session != id {
			break
		}
		switch {
		case action == "cancel" && t.State == "waiting":
			a.discardFileLocked(t)
		case action == "cancel" && t.cancel != nil:
			t.State = "cancelling"
			t.cancel()
		case action == "pause" && t.State == "running", action == "resume" && t.State == "paused":
			if err := a.manager.PauseFileTransfer(id, taskID, action == "pause"); err != nil {
				return err
			}
			t.State = "running"
			if action == "pause" {
				t.State = "paused"
			}
		default:
			return fmt.Errorf("无效的传输状态 %s", t.State)
		}
		a.emit("sftp:queue:"+id, true)
		return nil
	}
	return errors.New("传输任务不存在或已结束")
}
