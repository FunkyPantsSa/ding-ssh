package sshx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ding-ssh/internal/models"
	"github.com/google/uuid"
)

func TestFileWindowTransfers(t *testing.T) {
	local, remote := t.TempDir(), t.TempDir()
	state := &sessionSFTP{client: startInProcessSFTP(t, remote)}
	state.once.Do(func() {})
	var last models.SFTPTransferEvent
	m := NewManager(func(_ string, v any) {
		if e, ok := v.(models.SFTPTransferEvent); ok && e.Done {
			last = e
		}
	})
	m.sessions["a"] = &Session{ID: "a", sftpState: state}
	for _, folder := range []bool{false, true} {
		name := map[bool]string{false: "data.txt", true: "子目录"}[folder]
		rel := name
		if folder {
			rel = filepath.Join(name, "sub", "nested.txt")
		}
		data := []byte("sftp contents")
		writeFile(t, filepath.Join(local, rel), data)
		req := FileTransferRequest{ID: uuid.NewString(), Name: name, LocalDir: local, RemoteDir: remoteTestPath(remote), Direction: "upload", IsDir: folder}
		n, err := m.TransferFiles("a", req)
		if err != nil || n != int64(len(data)) || last.TransferID != req.ID || last.Transferred != n {
			t.Fatalf("upload %d %v %+v", n, err, last)
		}
		assertFileContent(t, filepath.Join(remote, rel), data)
		if _, err := m.TransferFiles("a", req); err == nil {
			t.Fatal("overwrote without confirmation")
		}
		req.ID = uuid.NewString()
		req.Direction = "download"
		req.LocalDir = t.TempDir()
		n, err = m.TransferFiles("a", req)
		if err != nil || n != int64(len(data)) || last.TransferID != req.ID || last.Transferred != n {
			t.Fatalf("download %d %v %+v", n, err, last)
		}
		assertFileContent(t, filepath.Join(req.LocalDir, rel), data)
		if _, err := m.TransferFiles("a", req); err == nil {
			t.Fatal("download overwrote without confirmation")
		}
		req.Overwrite = true
		parent, err := os.Stat(req.LocalDir)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(filepath.Join(req.LocalDir, name))
		if err != nil {
			t.Fatal(err)
		}
		expected := LocalEntry(req.LocalDir, parent, info)
		req.Expected = &expected
		if _, err := m.TransferFiles("a", req); (err != nil) != folder {
			t.Fatalf("overwrite folder=%v: %v", folder, err)
		}
		if m.HasFileTransfers("a") {
			t.Fatal("transfer leaked")
		}
	}
	for _, name := range []string{"", "..", ".", "../x", "/path", "a/b", "a\\b", "nul\x00byte"} {
		if ValidTransferName(name) {
			t.Fatalf("unsafe transfer name %q", name)
		}
	}
}

func TestPauseResumeAndCancelFileTransferByID(t *testing.T) {
	m := NewManager(nil)
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	id := uuid.NewString()
	job := &fileJob{request: FileTransferRequest{ID: id}}
	ctx, tr, err := m.beginTransfer(parent, "a", "download", "file", cancel, job)
	if err != nil {
		t.Fatal(err)
	}
	defer m.unregisterTransfer(tr)
	if !m.HasFileTransfers("a") || m.HasFileTransfers("b") {
		t.Fatal("different windows share state")
	}
	if err := m.PauseFileTransfer("b", id, true); err == nil {
		t.Fatal("paused a different session")
	}
	for _, stop := range []bool{false, true} {
		if err := m.PauseFileTransfer("a", id, true); err != nil {
			t.Fatal(err)
		}
		finished := make(chan error, 1)
		go func() { finished <- waitForTransfer(ctx) }()
		select {
		case <-finished:
			t.Fatal("paused copy continued")
		case <-time.After(25 * time.Millisecond):
		}
		if stop {
			err = m.SftpCancelTransfer("a", "download", "@id:"+id)
		} else {
			err = m.PauseFileTransfer("a", id, false)
		}
		if err != nil {
			t.Fatal(err)
		}
		select {
		case err = <-finished:
			if stop != errors.Is(err, context.Canceled) {
				t.Fatalf("cancel=%v err=%v", stop, err)
			}
		case <-time.After(time.Second):
			t.Fatal("paused copy blocked")
		}
	}
}

func TestFileWindowDoesNotReplaceLateDestination(t *testing.T) {
	dir := t.TempDir()
	temp, target := filepath.Join(dir, "temp"), filepath.Join(dir, "target")
	writeFile(t, temp, []byte("temp"))
	writeFile(t, target, []byte("existing"))
	job := &fileJob{}
	if err := job.publishLocal(temp, target); err == nil {
		t.Fatal("replaced unexpected file")
	}
	assertFileContent(t, target, []byte("existing"))
	if err := os.Remove(temp); err != nil {
		t.Fatal(err)
	}
}
