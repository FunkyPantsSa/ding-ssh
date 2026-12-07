package apphost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"ding-ssh/internal/debugsrv"
	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
)

type trustedDebugSession struct {
	server    *debugsrv.Server
	cancel    context.CancelFunc
	timer     *time.Timer
	url       string
	expiresAt time.Time
}

func (a *App) TrustedDebugSession() map[string]any {
	if c := a.debug; c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if active := c.trustedAI; active != nil && time.Now().Before(active.expiresAt) {
			return map[string]any{"url": active.url, "expiresAt": active.expiresAt.UnixMilli()}
		}
	}
	return nil
}

func (a *App) StartTrustedDebugSession(minutes int) (map[string]any, error) {
	if minutes < 1 || minutes > 480 {
		return nil, errors.New(i18n.T("本机 AI 调试时长必须为 1 到 480 分钟"))
	}
	c := a.debug
	if c == nil || c.permissionServer() == nil {
		return nil, errors.New(i18n.T("请先开启调试模式"))
	}
	if a.ctx == nil && a.debugDialog == nil {
		return nil, errors.New(i18n.T("无法显示可信授权窗口"))
	}
	nativeApprovalMu.Lock()
	defer nativeApprovalMu.Unlock()
	cancelLabel, startLabel := i18n.T("取消"), i18n.T("开启本机 AI 调试")
	choice, err := a.showDebugDialog(approvalDialogOptions{
		Title:   i18n.T("本机 AI 完全调试"),
		Message: fmt.Sprintf(i18n.T("持有此次凭据的本机 AI 可执行本机和远端命令、访问保存的敏感信息、修改配置并操作界面。%d 分钟内，MCP 操作无需逐次审批。SFTP 写入仍受全局路径白名单约束。"), minutes),
		Buttons: []string{cancelLabel, startLabel}, DefaultButton: cancelLabel, CancelButton: cancelLabel,
	})
	if err != nil {
		return nil, err
	}
	if choice != startLabel {
		return nil, errors.New(i18n.T("已取消本机 AI 调试"))
	}
	return c.startTrustedDebugSession(time.Duration(minutes) * time.Minute)
}

func (c *debugController) startTrustedDebugSession(duration time.Duration) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.srv == nil {
		return nil, errors.New(i18n.T("调试服务未启动"))
	}
	if c.trustedAI != nil {
		return nil, errors.New(i18n.T("本机 AI 调试已开启"))
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(key[:])
	expiresAt := time.Now().Add(duration)
	lifetime, cancel := context.WithDeadline(context.Background(), expiresAt)
	srv := c.srv.NewTrustedLocalListener(lifetime, token, debugGate{ctrl: c, trusted: true})
	addr, err := srv.Start()
	if err != nil {
		cancel()
		return nil, err
	}
	active := &trustedDebugSession{server: srv, cancel: cancel, url: "http://" + addr + "/mcp", expiresAt: expiresAt}
	c.trustedAI = active
	active.timer = time.AfterFunc(time.Until(expiresAt), func() { c.stopTrustedDebugSession(active) })
	c.auditTrustedDebugSession("authorization.local_ai.start")
	return map[string]any{"url": active.url, "token": token, "expiresAt": expiresAt.UnixMilli()}, nil
}

func (a *App) StopTrustedDebugSession() {
	if c := a.debug; c != nil {
		c.stopTrustedDebugSession(nil)
	}
}

func (c *debugController) stopTrustedDebugSession(expected *trustedDebugSession) {
	c.mu.Lock()
	active := c.takeTrustedDebugSessionLocked(expected)
	c.mu.Unlock()
	c.closeTrustedDebugSession(active)
}

func (c *debugController) takeTrustedDebugSessionLocked(expected *trustedDebugSession) *trustedDebugSession {
	active := c.trustedAI
	if active == nil || (expected != nil && expected != active) {
		return nil
	}
	c.trustedAI = nil
	active.timer.Stop()
	active.cancel()
	return active
}

func (c *debugController) closeTrustedDebugSession(active *trustedDebugSession) {
	if active == nil {
		return
	}
	c.auditTrustedDebugSession("authorization.local_ai.stop")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := active.server.Stop(ctx); err != nil {
		logx.Warnf("[apphost] 停止本机 AI 调试服务: %v", err)
	}
}

func (c *debugController) auditTrustedDebugSession(tool string) {
	if c.audits != nil {
		c.audits.Append(debugsrv.AuditRecord{Source: "ui", Tool: tool, ClientID: "local-owner", OK: true})
	}
}
