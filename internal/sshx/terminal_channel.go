package sshx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"
	"golang.org/x/crypto/ssh"
)

type terminalIO struct {
	shell  *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader
	stderr io.Reader
}

func (p *terminalTransportPool) open(ctx context.Context, id string, node models.ServerNode, cols, rows int,
	report progressFn, keepAlive bool,
) (*terminalTransport, terminalIO, error) {
	for attempt := 0; ; attempt++ {
		t, err := p.acquire(ctx, node, report, keepAlive)
		if err != nil {
			return nil, terminalIO{}, err
		}
		pipes, err := t.openTerminal(ctx, id, cols, rows, report)
		if err == nil {
			return t, pipes, nil
		}
		// If the connection died just as we took a lease, retry once on a
		// fresh transport. A rejected PTY/channel never triggers another login.
		retry := false
		select {
		case <-t.done:
			retry = attempt == 0 && ctx.Err() == nil
		default:
		}
		t.release()
		if !retry {
			return nil, terminalIO{}, err
		}
	}
}

func (t *terminalTransport) openTerminal(ctx context.Context, id string, cols, rows int, report progressFn) (terminalIO, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	select {
	case t.setup <- struct{}{}:
	case <-ctx.Done():
		return terminalIO{}, ctx.Err()
	}

	type opened struct {
		terminalIO
		err error
	}
	ready := make(chan opened)
	go func() {
		defer func() { <-t.setup }()
		pipes, err := t.openTerminalChannel(ctx, id, cols, rows, report)
		select {
		case ready <- opened{pipes, err}:
		case <-ctx.Done():
			if pipes.shell != nil {
				_ = pipes.shell.Close()
			}
		}
	}()
	select {
	case result := <-ready:
		if err := ctx.Err(); err != nil && result.shell != nil {
			_ = result.shell.Close()
			return terminalIO{}, err
		}
		return result.terminalIO, result.err
	case <-ctx.Done():
		return terminalIO{}, ctx.Err()
	}
}

func (t *terminalTransport) openTerminalChannel(ctx context.Context, id string, cols, rows int, report progressFn) (result terminalIO, err error) {
	// 分配 PTY，使用 256 色终端。
	report(models.ConnectStepPTY, "running", i18n.T("正在创建 SSH 会话通道…"), "")
	shell, err := t.client.NewSession()
	if err != nil {
		var rejection *ssh.OpenChannelError
		if ctx.Err() == nil && !errors.As(err, &rejection) {
			t.stop("")
		}
		logx.Debugf("[sshx] 创建 SSH 会话通道失败: session=%s err=%v", id, err)
		report(models.ConnectStepPTY, "error", fmt.Sprintf(i18n.T("创建 SSH 会话失败：%v"), err), i18n.T("创建 SSH 会话失败"))
		return terminalIO{}, fmt.Errorf(i18n.T("创建 SSH 会话失败: %w"), err)
	}

	// A cancelled tab only closes its own channel. A pending NewSession has
	// no channel to close yet, so its slot stays occupied until it returns.
	stop := context.AfterFunc(ctx, func() { _ = shell.Close() })
	defer stop()
	defer func() {
		if result.shell == nil {
			_ = shell.Close()
		}
	}()
	if err := ctx.Err(); err != nil {
		return terminalIO{}, err
	}

	report(models.ConnectStepPTY, "running", fmt.Sprintf(i18n.T("请求 PTY（xterm-256color %d×%d）…"), cols, rows), "")
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	ptyStart := time.Now()
	if err := shell.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		logx.Debugf("[sshx] 请求 PTY 失败: session=%s term=xterm-256color size=%dx%d err=%v", id, rows, cols, err)
		report(models.ConnectStepPTY, "error", fmt.Sprintf(i18n.T("请求 PTY 失败：%v"), err), i18n.T("请求 PTY 失败"))
		return terminalIO{}, fmt.Errorf(i18n.T("请求 PTY 失败: %w"), err)
	}
	logx.Debugf("[sshx] PTY 分配成功: session=%s term=xterm-256color size=%dx%d elapsed=%s", id, rows, cols, time.Since(ptyStart))
	report(models.ConnectStepPTY, "done", i18n.T("PTY 分配成功"), "")

	report(models.ConnectStepReady, "running", i18n.T("正在获取 IO 管道…"), "")
	stdin, err := shell.StdinPipe()
	if err != nil {
		report(models.ConnectStepReady, "error", fmt.Sprintf(i18n.T("获取 stdin 失败：%v"), err), i18n.T("获取 stdin 失败"))
		return terminalIO{}, fmt.Errorf(i18n.T("获取 stdin 失败: %w"), err)
	}
	stdout, err := shell.StdoutPipe()
	if err != nil {
		report(models.ConnectStepReady, "error", fmt.Sprintf(i18n.T("获取 stdout 失败：%v"), err), i18n.T("获取 stdout 失败"))
		return terminalIO{}, fmt.Errorf(i18n.T("获取 stdout 失败: %w"), err)
	}
	stderr, err := shell.StderrPipe()
	if err != nil {
		report(models.ConnectStepReady, "error", fmt.Sprintf(i18n.T("获取 stderr 失败：%v"), err), i18n.T("获取 stderr 失败"))
		return terminalIO{}, fmt.Errorf(i18n.T("获取 stderr 失败: %w"), err)
	}

	report(models.ConnectStepReady, "running", i18n.T("正在启动 Shell…"), "")
	shellStart := time.Now()
	if err := shell.Shell(); err != nil {
		logx.Debugf("[sshx] 启动 Shell 失败: session=%s err=%v", id, err)
		report(models.ConnectStepReady, "error", fmt.Sprintf(i18n.T("启动 Shell 失败：%v"), err), i18n.T("启动 Shell 失败"))
		return terminalIO{}, fmt.Errorf(i18n.T("启动 Shell 失败: %w"), err)
	}
	logx.Debugf("[sshx] SSH Shell 已就绪: session=%s elapsed=%s", id, time.Since(shellStart))
	report(models.ConnectStepReady, "done", i18n.T("Shell 已启动，会话就绪"), "")

	if !stop() {
		return terminalIO{}, ctx.Err()
	}
	return terminalIO{shell, stdin, stdout, stderr}, nil
}
