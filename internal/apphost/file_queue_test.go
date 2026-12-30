package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ding-ssh/internal/models"
	"ding-ssh/internal/sshx"
	"ding-ssh/internal/store"
	"github.com/google/uuid"
)

func newQueueFixture(t *testing.T) (*App, DesktopSession, sshx.FileTransferRequest) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.OpenSQLite(filepath.Join(dir, "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	info := DesktopSession{SessionInfo: models.SessionInfo{SessionID: "one", User: "u", Host: "example", CreatedAt: 1, Status: models.StatusConnected}, Kind: "ssh", Node: models.ServerNode{ID: "server", Port: 22}}
	req := sshx.FileTransferRequest{ID: uuid.NewString(), LocalDir: dir, RemoteDir: "/test", Name: "target", Direction: "download"}
	return &App{db: db}, info, req
}

func TestFileQueueLifecycle(t *testing.T) {
	a, info, req := newQueueFixture(t)
	q := &a.fileQueue
	if err := q.load(a.db); err != nil {
		t.Fatal(err)
	}
	// Occupy both workers and check a third task stays queued.
	for _, name := range []string{"a", "b"} {
		r := req
		r.Name = name
		r.ID = uuid.NewString()
		_, cancel := context.WithCancel(context.Background())
		defer cancel()
		q.tasks = append(q.tasks, &queuedFile{session: info.SessionID, cancel: cancel, FileTask: FileTask{Request: r, State: "running"}})
	}
	if err := a.enqueueFile(info, req, 100); err != nil {
		t.Fatal(err)
	}
	if len(q.tasks) != 3 || q.tasks[2].State != "waiting" || !q.active("one") || q.active("two") {
		t.Fatal("incorrect scheduling")
	}
	collision := req
	collision.ID = uuid.NewString()
	if err := a.enqueueFile(info, collision, 100); err == nil {
		t.Fatal("allowed two writes to one file")
	}
	// A restarted process must not silently run an old queued request.
	other := &App{db: a.db}
	if err := other.fileQueue.load(a.db); err != nil {
		t.Fatal(err)
	}
	if tasks := other.fileQueue.tasks; len(tasks) != 1 || tasks[0].State != "interrupted" || tasks[0].Request != req {
		t.Fatal("pending job lost")
	}
	task := q.tasks[2]
	task.State = "running"
	_, task.cancel = context.WithCancel(context.Background())
	q.progress(models.SFTPTransferEvent{TransferID: req.ID, SessionID: "one", Scanning: true, Scanned: 12, Total: 100})
	q.progress(models.SFTPTransferEvent{TransferID: req.ID, SessionID: "two", Total: 400})
	if !task.Scanning || task.Scanned != 12 || task.Size != 100 {
		t.Fatal("scan state or session isolation lost")
	}
	task.hasCheckpoint = true
	if _, err := a.db.Exec("UPDATE file_jobs SET checkpoint=? WHERE task_id=?", []byte("opaque"), req.ID); err != nil {
		t.Fatal(err)
	}
	a.finishFile(task, 0, errors.New("offline"), false)
	if task.State != "interrupted" || task.Error != "offline" {
		t.Fatal("interruption missing")
	}
	var restored fileQueue
	if err := restored.load(a.db); err != nil {
		t.Fatal(err)
	}
	if len(restored.tasks) != 1 {
		t.Fatal("lost job")
	}
	if data, err := restored.tasks[0].checkpoint(a.db); err != nil || string(data) != "opaque" {
		t.Fatal("checkpoint lost")
	}
	a.finishFile(task, 100, nil, false)
	var after fileQueue
	if err := after.load(a.db); err != nil || len(after.tasks) != 0 {
		t.Fatal("completed task resurrected", err)
	}
	h, err := store.ReadTransferHistory(a.db, -1)
	if err != nil || len(h.Records) != 1 {
		t.Fatal(h, err)
	}
	r := h.Records[0]
	if r.Status != "done" || r.Transferred != 100 || r.ID != req.ID || r.Endpoint != `["server","u","example",22]` {
		t.Fatal(r)
	}
}

func TestFileQueueCancellationAndScope(t *testing.T) {
	a, info, req := newQueueFixture(t)
	service := NewSFTPService(a)
	if _, err := service.FileTransferQueue(windowContext("files-other"), info.SessionID); err == nil {
		t.Fatal("foreign window read jobs")
	}
	if err := service.QueueFileTransfer(windowContext("files-one"), "one", req, 10); err == nil {
		t.Fatal("locked session accepted transfer")
	}
	task := &queuedFile{session: "one", FileTask: FileTask{State: "cancelling", Request: req, Transferred: 9, Size: 10}}
	a.fileQueue.tasks = append(a.fileQueue.tasks, task)
	a.finishFile(task, 0, sshx.ErrTransferCancelled, false)
	h, err := store.ReadTransferHistory(a.db, -1)
	if err != nil || len(h.Records) != 1 || h.Records[0].Status != "cancelled" || h.Records[0].Transferred != 9 || a.fileQueue.active("one") {
		t.Fatal(h, err)
	}
}

func TestFileQueueOverlappingPaths(t *testing.T) {
	if !overlaps("/dir/a", "/dir/a/item") || !overlaps("/dir/a", "/dir/a") || overlaps("/dir/a", "/dir/ab") {
		t.Fatal("path segment matching")
	}
}

func persistedQueueTask(t *testing.T, a *App, info DesktopSession, req sshx.FileTransferRequest) *queuedFile {
	t.Helper()
	raw, err := json.Marshal(FileTask{Request: req, State: "running", Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.db.Exec("INSERT INTO file_jobs(task_id,endpoint,task,checkpoint) VALUES(?,?,?,?)", req.ID, fileEndpoint(info), raw, []byte("checkpoint")); err != nil {
		t.Fatal(err)
	}
	q := &a.fileQueue
	if err = q.load(a.db); err != nil {
		t.Fatal(err)
	}
	task := q.tasks[0]
	task.session = info.SessionID
	return task
}

func TestFileQueueHistoryFailureOnlyRetriesHistory(t *testing.T) {
	for _, status := range []string{"done", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			a, info, req := newQueueFixture(t)
			task := persistedQueueTask(t, a, info, req)
			task.State = "running"
			task.SFTPSkips = models.SFTPSkips{Skipped: 2, SkippedExample: "alias"}
			if _, err := a.db.Exec("CREATE TRIGGER fail_history BEFORE INSERT ON transfer_history BEGIN SELECT RAISE(ABORT,'simulated history I/O failure'); END"); err != nil {
				t.Fatal(err)
			}
			var result error
			if status == "cancelled" {
				result = sshx.ErrTransferCancelled
			}
			a.finishFile(task, 100, result, false)
			if len(a.fileQueue.tasks) != 0 || len(a.fileQueue.pending) != 1 {
				t.Fatal("expected a pending history write only")
			}
			restored := &App{db: a.db}
			if err := restored.recoverTransferHistory(); err == nil {
				t.Fatal("expected persistent failure")
			}
			if len(restored.fileQueue.tasks) != 0 || len(restored.fileQueue.pending) != 1 {
				t.Fatal("restored an already finished job")
			}
			if _, err := a.db.Exec("DROP TRIGGER fail_history"); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := restored.recoverTransferHistory(); err != nil {
					t.Fatal(err)
				}
			}
			h, err := store.ReadTransferHistory(a.db, -1)
			if err != nil || len(h.Records) != 1 || h.Records[0].Status != status || h.Records[0].ID != req.ID || h.Records[0].Skipped != 2 || h.Records[0].SkippedExample != "alias" {
				t.Fatal(h, err)
			}
			var q fileQueue
			if err = q.load(a.db); err != nil || len(q.tasks)+len(q.pending) != 0 {
				t.Fatal("stale jobs", err)
			}
		})
	}
}

func TestFileQueueForgetOnlyInterruptedMetadata(t *testing.T) {
	a, info, req := newQueueFixture(t)
	task := persistedQueueTask(t, a, info, req)
	target := filepath.Join(req.LocalDir, req.Name)
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	other := info
	other.Host = "another.example"
	if err := a.controlFileTransfer(other, req.ID, "forget"); err == nil {
		t.Fatal("foreign endpoint")
	}
	task.State = "running"
	if err := a.controlFileTransfer(info, req.ID, "forget"); err == nil {
		t.Fatal("active task removed")
	}
	task.State = "interrupted"
	if _, err := a.db.Exec("CREATE TRIGGER fail_forget BEFORE DELETE ON file_jobs BEGIN SELECT RAISE(ABORT,'busy'); END"); err != nil {
		t.Fatal(err)
	}
	if err := a.controlFileTransfer(info, req.ID, "forget"); err == nil || len(a.fileQueue.tasks) != 1 {
		t.Fatal("lost job on SQL error")
	}
	if _, err := a.db.Exec("DROP TRIGGER fail_forget"); err != nil {
		t.Fatal(err)
	}
	info.Status = models.StatusDisconnected
	if err := a.controlFileTransfer(info, req.ID, "forget"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatal("target modified", err)
	}
	if a.fileQueue.conflict(req, fileEndpoint(info), nil) {
		t.Fatal("path still blocked")
	}
	var restored fileQueue
	if err := restored.load(a.db); err != nil || len(restored.tasks) != 0 {
		t.Fatal("forgotten job resurrected", err)
	}
}
