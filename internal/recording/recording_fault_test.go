package recording

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ding-ssh/internal/store"
)

const faultTestPassword = "recovery-test-recording"

func waitForRecording(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for recorder")
}

func TestAbruptRecordingExitRecoversAuthenticatedFrames(t *testing.T) {
	base := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestRecordingCrashProcessFixture$")
	cmd.Env = append(os.Environ(), "DING_RECORDING_CRASH_FIXTURE="+base)
	stream, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	ready := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(stream).ReadString('\n'); ready <- line }()
	select {
	case line := <-ready:
		if line != "ready\n" {
			t.Fatalf("child did not flush its frames: %q", line)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("child never reached the crash boundary")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("fixture exited cleanly")
	}

	root := ChooseDirectory(base)
	files := matching(t, root, ".dingrec")
	if len(files) != 1 {
		t.Fatalf("crash fixture produced %d files", len(files))
	}
	before, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.NewRecordingStore(nil, base)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := NewService(st, filepath.Join(base, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(restarted.Shutdown)
	library, err := restarted.Library()
	if err != nil || len(library.Entries) != 1 || library.Entries[0].Status != "incomplete" {
		t.Fatalf("recovery library: %+v, %v", library, err)
	}
	entry := library.Entries[0]
	if entry.Name != "Crash QA" {
		t.Fatalf("display name did not survive the crash: %q", entry.Name)
	}
	if _, err := restarted.Open(entry.ID, "wrong"); !errors.Is(err, ErrPassword) {
		t.Fatalf("crash data accepted with wrong password: %v", err)
	}
	play, err := restarted.Open(entry.ID, faultTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	page, err := restarted.Read(play.Token, false)
	if err != nil || !page.Incomplete {
		t.Fatalf("recovery page: %+v, %v", page, err)
	}
	if !strings.Contains(outputOf(page.Events), "flushed before process kill") {
		t.Fatal("authenticated prefix did not survive the kill")
	}
	restarted.ClosePlayer(play.Token)

	live := restarted.Begin(Terminal{SessionID: "fixture", Kind: "ssh", Target: "recovery-test", Name: "Crash QA"})
	live.Output([]byte("before unlock after crash\n"))
	if restarted.States()["fixture"].Status != "locked" {
		t.Fatal("restart retained capture password")
	}
	if err := restarted.Unlock(faultTestPassword); err != nil {
		t.Fatal(err)
	}
	live.Output([]byte("after unlock and restart\n"))
	fresh, events := closeAndRead(t, restarted, live, faultTestPassword)
	if fresh.Metadata.ID == entry.ID || strings.Contains(outputOf(events), "before unlock after crash") {
		t.Fatal("restart reused the old recording or replayed protected history")
	}
	after, err := os.ReadFile(files[0])
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("recovery changed the original recording")
	}
}

func TestRecordingCrashProcessFixture(t *testing.T) {
	base := os.Getenv("DING_RECORDING_CRASH_FIXTURE")
	if base == "" {
		t.Skip("run by the abrupt-exit test")
	}
	st, err := store.NewRecordingStore(nil, base)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewService(st, filepath.Join(base, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	root := ChooseDirectory(base)
	enable(t, s, root, "encrypted", faultTestPassword)
	c := s.Begin(Terminal{SessionID: "fixture", Kind: "ssh", Target: "recovery-test", Name: "Crash QA"})
	c.Output([]byte("flushed before process kill\n"))
	waitForRecording(t, func() bool {
		list, err := s.Library()
		return err == nil && len(list.Entries) == 1 && list.Entries[0].Bytes > 300 &&
			list.Entries[0].Name == "Crash QA"
	})
	// Ensure the local name catalog has been committed independently of the .dingrec file.
	s.saveDisplayNames()
	fmt.Println("ready")
	time.Sleep(time.Minute)
	t.Fatal("parent did not kill child")
}

func outputOf(events []Event) string {
	var output strings.Builder
	for _, e := range events {
		if e.Kind == "output" {
			output.Write(e.Data)
		}
	}
	return output.String()
}

func TestInputsCanBeReadBeforePlayingAndAreRevokedOnLock(t *testing.T) {
	s, root := newTestService(t, nil)
	enable(t, s, root, "encrypted", faultTestPassword)
	c := s.Begin(Terminal{SessionID: "input", Kind: "ssh", Name: "Input QA"})
	c.Output([]byte("welcome\n"))
	c.Input([]byte("printf hello\r"))
	c.Output([]byte("Password:"))
	c.Input([]byte("password-must-not-appear\r"))
	c.Output([]byte("\r\nhello\n"))
	published, _ := closeAndRead(t, s, c, faultTestPassword)
	play, err := s.Open(published.Metadata.ID, faultTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	typed, err := s.ReadInputs(t.Context(), play.Token)
	if err != nil || len(typed.Events) != 2 ||
		typed.Events[0].Kind != "input" || typed.Events[0].Text != "printf hello" ||
		typed.Events[1].Kind != "filtered" || typed.Events[1].Text != "" {
		t.Fatalf("inputs: %+v, %v", typed, err)
	}
	page, err := s.Read(play.Token, false)
	if err != nil || len(page.Events) == 0 || page.Events[0].Kind != "resize" {
		t.Fatalf("reading inputs moved the screen timeline: %+v, %v", page, err)
	}
	s.SystemLock(8, true)
	s.SystemLock(8, false)
	if _, err := s.ReadInputs(t.Context(), play.Token); !errors.Is(err, ErrLocked) {
		t.Fatalf("system unlock restored an old inputs token: %v", err)
	}
}

func TestLegacyEncryptedNamesBackfillAfterAuthenticatedOpen(t *testing.T) {
	prefs := &memoryStore{}
	original, root := newTestService(t, prefs)
	enable(t, original, root, "encrypted", faultTestPassword)
	first := original.Begin(Terminal{SessionID: "one", Kind: "ssh", Target: "prod", Name: "生产机"})
	second := original.Begin(Terminal{SessionID: "two", Kind: "ssh", Target: "staging", Name: "预发机"})
	one, _ := closeAndRead(t, original, first, faultTestPassword)
	two, _ := closeAndRead(t, original, second, faultTestPassword)
	original.Shutdown()
	raw, err := prefs.LoadRecording()
	if err != nil {
		t.Fatal(err)
	}
	var previous storedConfig
	if err := json.Unmarshal(raw, &previous); err != nil {
		t.Fatal(err)
	}
	previous.DisplayNames = nil
	raw, err = json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	if err := prefs.SaveRecording(raw); err != nil {
		t.Fatal(err)
	}
	legacy, _ := newTestService(t, prefs)
	assertNames := func(s *Service, want map[string]string) {
		t.Helper()
		lib, err := s.Library()
		if err != nil || len(lib.Entries) != len(want) {
			t.Fatalf("library: %+v %v", lib, err)
		}
		for _, entry := range lib.Entries {
			if entry.Name != want[entry.ID] {
				t.Errorf("record %s label = %q, want %q", entry.ID, entry.Name, want[entry.ID])
			}
		}
	}
	assertNames(legacy, map[string]string{one.Metadata.ID: "", two.Metadata.ID: ""})
	if _, err := legacy.Open(one.Metadata.ID, "wrong"); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	assertNames(legacy, map[string]string{one.Metadata.ID: "", two.Metadata.ID: ""})
	player, err := legacy.Open(one.Metadata.ID, faultTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	legacy.ClosePlayer(player.Token)
	assertNames(legacy, map[string]string{one.Metadata.ID: "生产机", two.Metadata.ID: ""})
	if err := legacy.Unlock(faultTestPassword); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{one.Metadata.ID: "生产机", two.Metadata.ID: "预发机"}
	assertNames(legacy, want)
	legacy.Shutdown()
	restarted, _ := newTestService(t, prefs)
	assertNames(restarted, want)
}

func TestEncryptedRecoveryRejectsDamagedAndOversizedFrames(t *testing.T) {
	s, root := newTestService(t, nil)
	enable(t, s, root, "encrypted", faultTestPassword)
	c := s.Begin(Terminal{SessionID: "damaged", Kind: "ssh", Name: "Integrity QA"})
	c.Output([]byte("authenticated prefix\n"))
	c.Output([]byte("damaged or unverifiable content\n"))
	_, events := closeAndRead(t, s, c, faultTestPassword)
	if len(events) < 4 {
		t.Fatal("fixture needs authenticated output before the damaged frame")
	}
	original, err := os.ReadFile(matching(t, root, ".dingrec")[0])
	if err != nil {
		t.Fatal(err)
	}
	// Skip the v1 envelope, metadata, resize, output and rendered text
	// to change the next output frame. The rest of the recording stays intact.
	const headerSize = 8 + 16 + 32 + 28
	pos := headerSize
	for range 4 {
		pos += 4 + int(binary.BigEndian.Uint32(original[pos:pos+4]))
	}
	for _, name := range []string{"tampered", "oversized"} {
		t.Run(name, func(t *testing.T) {
			corrupt := bytes.Clone(original)
			if name == "tampered" {
				corrupt[pos+5] ^= 1
			} else {
				binary.BigEndian.PutUint32(corrupt[pos:pos+4], maxFrame+1)
			}
			path := filepath.Join(t.TempDir(), name+".dingrec")
			if err := os.WriteFile(path, corrupt, 0600); err != nil {
				t.Fatal(err)
			}
			ids, err := s.Import([]string{path})
			if err != nil {
				t.Fatal(err)
			}
			p, err := s.Open(ids[0], faultTestPassword)
			if err != nil {
				t.Fatal(err)
			}
			defer s.ClosePlayer(p.Token)
			page, err := s.Read(p.Token, false)
			if err != nil || !page.Incomplete || outputOf(page.Events) != "authenticated prefix\n" {
				t.Fatalf("authenticated prefix after %s was %q, incomplete=%v err=%v", name, outputOf(page.Events), page.Incomplete, err)
			}
		})
	}
}

func TestMissingSegmentAfterRotationIsIncompleteBeforePlayback(t *testing.T) {
	s, root := newTestService(t, nil)
	enable(t, s, root, "encrypted", faultTestPassword)
	c := s.Begin(Terminal{SessionID: "missing", Kind: "ssh", Name: "Missing QA"})
	s.mu.Lock()
	now := c.current.start
	c.queueLocked(Event{Kind: "output", Data: []byte("first date\n")}, now)
	c.queueLocked(Event{Kind: "output", Data: []byte("second date\n")}, now.AddDate(0, 0, 1))
	s.mu.Unlock()
	_, _ = closeAndRead(t, s, c, faultTestPassword)
	for _, ext := range []string{".dingrec", ".owned", ".sealed"} {
		for _, path := range matching(t, root, ext) {
			if strings.Contains(path, "_p000002.") {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	lib, err := s.Library()
	if err != nil || len(lib.Entries) != 1 || lib.Entries[0].Status != "incomplete" {
		t.Fatalf("rotation without its next part was accepted as complete: %+v %v", lib, err)
	}
}

func TestAutomaticCleanupKeepsActivePlayingAndProtected(t *testing.T) {
	s, root := newTestService(t, nil)
	enable(t, s, root, "plain", "")
	old := time.Now().AddDate(0, 0, -40)
	write := func(sid string) string {
		c := s.Begin(Terminal{SessionID: sid, Kind: "local", Name: "QA", Target: "local"})
		c.Output([]byte(sid + "\n"))
		p, _ := closeAndRead(t, s, c, "")
		for _, ext := range []string{".events", ".txt", ".owned", ".sealed"} {
			for _, path := range matching(t, root, ext) {
				if strings.Contains(path, p.Metadata.ID) {
					if err := os.Chtimes(path, old, old); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		return p.Metadata.ID
	}
	aged, protected, playing := write("aged"), write("protected"), write("playing")
	if err := s.Protect(protected, true); err != nil {
		t.Fatal(err)
	}
	play, err := s.Open(playing, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.ClosePlayer(play.Token)
	live := s.Begin(Terminal{SessionID: "live", Kind: "serial", Name: "QA", Target: "live"})
	defer live.Close(true)
	cfg := s.Settings().Config
	cfg.Auto, cfg.Days = true, 1
	if err := s.Change(Change{Config: cfg}); err != nil {
		t.Fatal(err)
	}
	live.Output([]byte("still receiving\n"))
	waitForRecording(t, func() bool {
		lib, err := s.Library()
		return err == nil && len(lib.Entries) == 4
	})
	unrelated := filepath.Join(root, "unrelated.txt")
	if err := os.WriteFile(unrelated, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	s.autoCleanup()
	lib, err := s.Library()
	if err != nil || len(lib.Entries) != 3 {
		t.Fatalf("automatic cleanup: %+v %v", lib, err)
	}
	var actualBytes int64
	for _, entry := range lib.Entries {
		if entry.ID == aged {
			t.Fatal("expired ended recording remained")
		}
	}
	for _, ext := range []string{".txt", ".events", ".owned", ".sealed"} {
		for _, f := range matching(t, root, ext) {
			if f == unrelated {
				continue
			}
			info, err := os.Stat(f)
			if err != nil {
				t.Fatal(err)
			}
			actualBytes += info.Size()
		}
	}
	if lib.Bytes != actualBytes {
		t.Fatalf("managed storage %d, sum of sizes %d", lib.Bytes, actualBytes)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchingAndRelocatingRecordingDirectoriesKeepsBothRecordings(t *testing.T) {
	s, oldRoot := newTestService(t, nil)
	enable(t, s, oldRoot, "encrypted", faultTestPassword)
	c := s.Begin(Terminal{SessionID: "move", Kind: "ssh", Target: "host", Name: "Directory QA"})
	original := c.current
	c.Output([]byte("in the original recording folder\n"))

	newRoot := ChooseDirectory(t.TempDir())
	cfg := s.Settings().Config
	cfg.Directory = newRoot
	if err := s.Change(Change{Config: cfg}); err != nil {
		t.Fatal(err)
	}
	<-original.done
	c.Output([]byte("in the new recording folder\n"))
	latest, events := closeAndRead(t, s, c, faultTestPassword)
	if latest.Metadata.Previous != original.metadata.ID || outputOf(events) != "in the new recording folder\n" {
		t.Fatal("switching folders lost the connection link or crossed the capture boundary")
	}
	moved := filepath.Join(filepath.Dir(oldRoot), "moved-recordings")
	if err := os.Rename(oldRoot, moved); err != nil {
		t.Fatal(err)
	}
	lib, err := s.Library()
	if err != nil || len(lib.Offline) != 1 || len(lib.Entries) != 1 {
		t.Fatalf("offline folder: %+v %v", lib, err)
	}
	if err := s.Relocate(lib.Offline[0], moved); err != nil {
		t.Fatal(err)
	}
	lib, err = s.Library()
	if err != nil || len(lib.Offline) != 0 || len(lib.Entries) != 2 || s.Settings().Directory != newRoot {
		t.Fatalf("relocated history: %+v %v", lib, err)
	}
}

func TestWriterRecoveryRequiresLastUnlockAndAnAuthorizedKey(t *testing.T) {
	s, root := newTestService(t, nil)
	cfg := s.Settings().Config
	cfg.Directory, cfg.Enabled = root, true
	reloads := 0
	key := bytes.Repeat([]byte{1}, 32)
	master := MasterKey{Key: key, Reload: func() ([]byte, error) {
		reloads++
		if reloads == 1 {
			return nil, ErrLocked
		}
		return bytes.Clone(key), nil
	}}
	if err := s.ConfigureMaster(cfg, "", master); err != nil {
		t.Fatal(err)
	}
	c := s.Begin(Terminal{SessionID: "secure", Kind: "ssh"})
	defer c.Close(true)
	original := s.key
	s.SystemLock(1, true)
	s.ScreenLock(true)
	s.SystemLock(1, false)
	if s.Settings().Unlocked || !bytes.Equal(original, make([]byte, 32)) || reloads != 0 {
		t.Fatal("held a writer key or tried to resume under workspace lock")
	}
	s.ScreenLock(false)
	if reloads != 1 || s.Settings().Unlocked || s.States()["secure"].Status != "locked" || c.current != nil {
		t.Fatal("vault failure should not start a plaintext or encrypted writer")
	}
	s.SystemLock(8, true)
	s.SystemLock(8, false)
	s.SystemLock(8, false)
	if reloads != 2 || !s.Settings().Unlocked || s.States()["secure"].Status != "recording" {
		t.Fatal("unexpected retry or duplicate resume")
	}
	cfg.Enabled = false
	if err := s.ConfigureMaster(cfg, "", MasterKey{}); err != nil {
		t.Fatal(err)
	}
	s.SystemLock(1, true)
	s.SystemLock(1, false)
	if s.Settings().Unlocked || reloads != 2 || c.current != nil {
		t.Fatal("wake restored a disabled recorder")
	}
}
