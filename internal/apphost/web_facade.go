package apphost

import (
	"context"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/localterm"
	"ding-ssh/internal/models"
	"ding-ssh/internal/sshx"
	"errors"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
	"net/netip"
	"strings"
	"time"
)

// WebFacade deliberately exposes only the browser workspace operations. Native
// file access, debug automation and process/update controls are not registered.
type WebFacade struct{ app *App }

func NewWebFacade(app *App, allowServerTerminal bool) *WebFacade {
	app.web = &webRuntime{sessions: make(map[string]*webSession), allowLocal: allowServerTerminal, retention: 10 * time.Minute}
	return &WebFacade{app: app}
}

func (f *WebFacade) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	f.app.startup(ctx)
	return nil
}
func (f *WebFacade) ServiceShutdown() error { f.app.shutdown(); return nil }

func validateWebNode(node models.ServerNode) error {
	if node.KeyPath != "" || len(node.IdentityFiles) > 0 || node.IdentityAgent != "" || len(node.KnownHostsSources) > 0 || node.ImportSource != "" {
		return errors.New("browser connections use uploaded private-key contents; server file paths and agents are unavailable")
	}
	if node.AuthType == "agent" || node.AuthType == "auto" {
		return errors.New("browser connections require password or uploaded private-key authentication; server SSH agents are unavailable")
	}
	if strings.HasPrefix(node.BgImage, "file:") {
		return errors.New("server file images are unavailable")
	}
	return nil
}

func (f *WebFacade) validateConnectionNode(node models.ServerNode) error {
	if err := validateWebNode(node); err != nil {
		return err
	}
	resolved, err := f.app.resolveSSHNode(node)
	if err != nil {
		return err
	}
	for _, hop := range resolved.ResolvedJumps {
		if err := validateWebNode(hop); err != nil {
			return err
		}
	}
	return nil
}

// validateWebTunnelListenHost keeps browser-created local forwards private to
// the server host.  A desktop client may still bind a LAN address through the
// native facade; a browser session must opt into that capability through a
// separately reviewed server policy instead of exposing it by default.
func validateWebTunnelListenHost(mode, listenHost string) error {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = string(sshx.TunnelLocal)
	}
	if strings.TrimSpace(listenHost) == "" || mode != string(sshx.TunnelLocal) {
		return nil
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(listenHost))
	if err != nil || !ip.IsLoopback() {
		return errors.New("browser tunnels may listen only on the server loopback address")
	}
	return nil
}

func (f *WebFacade) SaveServer(node models.ServerNode) (models.ServerNode, error) {
	if err := f.validateConnectionNode(node); err != nil {
		return models.ServerNode{}, err
	}
	return f.app.SaveServer(node)
}
func (f *WebFacade) SaveCredential(credential models.Credential) (models.Credential, error) {
	if credential.KeyPath != "" {
		return models.Credential{}, errors.New("upload private-key contents instead of a server path")
	}
	if err := validateWebNode(models.ServerNode{AuthType: credential.AuthType}); err != nil {
		return models.Credential{}, err
	}
	return f.app.SaveCredential(credential)
}
func (f *WebFacade) GetSettings() models.Settings {
	settings := f.app.GetSettings()
	settings.AutoStart = false
	settings.TrayIconEnabled = false
	settings.IndependentSFTP = false
	settings.Debug = models.DefaultDebugSettings()
	settings.Debug.Enabled = false
	return settings
}
func (f *WebFacade) GetLogInfo() map[string]any {
	info := f.app.GetLogInfo()
	info["dir"] = "server"
	return info
}
func (f *WebFacade) ReadLogTail(lines int) map[string]any       { return f.app.ReadLogTail(lines) }
func (f *WebFacade) SetLogOptions(options map[string]any) error { return f.app.SetLogOptions(options) }
func (f *WebFacade) ClearLogs() map[string]any                  { return f.app.ClearLogs() }
func (f *WebFacade) SaveSettings(settings models.Settings) error {
	if err := f.app.ensureUnlocked(); err != nil {
		return err
	}
	previous, err := f.app.settings.Get()
	if err != nil {
		return err
	}
	settings.AutoStart = previous.AutoStart
	settings.TrayIconEnabled = previous.TrayIconEnabled
	settings.IndependentSFTP = previous.IndependentSFTP
	settings.Debug = previous.Debug
	if err = f.app.settings.Save(settings); err != nil {
		return err
	}
	f.app.applyLogSettings(settings)
	f.app.manager.SetKeepAliveEnabled(settings.KeepAliveEnabled)
	if !settings.SysInfoCollectEnabled {
		f.app.manager.StopAllSysInfoCollectors()
	}
	return nil
}
func (f *WebFacade) SetUILanguage(language string)           { i18n.SetLanguage(language) }
func (f *WebFacade) Notify(title, body string) error         { return nil }
func (f *WebFacade) SetWindowContentProtection(enabled bool) {}

func (f *WebFacade) Connect(id string, node models.ServerNode, cols, rows int) (models.ConnectResult, error) {
	return f.ConnectAuthenticated(id, node, cols, rows, nil)
}
func (f *WebFacade) ConnectAuthenticated(id string, node models.ServerNode, cols, rows int, phrases map[string]string) (models.ConnectResult, error) {
	if err := f.app.ensureUnlocked(); err != nil {
		return models.ConnectResult{}, err
	}
	if err := f.validateConnectionNode(node); err != nil {
		return models.ConnectResult{}, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	if err := f.remember(id, node, "ssh"); err != nil {
		return models.ConnectResult{}, err
	}
	result, err := f.app.ConnectAuthenticated(id, node, cols, rows, phrases)
	if err != nil {
		f.forget(id)
	} else {
		f.markConnected(id)
	}
	return result, err
}
func (f *WebFacade) ConnectLocal(id string, cols, rows int) (models.ConnectResult, error) {
	if !f.app.web.allowLocal {
		return models.ConnectResult{}, errors.New("server terminal is disabled; start with --allow-server-terminal to enable")
	}
	if err := f.app.ensureUnlocked(); err != nil {
		return models.ConnectResult{}, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	node := models.ServerNode{ID: id, Name: "服务端终端", Host: "localhost"}
	if err := f.remember(id, node, "local"); err != nil {
		return models.ConnectResult{}, err
	}
	result, err := f.app.ConnectLocal(id, cols, rows)
	if err != nil {
		f.forget(id)
	} else {
		f.markConnected(id)
	}
	return result, err
}
func (f *WebFacade) Disconnect(id string) error {
	f.forget(id)
	err := f.app.Disconnect(id)
	if errors.Is(err, sshx.ErrSessionNotFound) {
		return nil
	}
	return err
}
func (f *WebFacade) Reconnect(id string, cols, rows int) (models.ConnectResult, error) {
	f.app.web.mu.Lock()
	entry := f.app.web.sessions[id]
	f.app.web.mu.Unlock()
	if entry == nil {
		return models.ConnectResult{}, errors.New("session no longer exists")
	}
	result, err := f.app.Reconnect(id, cols, rows)
	if err == nil {
		f.markConnected(id)
	}
	return result, err
}
func (f *WebFacade) TestServer(node models.ServerNode) models.ServerTestResult {
	// TestServer falls back to a real SSH login when the node has jump servers.
	// Validate the resolved chain first so a browser request cannot make the
	// server use host-only jump credentials, paths, or its SSH agent.
	if err := f.validateConnectionNode(node); err != nil {
		return models.ServerTestResult{NodeID: node.ID, Error: err.Error()}
	}
	return f.app.TestServer(node)
}
func (f *WebFacade) TestServers(nodes []models.ServerNode) []models.ServerTestResult {
	result := make([]models.ServerTestResult, 0, len(nodes))
	for _, node := range nodes {
		result = append(result, f.TestServer(node))
	}
	return result
}
func (f *WebFacade) TestServerLogin(node models.ServerNode) models.ServerTestResult {
	return f.TestServerLoginAuthenticated(node, nil)
}
func (f *WebFacade) TestServerLoginAuthenticated(node models.ServerNode, phrases map[string]string) models.ServerTestResult {
	if err := f.validateConnectionNode(node); err != nil {
		return models.ServerTestResult{NodeID: node.ID, Error: err.Error()}
	}
	return f.app.TestServerLoginAuthenticated(node, phrases)
}
func (f *WebFacade) StartTunnelWithListenHost(node models.ServerNode, name, mode string, localPort int, remoteHost string, remotePort int, listenHost string, phrases map[string]string) (models.TunnelInfo, error) {
	if err := f.validateConnectionNode(node); err != nil {
		return models.TunnelInfo{}, err
	}
	if err := validateWebTunnelListenHost(mode, listenHost); err != nil {
		return models.TunnelInfo{}, err
	}
	return f.app.StartTunnelWithListenHost(node, name, mode, localPort, remoteHost, remotePort, listenHost, phrases)
}
func (f *WebFacade) UpdateTunnelWithListenHost(id string, node models.ServerNode, name, mode string, localPort int, remoteHost string, remotePort int, listenHost string, phrases map[string]string) (models.TunnelInfo, error) {
	if err := f.validateConnectionNode(node); err != nil {
		return models.TunnelInfo{}, err
	}
	if err := validateWebTunnelListenHost(mode, listenHost); err != nil {
		return models.TunnelInfo{}, err
	}
	return f.app.UpdateTunnelWithListenHost(id, node, name, mode, localPort, remoteHost, remotePort, listenHost, phrases)
}

func (f *WebFacade) RevealSecret(source, id, field, password string) (string, error) {
	return f.app.RevealSecret(source, id, field, password)
}

func (f *WebFacade) GetServers() []models.ServerNode { return f.app.GetServers() }

func (f *WebFacade) DeleteServer(id string) error { return f.app.DeleteServer(id) }

func (f *WebFacade) GetCredentials() []models.Credential { return f.app.GetCredentials() }

func (f *WebFacade) DeleteCredential(id string) error { return f.app.DeleteCredential(id) }

func (f *WebFacade) GetGroups() []string { return f.app.GetGroups() }

func (f *WebFacade) AddGroup(path string) error { return f.app.AddGroup(path) }

func (f *WebFacade) AddGroups(paths []string) error { return f.app.AddGroups(paths) }

func (f *WebFacade) RenameGroup(path, newLeaf string) error { return f.app.RenameGroup(path, newLeaf) }

func (f *WebFacade) RemoveGroup(path string, keepChildren bool) error {
	return f.app.RemoveGroup(path, keepChildren)
}

func (f *WebFacade) GetSecurityStatus() models.SecurityStatus { return f.app.GetSecurityStatus() }

func (f *WebFacade) UnlockWithMasterPassword(password string) error {
	return f.app.UnlockWithMasterPassword(password)
}

func (f *WebFacade) EnableMasterPassword(password string) error {
	return f.app.EnableMasterPassword(password)
}

func (f *WebFacade) EnableWithRecovery(password string) (string, error) {
	return f.app.EnableWithRecovery(password)
}

func (f *WebFacade) RegenerateRecoveryCode(password string) (string, error) {
	return f.app.RegenerateRecoveryCode(password)
}

func (f *WebFacade) ResetWithRecoveryCode(code, password string) (string, error) {
	return f.app.ResetWithRecoveryCode(code, password)
}

func (f *WebFacade) SkipMasterSetup() error {
	return f.app.SkipMasterSetup()
}

func (f *WebFacade) SetQuickUnlock(password string, enabled bool) error {
	return f.app.SetQuickUnlock(password, enabled)
}

func (f *WebFacade) QuickUnlock() error {
	return f.app.QuickUnlock()
}

func (f *WebFacade) DisableMasterPassword(password string) error {
	return f.app.DisableMasterPassword(password)
}

func (f *WebFacade) ChangeMasterPassword(oldPassword, newPassword string) error {
	return f.app.ChangeMasterPassword(oldPassword, newPassword)
}

func (f *WebFacade) GetRuntimeStatus() map[string]int64 { return f.app.GetRuntimeStatus() }

// Performance sampling in web mode reports only server-host resources. The
// remote browser's processes remain outside the server's visibility.
func (f *WebFacade) GetPerformanceSnapshot() map[string]any {
	return f.app.GetPerformanceSnapshot()
}
func (f *WebFacade) SetPerformanceMonitoring(enabled bool, intervalMs int, background bool) error {
	return f.app.SetPerformanceMonitoring(enabled, intervalMs, background)
}
func (f *WebFacade) ExportPerformanceDiagnostics() (map[string]any, error) {
	return f.app.ExportPerformanceDiagnostics()
}

func (f *WebFacade) GetPlatform() string { return f.app.GetPlatform() }

func (f *WebFacade) GetLocalShellOptions() []localterm.ShellOption {
	return f.app.GetLocalShellOptions()
}

func (f *WebFacade) GetHostTrust() ([]sshx.HostTrustRecord, error) { return f.app.GetHostTrust() }

func (f *WebFacade) DeleteHostTrust(line int, fingerprint string) error {
	return f.app.DeleteHostTrust(line, fingerprint)
}

func (f *WebFacade) ResolveHostTrust(id string, approve, replace bool) error {
	return f.app.ResolveHostTrust(id, approve, replace)
}

func (f *WebFacade) StartSysInfoCollector(sessionID string) error {
	return f.app.StartSysInfoCollector(sessionID)
}

func (f *WebFacade) StopSysInfoCollector(sessionID string) error {
	return f.app.StopSysInfoCollector(sessionID)
}

func (f *WebFacade) SetSysInfoIdle(sessionID string, idle bool) {
	f.app.SetSysInfoIdle(sessionID, idle)
}

func (f *WebFacade) SetSysInfoRealtime(sessionID string, enabled bool) error {
	return f.app.SetSysInfoRealtime(sessionID, enabled)
}

func (f *WebFacade) Write(sessionID, data string) error { return f.app.Write(sessionID, data) }

func (f *WebFacade) WriteInteractive(sessionID, data, command string) error {
	return f.app.WriteInteractive(sessionID, data, command)
}

func (f *WebFacade) Resize(sessionID string, cols, rows int) error {
	return f.app.Resize(sessionID, cols, rows)
}

func (f *WebFacade) SubmitSudoPassword(sessionID, requestID, password string, useSaved bool) error {
	return f.app.SubmitSudoPassword(sessionID, requestID, password, useSaved)
}

func (f *WebFacade) CancelSudoPrompt(sessionID, requestID string) error {
	return f.app.CancelSudoPrompt(sessionID, requestID)
}

func (f *WebFacade) SyncSftpToTerminal(sessionID, path string) error {
	return f.app.SyncSftpToTerminal(context.Background(), sessionID, path)
}

func (f *WebFacade) SetSftpPathFromTerminal(sessionID, path string) error {
	return f.app.SetSftpPathFromTerminal(sessionID, path)
}

func (f *WebFacade) AddCommandHistory(serverID, command string) {
	f.app.AddCommandHistory(serverID, command)
}

func (f *WebFacade) QueryCommandHistory(serverID, prefix string, limit int) []models.CommandSuggestion {
	return f.app.QueryCommandHistory(serverID, prefix, limit)
}

func (f *WebFacade) ClearCommandHistory(serverID string) error {
	return f.app.ClearCommandHistory(serverID)
}

func (f *WebFacade) ListTunnels() []models.TunnelInfo { return f.app.ListTunnels() }

func (f *WebFacade) StopTunnel(id string) error { return f.app.StopTunnel(id) }

func (f *WebFacade) RestartTunnel(id string) error { return f.app.RestartTunnel(id) }

func (f *WebFacade) RemoveTunnel(id string) error { return f.app.RemoveTunnel(id) }

func (f *WebFacade) ListLocalIPv4() ([]string, error) { return f.app.ListLocalIPv4() }

func (f *WebFacade) TerminalDirectory(sessionID string) (string, error) {
	return f.app.TerminalDirectory(sessionID)
}

func (f *WebFacade) SftpUploadTarget(sessionID, target string) (*models.SFTPEntry, error) {
	return f.app.SftpUploadTarget(context.Background(), sessionID, target)
}

func (f *WebFacade) SftpList(sessionID, path string, force bool) ([]models.SFTPEntry, error) {
	return f.app.SftpList(context.Background(), sessionID, path, force)
}

func (f *WebFacade) SftpMkdir(sessionID, path string) error {
	return f.app.SftpMkdir(context.Background(), sessionID, path)
}

func (f *WebFacade) SftpRename(sessionID, oldPath, newPath string) error {
	return f.app.SftpRename(context.Background(), sessionID, oldPath, newPath)
}

func (f *WebFacade) SftpRemove(sessionID string, expected models.SFTPEntry) error {
	return f.app.SftpRemove(context.Background(), sessionID, expected)
}

func (f *WebFacade) SftpCancelTransfer(sessionID, direction, name string) error {
	return f.app.SftpCancelTransfer(sessionID, direction, name)
}
