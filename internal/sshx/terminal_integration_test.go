package sshx

import (
	"bytes"
	"encoding/base64"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/models"
	"ding-ssh/internal/recording"
	"ding-ssh/internal/store"
	"golang.org/x/crypto/ssh"
)

func sessionFixture(exit bool) func(ssh.NewChannel) {
	return func(in ssh.NewChannel) {
		ch, requests, err := in.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		for req := range requests {
			switch req.Type {
			case "pty-req", "window-change", "env":
				_ = req.Reply(true, nil)
			case "shell":
				_ = req.Reply(true, nil)
				if exit {
					_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
					return
				}
				go func() { _, _ = io.Copy(ch, ch) }()
			default:
				_ = req.Reply(false, nil)
			}
		}
	}
}

func TestSSHManagerRealInteractiveChannelLifecycle(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	server := startLocalSSHChannels(t, "audit", false, sessionFixture(false))
	trustLocal(t, server)
	node := localNode(t, server, "audit")
	node.JumpServerMode = true
	output := make(chan string, 30)
	m := NewManager(func(_ string, payload interface{}) {
		if e, ok := payload.(models.OutputEvent); ok {
			data, _ := base64.StdEncoding.DecodeString(e.Data)
			output <- string(data)
		}
	})
	root := t.TempDir()
	prefs, err := store.NewRecordingStore(nil, root)
	if err != nil {
		t.Fatal(err)
	}
	recorder, err := recording.NewService(prefs, filepath.Join(root, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(recorder.Shutdown)
	const password = "recording-fixture-passphrase"
	cfg := recorder.Settings().Config
	cfg.Enabled, cfg.Directory = true, recording.ChooseDirectory(root)
	if err := recorder.Change(recording.Change{Config: cfg, Password: password, Confirmation: password}); err != nil {
		t.Fatal(err)
	}
	m.SetRecorder(recorder)
	t.Cleanup(m.CloseAll)
	if err := m.Connect("terminal", node, 80, 24); err != nil {
		t.Fatal(err)
	}
	if err := m.Connect("terminal", node, 80, 24); err == nil {
		t.Fatal("duplicate connection accepted")
	}
	if err := m.Resize("terminal", 92, 28); err != nil {
		t.Fatal(err)
	}
	const text = "audit-é中文\n"
	if err := m.Write("terminal", base64.StdEncoding.EncodeToString([]byte(text))); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-output:
		if got != text {
			t.Fatalf("SSH output %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing SSH output")
	}
	// Concurrent connects/closes exercise the manager map and cleanup paths.
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b", "c", "d"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if err := m.Connect(id, node, 80, 24); err != nil {
				t.Error(err)
				return
			}
			defer func() {
				if err := m.Disconnect(id); err != nil {
					t.Error(err)
				}
			}()
			first, mirror := make(chan string, 1), make(chan string, 1)
			defer m.SubscribeRawOutput(id, func(data []byte) { first <- string(data) })()
			defer m.SubscribeRawOutput(id, func(data []byte) { mirror <- string(data) })()
			if err := m.WriteRaw(id, []byte("unique-recording-"+id+"\n")); err != nil {
				t.Error(err)
				return
			}
			for _, sink := range []chan string{first, mirror} {
				select {
				case received := <-sink:
					if received != "unique-recording-"+id+"\n" {
						t.Errorf("wrong output for %s: %q", id, received)
					}
				case <-time.After(3 * time.Second):
					t.Errorf("missing mirrored output for %s", id)
				}
			}
		}(id)
	}
	wg.Wait()
	if err := m.Disconnect("terminal"); err != nil {
		t.Fatal(err)
	}
	if len(m.List()) != 0 {
		t.Fatal("closed SSH sessions retained")
	}
	deadline := time.Now().Add(3 * time.Second)
	var id string
	var recordings []recording.Entry
	for time.Now().Before(deadline) {
		list, err := recorder.Library()
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Entries) == 5 && list.Active == 0 {
			recordings = list.Entries
			for _, entry := range list.Entries {
				if entry.Number == 1 {
					id = entry.ID
				}
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if id == "" {
		t.Fatal("SSH connections did not produce one recording each")
	}
	playback, err := recorder.Open(id, password)
	if err != nil {
		t.Fatal(err)
	}
	defer recorder.ClosePlayer(playback.Token)
	var recorded []byte
	var wrote, resized bool
	for {
		page, err := recorder.Read(playback.Token, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range page.Events {
			if event.Kind == "output" {
				recorded = append(recorded, event.Data...)
			}
			wrote = wrote || (event.Kind == "input" && event.Text == "audit-é中文")
			resized = resized || (event.Kind == "resize" && event.Cols == 92 && event.Rows == 28)
		}
		if page.EOF {
			break
		}
	}
	if bytes.Count(recorded, []byte(text)) != 1 || !wrote || !resized {
		t.Fatalf("SSH recording mismatch: data=%q, input=%t, resize=%t", recorded, wrote, resized)
	}

	seen := map[string]bool{}
	for _, entry := range recordings {
		if entry.ID == id {
			continue
		}
		rec, err := recorder.Open(entry.ID, password)
		if err != nil {
			t.Fatal(err)
		}
		page, err := recorder.Read(rec.Token, false)
		recorder.ClosePlayer(rec.Token)
		if err != nil || page.Incomplete {
			t.Fatalf("read %s: %v", entry.ID, err)
		}
		var data []byte
		for _, event := range page.Events {
			data = append(data, event.Data...)
		}
		value := string(data)
		if seen[value] {
			t.Fatalf("duplicate recording despite separate connections: %q", value)
		}
		seen[value] = true
	}
	for _, sid := range []string{"a", "b", "c", "d"} {
		if !seen["unique-recording-"+sid+"\n"] {
			t.Fatalf("missing or mixed output from %s: %v", sid, seen)
		}
	}

}

func TestSSHImmediateShellExitDoesNotLeaveSession(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	server := startLocalSSHChannels(t, "audit", false, sessionFixture(true))
	trustLocal(t, server)
	node := localNode(t, server, "audit")
	node.JumpServerMode = true
	m := NewManager(func(string, interface{}) {})
	t.Cleanup(m.CloseAll)
	for i := 0; i < 80; i++ {
		_ = m.Connect("quick-exit", node, 80, 24)
		deadline := time.Now().Add(3 * time.Second)
		for len(m.List()) > 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if len(m.List()) > 0 {
			t.Fatal("exited SSH shell retained as connected")
		}
	}
}

func TestSSHReconnectAfterTransportLossStartsShellWithoutInput(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	conns := make(chan *ssh.ServerConn, 2)
	server := startLocalSSHChannels(t, "terminal-password", false, func(in ssh.NewChannel) {
		ch, reqs, err := in.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		for req := range reqs {
			_ = req.Reply(true, nil)
			if req.Type == "exec" {
				_, _ = io.WriteString(ch, "---MEM---\nMemTotal: 2048 kB\n")
				_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				return
			}
			if req.Type == "shell" {
				_, _ = io.WriteString(ch, "login-shell> ")
			}
		}
	}, func(conn *ssh.ServerConn, reqs <-chan *ssh.Request) {
		conns <- conn
		ssh.DiscardRequests(reqs)
	})
	trustLocal(t, server)
	node := localNode(t, server, "terminal-password")
	node.JumpServerMode = true

	output := make(chan string, 4)
	snapshots := make(chan models.SysInfoSnapshot, 4)
	status := make(chan models.SessionStatus, 4)
	m := NewManager(func(_ string, payload interface{}) {
		switch event := payload.(type) {
		case models.OutputEvent:
			data, _ := base64.StdEncoding.DecodeString(event.Data)
			output <- string(data)
		case models.SysInfoSnapshot:
			snapshots <- event
		case models.StatusEvent:
			status <- event.Status
		}
	})
	t.Cleanup(m.CloseAll)
	wantPrompt := func() {
		t.Helper()
		select {
		case got := <-output:
			if got != "login-shell> " {
				t.Fatalf("output = %q", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("shell did not print a prompt without input")
		}
	}
	wantMetrics := func() {
		t.Helper()
		select {
		case snap := <-snapshots:
			if snap.MemTotalMB != 2 {
				t.Fatalf("missing metrics over the active transport: %+v", snap)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("active transport did not produce a metrics snapshot")
		}
	}
	dropTransport := func() {
		t.Helper()
		_ = (<-conns).Close()
		select {
		case got := <-status:
			if got != models.StatusDisconnected {
				t.Fatalf("transport loss status = %s, want disconnected", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("transport loss did not notify the client")
		}
	}

	if err := m.Connect("terminal", node, 80, 24); err != nil {
		t.Fatal(err)
	}
	wantPrompt()
	if err := m.StartSysInfoCollector("terminal"); err != nil {
		t.Fatal(err)
	}
	wantMetrics()
	dropTransport()
	if err := m.StartSysInfoCollector("terminal"); err == nil {
		t.Fatal("collector accepted a request on the closed transport")
	}
	if err := m.Reconnect("terminal", 92, 28); err != nil {
		t.Fatal(err)
	}
	if got := <-status; got != models.StatusConnected {
		t.Fatalf("reconnect status = %s, want connected", got)
	}
	wantPrompt()
	wantMetrics() // one-shot collector resumes without reopening the dashboard
	if got := server.auth.Load(); got != 2 {
		t.Fatalf("SSH authenticated %d times, want 2", got)
	}
	dropTransport()
	if err := m.Disconnect("terminal"); err != nil || len(m.List()) != 0 {
		t.Fatalf("could not remove disconnected session: %v", err)
	}
}

func TestSudoPromptAfterSSHReconnect(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	conns := make(chan *ssh.ServerConn, 2)
	server := startLocalSSHChannels(t, "test-password", false, func(in ssh.NewChannel) {
		ch, requests, err := in.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		for req := range requests {
			shell := req.Type == "shell"
			_ = req.Reply(shell || req.Type == "pty-req", nil)
			if shell {
				var enter [1]byte
				if _, err := io.ReadFull(ch, enter[:]); err == nil && enter[0] == '\r' {
					_, _ = io.WriteString(ch, "\r\n[sudo: authenticate] Password: ")
				}
			}
		}
	}, func(conn *ssh.ServerConn, requests <-chan *ssh.Request) {
		conns <- conn
		ssh.DiscardRequests(requests)
	})
	trustLocal(t, server)
	node := localNode(t, server, "test-password")
	node.SudoAutoFill = true
	prompts := make(chan models.SudoPromptEvent, 2)
	disconnected := make(chan struct{}, 2)
	m := NewManager(func(_ string, payload interface{}) {
		switch event := payload.(type) {
		case models.SudoPromptEvent:
			if event.State == "prompt" {
				prompts <- event
			}
		case models.StatusEvent:
			if event.Status == models.StatusDisconnected {
				disconnected <- struct{}{}
			}
		}
	})
	t.Cleanup(m.CloseAll)
	if err := m.Connect("sudo", node, 80, 24); err != nil {
		t.Fatal(err)
	}
	prompt := func() string {
		t.Helper()
		if err := m.WriteRawInteractive("sudo", []byte("\r"), "sudo -i"); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-prompts:
			if !e.HasSavedPassword || e.User != node.User || e.RequestID == "" {
				t.Fatalf("unexpected password prompt: %+v", e)
			}
			return e.RequestID
		case <-time.After(3 * time.Second):
			t.Fatal("missing sudo prompt")
			return ""
		}
	}
	oldID := prompt()
	_ = (<-conns).Close()
	select {
	case <-disconnected:
	case <-time.After(3 * time.Second):
		t.Fatal("missing disconnect")
	}
	if err := m.Reconnect("sudo", 80, 24); err != nil {
		t.Fatal(err)
	}
	newID := prompt()
	if newID == oldID || m.SubmitSudoPassword("sudo", oldID, "test-password", true) == nil {
		t.Fatal("previous connection's password challenge remained valid")
	}
	if err := m.SubmitSudoPassword("sudo", newID, "test-password", true); err != nil {
		t.Fatal(err)
	}
}
