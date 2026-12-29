package apphost

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ding-ssh/internal/models"
	"ding-ssh/internal/store"
)

func TestWebFacadeOmitsNativeDesktopOperations(t *testing.T) {
	typeOfFacade := reflect.TypeOf((*WebFacade)(nil))
	for _, forbidden := range []string{
		"SelectKeyFile", "SelectImportFile", "SelectExportFile", "OpenTerminalWindow",
		"RegisterGlobalShortcut", "UnregisterGlobalShortcut",
		"CheckUpdate", "CheckUpdateWithProxy", "DownloadUpdate", "InstallUpdateNow",
	} {
		if _, ok := typeOfFacade.MethodByName(forbidden); ok {
			t.Fatalf("WebFacade exposes native operation %s", forbidden)
		}
	}
}

func TestWebConnectionsRejectServerOnlyJumpCredentials(t *testing.T) {
	for name, jump := range map[string]models.ServerNode{
		"key path":      {KeyPath: "/home/server/.ssh/private-key"},
		"agent":         {AuthType: "agent"},
		"identity file": {SSHOptions: models.SSHOptions{IdentityFiles: []string{"/etc/private-key"}}},
	} {
		t.Run(name, func(t *testing.T) {
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			host := &App{vault: unlockedTestVault(t), store: store.NewSQLiteStore(db)}
			jump.ID, jump.Name, jump.Host = "jump", "jump", "192.0.2.1"
			if err := host.store.Save(jump); err != nil {
				t.Fatal(err)
			}
			facade := NewWebFacade(host, false)
			node := models.ServerNode{SSHOptions: models.SSHOptions{JumpServerIDs: []string{"jump"}}, Host: "192.0.2.2", AuthType: "password"}
			if _, err := facade.Connect("session", node, 80, 24); err == nil {
				t.Fatal("browser connection accepted server-only jump credentials")
			}
			if result := facade.TestServer(node); result.Error == "" {
				t.Fatal("browser connectivity test accepted server-only jump credentials")
			}
			if len(host.web.sessions) != 0 {
				t.Fatal("rejected connection retained a session")
			}
		})
	}
}

func TestWebNodeRejectsServerPathInputs(t *testing.T) {
	for field, node := range map[string]struct {
		keyPath           string
		identityFiles     []string
		identityAgent     string
		knownHostsSources []string
		importSource      string
		backgroundImage   string
	}{
		"key path":        {keyPath: "/home/user/.ssh/id_ed25519"},
		"identity file":   {identityFiles: []string{"/home/user/.ssh/id_ed25519"}},
		"identity agent":  {identityAgent: "SSH_AUTH_SOCK"},
		"known hosts":     {knownHostsSources: []string{"/etc/ssh/ssh_known_hosts"}},
		"import source":   {importSource: "/home/user/.ssh/config"},
		"file background": {backgroundImage: "file:///etc/issue"},
	} {
		value := models.ServerNode{SSHOptions: models.SSHOptions{IdentityFiles: node.identityFiles, IdentityAgent: node.identityAgent, KnownHostsSources: node.knownHostsSources, ImportSource: node.importSource}, KeyPath: node.keyPath, BgImage: node.backgroundImage}
		if err := validateWebNode(value); err == nil {
			t.Errorf("accepted server path in %s", field)
		}
	}
	if err := validateWebNode(models.ServerNode{KeyContent: "-----BEGIN PRIVATE KEY-----"}); err != nil {
		t.Fatalf("rejected uploaded key content: %v", err)
	}
	for _, auth := range []string{"agent", "auto"} {
		if err := validateWebNode(models.ServerNode{AuthType: auth}); err == nil {
			t.Errorf("accepted server SSH Agent authentication %q", auth)
		}
	}
}

func TestWebSSHConfigRejectsPathExpansionDirectives(t *testing.T) {
	for _, directive := range []string{
		"Include ~/.ssh/config.d/*", "Match host *", "IdentityFile ~/.ssh/id_ed25519", "ProxyCommand ssh jump",
		`"Include" /does-not-exist`, `'IdentityFile' /etc/private-key`, `Identit\yAgent SSH_AUTH_SOCK`,
		`"UserKnownHostsFile"=/etc/ssh/ssh_known_hosts`,
		`=Include /does-not-exist`, `==Include=/does-not-exist`, `= IdentityFile /etc/private-key`,
	} {
		if _, err := webSSHPreviews("Host example\n  HostName 192.0.2.1\n" + directive + "\n"); err == nil {
			t.Errorf("accepted unsafe SSH directive %q", directive)
		}
	}
	previews, err := webSSHPreviews("#don't parse this 'Include' comment\nHost example\n  HostName 192.0.2.1\n  User root\n")
	if err != nil || len(previews) != 1 {
		t.Fatalf("safe SSH config failed: %d %v", len(previews), err)
	}
	if strings.Contains(previews[0].Node.ImportSource, "/") {
		t.Fatalf("SSH preview retained local source: %+v", previews[0])
	}
	if err := validateWebNode(previews[0].Node); err != nil {
		t.Fatalf("SSH preview needs server-only credentials: %v", err)
	}
}

func TestWebTunnelListenHostStaysOnLoopback(t *testing.T) {
	for _, host := range []string{"", "127.0.0.1", "::1"} {
		if err := validateWebTunnelListenHost("local", host); err != nil {
			t.Errorf("accepted loopback host %q: %v", host, err)
		}
	}
	for _, host := range []string{"0.0.0.0", "192.168.1.199", "::"} {
		if err := validateWebTunnelListenHost("local", host); err == nil {
			t.Errorf("accepted public listen host %q", host)
		}
	}
	// listenHost has no effect for remote and dynamic modes; their existing
	// semantics remain unchanged.
	for _, mode := range []string{"remote", "dynamic", "reverse-dynamic"} {
		if err := validateWebTunnelListenHost(mode, "0.0.0.0"); err != nil {
			t.Errorf("rejected ignored host for %s mode: %v", mode, err)
		}
	}
}
