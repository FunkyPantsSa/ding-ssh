package sshx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ding-ssh/internal/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

type resumeFixture struct {
	m              *Manager
	s              *Session
	req            FileTransferRequest
	source, target string
	checkpoint     []byte
	events         []models.SFTPTransferEvent
}

func resumeKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newResumeFixture(t *testing.T, direction string, folder bool) *resumeFixture {
	t.Helper()
	local, remote := t.TempDir(), t.TempDir()
	state := &sessionSFTP{client: startInProcessSFTP(t, remote)}
	state.once.Do(func() {})
	transport := &terminalTransport{hosts: []trustedTerminalHost{{address: "host:22", key: resumeKey(t)}}, profile: []terminalHopProfile{{address: terminalHopAddress{host: "host", port: 22, user: "test"}}}}
	f := &resumeFixture{source: local, target: remote, req: FileTransferRequest{
		Name: "文件", ID: uuid.NewString(), LocalDir: local, RemoteDir: remoteTestPath(remote), Direction: direction, IsDir: folder,
	}, s: &Session{ID: "s", transport: transport, sftpState: state}}
	if direction == "download" {
		f.source, f.target = remote, local
	}
	f.s.lifetime, f.s.cancelLifetime = context.WithCancel(context.Background())
	t.Cleanup(func() { f.s.cancelLifetime() })
	f.m = NewManager(func(_ string, e any) { f.events = append(f.events, e.(models.SFTPTransferEvent)) })
	f.m.sessions["s"] = f.s
	return f
}

func (f *resumeFixture) save(data []byte) error { f.checkpoint = data; return nil }
func (f *resumeFixture) execute(ctx context.Context) (int64, error) {
	return f.m.TransferFilesResumable(ctx, "s", f.req, f.checkpoint, f.save)
}

// Simulate a process stopping just after the durable checkpoint is stored.
// No synthetic offsets are used. The next call discovers the actual stage size.
func (f *resumeFixture) interrupt(t *testing.T) string {
	t.Helper()
	user := context.Background()
	_, err := f.m.TransferFilesResumable(user, "s", f.req, nil, func(data []byte) error {
		f.s.cancelLifetime()
		return f.save(data)
	})
	if err == nil || errors.Is(err, ErrTransferCancelled) || len(f.checkpoint) == 0 {
		t.Fatalf("interruption lost checkpoint %v", err)
	}
	var cp fileCheckpoint
	if err = json.Unmarshal(f.checkpoint, &cp); err != nil {
		t.Fatal(err)
	}
	f.s.lifetime, f.s.cancelLifetime = context.WithCancel(context.Background())
	return filepath.Join(f.target, cp.Stage)
}

func TestResumeFileAndTree(t *testing.T) {
	for _, direction := range []string{"upload", "download"} {
		for _, folder := range []bool{false, true} {
			t.Run(direction+map[bool]string{true: "Folder", false: "File"}[folder], func(t *testing.T) {
				f := newResumeFixture(t, direction, folder)
				content := bytes.Repeat([]byte("0123中文"), 60000)
				rel := ""
				if folder {
					rel = filepath.Join("sub", "partial.dat")
					writeFile(t, filepath.Join(f.source, f.req.Name, "first.txt"), []byte("ok"))
					if err := os.MkdirAll(filepath.Join(f.source, f.req.Name, "empty"), 0755); err != nil {
						t.Fatal(err)
					}
				}
				writeFile(t, filepath.Join(f.source, f.req.Name, rel), content)
				stage := f.interrupt(t)
				if folder {
					writeFile(t, filepath.Join(stage, "first.txt"), []byte("ok"))
				}
				writeFile(t, filepath.Join(stage, rel), content[:110233])
				n, err := f.execute(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				want := int64(len(content))
				if folder {
					want += 2
					assertFileContent(t, filepath.Join(f.target, f.req.Name, "first.txt"), []byte("ok"))
					if fi, err := os.Stat(filepath.Join(f.target, f.req.Name, "empty")); err != nil || !fi.IsDir() {
						t.Fatal(err)
					}
					if !f.events[0].Scanning || f.events[0].Scanned != 1 {
						t.Fatal("missing scan status")
					}
				}
				assertFileContent(t, filepath.Join(f.target, f.req.Name, rel), content)
				last := f.events[len(f.events)-1]
				if n != want || !last.Done || last.Transferred != want || len(f.checkpoint) != 0 || f.m.HasFileTransfers("s") {
					t.Fatalf("total=%d last=%+v", n, last)
				}
				if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("stage still present")
				}
			})
		}
	}
}

func TestResumeRejectsConflictsAndPreservesTarget(t *testing.T) {
	for _, reason := range []string{"key", "user", "source", "prefix", "destination", "extra", "link"} {
		t.Run(reason, func(t *testing.T) {
			f := newResumeFixture(t, "download", reason == "extra")
			rel := ""
			if f.req.IsDir {
				rel = "expected"
			}
			src := filepath.Join(f.source, f.req.Name, rel)
			target := filepath.Join(f.target, f.req.Name)
			writeFile(t, src, []byte("original"))
			stage := f.interrupt(t)
			switch reason {
			case "key":
				f.s.transport.hosts[0].key = resumeKey(t)
			case "user":
				f.s.transport.profile[0].address.user = "other"
			case "source":
				writeFile(t, src, []byte("replacement"))
			case "prefix":
				writeFile(t, stage, []byte("xyz"))
			case "destination":
				writeFile(t, target, []byte("late"))
			case "extra":
				writeFile(t, filepath.Join(stage, "foreign"), []byte("other"))
			case "link":
				if err := os.Remove(stage); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(src, stage); err != nil {
					t.Skip(err)
				}
			}
			if _, err := f.execute(context.Background()); err == nil {
				t.Fatal("conflict accepted")
			}
			if reason == "destination" {
				assertFileContent(t, target, []byte("late"))
			} else if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("published invalid transfer")
			}
			err := f.m.DiscardFileTransfer("s", f.req, f.checkpoint)
			switch reason {
			case "extra", "link", "key", "user":
				if err == nil {
					t.Fatal("removed unverified partial transfer")
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(stage); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("discard left stage")
				}
			}
		})
	}
}

func TestResumeNamesChangedChildren(t *testing.T) {
	f := newResumeFixture(t, "upload", true)
	root := filepath.Join(f.source, f.req.Name)
	writeFile(t, filepath.Join(root, "removed"), []byte("old"))
	writeFile(t, filepath.Join(root, "nested", "file"), []byte("original"))
	writeFile(t, filepath.Join(root, "untouched"), []byte("same"))
	f.interrupt(t)
	if err := os.Remove(filepath.Join(root, "removed")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "added"), []byte("new"))
	writeFile(t, filepath.Join(root, "nested", "file"), []byte("changed"))
	_, err := f.execute(context.Background())
	if err == nil || strings.Contains(err.Error(), "untouched") {
		t.Fatal("missing or inaccurate conflict report", err)
	}
	for _, rel := range []string{"removed", "added", "nested/file"} {
		if !strings.Contains(err.Error(), f.req.Name+"/"+rel) {
			t.Fatalf("missing conflict %s in %v", rel, err)
		}
	}
}

func TestResumeCancellationAndPersistenceFailure(t *testing.T) {
	for _, reason := range []string{"cancel", "scan", "storage"} {
		t.Run(reason, func(t *testing.T) {
			f := newResumeFixture(t, "upload", true)
			writeFile(t, filepath.Join(f.source, f.req.Name, "file"), []byte("ok"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if reason == "scan" {
				f.m.notify = func(_ string, evt any) {
					if evt.(models.SFTPTransferEvent).Scanning {
						cancel()
					}
				}
			}
			_, err := f.m.TransferFilesResumable(ctx, "s", f.req, nil, func(data []byte) error {
				if reason == "storage" {
					return errors.New("disk full")
				}
				cancel()
				return f.save(data)
			})
			if err == nil || reason != "storage" && !errors.Is(err, ErrTransferCancelled) {
				t.Fatal(err)
			}
			files, err := os.ReadDir(f.target)
			if err != nil || len(files) != 0 || f.m.HasFileTransfers("s") || len(f.checkpoint) > 0 {
				t.Fatalf("leaked stage or active job %v %v", files, err)
			}
		})
	}
}

func TestResumeAfterSFTPConnectionLoss(t *testing.T) {
	for _, direction := range []string{"upload", "download"} {
		t.Run(direction, func(t *testing.T) {
			f := newResumeFixture(t, direction, false)
			content := bytes.Repeat([]byte("0123456789abcdef"), 32768)
			writeFile(t, filepath.Join(f.source, f.req.Name), content)
			// Ensure at least one intermediate progress notification before EOF.
			DefaultTransferPool.Limiter().SetRateLimit(256 << 10)
			defer DefaultTransferPool.Limiter().SetRateLimit(0)
			var cut int64
			f.m.notify = func(_ string, value any) {
				e := value.(models.SFTPTransferEvent)
				if e.Transferred > 0 && !e.Done && cut == 0 {
					cut = e.Transferred
					_ = f.s.sftpState.client.Close()
				}
			}
			_, err := f.execute(context.Background())
			if err == nil || errors.Is(err, ErrTransferCancelled) || cut == 0 || cut >= int64(len(content)) || len(f.checkpoint) == 0 {
				t.Fatalf("cut=%d err=%v", cut, err)
			}
			DefaultTransferPool.Limiter().SetRateLimit(0)
			var cp fileCheckpoint
			if err = json.Unmarshal(f.checkpoint, &cp); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, filepath.Join(f.target, cp.Stage), content[:cut])
			if _, err := os.Stat(filepath.Join(f.target, f.req.Name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("published partial transfer")
			}
			f.s.cancelLifetime()
			f.s.lifetime, f.s.cancelLifetime = context.WithCancel(context.Background())
			remote := map[string]string{"upload": f.target, "download": f.source}[direction]
			f.s.sftpState = &sessionSFTP{client: startInProcessSFTP(t, remote)}
			f.s.sftpState.once.Do(func() {})
			if _, err := f.execute(context.Background()); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, filepath.Join(f.target, f.req.Name), content)
		})
	}
}

func TestResumeOverwriteRefusesLateChanges(t *testing.T) {
	for _, direction := range []string{"upload", "download"} {
		t.Run(direction, func(t *testing.T) {
			f := newResumeFixture(t, direction, false)
			writeFile(t, filepath.Join(f.source, f.req.Name), []byte("new"))
			dest := filepath.Join(f.target, f.req.Name)
			writeFile(t, dest, []byte("old"))
			var expected models.SFTPEntry
			if direction == "upload" {
				list, err := f.m.SftpList("s", f.req.RemoteDir, true)
				if err != nil || len(list) != 1 {
					t.Fatal(err)
				}
				expected = list[0]
			} else {
				info, err := os.Lstat(dest)
				if err != nil {
					t.Fatal(err)
				}
				parent, err := os.Stat(f.target)
				if err != nil {
					t.Fatal(err)
				}
				expected = LocalEntry(f.target, parent, info)
			}
			f.req.Expected = &expected
			f.req.Overwrite = true
			_, err := f.m.TransferFilesResumable(context.Background(), "s", f.req, nil, func(data []byte) error {
				if len(data) > 0 {
					writeFile(t, dest, []byte("changed while copying"))
				}
				return f.save(data)
			})
			if !errors.Is(err, ErrEntryChanged) || len(f.checkpoint) == 0 {
				t.Fatal("ignored changed destination", err)
			}
			if _, err = f.execute(context.Background()); !errors.Is(err, ErrEntryChanged) {
				t.Fatal("retry replaced changed destination")
			}
			if err = f.m.DiscardFileTransfer("s", f.req, f.checkpoint); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, dest, []byte("changed while copying"))
		})
	}
}

func TestResumeCancelPreservesCheckpointWhenCleanupFails(t *testing.T) {
	f := newResumeFixture(t, "upload", true)
	writeFile(t, filepath.Join(f.source, f.req.Name, "file"), []byte("source"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := f.m.TransferFilesResumable(ctx, "s", f.req, nil, func(data []byte) error {
		var cp fileCheckpoint
		if err := json.Unmarshal(data, &cp); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(f.target, cp.Stage, "foreign"), []byte("late"))
		cancel()
		return f.save(data)
	})
	if err == nil || errors.Is(err, ErrTransferCancelled) || len(f.checkpoint) == 0 {
		t.Fatal("lost checkpoint after failed cleanup", err)
	}
}

func TestResumeAndDrawerReportSkippedEntries(t *testing.T) {
	for _, direction := range []string{"upload", "download"} {
		for _, drawer := range []bool{false, true} {
			t.Run(direction+map[bool]string{true: "Drawer", false: "Resume"}[drawer], func(t *testing.T) {
				f := newResumeFixture(t, direction, true)
				source := filepath.Join(f.source, f.req.Name)
				dest := filepath.Join(f.target, f.req.Name)
				writeFile(t, filepath.Join(source, "data"), []byte("keep"))
				for _, name := range []string{"alias", "loop"} {
					if err := os.Symlink(map[string]string{"alias": "data", "loop": "."}[name], filepath.Join(source, name)); err != nil {
						t.Skip(err)
					}
				}
				var err error
				var result models.SFTPSkips
				if !drawer {
					f.interrupt(t)
					_, err = f.execute(context.Background())
				} else if direction == "upload" {
					result, err = f.m.SftpUploadFolder("s", source, f.req.RemoteDir)
				} else {
					result, err = f.m.SftpDownloadFolder("s", remoteTestPath(source), dest, false)
				}
				if err != nil {
					t.Fatal(err)
				}
				assertFileContent(t, filepath.Join(dest, "data"), []byte("keep"))
				if files, err := os.ReadDir(dest); err != nil || len(files) != 1 {
					t.Fatal(files, err)
				}
				last := f.events[len(f.events)-1]
				if !last.Done || last.Error != "" || last.Skipped != 2 || last.SkippedExample == "" || last.Total != 4 {
					t.Fatal(last)
				}
				if drawer && result != last.SFTPSkips {
					t.Fatal("return value lost skips", result, last)
				}
			})
		}
	}
}
