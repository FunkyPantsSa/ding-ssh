package sshx

import (
	"encoding/base64"
	"io"
	"sync"
	"testing"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/models"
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
			if err := m.Disconnect(id); err != nil {
				t.Error(err)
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
	status := make(chan models.SessionStatus, 4)
	m := NewManager(func(_ string, payload interface{}) {
		switch event := payload.(type) {
		case models.OutputEvent:
			data, _ := base64.StdEncoding.DecodeString(event.Data)
			output <- string(data)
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
	dropTransport()
	if err := m.Reconnect("terminal", 92, 28); err != nil {
		t.Fatal(err)
	}
	if got := <-status; got != models.StatusConnected {
		t.Fatalf("reconnect status = %s, want connected", got)
	}
	wantPrompt()
	if got := server.auth.Load(); got != 2 {
		t.Fatalf("SSH authenticated %d times, want 2", got)
	}
	dropTransport()
	if err := m.Disconnect("terminal"); err != nil || len(m.List()) != 0 {
		t.Fatalf("could not remove disconnected session: %v", err)
	}
}
