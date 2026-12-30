package apphost

import (
	"context"
	"errors"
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
