package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"runtime"
	"strconv"
	"testing"
	"time"

	"ding-ssh/internal/debugsrv"
	"ding-ssh/internal/localterm"
	"ding-ssh/internal/models"
)

func checkFrame(t *testing.T, got []byte, start uint64, expect []byte) {
	t.Helper()
	if len(got) < 8 || binary.BigEndian.Uint64(got) != start || !bytes.Equal(got[8:], expect) {
		t.Fatalf("bad frame length %d, expected %d bytes at offset %d", len(got), len(expect), start)
	}
}

func TestOutputRingWrapAndFrameOwnership(t *testing.T) {
	r := outputRing{data: make([]byte, 7)}
	r.append([]byte("ab"))
	old := r.frame(0)
	r.append([]byte("cdefghij"))
	checkFrame(t, old, 0, []byte("ab"))
	checkFrame(t, r.frame(0), 3, []byte("defghij"))
	r.append([]byte("kl"))
	checkFrame(t, r.frame(6), 6, []byte("ghijkl"))
	r.resize(4)
	checkFrame(t, r.frame(0), 8, []byte("ijkl"))
	checkFrame(t, r.frame(12), 12, nil)
	r.resize(10)
	r.append([]byte("mn"))
	checkFrame(t, r.frame(0), 8, []byte("ijklmn"))
}

func TestOutputPublishWithoutAuxiliaryConsumersDoesNotAllocate(t *testing.T) {
	app := &App{}
	publish, stop := app.bindTerminalOutput("one")
	defer stop()
	chunk := make([]byte, 4096)
	if n := testing.AllocsPerRun(500, func() { publish(chunk) }); n != 0 {
		t.Fatalf("desktop append allocated %v times", n)
	}
	var ring outputRing
	ring.append(chunk)
	if n := testing.AllocsPerRun(500, func() { ring.append(chunk) }); n != 0 {
		t.Fatalf("web replay append allocated %v times", n)
	}
}

func BenchmarkOutputRingMiB(b *testing.B) {
	for _, size := range []int{4096, 32768} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			var ring outputRing
			ring.append(make([]byte, terminalReplayBytes))
			chunk := make([]byte, size)
			b.ReportAllocs()
			b.SetBytes(1 << 20)
			for b.Loop() {
				for range (1 << 20) / size {
					ring.append(chunk)
				}
			}
		})
	}
}

func TestDesktopOutputSlowWindowAndReconnect(t *testing.T) {
	app := &App{}
	publish, stop := app.bindTerminalOutput("one")
	defer stop()
	out := app.outputs.lookup("one", app.outputs.generation("one"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	publish([]byte("login"))
	blocked := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	go out.stream(ctx, 0, func(frame []byte) error {
		select {
		case <-blocked:
		default:
			close(blocked)
		}
		<-release
		return context.Canceled
	})
	select {
	case <-blocked:
	case <-time.After(time.Second):
		t.Fatal("no first snapshot")
	}
	receive := func(frames <-chan []byte) []byte {
		t.Helper()
		select {
		case frame := <-frames:
			return frame
		case <-time.After(time.Second):
			t.Fatal("slow view blocked delivery")
		}
		return nil
	}
	fast := make(chan []byte, 3)
	go out.stream(ctx, 0, func(frame []byte) error { fast <- frame; return nil })
	checkFrame(t, receive(fast), 0, []byte("login"))
	publish([]byte("ABC"))
	checkFrame(t, receive(fast), 5, []byte("ABC"))
	publish([]byte("DEF"))
	checkFrame(t, receive(fast), 8, []byte("DEF"))
	rejoined := make(chan []byte, 1)
	go out.stream(ctx, 7, func(frame []byte) error { rejoined <- frame; return context.Canceled })
	checkFrame(t, receive(rejoined), 7, []byte("CDEF"))
	quiet := make(chan []byte, 1)
	go out.stream(ctx, 11, func(frame []byte) error { quiet <- frame; return context.Canceled })
	checkFrame(t, receive(quiet), 11, nil)
}

func TestDesktopOutputFallbackChecksLockWindowAndGeneration(t *testing.T) {
	app := &App{vault: unlockedTestVault(t)}
	publish, stop := app.bindTerminalOutput("one")
	generation := app.outputs.generation("one")
	publish([]byte("secret"))
	for _, window := range []string{"sftp-one", "terminal-two", "other"} {
		if _, err := app.ReadDesktopOutput(windowContext(window), "one", generation, 0); err == nil {
			t.Errorf("unauthorized window %q", window)
		}
	}
	data, err := app.ReadDesktopOutput(windowContext("terminal-one"), "one", generation, 3)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	checkFrame(t, frame, 3, []byte("ret"))
	app.idle.state.Locked = true
	if _, err := app.ReadDesktopOutput(windowContext("main"), "one", generation, 0); err == nil {
		t.Fatal("locked workspace delivered output")
	}
	app.idle.state.Locked = false
	second, finish := app.bindTerminalOutput("one")
	defer finish()
	stop()
	publish([]byte("old"))
	second([]byte("new"))
	if data, err := app.ReadDesktopOutput(windowContext("main"), "one", generation, 0); err != nil || data != "" {
		t.Fatalf("stale view: %q %v", data, err)
	}
	out := app.outputs.lookup("one", app.outputs.generation("one"))
	checkFrame(t, out.ring.frame(0), 0, []byte("new"))
}

func TestDesktopOutputBoundedAndDebugMirror(t *testing.T) {
	app := &App{}
	hub := debugsrv.NewHub()
	app.debugEvents.Store(hub)
	for i := 0; i <= desktopReplayBudget/terminalReplayBytes; i++ {
		publish, stop := app.bindTerminalOutput(strconv.Itoa(i))
		defer stop()
		publish([]byte{0, 255, byte(i)})
	}
	var total int
	for _, out := range app.outputs.sessions {
		total += len(out.ring.data)
	}
	if total > desktopReplayBudget {
		t.Fatalf("retained %d bytes", total)
	}
	checkFrame(t, app.outputs.sessions["0"].ring.frame(0), 0, []byte{0, 255, 0})
	recent := hub.Recent(1, "ssh.output")
	var event models.OutputEvent
	if len(recent) != 1 || json.Unmarshal(recent[0].Data, &event) != nil || event.Data != base64.StdEncoding.EncodeToString([]byte{0, 255, byte(desktopReplayBudget / terminalReplayBytes)}) {
		t.Fatalf("debug mirror missing %+v", recent)
	}
}

func TestDesktopOutputRealLocalSession(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SHELL", "/bin/sh")
	shell := "bash"
	if runtime.GOOS == "windows" {
		shell = "cmd"
	}
	app := &App{}
	app.local = localterm.NewManager(func(_ string, payload any) {
		if _, ok := payload.(models.OutputEvent); ok {
			t.Error("generated Base64 while binary transport installed")
		}
	})
	app.local.SetOutputFactory(app.bindTerminalOutput)
	t.Cleanup(app.local.CloseAll)
	const id = "native-terminal"
	if err := app.local.Connect(id, shell, 80, 24); err != nil {
		t.Fatal(err)
	}
	gen := app.outputs.generation(id)
	out := app.outputs.lookup(id, gen)
	if out == nil {
		t.Fatal("no output registered")
	}
	if err := app.local.WriteRaw(id, []byte("echo DING_TEST_OUTPUT\r")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var data []byte
	out.stream(ctx, 0, func(frame []byte) error {
		if binary.BigEndian.Uint64(frame) != uint64(len(data)) {
			t.Fatal("hole in session output")
		}
		data = append(data, frame[8:]...)
		if bytes.Contains(data, []byte("DING_TEST_OUTPUT")) {
			return context.Canceled
		}
		return nil
	})
	if !bytes.Contains(data, []byte("DING_TEST_OUTPUT")) {
		t.Fatal("missing shell output")
	}
	app.local.CloseAll()
	if app.outputs.lookup(id, gen) != nil {
		t.Fatal("retained closed PTY")
	}
}
