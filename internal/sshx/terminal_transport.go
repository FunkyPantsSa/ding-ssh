package sshx

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"

	"golang.org/x/crypto/ssh"
)

// Only interactive terminals lease these transports. Tunnels and login tests
// continue to use their own connection and lifecycle.
type terminalTransportPool struct {
	mu    sync.Mutex
	items []*terminalTransport
}

type terminalTransport struct {
	pool    *terminalTransportPool
	profile []terminalHopProfile
	refs    int // pending opens and live terminals, guarded by pool.mu
	cancel  context.CancelFunc
	client  *ssh.Client
	err     error
	ready   chan struct{}
	done    chan struct{}
	loss    string // guarded by pool.mu

	hosts     []trustedTerminalHost
	setup     chan struct{}
	sftp      sessionSFTP
	keepAlive atomic.Bool
}

type terminalHopAddress struct {
	profileID, host, user, authType, hostKeyAlias string
	port                                          int
}

type terminalHopProfile struct {
	address    terminalHopAddress
	sources    []string
	credential []string
}

type terminalHop struct {
	profile terminalHopProfile
	auth    func() ([]ssh.AuthMethod, error)
}

type trustedTerminalHost struct {
	address string
	remote  net.Addr
	key     ssh.PublicKey
}

func prepareTerminalHop(node models.ServerNode) (terminalHop, error) {
	if node.Port == 0 {
		node.Port = 22
	}
	if node.AuthType == "" {
		node.AuthType = "password"
	}
	id := node.ID
	if strings.HasPrefix(id, "temp-") {
		id = ""
	}
	profile := terminalHopProfile{
		address: terminalHopAddress{id, node.Host, node.User, node.AuthType, node.HostKeyAlias, node.Port},
		sources: slices.Clone(node.KnownHostsSources),
	}
	auth := func() ([]ssh.AuthMethod, error) { return buildAuthMethods(node) }
	switch node.AuthType {
	case "password":
		profile.credential = []string{node.Password}
	case "privateKey":
		data, err := privateKeyData(node)
		if err != nil {
			return terminalHop{}, err
		}
		phrase := node.RuntimePassphrases[node.KeyPath]
		if phrase == "" {
			phrase = node.Password
		}
		// Dial with the same key bytes and passphrase used to match the pool.
		node.KeyContent, node.Password, node.RuntimePassphrases = string(data), phrase, nil
		profile.credential = []string{node.KeyPath, node.KeyContent, phrase}
	case "agent", "auto":
		var signers []ssh.Signer
		var err error
		if node.AuthType == "auto" {
			signers, err = autoSigners(node)
		} else {
			signers, err = AgentSigners(node)
		}
		if err != nil {
			return terminalHop{}, err
		}
		for _, signer := range signers {
			socket := ""
			if agent, ok := signer.(*agentIdentity); ok {
				socket = agent.socket
			}
			profile.credential = append(profile.credential, socket, string(signer.PublicKey().Marshal()))
		}
		auth = func() ([]ssh.AuthMethod, error) { return []ssh.AuthMethod{ssh.PublicKeys(signers...)}, nil }
	}
	return terminalHop{profile: profile, auth: auth}, nil
}

func (p *terminalTransportPool) acquire(ctx context.Context, node models.ServerNode, report progressFn, keepAlive bool) (*terminalTransport, error) {
	chain, err := sshChain(node)
	if err != nil {
		return nil, err
	}
	hops := make([]terminalHop, 0, len(chain))
	profile := make([]terminalHopProfile, 0, len(chain))
	for _, node := range chain {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		hop, err := prepareTerminalHop(node)
		if err != nil {
			return nil, fmt.Errorf(i18n.T("%s：认证配置失败: %w"), node.Name, err)
		}
		hops = append(hops, hop)
		profile = append(profile, hop.profile)
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p.mu.Lock()
		idx := slices.IndexFunc(p.items, func(t *terminalTransport) bool {
			return slices.EqualFunc(t.profile, profile, func(a, b terminalHopProfile) bool {
				return a.address == b.address && slices.Equal(a.sources, b.sources) && slices.Equal(a.credential, b.credential)
			})
		})
		var t *terminalTransport
		if idx < 0 {
			dialCtx, cancel := context.WithCancel(context.Background())
			t = &terminalTransport{pool: p, profile: profile, cancel: cancel, ready: make(chan struct{}), done: make(chan struct{}), setup: make(chan struct{}, 8)}
			t.keepAlive.Store(keepAlive)
			p.items = append(p.items, t)
			go t.dial(dialCtx, node, hops, report)
		} else {
			t = p.items[idx]
		}
		t.refs++
		p.mu.Unlock()

		select {
		case <-ctx.Done():
			t.release()
			return nil, ctx.Err()
		case <-t.ready:
		}
		if t.err != nil {
			t.release()
			return nil, t.err
		}
		select {
		case <-t.done:
			t.release()
			continue
		default:
		}
		if idx >= 0 {
			// Recheck the negotiated keys against current trust on every reuse,
			// including upstream hosts. Trust edits take effect for new tabs.
			if !t.stillTrusted() {
				p.mu.Lock()
				p.remove(t)
				p.mu.Unlock()
				t.release()
				continue
			}
			for _, step := range []string{models.ConnectStepDNS, models.ConnectStepTCP, models.ConnectStepAuth} {
				report(step, "done", i18n.T("复用现有 SSH 连接"), "")
			}
		}
		return t, nil
	}
}

func (t *terminalTransport) dial(ctx context.Context, node models.ServerNode, hops []terminalHop, report progressFn) {
	hosts := make([]trustedTerminalHost, len(hops))
	client, err := dialNodeWithConfig(ctx, node, report, func(i int, hop models.ServerNode, progress progressFn) (*ssh.ClientConfig, error) {
		auth, err := hops[i].auth()
		if err != nil {
			return nil, err
		}
		config := clientConfigWithAuth(hop, progress, auth)
		check := config.HostKeyCallback
		var record sync.Once
		config.HostKeyCallback = func(host string, remote net.Addr, key ssh.PublicKey) error {
			if err := check(host, remote, key); err != nil {
				return err
			}
			if hop.HostKeyAlias != "" {
				host = net.JoinHostPort(hop.HostKeyAlias, fmt.Sprint(hop.Port))
			}
			record.Do(func() { hosts[i] = trustedTerminalHost{host, remote, key} })
			return nil
		}
		return config, nil
	})

	t.pool.mu.Lock()
	var abandoned *ssh.Client
	if err == nil && ctx.Err() != nil {
		abandoned = client
		client, err = nil, ctx.Err()
	}
	t.client, t.err, t.hosts = client, err, hosts
	if err != nil {
		t.pool.remove(t)
	}
	close(t.ready)
	t.pool.mu.Unlock()
	if abandoned != nil {
		_ = abandoned.Close()
	}
	if err != nil {
		return
	}
	go t.keepAliveLoop()
	_ = client.Wait()
	t.stop("")
}

func (t *terminalTransport) stillTrusted() bool {
	for i, host := range t.hosts {
		if host.key == nil || VerifyHostKey(host.address, host.remote, host.key, t.profile[i].sources) != nil {
			return false
		}
	}
	return true
}

// remove is called with the pool mutex held. Retiring a transport leaves its
// current terminals alone and prevents new leases.
func (p *terminalTransportPool) remove(t *terminalTransport) {
	if idx := slices.Index(p.items, t); idx >= 0 {
		p.items = slices.Delete(p.items, idx, idx+1)
	}
}

func (t *terminalTransport) release() {
	p := t.pool
	p.mu.Lock()
	t.refs--
	last := t.refs == 0
	if last {
		p.remove(t)
	}
	p.mu.Unlock()
	if last {
		t.stop("")
	}
}

func (t *terminalTransport) stop(message string) {
	p := t.pool
	p.mu.Lock()
	select {
	case <-t.done:
		p.mu.Unlock()
		return
	default:
	}
	t.loss = message
	close(t.done)
	p.remove(t)
	t.cancel()
	client := t.client
	p.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
}

func (t *terminalTransport) disconnectMessage() string {
	t.pool.mu.Lock()
	defer t.pool.mu.Unlock()
	if t.loss != "" {
		return t.loss
	}
	return i18n.T("SSH 连接意外中断")
}

func (t *terminalTransport) keepAliveLoop() {
	const replyTimeout = 10 * time.Second
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-ticker.C:
		}
		if !t.keepAlive.Load() {
			_, _, _ = t.client.SendRequest("keepalive@openssh.com", false, nil)
			continue
		}
		result := make(chan error, 1)
		go func() {
			_, _, err := t.client.SendRequest("keepalive@openssh.com", true, nil)
			result <- err
		}()
		timer := time.NewTimer(replyTimeout)
		select {
		case <-t.done:
			timer.Stop()
			return
		case err := <-result:
			timer.Stop()
			if err == nil {
				logx.DebugSampled(keepAliveLog, "[sshx] 心跳成功")
				continue
			}
			t.stop(i18n.T("连接已断开（心跳请求失败）"))
		case <-timer.C:
			t.stop(i18n.T("连接已断开（心跳超时）"))
		}
		return
	}
}
