package recording

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestMacRecordingOnFullDiskImage(t *testing.T) {
	if os.Getenv("DING_RECORDING_TEST_DISK_IMAGE") != "1" {
		t.Skip("explicitly enable mounting a temporary disk image")
	}
	base := t.TempDir()
	image := filepath.Join(base, "full.dmg")
	volume := filepath.Join(base, "mount")
	if err := os.Mkdir(volume, 0700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		out, err := exec.Command("hdiutil", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("hdiutil %s: %v: %s", args[0], err, out)
		}
	}
	run("create", "-size", "32m", "-fs", "HFS+", "-volname", "DingRecordingQAFill", image)
	run("attach", "-nobrowse", "-noautoopen", "-owners", "on", "-mountpoint", volume, image)
	mounted := true
	defer func() {
		if mounted {
			run("detach", volume)
		}
	}()
	free, err := diskFree(volume)
	if err != nil || free < 4<<20 || free > 32<<20 {
		t.Fatalf("expected a bounded, freshly mounted volume: %d, %v", free, err)
	}
	s, _ := newTestService(t, nil)
	root := ChooseDirectory(volume)
	enable(t, s, root, "encrypted", faultTestPassword)
	c := s.Begin(Terminal{SessionID: "fixed-size-disk", Kind: "local", Name: "Disk QA"})
	w := c.current
	c.Output([]byte("preserved before disk full\n"))
	waitForRecording(t, func() bool {
		list, err := s.Library()
		return err == nil && len(list.Entries) == 1 && list.Entries[0].Bytes > 300
	})
	filler := filepath.Join(volume, "filler")
	f, err := os.OpenFile(filler, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	block := make([]byte, 1<<20)
	var full error
	for range 40 {
		if _, full = f.Write(block); full != nil {
			break
		}
	}
	f.Close()
	if !errors.Is(full, syscall.ENOSPC) {
		t.Fatalf("temporary volume did not hit ENOSPC: %v", full)
	}
	// HFS+ can leave less than the allocation unit free after a short write.
	// Require the recorder to flush more than the remaining space.
	for range 8 {
		c.Output(make([]byte, maxData))
	}
	waitForRecording(t, func() bool { return s.States()["fixed-size-disk"].Status == "error" })
	if detail := s.States()["fixed-size-disk"].Detail; detail != "录制磁盘空间已用完" {
		t.Fatalf("disk failure not distinguished: %q", detail)
	}
	<-w.done
	if err := os.Remove(filler); err != nil {
		t.Fatal(err)
	}
	if err := s.Pause([]string{"fixed-size-disk"}, false); err != nil {
		t.Fatal(err)
	}
	c.Input([]byte("echo resumed\r"))
	c.Output([]byte("recorded after freeing space\n"))
	newPlay, newEvents := closeAndRead(t, s, c, faultTestPassword)
	if newPlay.Metadata.Previous != w.metadata.ID || !strings.Contains(outputOf(newEvents), "recorded after freeing space") {
		t.Fatal("recording did not recover into a linked recording")
	}
	p, err := s.Open(w.metadata.ID, faultTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.Read(p.Token, false)
	s.ClosePlayer(p.Token)
	if err != nil || !page.Incomplete || !strings.Contains(outputOf(page.Events), "preserved before disk full") {
		t.Fatalf("before ENOSPC: %+v %v", page, err)
	}
	run("detach", volume)
	mounted = false
	run("attach", "-nobrowse", "-noautoopen", "-readonly", "-owners", "on", "-mountpoint", volume, image)
	mounted = true
	fallback, fallbackRoot := newTestService(t, nil)
	enable(t, fallback, fallbackRoot, "encrypted", faultTestPassword)
	cfg := fallback.Settings().Config
	cfg.Directory = root
	if err := fallback.Change(Change{Config: cfg}); !errors.Is(err, syscall.EROFS) {
		t.Fatalf("expected read-only mount to reject new settings: %v", err)
	}
	if fallback.Settings().Directory != fallbackRoot || !fallback.Settings().Unlocked {
		t.Fatal("failed switch altered earlier write configuration")
	}
	lib, err := s.Library()
	if err != nil || len(lib.Entries) != 2 {
		t.Fatalf("read-only mount lost existing recordings: %+v %v", lib, err)
	}

}
