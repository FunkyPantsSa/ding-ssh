package apphost

import (
	"context"
	"ding-ssh/internal/i18n"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"ding-ssh/internal/debugsrv"
	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"
)

var nativeApprovalMu sync.Mutex

// The confirmation is a native dialog, outside the scriptable application DOM.
// A missing app context fails closed, which also makes headless testing safe.
func (c *debugController) approveDebugOperation(ctx context.Context, req debugsrv.ApprovalRequest) (debugsrv.ApprovalDecision, error) {
	if c.app == nil || (c.app.ctx == nil && c.app.debugDialog == nil) {
		return debugsrv.ApprovalDecision{}, errors.New(i18n.T("应用尚未就绪，无法显示可信审批窗口"))
	}
	nativeApprovalMu.Lock()
	defer nativeApprovalMu.Unlock()
	if ctx.Err() != nil {
		return debugsrv.ApprovalDecision{}, ctx.Err()
	}
	message := fmt.Sprintf(i18n.T("客户端：%s\n操作：%s\n\n%s\n\n仅批准这次操作，或在 10 分钟内批准相同参数的同一操作。"), req.ClientID, req.Tool, req.Summary)
	if req.HasPermissionDraft {
		message += "\n\n" + i18n.T("批准后会生成可编辑的客户端授权草稿，可在设置的「客户端授权」中查看。")
	}
	if len(message) > 12000 {
		return debugsrv.ApprovalDecision{}, errors.New(i18n.T("操作摘要过长，请缩小变更范围"))
	}
	reject, once, tenMinutes := i18n.T("拒绝"), i18n.T("允许一次"), i18n.T("同一操作允许 10 分钟")
	choice, err := c.app.showDebugDialog(approvalDialogOptions{Title: i18n.T("MCP 操作授权"), Message: message, Buttons: []string{reject, once, tenMinutes}, DefaultButton: reject, CancelButton: reject})
	if err != nil {
		return debugsrv.ApprovalDecision{}, err
	}
	if ctx.Err() != nil {
		return debugsrv.ApprovalDecision{}, ctx.Err()
	}
	return debugsrv.ApprovalDecision{Approved: choice == once || choice == tenMinutes, AllowFor: func() time.Duration {
		if choice == tenMinutes {
			return 10 * time.Minute
		}
		return 0
	}()}, nil
}

// Client grants can only be created through the native host UI. This binding is
// deliberately absent from the MCP tool catalog and always asks the user.
func (a *App) CreateDebugClient(policyJSON string) (map[string]any, error) {
	if a.debug == nil || a.debug.srv == nil {
		return nil, errors.New(i18n.T("调试服务未启动"))
	}
	var p debugsrv.ClientPolicy
	if err := json.Unmarshal([]byte(policyJSON), &p); err != nil {
		return nil, errors.New(i18n.T("客户端策略不是合法 JSON"))
	}
	if err := p.NormalizeFilePaths(); err != nil {
		return nil, err
	}
	if a.ctx == nil && a.debugDialog == nil {
		return nil, errors.New(i18n.T("无法显示可信授权窗口"))
	}
	data, _ := json.MarshalIndent(p, "", "  ")
	nativeApprovalMu.Lock()
	reject, create := i18n.T("拒绝"), i18n.T("创建授权")
	choice, err := a.showDebugDialog(approvalDialogOptions{Title: i18n.T("创建 MCP 客户端授权"), Message: i18n.T("请核对客户端、目标范围、权限和到期时间：\n") + string(data), Buttons: []string{reject, create}, DefaultButton: reject, CancelButton: reject})
	nativeApprovalMu.Unlock()
	if err != nil {
		return nil, err
	}
	if choice != create {
		return nil, errors.New(i18n.T("用户拒绝授权"))
	}
	return a.debug.srv.IssueClient(p)
}
func (a *App) ListDebugClients() []debugsrv.ClientPolicy {
	if a.debug == nil || a.debug.srv == nil {
		return []debugsrv.ClientPolicy{}
	}
	return a.debug.srv.ListClients()
}

func (c *debugController) ClientPermissionRequested(fromOperation bool) {
	c.app.emit("mcp:permission-requested", fromOperation)
}

func (c *debugController) permissionServer() *debugsrv.Server {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.srv
}

func (a *App) ListDebugPermissionRequests() []debugsrv.ClientPermissionRequest {
	if srv := a.debug.permissionServer(); srv != nil {
		return srv.ListClientPermissionRequests()
	}
	return []debugsrv.ClientPermissionRequest{}
}

func (a *App) ResolveDebugPermissionRequest(id string, approve bool, policyJSON string) error {
	srv := a.debug.permissionServer()
	if srv == nil {
		return errors.New(i18n.T("调试服务未启动"))
	}
	if !approve {
		return srv.ResolveClientPermissionRequest(id, nil)
	}
	var draft debugsrv.ClientPermissionDraft
	if len(policyJSON) > 12000 || json.Unmarshal([]byte(policyJSON), &draft) != nil {
		return errors.New(i18n.T("客户端策略不是合法 JSON"))
	}
	if err := draft.Normalize(); err != nil {
		return err
	}
	for _, req := range srv.ListClientPermissionRequests() {
		if req.ID == id {
			return a.approveDebugPermissionRequest(srv, req, draft)
		}
	}
	return errors.New(i18n.T("申请已处理或已过期"))
}

func (a *App) approveDebugPermissionRequest(srv *debugsrv.Server, req debugsrv.ClientPermissionRequest, draft debugsrv.ClientPermissionDraft) error {
	list := func(items []string) string {
		if len(items) == 0 {
			return i18n.T("无")
		}
		quoted := make([]string, len(items))
		for i, item := range items {
			quoted[i] = strconv.Quote(item)
		}
		return strings.Join(quoted, ", ")
	}
	sessions := i18n.T("仅使用明确选择的 SSH 会话")
	if draft.ServerSessions && len(draft.ServerIDs) > 0 {
		sessions = i18n.T("包含所选服务器的当前和后续 SSH 会话")
	}
	details := strings.Join([]string{
		fmt.Sprintf("%s  %s", i18n.T("客户端名称"), strconv.Quote(draft.Name)),
		fmt.Sprintf("%s  %d", i18n.T("授权时长（分钟）"), draft.DurationMinutes),
		fmt.Sprintf("%s  %s", i18n.T("能力"), strings.Join(draft.Capabilities, ", ")),
		fmt.Sprintf("%s  %s", i18n.T("已保存服务器"), list(draft.ServerIDs)),
		fmt.Sprintf("%s  %s", i18n.T("SSH 会话"), list(draft.SessionIDs)), sessions,
		fmt.Sprintf("%s  %s", i18n.T("客户端可读路径"), list(draft.ReadPaths)),
		fmt.Sprintf("%s  %s", i18n.T("客户端可写路径"), list(draft.WritePaths)),
	}, "\n")
	message := fmt.Sprintf(i18n.T("申请方：%s\n批准后，申请方会收到按以下规则签发的客户端 token。\n\n%s"), req.RequesterID, details)
	nativeApprovalMu.Lock()
	defer nativeApprovalMu.Unlock()
	cancel, approve := i18n.T("取消"), i18n.T("批准授权规则")
	choice, err := a.showDebugDialog(approvalDialogOptions{
		Title: i18n.T("批准客户端权限申请"), Message: message,
		Buttons: []string{cancel, approve}, DefaultButton: cancel, CancelButton: cancel,
	})
	if err != nil {
		return err
	}
	if choice != approve {
		return errors.New(i18n.T("已取消审批，申请仍待处理"))
	}
	if a.debug.permissionServer() != srv {
		return errors.New(i18n.T("调试服务未启动"))
	}
	return srv.ResolveClientPermissionRequest(req.ID, &draft)
}

func (a *App) RevokeDebugClient(id string) {
	if a.debug != nil && a.debug.srv != nil {
		a.debug.srv.RevokeClient(id)
		if a.audits != nil {
			a.audits.Append(debugsrv.AuditRecord{Source: "ui", Tool: "authorization.revoke", ClientID: id, OK: true})
		}
	}
}

func (a *App) configureDebugAudit(d models.DebugSettings) {
	if a.audits == nil {
		return
	}
	path := ""
	if d.AuditPersistent && a.dataDir != "" {
		path = filepath.Join(a.dataDir, "mcp-audit.jsonl")
	}
	if err := a.audits.ConfigurePersistence(path); err != nil {
		logx.Errorf("[debugsrv/audit] 无法配置持久审计: err=%v", err)
	}
}

func debugCapabilityValue(d models.DebugSettings, cap debugsrv.Capability) (bool, bool) {
	switch cap {
	case debugsrv.CapRemoteExec:
		return d.CapRemoteExec, true
	case debugsrv.CapRemoteDiagnostics:
		return d.CapRemoteDiagnostics, true
	case debugsrv.CapServiceRestart:
		return d.CapServiceRestart, true
	case debugsrv.CapTerminalRead:
		return d.CapTerminalRead, true
	case debugsrv.CapRemoteFSRead:
		return d.CapRemoteFSRead, true
	case debugsrv.CapUIInspect:
		return d.CapUIInspect, true
	case debugsrv.CapConnect:
		return d.CapConnect, true
	case debugsrv.CapDisconnect:
		return d.CapDisconnect, true
	case debugsrv.CapTransferCancel:
		return d.CapTransferCancel, true
	case debugsrv.CapLocalExec:
		return d.CapLocalExec, true
	case debugsrv.CapCredentialUse:
		return d.CapCredentialUse, true
	case debugsrv.CapTrustedAutomation:
		return d.TrustedAutomation, true
	}
	return false, false
}
func setDebugCapability(d *models.DebugSettings, cap debugsrv.Capability, value bool) bool {
	switch cap {
	case debugsrv.CapRemoteExec:
		d.CapRemoteExec = value
	case debugsrv.CapRemoteDiagnostics:
		d.CapRemoteDiagnostics = value
	case debugsrv.CapServiceRestart:
		d.CapServiceRestart = value
	case debugsrv.CapTerminalRead:
		d.CapTerminalRead = value
	case debugsrv.CapRemoteFSRead:
		d.CapRemoteFSRead = value
	case debugsrv.CapUIInspect:
		d.CapUIInspect = value
	case debugsrv.CapConnect:
		d.CapConnect = value
	case debugsrv.CapDisconnect:
		d.CapDisconnect = value
	case debugsrv.CapTransferCancel:
		d.CapTransferCancel = value
	case debugsrv.CapLocalExec:
		d.CapLocalExec = value
	case debugsrv.CapCredentialUse:
		d.CapCredentialUse = value
	case debugsrv.CapTrustedAutomation:
		d.TrustedAutomation = value
	default:
		return false
	}
	return true
}

// Debug changes are protected even if an application service is invoked through
// a scriptable WebView binding. Arbitrary JS remains an explicit trust boundary.
func (a *App) approveDebugSettingsChange(before, after models.DebugSettings) error {
	x, _ := json.Marshal(before)
	y, _ := json.Marshal(after)
	if string(x) == string(y) {
		return nil
	}
	// Disabling the service/capabilities is always allowed. Any broader change
	// requires a native decision, independent of DOM click synthesis.
	var old, new map[string]any
	_ = json.Unmarshal(x, &old)
	_ = json.Unmarshal(y, &new)
	expansion := false
	for key, value := range new {
		if reflect.DeepEqual(value, old[key]) {
			continue
		}
		if b, ok := value.(bool); ok {
			if b {
				expansion = true
			}
		} else if key == "sftpWriteAllowlist" {
			for _, root := range after.SFTPWriteAllowlist {
				norm, err := debugsrv.NormalizeRemotePath(root)
				if err != nil || !debugsrv.SFTPPathAllowed(before.SFTPWriteAllowlist, norm) {
					expansion = true
				}
			}
		} else if key == "port" {
			expansion = true
		}
	}
	if !expansion {
		return nil
	}
	if a.ctx == nil && a.debugDialog == nil {
		return errors.New(i18n.T("权限或监听变更需要独立的用户批准"))
	}
	nativeApprovalMu.Lock()
	defer nativeApprovalMu.Unlock()
	reject, approve := i18n.T("拒绝"), i18n.T("批准")
	choice, err := a.showDebugDialog(approvalDialogOptions{Title: i18n.T("更改 MCP 授权"), Message: i18n.T("本次修改涉及调试权限、访问范围或监听端口。是否批准？\n\n") + string(y), Buttons: []string{reject, approve}, DefaultButton: reject, CancelButton: reject})
	if err != nil {
		return err
	}
	if choice != approve {
		return errors.New(i18n.T("用户拒绝权限变更"))
	}
	return nil
}

func (a *App) showDebugDialog(opts approvalDialogOptions) (string, error) {
	if a.debugDialog != nil {
		return a.debugDialog(opts)
	}
	return a.promptApproval(opts)
}

func (a *App) ApplyDebugPreset(mode string) error {
	st, err := a.settings.Get()
	if err != nil {
		return err
	}
	old := st.Debug
	d := models.DefaultDebugSettings()
	d.Enabled = old.Enabled
	d.Port = old.Port
	d.BindLAN = old.BindLAN
	d.SFTPWriteAllowlist = old.SFTPWriteAllowlist
	switch mode {
	case "observe":
		d.CapTerminalRead = true
		d.CapRemoteFSRead = true
		d.CapUIInspect = true
		d.CapRemoteDiagnostics = true
	case "operate":
		d.CapTerminalRead = true
		d.CapRemoteFSRead = true
		d.CapConnect = true
		d.CapDisconnect = true
		d.CapCredentialUse = true
		d.CapTerminalInput = true
		d.CapRemoteDiagnostics = true
		d.CapRemoteExec = true
		d.CapServiceRestart = true
		d.CapTransferCancel = true
		d.CapConfigWrite = true
		d.CapRemoteFSWrite = true
	case "developer":
		d = old
		d.TrustedAutomation = true
		d.AllowEval = true
		d.CapUIWrite = true
		d.CapUIInspect = true
		d.CapTerminalRead = true
	default:
		return errors.New(i18n.T("预设必须为 observe / operate / developer"))
	}
	st.Debug = d
	return a.SaveSettings(st)
}
