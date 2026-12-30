package apphost

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"

	"ding-ssh/internal/i18n"
	"ding-ssh/internal/models"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed tray_icon.png
var trayIconPNG []byte

func setupFileDrop(window *application.WebviewWindow) {
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		ctx := event.Context()
		if target := ctx.DropTargetDetails(); target != nil && target.ElementID != "" {
			window.EmitEvent("sftp:files-dropped", map[string]any{
				"target": target.ElementID,
				"paths":  ctx.DroppedFiles(),
			})
		}
	})
}

func ConfigureDesktop(a *App, desktop *application.App, window *application.WebviewWindow, ns *notifications.NotificationService, ds *dock.DockService) {
	a.desktop = desktop
	a.window = window
	a.notifications = ns
	a.dock = ds
	setupFileDrop(window)
	a.setupNativeAppearance(window)
	setupTerminalStream(a, desktop)
	setupApplicationMenu(a, desktop)
	setupGlobalShortcut(a, desktop, window)
	setupSystemEvents(a, desktop)

	window.OnWindowEvent(events.Common.WindowFocus, func(event *application.WindowEvent) {
		window.Flash(false)
		if runtime.GOOS == "windows" && a.dock != nil {
			// 连接数量不代表未读消息，清除旧版本留下的任务栏角标。
			_ = a.dock.RemoveBadge()
		}
	})

	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if a.quitting.Load() {
			return
		}
		// 开启托盘图标（或 macOS 保留 Dock 入口）时隐藏窗口保持后台常驻；
		// 非 macOS 且关闭托盘图标时走正常关闭确认流程，避免窗口隐藏后无法唤回。
		if runtime.GOOS == "darwin" || a.isTrayIconEnabled() {
			event.Cancel()
			window.Hide()
			return
		}
		if a.needsCloseConfirmation() {
			event.Cancel()
			return
		}
		a.quit()
	})
}

func setupGlobalShortcut(a *App, desktop *application.App, window *application.WebviewWindow) {
	if desktop.GlobalShortcut == nil {
		return
	}
	shortcut := "CmdOrCtrl+OptionOrAlt+S"
	err := desktop.GlobalShortcut.Register(shortcut, func() {
		if window != nil {
			if window.IsVisible() && window.IsFocused() {
				window.Hide()
			} else {
				window.Show()
				window.Focus()
			}
		}
	})
	if err != nil {
		println("[desktop] 注册全局呼出快捷键失败:", shortcut, err.Error())
	}
}

func setupSystemEvents(a *App, desktop *application.App) {
	desktop.Event.OnApplicationEvent(events.Common.SystemDidWake, func(event *application.ApplicationEvent) {
		a.emit("system:did-wake")
	})
	desktop.Event.OnApplicationEvent(events.Common.NetworkChanged, func(event *application.ApplicationEvent) {
		a.emit("system:network-changed")
	})
	desktop.Event.OnApplicationEvent(events.Common.ThemeChanged, func(event *application.ApplicationEvent) {
		isDark := desktop.Env.IsDarkMode()
		a.emit("system:theme-changed", map[string]any{"isDark": isDark})
	})
}

func setupApplicationMenu(a *App, desktop *application.App) {
	menu := desktop.NewMenu()

	if runtime.GOOS == "darwin" {
		menu.AddRole(application.AppMenu)
	}

	// File menu
	fileMenu := menu.AddSubmenu(i18n.T("文件"))
	fileMenu.Add(i18n.T("新建会话")).SetAccelerator("CmdOrCtrl+N").OnClick(func(ctx *application.Context) {
		a.emit("menu:new-connection")
	})
	fileMenu.Add(i18n.T("快速连接")).SetAccelerator("CmdOrCtrl+K").OnClick(func(ctx *application.Context) {
		a.emit("menu:quick-connect")
	})
	fileMenu.AddSeparator()
	fileMenu.Add(i18n.T("导入配置...")).OnClick(func(ctx *application.Context) {
		a.emit("menu:import-config")
	})
	fileMenu.Add(i18n.T("导出配置...")).OnClick(func(ctx *application.Context) {
		a.emit("menu:export-config")
	})
	fileMenu.AddSeparator()
	fileMenu.Add(i18n.T("隐藏窗口")).SetAccelerator("CmdOrCtrl+W").OnClick(func(ctx *application.Context) {
		if a.window != nil {
			a.window.Hide()
		}
	})

	// Edit menu
	menu.AddRole(application.EditMenu)

	addSessionAndViewMenus(a, menu)

	// Window menu
	menu.AddRole(application.WindowMenu)

	// Help menu
	helpMenu := menu.AddSubmenu(i18n.T("帮助"))
	helpMenu.Add(i18n.T("打开日志目录")).OnClick(func(ctx *application.Context) {
		_ = a.OpenLogFolder()
	})
	helpMenu.Add(i18n.T("开发者与诊断")).OnClick(func(ctx *application.Context) {
		a.emit("menu:open-debug")
	})
	helpMenu.AddSeparator()
	helpMenu.Add(i18n.T("检查更新...")).OnClick(func(ctx *application.Context) {
		a.emit("menu:check-updates")
	})

	desktop.Menu.SetApplicationMenu(menu)
}

func addSessionAndViewMenus(a *App, menu *application.Menu) {
	// Reconnecting a live terminal interrupts its shell. Keep it an explicit
	// menu action and leave Ctrl+R available for shell history search.
	sessionMenu := menu.AddSubmenu(i18n.T("会话"))
	sessionMenu.Add(i18n.T("重连当前会话")).OnClick(func(ctx *application.Context) {
		a.emit("menu:reconnect-current")
	})
	sessionMenu.Add(i18n.T("断开当前会话")).OnClick(func(ctx *application.Context) {
		a.emit("menu:disconnect-current")
	})
	sessionMenu.AddSeparator()
	sessionMenu.Add(i18n.T("断开所有连接与隧道")).OnClick(func(ctx *application.Context) {
		a.DisconnectAll()
	})

	// Wails' default ViewMenu adds Reload and ForceReload, both of which
	// discard the workspace, including every terminal tab and its scrollback.
	view := menu.AddSubmenu(i18n.T("视图"))
	view.AddRole(application.OpenDevTools)
	if view.FindByRole(application.OpenDevTools) != nil {
		view.AddSeparator()
	}
	view.AddRole(application.ResetZoom)
	view.AddRole(application.ZoomIn)
	view.AddRole(application.ZoomOut)
	view.AddSeparator()
	view.AddRole(application.ToggleFullscreen)
}

func (a *App) isTrayIconEnabled() bool {
	if a.settings == nil {
		return a.tray != nil
	}
	settings, err := a.settings.Get()
	if err != nil {
		return a.tray != nil
	}
	return settings.TrayIconEnabled
}

func (a *App) syncSystemTray(enabled bool) {
	a.trayMu.Lock()
	defer a.trayMu.Unlock()
	if a.desktop == nil || a.web != nil {
		return
	}
	if enabled {
		if a.tray == nil {
			setupSystemTray(a, a.desktop, a.window)
		}
		return
	}
	if a.tray != nil {
		tray := a.tray
		a.tray = nil
		a.trayMenu = nil
		application.InvokeSync(func() {
			tray.Destroy()
		})
	}
}

func (a *App) connectedSSHSessions() []models.SessionInfo {
	if a.manager == nil {
		return nil
	}
	all := a.manager.List()
	connected := make([]models.SessionInfo, 0, len(all))
	for _, info := range all {
		if info.Status == models.StatusConnected {
			connected = append(connected, info)
		}
	}
	sort.Slice(connected, func(i, j int) bool {
		if connected[i].CreatedAt != connected[j].CreatedAt {
			return connected[i].CreatedAt < connected[j].CreatedAt
		}
		return connected[i].SessionID < connected[j].SessionID
	})
	return connected
}

func formatTraySessionLabel(info models.SessionInfo) string {
	endpoint := strings.TrimSpace(info.Host)
	if user := strings.TrimSpace(info.User); user != "" && endpoint != "" {
		endpoint = user + "@" + endpoint
	}
	name := strings.TrimSpace(info.ServerName)
	switch {
	case name != "" && endpoint != "" && name != endpoint:
		return fmt.Sprintf("%s (%s)", name, endpoint)
	case name != "":
		return name
	case endpoint != "":
		return endpoint
	default:
		return info.SessionID
	}
}

func (a *App) focusMainWindow() bool {
	w := a.window
	if w == nil {
		return false
	}
	if w.IsMinimised() {
		w.UnMinimise()
	}
	w.Show()
	w.Focus()
	return true
}

func (a *App) openSSHSessionWindow(sessionID string) {
	if sessionID == "" {
		return
	}
	if a.desktop != nil && a.desktop.Window != nil {
		if existing, ok := a.desktop.Window.GetByName("terminal-" + sessionID); ok {
			existing.Show()
			existing.Focus()
			return
		}
	}
	a.focusMainWindow()
	a.emit("tray:open-session", sessionID)
}

func populateTrayMenu(a *App, menu *application.Menu, window *application.WebviewWindow) {
	menu.Clear()
	connected := a.connectedSSHSessions()
	if len(connected) > 0 {
		menu.Add(fmt.Sprintf(i18n.T("已连接的 SSH (%d)"), len(connected))).SetEnabled(false)
		for _, sess := range connected {
			sid := sess.SessionID
			menu.Add(formatTraySessionLabel(sess)).OnClick(func(ctx *application.Context) {
				a.openSSHSessionWindow(sid)
			})
		}
	} else {
		menu.Add(i18n.T("暂无已连接的 SSH")).SetEnabled(false)
	}
	menu.AddSeparator()

	menu.Add(i18n.T("显示主窗口")).OnClick(func(ctx *application.Context) {
		if window != nil {
			window.Show()
			window.Focus()
		}
	})
	menu.AddSeparator()

	menu.Add(i18n.T("断开所有连接与隧道")).OnClick(func(ctx *application.Context) {
		a.DisconnectAll()
	})
	menu.AddSeparator()

	menu.Add(i18n.T("退出 ding-ssh")).OnClick(func(ctx *application.Context) {
		a.quit()
	})
}

func (a *App) refreshTrayMenu() {
	a.trayMu.Lock()
	defer a.trayMu.Unlock()
	if a.tray == nil || a.trayMenu == nil || a.desktop == nil {
		return
	}
	populateTrayMenu(a, a.trayMenu, a.window)
	a.trayMenu.Update()
}

func setupSystemTray(a *App, desktop *application.App, window *application.WebviewWindow) {
	tray := desktop.SystemTray.New()
	tray.SetIcon(trayIconPNG)
	tray.SetTooltip("ding-ssh")

	tray.OnClick(func() {
		if window != nil {
			if window.IsVisible() {
				window.Hide()
			} else {
				window.Show()
				window.Focus()
			}
		}
	})

	menu := desktop.NewMenu()
	populateTrayMenu(a, menu, window)

	tray.SetMenu(menu)
	a.trayMenu = menu
	a.tray = tray
}

type terminalControlMessage struct {
	Action    string `json:"action"` // "attach", "resize", "input", "input_interactive"
	SessionID string `json:"sessionId,omitempty"`
	Cols      int    `json:"cols,omitempty"`
	Rows      int    `json:"rows,omitempty"`
	Data      string `json:"data,omitempty"`
	Command   string `json:"command,omitempty"`
}

func setupTerminalStream(a *App, desktop *application.App) {
	desktop.HandleStream("terminal", func(c *application.StreamConn) {
		defer c.Close()
		var currentSessionID string
		var unsub func()
		defer func() {
			if unsub != nil {
				unsub()
			}
		}()

		for {
			frame, err := c.Receive()
			if err != nil {
				return
			}
			if len(frame) == 0 {
				continue
			}

			if frame[0] == '{' {
				var msg terminalControlMessage
				if err := json.Unmarshal(frame, &msg); err == nil && msg.Action != "" {
					switch msg.Action {
					case "attach":
						if unsub != nil {
							unsub()
							unsub = nil
						}
						currentSessionID = msg.SessionID
						if currentSessionID != "" {
							unsub = a.RegisterTerminalStream(currentSessionID, func(data []byte) {
								_ = c.Send(data)
							})
						}
					case "resize":
						sid := msg.SessionID
						if sid == "" {
							sid = currentSessionID
						}
						if sid != "" && msg.Cols > 0 && msg.Rows > 0 {
							_ = a.Resize(sid, msg.Cols, msg.Rows)
						}
					case "input_interactive":
						sid := msg.SessionID
						if sid == "" {
							sid = currentSessionID
						}
						if sid != "" {
							_ = a.WriteRawInteractive(sid, []byte(msg.Data), msg.Command)
						}
					case "input":
						sid := msg.SessionID
						if sid == "" {
							sid = currentSessionID
						}
						if sid != "" {
							_ = a.WriteRaw(sid, []byte(msg.Data))
						}
					}
					continue
				}
			}

			if currentSessionID != "" {
				_ = a.WriteRaw(currentSessionID, frame)
			}
		}
	})
}

func ShouldQuit(a *App) bool {
	return !a.needsCloseConfirmation()
}

func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.startup(ctx)
	return nil
}

func (a *App) ServiceShutdown() error {
	a.shutdown()
	return nil
}

func (a *App) emit(name string, data ...any) {
	if a.web != nil {
		a.web.emit(name, data...)
		return
	}
	if a.desktop != nil {
		a.desktop.Event.Emit(name, data...)
	}
}

func (a *App) requestQuit() {
	if a.desktop != nil && ShouldQuit(a) {
		a.quit()
	}
}

func (a *App) quit() {
	if a.desktop != nil && a.quitting.CompareAndSwap(false, true) {
		a.desktop.Quit()
	}
}

func (a *App) openFile(options application.OpenFileDialogOptions) (string, error) {
	options.Window = a.window
	options.CanChooseFiles = true
	return a.desktop.Dialog.OpenFileWithOptions(&options).PromptForSingleSelection()
}

func (a *App) openFiles(options application.OpenFileDialogOptions) ([]string, error) {
	options.Window = a.window
	options.CanChooseFiles = true
	return a.desktop.Dialog.OpenFileWithOptions(&options).PromptForMultipleSelection()
}

func (a *App) openDirectory(options application.OpenFileDialogOptions) (string, error) {
	options.Window = a.window
	options.CanChooseDirectories = true
	options.CanCreateDirectories = true
	return a.desktop.Dialog.OpenFileWithOptions(&options).PromptForSingleSelection()
}

func (a *App) saveFile(options application.SaveFileDialogOptions) (string, error) {
	options.Window = a.window
	options.CanCreateDirectories = true
	return a.desktop.Dialog.SaveFileWithOptions(&options).PromptForSingleSelection()
}

// CopyText exposes the native clipboard result so the UI can distinguish
// a failed write from a successful copy.
func (a *App) CopyText(text string) error {
	if a.desktop == nil || !a.desktop.Clipboard.SetText(text) {
		return errors.New(i18n.T("剪贴板写入失败"))
	}
	return nil
}

type approvalDialogOptions struct {
	Title, Message              string
	Buttons                     []string
	DefaultButton, CancelButton string
}

func (a *App) promptApproval(options approvalDialogOptions) (string, error) {
	if a.ctx == nil || a.window == nil || a.ctx.Err() != nil || a.window.NativeWindow() == nil {
		return "", errors.New(i18n.T("可信用户审批不可用"))
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	result := make(chan string, 1)
	message := options.Message
	if runtime.GOOS == "windows" {
		// Wails can fall back to a native Yes/No box. It detects the
		// default No button by its caption and maps Yes to the first
		// non-cancel choice. Explain that exact choice in the fallback.
		for _, label := range options.Buttons {
			if label != options.CancelButton {
				message += fmt.Sprintf(i18n.T("\n\n如果系统只显示“是 / 否”，“是”表示“%s”，“否 / No”表示拒绝。"), label)
				break
			}
		}
	}
	dialog := a.desktop.Dialog.Question().SetTitle(options.Title).SetMessage(message).AttachToWindow(a.window)
	for _, label := range options.Buttons {
		caption := label
		if runtime.GOOS == "windows" && label == options.CancelButton {
			caption = "No"
		}
		button := dialog.AddButton(caption).OnClick(func() {
			select {
			case result <- label:
			default:
			}
		})
		// AppKit gives a button only one key equivalent. Keep Escape
		// bound to rejection rather than assigning Return to that button.
		if label == options.DefaultButton && !(runtime.GOOS == "darwin" && label == options.CancelButton) {
			dialog.SetDefaultButton(button)
		}
		if label == options.CancelButton {
			dialog.SetCancelButton(button)
		}
	}
	dialog.Show()
	select {
	case choice := <-result:
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return choice, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
