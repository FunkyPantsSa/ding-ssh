package sshx

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/models"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func awaitTerminalCondition(t *testing.T, description string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatal(description)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestSSHTransportSharesConcurrentTerminalsAndReconnect(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	conns := make(chan *ssh.ServerConn, 8)
	server := startLocalSSHChannels(t, "shared", false, sessionFixture(false), func(conn *ssh.ServerConn, reqs <-chan *ssh.Request) {
		conns <- conn
		ssh.DiscardRequests(reqs)
	})
	trustLocal(t, server)
	node := localNode(t, server, "shared")
	node.JumpServerMode = true // Only the interactive channels are needed here.
	m := NewManager(func(_ string, payload any) {
		if _, ok := payload.(models.OutputEvent); ok {
			t.Error("unexpected Base64 event with binary output active")
		}
	})
	t.Cleanup(m.CloseAll)
	var started, stopped atomic.Int32
	binaryOutput := make(chan string, 8)
	m.SetOutputFactory(func(session string) (func([]byte), func()) {
		started.Add(1)
		return func(data []byte) { binaryOutput <- session + ":" + string(data) }, func() { stopped.Add(1) }
	})

	ids := []string{"one", "two", "three"}
	open := func(ids []string, connect func(string) error) {
		t.Helper()
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Go(func() {
				if err := connect(id); err != nil {
					t.Errorf("%s: %v", id, err)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			t.FailNow()
		}
	}
	receive := func() *ssh.ServerConn {
		t.Helper()
		select {
		case conn := <-conns:
			return conn
		case <-time.After(3 * time.Second):
			t.Fatal("SSH transport did not connect")
			return nil
		}
	}
	echo := func(id string) {
		t.Helper()
		output := make(chan string, 1)
		unsub := m.SubscribeRawOutput(id, func(data []byte) { output <- string(data) })
		defer unsub()
		if err := m.WriteRaw(id, []byte(id)); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-output:
			if got != id {
				t.Fatalf("terminal %s got %q", id, got)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("terminal %s had no output", id)
		}
		select {
		case got := <-binaryOutput:
			if got != id+":"+id {
				t.Fatalf("wrong binary route: %q", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing binary output")
		}
	}

	open(ids, func(id string) error { return m.Connect(id, node, 80, 24) })
	conn := receive()
	if got := server.auth.Load(); got != 1 {
		t.Fatalf("three concurrent terminal opens authenticated %d times", got)
	}
	for _, id := range ids {
		echo(id)
	}
	if err := m.Disconnect(ids[0]); err != nil {
		t.Fatal(err)
	}
	echo(ids[1])
	echo(ids[2])
	if server.closed.Load() != 0 {
		t.Fatal("closing one terminal disconnected the shared transport")
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	awaitTerminalCondition(t, "transport loss did not disconnect both remaining terminals", func() bool {
		list := m.List()
		return len(list) == 2 && list[0].Status == models.StatusDisconnected && list[1].Status == models.StatusDisconnected
	})
	open(ids[1:], func(id string) error { return m.Reconnect(id, 90, 30) })
	receive()
	if got := server.auth.Load(); got != 2 {
		t.Fatalf("concurrent reconnects used %d total authentications, want 2", got)
	}
	for _, id := range ids[1:] {
		echo(id)
		if err := m.Disconnect(id); err != nil {
			t.Fatal(err)
		}
	}
	awaitTerminalCondition(t, "last terminal did not close its SSH transport", func() bool {
		return server.closed.Load() == 2
	})
	if started.Load() != 3 || stopped.Load() != 3 {
		t.Fatalf("reconnect replaced or leaked a subscription: opened=%d closed=%d", started.Load(), stopped.Load())
	}
	if err := m.Connect("new", node, 80, 24); err != nil {
		t.Fatal(err)
	}
	if got := server.auth.Load(); got != 3 {
		t.Fatalf("new terminal after last close used %d total authentications, want 3", got)
	}
}

func TestSSHTransportCredentialAndTrustChangesDoNotReuse(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	server := startLocalSSHChannels(t, "secret", false, sessionFixture(false))
	trustLocal(t, server)
	node := localNode(t, server, "secret")
	node.ID, node.JumpServerMode = "profile-one", true
	m := NewManager(func(string, any) {})
	t.Cleanup(m.CloseAll)
	if err := m.Connect("original", node, 80, 24); err != nil {
		t.Fatal(err)
	}
	renamed := node
	renamed.Name = "New display name"
	if err := m.Connect("renamed", renamed, 80, 24); err != nil || server.auth.Load() != 1 {
		t.Fatalf("renamed profile should reuse its transport: %v, auth=%d", err, server.auth.Load())
	}
	other := node
	other.ID = "profile-two"
	if err := m.Connect("separate", other, 80, 24); err != nil || server.auth.Load() != 2 {
		t.Fatalf("distinct profile should have its own transport: %v, auth=%d", err, server.auth.Load())
	}
	other = node
	other.Password = "incorrect"
	if err := m.Connect("bad-password", other, 80, 24); err == nil {
		t.Fatal("wrong password reused the original transport")
	}
	records, err := ListHostTrust()
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if !record.ReadOnly && record.Fingerprint == ssh.FingerprintSHA256(server.key) {
			if err := DeleteHostTrust(record.Line, record.Fingerprint); err != nil {
				t.Fatal(err)
			}
		}
	}
	authCount := server.auth.Load()
	if err := m.Connect("untrusted", node, 80, 24); err == nil || server.auth.Load() != authCount {
		t.Fatalf("new terminal must honor current host trust: %v, auth=%d", err, server.auth.Load())
	}
	if err := m.WriteRaw("original", []byte("still connected")); err != nil {
		t.Fatal(err)
	}
}

func TestSSHTransportKeepsSiblingWhenChannelOpenIsCancelledOrRejected(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	var opens atomic.Int32
	blocked := make(chan struct{})
	unblock := make(chan struct{})
	echo := sessionFixture(false)
	server := startLocalSSHChannels(t, "secret", false, func(in ssh.NewChannel) {
		switch opens.Add(1) {
		case 2:
			close(blocked)
			<-unblock
			_ = in.Reject(ssh.Prohibited, "test cancelled channel")
		case 3:
			_ = in.Reject(ssh.ResourceShortage, "server channel limit")
		default:
			echo(in)
		}
	})
	trustLocal(t, server)
	node := localNode(t, server, "secret")
	node.JumpServerMode = true
	m := NewManager(func(string, any) {})
	t.Cleanup(m.CloseAll)
	t.Cleanup(func() { close(unblock) })
	if err := m.Connect("survivor", node, 80, 24); err != nil {
		t.Fatal(err)
	}
	cancelled := make(chan error, 1)
	go func() { cancelled <- m.Connect("cancelled", node, 80, 24) }()
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("second channel was not opened")
	}
	if err := m.Disconnect("cancelled"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-cancelled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled open returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel blocked on the shared SSH connection")
	}
	if err := m.Connect("rejected", node, 80, 24); err == nil {
		t.Fatal("server channel limit was ignored")
	}
	if err := m.WriteRaw("survivor", []byte("still connected")); err != nil {
		t.Fatal(err)
	}
	if got := server.auth.Load(); got != 1 || server.closed.Load() != 0 {
		t.Fatalf("failed channel open affected transport: auth=%d closed=%d", got, server.closed.Load())
	}
	if err := m.Connect("replacement", node, 80, 24); err != nil {
		t.Fatal(err)
	}
}

func TestSSHTransportSharesSFTPAndJumpChainUntilLastTerminal(t *testing.T) {
	t.Setenv(appdir.EnvDevConfigDir, t.TempDir())
	var subsystems atomic.Int32
	jump := startLocalSSH(t, "jump", true)
	target := startLocalSSHChannels(t, "target", false, func(in ssh.NewChannel) {
		ch, requests, err := in.Accept()
		if err != nil {
			return
		}
		defer ch.Close()
		for req := range requests {
			switch req.Type {
			case "pty-req", "shell":
				_ = req.Reply(true, nil)
			case "subsystem":
				subsystems.Add(1)
				_ = req.Reply(true, nil)
				srv, err := sftp.NewServer(ch)
				if err == nil {
					_ = srv.Serve()
					_ = srv.Close()
				}
				return
			default:
				_ = req.Reply(false, nil)
			}
		}
	})
	trustLocal(t, jump)
	trustLocal(t, target)
	node := localNode(t, target, "target")
	node.JumpServerIDs = []string{"jump"}
	node.ResolvedJumps = []models.ServerNode{localNode(t, jump, "jump")}
	m := NewManager(func(string, any) {})
	t.Cleanup(m.CloseAll)
	for _, id := range []string{"one", "two"} {
		if err := m.Connect(id, node, 80, 24); err != nil {
			t.Fatal(err)
		}
		c, err := m.SftpClient(id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Getwd(); err != nil {
			t.Fatal(err)
		}
	}
	if jump.auth.Load() != 1 || target.auth.Load() != 1 || subsystems.Load() != 1 {
		t.Fatalf("auth/SFTP counts: jump=%d target=%d subsystems=%d", jump.auth.Load(), target.auth.Load(), subsystems.Load())
	}
	if err := m.Disconnect("one"); err != nil {
		t.Fatal(err)
	}
	c, err := m.SftpClient("two")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Getwd(); err != nil {
		t.Fatal(err)
	}
	if err := m.Disconnect("two"); err != nil {
		t.Fatal(err)
	}
	awaitTerminalCondition(t, "jump and target were not released", func() bool {
		return jump.closed.Load() == 1 && target.closed.Load() == 1
	})
}
