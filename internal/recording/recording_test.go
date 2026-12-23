package recording

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryStore struct {
	mu   sync.Mutex
	data []byte
	fail bool
}

func (s *memoryStore) LoadRecording() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.data), nil
}
func (s *memoryStore) SaveRecording(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("settings unavailable")
	}
	s.data = bytes.Clone(data)
	return nil
}

func newTestService(t *testing.T, store *memoryStore) (*Service, string) {
	t.Helper()
	base := t.TempDir()
	if store == nil {
		store = &memoryStore{}
	}
	service, err := NewService(store, filepath.Join(base, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Shutdown)
	root := ChooseDirectory(base)
	return service, root
}

func enable(t *testing.T, s *Service, root, format, password string) {
	t.Helper()
	cfg := s.Settings().Config
	cfg.Enabled, cfg.Format, cfg.Directory = true, format, root
	change := Change{Config: cfg, Password: password, Confirmation: password}
	if format == "plain" {
		token, err := s.AuthorizePlain(cfg, true, func() error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		change.PlainToken = token
	}
	if err := s.Change(change); err != nil {
		t.Fatal(err)
	}
}

func closeAndRead(t *testing.T, s *Service, c *Capture, password string) (Playback, []Event) {
	t.Helper()
	w := c.current
	c.Close(true)
	if w != nil {
		<-w.done
	}
	p, err := s.Open(c.previous, password)
	if err != nil {
		t.Fatal(err)
	}
	defer s.ClosePlayer(p.Token)
	var out []Event
	for range 500 {
		page, err := s.Read(p.Token, false)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, page.Events...)
		if page.EOF {
			p.Incomplete = page.Incomplete
			return p, out
		}
	}
	t.Fatal("recording did not finish")
	return Playback{}, nil
}

func matching(t *testing.T, root, ext string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(path) == ext {
			found = append(found, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestCopyTextFilteringAndReplay(t *testing.T) {
	s, root := newTestService(t, nil)
	c := s.Begin(Terminal{SessionID: "s", Kind: "ssh", Name: "My server", Target: "user@host"})
	c.Output([]byte("BEFORE ENABLING\r\n"))
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default writes to disk: %v", err)
	}
	enable(t, s, root, "plain", "")
	c.Output([]byte("\x1b[32m  \xe4\xb8"))
	c.Output([]byte("\xad文\x1b[0m\r"))
	c.Output([]byte("\n\r\n"))
	c.Input([]byte("lst\x7f\r"))
	c.Output([]byte("Pass\x1b[31m"))
	c.Output([]byte("word:\x1b[0m "))
	c.Input([]byte("FILTERED_INPUT"))
	c.Output([]byte("FILTERED_ECHO"))
	c.Input([]byte("\r"))
	c.Output([]byte("\r\nvisible again\n"))
	c.Size(101, 43)
	if err := s.Pause([]string{"s"}, true); err != nil {
		t.Fatal(err)
	}
	c.Input([]byte("FILTERED_PAUSE\n"))
	c.Output([]byte("FILTERED_PAUSE\n"))
	if err := s.Pause([]string{"s"}, false); err != nil {
		t.Fatal(err)
	}
	c.Output([]byte("**\x18"))
	c.Output([]byte("B0000 FILTERED_FILE"))
	c.Input([]byte("FILTERED_FILE"))
	if err := s.Pause([]string{"s"}, false); err == nil {
		t.Fatal("resume accepted during transfer")
	}
	c.Output(zfin[:8])
	c.Output(append(bytes.Clone(zfin[8:]), '\r', '\n'))
	c.Input(zfin)
	c.Output([]byte("O"))
	c.Output([]byte("OTRANSFER_TAIL"))
	c.Output([]byte("tail without newline"))
	p, events := closeAndRead(t, s, c, "")
	if !p.Metadata.Midway || p.Incomplete || p.TextOnly {
		t.Fatalf("unexpected playback: %+v", p)
	}
	var data strings.Builder
	var kinds []string
	for i, e := range events {
		if int(e.Sequence) != i || (i > 0 && events[i-1].Offset > e.Offset) {
			t.Fatalf("invalid ordering at %d: %+v", i, e)
		}
		kinds = append(kinds, e.Kind)
		data.Write(e.Data)
		data.WriteString(e.Text)
	}
	for _, kind := range []string{"filtered", "pause", "resume", "transfer", "transfer-end", "resize", "end"} {
		if !slices.Contains(kinds, kind) {
			t.Errorf("missing %q in %v", kind, kinds)
		}
	}
	files := matching(t, root, ".txt")
	if len(files) != 1 {
		t.Fatalf("unexpected txt count %v", files)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"BEFORE ENABLING", "FILTERED_", "TRANSFER_TAIL"} {
		if strings.Contains(data.String(), secret) || bytes.Contains(raw, []byte(secret)) {
			t.Errorf("unexpected captured data %q", secret)
		}
	}
	for _, want := range []string{"  中文", "〔输入〕ls", "〔已自动过滤密码〕", "visible again", "tail without newline"} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Errorf("missing %q from %q", want, raw)
		}
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		if !regexp.MustCompile(`^\[\d\d:\d\d:\d\d:\d\d\d\]  `).MatchString(line) {
			t.Fatalf("bad text timestamp %q", line)
		}
	}
}

func TestRecordingOptionsRequireFreshPlaintextAuthorization(t *testing.T) {
	store := &memoryStore{}
	s, root := newTestService(t, store)
	c := s.Begin(Terminal{SessionID: "s", Kind: "local", Name: "Local", Target: "machine"})
	cfg := s.Settings().Config
	cfg.Enabled, cfg.Format, cfg.Directory = true, "plain", root
	called := 0
	verify := func(password string) error {
		called++
		if password != "valid" {
			return errors.New("wrong password")
		}
		return nil
	}
	request := Change{Config: cfg}
	if _, err := s.AuthorizePlain(cfg, false, func() error { return verify("wrong") }); err == nil || called != 0 {
		t.Fatal("skipped acknowledgement")
	}
	if _, err := s.AuthorizePlain(cfg, true, func() error { return verify("wrong") }); err == nil || called != 1 {
		t.Fatal("accepted invalid password")
	}
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory created before authorization: %v", err)
	}
	token, err := s.AuthorizePlain(cfg, true, func() error { return verify("valid") })
	if err != nil {
		t.Fatal(err)
	}
	request.PlainToken = token
	if err := s.Change(request); err != nil {
		t.Fatal(err)
	}
	if c.current == nil {
		t.Fatal("existing terminal did not start recording")
	}
	reduced := cfg
	reduced.SSH = false
	if err := s.Change(Change{Config: reduced}); err != nil {
		t.Fatal(err)
	}
	if err := s.Change(Change{Config: cfg}); err == nil {
		t.Fatal("scope expansion did not require authorization")
	}
	restarted, _ := newTestService(t, store)
	if !restarted.Settings().Enabled {
		t.Fatal("restart lost identical authorized scope")
	}
	disabled := reduced
	disabled.Enabled = false
	if err := s.Change(Change{Config: disabled}); err != nil {
		t.Fatal(err)
	}
	if c.current != nil {
		t.Fatal("disable left active writer")
	}
	if err := s.Change(Change{Config: reduced}); err == nil {
		t.Fatal("re-enabling plaintext did not require authorization")
	}
}

func TestSwitchLivePlainRecordingToEncrypted(t *testing.T) {
	const password = "recording-test-password"
	for _, tc := range []struct {
		name        string
		hasPassword bool
	}{
		{name: "set password"},
		{name: "reuse password", hasPassword: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &memoryStore{}
			s, root := newTestService(t, store)
			if tc.hasPassword {
				enable(t, s, root, "encrypted", password)
			}
			enable(t, s, root, "plain", "")
			capture := s.Begin(Terminal{SessionID: "live", Kind: "local", Name: "Local terminal"})
			paused := s.Begin(Terminal{SessionID: "paused", Kind: "local", Name: "Paused terminal"})
			defer paused.Close(true)
			if err := s.Pause([]string{"paused"}, true); err != nil {
				t.Fatal(err)
			}
			original := capture.current
			capture.Output([]byte("before switch\r\n"))

			cfg := s.Settings().Config
			cfg.CompactStatus = true
			if err := s.Change(Change{Config: cfg}); err != nil {
				t.Fatal(err)
			}
			if state := s.States()["live"]; !state.CompactStatus || state.ID != original.metadata.ID {
				t.Fatalf("presentation change interrupted the recording: %+v", state)
			}
			restarted, _ := newTestService(t, store)
			if settings := restarted.Settings(); !settings.Enabled || !settings.CompactStatus {
				t.Fatalf("compact setting or plaintext authorization lost: %+v", settings)
			}
			cfg.Format = "encrypted"
			change := Change{Config: cfg}
			if tc.hasPassword {
				change.UnlockPassword = "wrong password"
			}
			if err := s.Change(change); err == nil {
				t.Fatal("switched formats without a valid password")
			}
			if state := s.States()["live"]; state.ID != original.metadata.ID || s.Settings().Format != "plain" {
				t.Fatal("failed verification interrupted plaintext recording")
			}
			if tc.hasPassword {
				change.UnlockPassword = password
			} else {
				change.Password, change.Confirmation = password, password
			}
			if err := s.Change(change); err != nil {
				t.Fatal(err)
			}
			<-original.done
			if states := s.States(); states["live"].Status != "recording" || states["paused"].Status != "paused" {
				t.Fatalf("unexpected recording states after switching: %+v", states)
			}
			capture.Output([]byte("after switch\r\n"))
			latest, events := closeAndRead(t, s, capture, password)
			if outputOf(events) != "after switch\r\n" || latest.Metadata.Previous != original.metadata.ID || !latest.Metadata.Midway {
				t.Fatalf("encrypted continuation did not preserve the boundary: %+v", latest)
			}
			plain, err := s.Open(original.metadata.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			page, err := s.Read(plain.Token, false)
			if err != nil || outputOf(page.Events) != "before switch\r\n" {
				t.Fatalf("plain recording changed after switch: %+v, %v", page, err)
			}
			s.ClosePlayer(plain.Token)
		})
	}
}

func TestEncryptedPortableReplayAndRecovery(t *testing.T) {
	store := &memoryStore{}
	s, root := newTestService(t, store)
	const old = "old-test-password"
	const next = "new-test-password"
	enable(t, s, root, "encrypted", old)
	c := s.Begin(Terminal{SessionID: "same", Kind: "ssh", Name: "private-server", Target: "private-user@private-host"})
	c.Output([]byte("portable-only-in-ciphertext\r\n"))
	first, _ := closeAndRead(t, s, c, old)
	files := matching(t, root, ".dingrec")
	if len(files) != 1 || len(matching(t, root, ".txt")) != 0 {
		t.Fatalf("unexpected files %v", files)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("private-server")) || bytes.Contains(raw, []byte("portable-only-in-ciphertext")) {
		t.Fatal("clear data in encrypted package")
	}
	other, dir := newTestService(t, nil)
	importPath := filepath.Join(filepath.Dir(dir), "portable.dingrec")
	if err := os.WriteFile(importPath, raw[:len(raw)-7], 0600); err != nil {
		t.Fatal(err)
	}
	imported, err := other.Import([]string{importPath})
	if err != nil {
		t.Fatal(err)
	}
	id := imported[0]
	if _, err = other.Open(id, next); !errors.Is(err, ErrPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	p, err := other.Open(id, old)
	if err != nil {
		t.Fatal(err)
	}
	page, err := other.Read(p.Token, false)
	if err != nil || !page.Incomplete || p.Metadata.ID != first.Metadata.ID {
		t.Fatalf("truncated result: %+v %v", page, err)
	}
	var recovered bool
	for _, event := range page.Events {
		recovered = recovered || bytes.Contains(event.Data, []byte("portable-only"))
	}
	if !recovered {
		t.Fatal("authenticated prefix missing")
	}
	other.ScreenLock(true)
	if _, err := other.Read(p.Token, false); !errors.Is(err, ErrLocked) {
		t.Fatal("old playback token usable while locked")
	}
	other.ScreenLock(false)
	if _, err := other.Read(p.Token, false); !errors.Is(err, ErrLocked) {
		t.Fatal("old playback token reusable after lock")
	}
	cfg := s.Settings().Config
	if err := s.Change(Change{Config: cfg, Password: next, Confirmation: next, CurrentPassword: old}); err != nil {
		t.Fatal(err)
	}
	c = s.Begin(Terminal{SessionID: "same", Kind: "ssh", Name: "private-server", Target: "private-user@private-host"})
	c.Output([]byte("new epoch\n"))
	second, _ := closeAndRead(t, s, c, next)
	if second.Metadata.Previous != first.Metadata.ID || second.Metadata.ID == first.Metadata.ID {
		t.Fatal("reconnect linkage lost")
	}
	if _, err := s.Open(first.Metadata.ID, next); !errors.Is(err, ErrPassword) {
		t.Fatal("rotation exposed old file with new password")
	}
	restarted, _ := newTestService(t, store)
	live := restarted.Begin(Terminal{SessionID: "wait", Kind: "local", Name: "Local"})
	live.Output([]byte("before unlock\n"))
	if restarted.States()["wait"].Status != "locked" {
		t.Fatal("restarted unlocked")
	}
	if err := restarted.Unlock(next); err != nil {
		t.Fatal(err)
	}
	live.Output([]byte("after unlock\n"))
	_, events := closeAndRead(t, restarted, live, next)
	for _, e := range events {
		if bytes.Contains(e.Data, []byte("before unlock")) {
			t.Fatal("historical scrollback was backfilled")
		}
	}
}

func TestRotationAndCleanupWithProtectedAndImportedFiles(t *testing.T) {
	s, root := newTestService(t, nil)
	enable(t, s, root, "plain", "")
	c := s.Begin(Terminal{SessionID: "x", Kind: "serial", Name: "Serial", Target: "USB serial"})
	s.mu.Lock()
	now := c.current.start
	c.queueLocked(Event{Kind: "output", Data: []byte("first date\n")}, now)
	c.queueLocked(Event{Kind: "output", Data: []byte("next date\n")}, now.AddDate(0, 0, 1))
	s.mu.Unlock()
	playback, _ := closeAndRead(t, s, c, "")
	list, err := s.Library()
	if err != nil || len(list.Entries) != 1 || list.Entries[0].Parts != 2 || len(list.Entries[0].Dates) != 2 {
		t.Fatalf("rotation index: %+v %v", list, err)
	}
	if !slices.Contains(list.Entries[0].Dates, time.Now().AddDate(0, 0, 1).Format(time.DateOnly)) {
		t.Fatal("cross-day segment missing")
	}
	copyTXT := filepath.Join(filepath.Dir(root), "external.txt")
	if err := os.WriteFile(copyTXT, []byte("[12:00:02:050]  external\n[12:00:05:100]  needle\n"), 0600); err != nil {
		t.Fatal(err)
	}
	imports, err := s.Import([]string{copyTXT})
	if err != nil {
		t.Fatal(err)
	}
	imported := imports[0]
	p, err := s.Open(imported, "")
	if err != nil {
		t.Fatal(err)
	}
	matches, err := s.Search(context.Background(), p.Token, "needle", false)
	s.ClosePlayer(p.Token)
	if err != nil || len(matches) != 1 || matches[0].Offset != 3050 {
		t.Fatalf("search: %+v %v", matches, err)
	}
	if err := s.Protect(playback.Metadata.ID, true); err != nil {
		t.Fatal(err)
	}
	plan, err := s.Preview(Filter{}, 0, 0)
	if err != nil || len(plan.Entries) != 1 || plan.Entries[0].ID != imported || len(plan.Skipped) != 1 {
		t.Fatalf("preview %+v %v", plan, err)
	}
	if _, err := s.Delete(plan.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copyTXT); err != nil {
		t.Fatal("external original deleted", err)
	}
	if err := s.Protect(playback.Metadata.ID, false); err != nil {
		t.Fatal(err)
	}
	paths := matching(t, root, ".txt")
	unrelated := filepath.Join(filepath.Dir(paths[0]), "unrelated.txt")
	if err := os.WriteFile(unrelated, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	plan, err = s.Preview(Filter{From: list.Entries[0].Dates[1]}, 0, 0)
	if err != nil || len(plan.Entries) != 1 || len(plan.Entries[0].Dates) != 2 {
		t.Fatalf("cross-day cleanup %+v %v", plan, err)
	}
	res, err := s.Delete(plan.Token)
	if err != nil || res.Deleted != 1 || res.Bytes != plan.Bytes || len(res.Failed) != 0 {
		t.Fatalf("delete %+v %v", res, err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal("unrelated file removed", err)
	}
}

func TestRecordingQueueFaultAndDirectoryLossKeepTerminalUsable(t *testing.T) {
	t.Run("closed writer", func(t *testing.T) { testRecordingDirectoryLoss(t, false) })
	// Windows can reject renaming a directory with open descendant files.
	if runtime.GOOS != "windows" {
		t.Run("open writer", func(t *testing.T) { testRecordingDirectoryLoss(t, true) })
	}
}

func testRecordingDirectoryLoss(t *testing.T, moveWhileWriting bool) {
	t.Helper()
	s, root := newTestService(t, nil)
	enable(t, s, root, "plain", "")
	c := s.Begin(Terminal{SessionID: "slow-disk", Kind: "local", Name: "Local", Target: "localhost"})
	c.Output([]byte("before gap\n"))
	w := c.current
	// Exhaust the aggregate budget without depending on real disk speed.
	s.queued.Add(queueBudget)
	c.Output([]byte("discard overloaded bytes\n"))
	<-w.done
	s.queued.Add(-queueBudget)
	if state := s.States()["slow-disk"]; state.Status != "error" {
		t.Fatalf("missing queue exhaustion state: %+v", state)
	}
	if err := s.Pause([]string{"slow-disk"}, false); err != nil {
		t.Fatal(err)
	}
	current := c.current
	if current.metadata.ID == w.metadata.ID || current.metadata.Previous != w.metadata.ID {
		t.Fatal("retry overwrote a failed recording")
	}
	c.Output([]byte("new output\n"))
	if moveWhileWriting {
		waitForRecording(t, func() bool { return len(matching(t, root, ".events")) == 2 })
	} else {
		// Seal the writer while keeping the terminal attached.
		s.ScreenLock(true)
		<-current.done
	}
	offline := root + "-offline"
	if err := os.Rename(root, offline); err != nil {
		t.Fatal(err)
	}
	if !moveWhileWriting {
		s.ScreenLock(false)
	}
	waitForRecording(t, func() bool { return s.States()["slow-disk"].Status == "error" })

	for range 500 {
		c.Output([]byte("live terminal output after failure"))
	}
	if state := s.States()["slow-disk"]; state.Status != "error" || state.Detail != "录制目录不可用" {
		t.Fatalf("missing directory loss state: %+v", state)
	}
	if err := os.Rename(offline, root); err != nil {
		t.Fatal(err)
	}
	if err := s.Pause([]string{"slow-disk"}, false); err != nil {
		t.Fatal(err)
	}
	c.Output([]byte("output after directory recovery\n"))
	_, events := closeAndRead(t, s, c, "")
	if got := outputOf(events); got != "output after directory recovery\n" {
		t.Fatalf("unexpected restored recording output: %q", got)
	}
}

func TestPlainGrantCannotBeReplayedOrUsedForAnotherDirectory(t *testing.T) {
	s, root := newTestService(t, nil)
	cfg := s.Settings().Config
	cfg.Enabled, cfg.Format, cfg.Directory = true, "plain", root
	token, err := s.AuthorizePlain(cfg, true, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	replacement := cfg
	replacement.Directory = ChooseDirectory(t.TempDir())
	if err := s.Change(Change{Config: replacement, PlainToken: token}); err == nil {
		t.Fatal("grant accepted for another directory")
	}
	if err := s.Change(Change{Config: cfg, PlainToken: token}); err == nil {
		t.Fatal("consumed grant reused")
	}
	if _, err := os.Stat(replacement.Directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unauthorized configuration created files")
	}
}

func TestImportedSegmentsKeepOrderAndRecoveryNeverFollowsSymlinks(t *testing.T) {
	s, root := newTestService(t, nil)
	enable(t, s, root, "plain", "")
	c := s.Begin(Terminal{SessionID: "rotation", Kind: "ssh", Name: "server", Target: "server"})
	s.mu.Lock()
	now := c.current.start
	c.queueLocked(Event{Kind: "output", Data: []byte("prior segment\n")}, now)
	c.queueLocked(Event{Kind: "output", Data: []byte("later segment\n")}, now.AddDate(0, 0, 1))
	s.mu.Unlock()
	p, _ := closeAndRead(t, s, c, "")
	foreign, _ := newTestService(t, nil)
	files := matching(t, root, ".events")
	slices.Reverse(files)
	ids, err := foreign.Import(files)
	if err != nil || len(ids) != 1 {
		t.Fatalf("import segments: %v %v", ids, err)
	}
	opened, err := foreign.Open(ids[0], "")
	if err != nil {
		t.Fatal(err)
	}
	page, err := foreign.Read(opened.Token, false)
	if err != nil || page.Incomplete || opened.Metadata.ID != p.Metadata.ID {
		t.Fatalf("import playback: %+v %v", page, err)
	}
	var output []string
	for _, e := range page.Events {
		if e.Kind == "output" {
			output = append(output, string(e.Data))
		}
	}
	if !slices.Equal(output, []string{"prior segment\n", "later segment\n"}) {
		t.Fatalf("segment order %q", output)
	}
	foreign.ClosePlayer(opened.Token)

	plan, err := s.Preview(Filter{}, 0, 0)
	if err != nil || len(plan.Entries) != 1 {
		t.Fatalf("cleanup preview %+v %v", plan, err)
	}
	outside := filepath.Join(t.TempDir(), "original.txt")
	if err := os.WriteFile(outside, []byte("outside managed directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, files[0]); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	result, err := s.Delete(plan.Token)
	if err != nil || result.Deleted != 0 || len(result.Failed) != 1 {
		t.Fatalf("cleanup accepted changed file: %+v %v", result, err)
	}
	disk, err := os.ReadFile(outside)
	if err != nil || string(disk) != "outside managed directory" {
		t.Fatalf("link target changed: %q %v", disk, err)
	}
}

// BenchmarkRecordingIngress compares the desktop capture hook with recording
// disabled and with a steady stream written to authenticated frames.
func BenchmarkRecordingIngress(b *testing.B) {
	data := bytes.Repeat([]byte("terminal output line\r\n"), 192)
	for _, enabled := range []bool{false, true} {
		name := "disabled"
		if enabled {
			name = "encrypted"
		}
		b.Run(name, func(b *testing.B) {
			base := b.TempDir()
			s, err := NewService(&memoryStore{}, filepath.Join(base, "logs"))
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(s.Shutdown)
			if enabled {
				cfg := s.Settings().Config
				cfg.Enabled, cfg.Directory = true, ChooseDirectory(base)
				const password = "recording-benchmark-password"
				if err := s.Change(Change{Config: cfg, Password: password, Confirmation: password}); err != nil {
					b.Fatal(err)
				}
			}
			c := s.Begin(Terminal{SessionID: "bench", Kind: "local", Target: "local", Name: "Local"})
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				c.Output(data)
				// Keep the writer in steady state without timing a failed queue.
				for s.queued.Load() > 256<<10 {
					time.Sleep(100 * time.Microsecond)
				}
			}
			c.Close(true)
			if enabled && c.problem {
				b.Fatal("recording failed during benchmark")
			}
		})
	}
}
