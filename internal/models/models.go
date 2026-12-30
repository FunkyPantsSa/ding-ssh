// Package models 定义 ding-ssh 前后端共享的数据结构。
package models

import "strings"

// ServerNode 服务器节点定义（与设计文档第 4 节保持一致）。
type SSHOptions struct {
	SudoAutoFill               bool     `json:"sudoAutoFill,omitempty"`
	SudoAutoSubmitDelaySeconds int      `json:"sudoAutoSubmitDelaySeconds,omitempty"`
	JumpServerMode             bool     `json:"jumpServerMode,omitempty"`
	IdentityFiles              []string `json:"identityFiles,omitempty"`
	IdentityAgent              string   `json:"identityAgent,omitempty"`
	IdentitiesOnly             bool     `json:"identitiesOnly,omitempty"`
	JumpServerIDs              []string `json:"jumpServerIds,omitempty"`
	HostKeyAlias               string   `json:"hostKeyAlias,omitempty"`
	KnownHostsSources          []string `json:"knownHostsSources,omitempty"`
	ImportAlias                string   `json:"importAlias,omitempty"`
	ImportSource               string   `json:"importSource,omitempty"`
	CredentialID               string   `json:"credentialId,omitempty"` // 登录信息的来源，连接时仍使用节点保存的副本
}

// SudoPromptEvent contains prompt metadata only; passwords never cross this event.
type SudoPromptEvent struct {
	Sequence               uint64 `json:"sequence"`
	RequestID              string `json:"requestId"`
	State                  string `json:"state"` // prompt | input | close
	User                   string `json:"user"`
	HasSavedPassword       bool   `json:"hasSavedPassword"`
	Retry                  bool   `json:"retry"`
	Sensitive              bool   `json:"sensitive"`
	ExpiresAt              int64  `json:"expiresAt"`
	AutoSubmitDelaySeconds int    `json:"autoSubmitDelaySeconds"`
}

// SavedLogin is a bridge-only reference to stored fields, never persisted.
type SavedLogin struct {
	Source      string `json:"source"`
	ID          string `json:"id"`
	HasPassword bool   `json:"hasPassword"`
	HasKey      bool   `json:"hasKey"`
}

type ServerNode struct {
	SavedLogin *SavedLogin `json:"savedLogin,omitempty"`
	SSHOptions
	ResolvedJumps      []ServerNode      `json:"-"`
	RuntimePassphrases map[string]string `json:"-"`

	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Group      string            `json:"group"` // 分组名，空为未分组
	Host       string            `json:"host"`
	Port       int               `json:"port"`
	User       string            `json:"user"`
	AuthType   string            `json:"authType"` // password | privateKey
	Password   string            `json:"password,omitempty"`
	KeyPath    string            `json:"keyPath,omitempty"`
	KeyContent string            `json:"keyContent,omitempty"` // 直接粘贴的私钥内容，优先于 KeyPath
	BgImage    string            `json:"bgImage"`
	BlurAmount int               `json:"blurAmount"`
	EnvVars    map[string]string `json:"envVars"`
}

// ConnectResult 连接结果，返回给前端用于建立会话。
type ConnectResult struct {
	TerminalGeneration uint64 `json:"terminalGeneration,omitempty"`
	SessionID          string `json:"sessionId"`
	Server             string `json:"server"`
}

// ServerTestResult 服务器在线状态测试结果（TCP 延迟 + SSH 端口连通性）。
type ServerTestResult struct {
	NodeID    string `json:"nodeId"`          // 对应服务器节点 ID（批量测试时回填）
	LatencyMS int64  `json:"latencyMs"`       // TCP 握手延迟（毫秒），-1 表示连接失败
	Reachable bool   `json:"reachable"`       // SSH 端口是否畅通
	Error     string `json:"error,omitempty"` // 失败原因（超时 / 拒绝 / 不可达等）
}

// SessionStatus 会话状态。
type SessionStatus string

const (
	StatusConnecting   SessionStatus = "connecting"
	StatusConnected    SessionStatus = "connected"
	StatusClosed       SessionStatus = "closed"
	StatusError        SessionStatus = "error"
	StatusDisconnected SessionStatus = "disconnected"
)

// SessionInfo 会话摘要信息。
type SessionInfo struct {
	SessionID  string        `json:"sessionId"`
	ServerName string        `json:"serverName"`
	Host       string        `json:"host"`
	User       string        `json:"user"`
	Status     SessionStatus `json:"status"`
	CreatedAt  int64         `json:"createdAt"`
}

// OutputEvent 终端输出事件（data 为 base64 编码的原始字节流）。
type OutputEvent struct {
	SessionID string `json:"sessionId"`
	Data      string `json:"data"`
}

// StatusEvent 会话状态事件。
type StatusEvent struct {
	SessionID string        `json:"sessionId"`
	Status    SessionStatus `json:"status"`
	Message   string        `json:"message,omitempty"`
}

// 连接步骤标识，对应前端连接面板的五步展示。
const (
	ConnectStepDNS   = "dns"   // 1 DNS / 直连
	ConnectStepTCP   = "tcp"   // 2 TCP 握手
	ConnectStepAuth  = "auth"  // 3 SSH 鉴权
	ConnectStepPTY   = "pty"   // 4 分配 PTY
	ConnectStepReady = "ready" // 5 会话就绪
)

// ProgressEvent SSH 连接过程进度事件：每个事件代表一次步骤状态变更或一条步骤内详细日志，
// 前端按 step 聚合日志并支持展开排查卡住原因。
type ProgressEvent struct {
	SessionID string `json:"sessionId"`
	Step      string `json:"step"`              // dns | tcp | auth | pty | ready
	Status    string `json:"status"`            // running | done | error
	Log       string `json:"log,omitempty"`     // 追加到该步骤的一条详细日志
	Message   string `json:"message,omitempty"` // 步骤结束/失败时的摘要（错误时用于错误提示）
}

// Settings 应用设置（持久化到 settings.json / SQLite settings 表）。
type Settings struct {
	AutoStart             bool `json:"autoStart"`
	TrayIconEnabled       bool `json:"trayIconEnabled"` // 是否在系统菜单栏/托盘显示应用图标（默认开启）
	ConfirmTerminalUpload bool `json:"confirmTerminalUpload"`
	ConfirmCloseTab       bool `json:"confirmCloseTab"`
	ConfirmCloseApp       bool `json:"confirmCloseApp"`
	SmoothAnimations      bool `json:"smoothAnimations"`

	UISchema             int          `json:"uiSchema"`             // UI 外观配置版本；2 为 Geist 设计系统
	LogEnabled           bool         `json:"logEnabled"`           // 是否输出调试日志（默认关闭）
	LogToFile            bool         `json:"logToFile"`            // 是否把日志写入文件（默认关闭）
	LogLevel             string       `json:"logLevel"`             // 日志级别：debug|info|warn|error（默认 info，非法值回落 info）
	LogAPICalls          bool         `json:"logApiCalls"`          // 是否记录调用日志（调试 HTTP / MCP，默认关闭）
	LogTraceTabs         []string     `json:"logTraceTabs"`         // 需要全量跟踪输出的会话标签 id 列表（默认空）
	CopyOnSelect         bool         `json:"copyOnSelect"`         // 终端选中内容自动复制到剪贴板
	WebGLEnabled         bool         `json:"webGLEnabled"`         // 优先使用 WebGL 渲染（失败自动降级）
	CompletionEnabled    bool         `json:"completionEnabled"`    // 智能命令补全
	CompletionNavHotkey  string       `json:"completionNavHotkey"`  // 补全导航开关键键，如 Alt+ArrowDown
	CompletionPanelLimit int          `json:"completionPanelLimit"` // 补全面板最多展示条数，默认 8
	SftpToTerminalSync   bool         `json:"sftpToTerminalSync"`   // SFTP 目录变化是否同步到终端（发 cd 命令），默认开启
	IndependentSFTP      bool         `json:"independentSftp"`      // 桌面端使用独立双栏文件传输窗口
	TerminalToSftpSync   bool         `json:"terminalToSftpSync"`   // 终端目录变化是否同步到 SFTP 面板，默认开启
	TerminalColorMode    string       `json:"terminalColorMode"`    // 终端输出语义着色：off 关 | auto 语义（默认）| vivid 语义 + 数值/路径/键名强调
	UIScale              int          `json:"uiScale"`              // 界面缩放百分比，默认 100（80–150）
	Theme                Theme        `json:"theme"`                // 终端主题（含 ANSI 16 色）
	Appearance           UIAppearance `json:"appearance"`           // UI 外观（品牌色 + 明暗模式）
	Fonts                Fonts        `json:"fonts"`                // 字体设置
	AutoReconnect        bool         `json:"autoReconnect"`        // 断开后自动重连（默认开启）
	KeepAliveEnabled     bool         `json:"keepAliveEnabled"`     // 发送心跳包防止终端超时（默认开启）
	// SysInfoCollectEnabled 登录 SSH 服务器后是否自动采集系统指标（默认开启）。
	// 关闭后连接服务器不再向远端执行任何采集命令；系统看板与底部状态栏不再有数据。
	SysInfoRealtimeEnabled bool   `json:"sysInfoRealtimeEnabled"`
	SysInfoCollectEnabled  bool   `json:"sysInfoCollectEnabled"`
	LocalShell             string `json:"localShell"` // 本机终端 Shell：darwin zsh|bash；windows powershell|cmd；linux default
	// AutoLoginLastServer 启动（解锁）后自动重新连接「上次关闭时仍在打开的服务器」（默认关闭）。
	// LastOpenServers 记录上次关闭应用时仍在打开的服务器 ID 列表（按打开顺序，可重复），
	// 由前端在标签页增删时写入，启动时据此提示并恢复会话。
	AutoLoginLastServer bool          `json:"autoLoginLastServer"`
	LastOpenServers     []string      `json:"lastOpenServers"`
	MergeSameTerminals  bool          `json:"mergeSameTerminals"`
	TabBarPlacement     string        `json:"tabBarPlacement"`   // 会话标签页位置：top 顶栏横向 | side 左侧导航纵向（默认 side）
	SettingsPlacement   string        `json:"settingsPlacement"` // 设置按钮位置：sidebar 左侧导航栏（默认） | bottom 左下方底栏
	RightClickAction    string        `json:"rightClickAction"`  // 终端鼠标右键行为：menu 打开选项栏（默认）| paste 直接粘贴
	NavSectionOrder     string        `json:"navSectionOrder"`   // 左侧导航区段顺序：nav / sessions / tabs 三键排列（默认 "nav,sessions,tabs"）
	Debug               DebugSettings `json:"debug"`             // 调试模式（本地控制面，供 AI / 自动化调用）
}

// DebugSettings 调试模式：应用内置的本地控制面（HTTP + MCP），供 AI / 自动化调用。
//
// 后半部分是「能力位」（capability）：它们的语义与 internal/debugsrv 的 Capability 一一对应
// （终端输入 / 界面写入 / 配置写入 / 凭据写入 / 远端文件写入 / sudo 凭证提权 / 应用生命周期），
// 由 internal/debugsrv.Gate 在每次工具调用前校验；read 能力永远允许，eval 沿用 AllowEval。
type DebugSettings struct {
	// New capabilities are denied when absent in older configurations.
	CapTerminalRead   bool `json:"capTerminalRead"`
	CapRemoteFSRead   bool `json:"capRemoteFsRead"`
	CapUIInspect      bool `json:"capUiInspect"`
	CapConnect        bool `json:"capConnect"`
	CapDisconnect     bool `json:"capDisconnect"`
	CapTransferCancel bool `json:"capTransferCancel"`
	CapLocalExec      bool `json:"capLocalExec"`
	CapCredentialUse  bool `json:"capCredentialUse"`
	TrustedAutomation bool `json:"trustedAutomation"`
	AuditPersistent   bool `json:"auditPersistent"` // 仅持久化调用元数据，不保存参数、输出或错误正文
	Enabled           bool `json:"enabled"`         // 总开关（默认关）
	Port              int  `json:"port"`            // HTTP 监听端口；0 表示自动挑空闲端口
	BindLAN           bool `json:"bindLan"`         // false: 仅 127.0.0.1；true: 0.0.0.0（局域网可访问）
	AllowEval         bool `json:"allowEval"`       // 允许在页面上下文执行 JS（危险，默认关）
	AllowSecrets      bool `json:"allowSecrets"`    // 允许读取含密码等敏感数据（默认关）
	CDPEnabled        bool `json:"cdpEnabled"`      // 同时开启 WebView2 远程调试（截图 / DOM；重启后生效）

	// ---- 能力位（权限内核，见 internal/debugsrv/caps.go）----
	//
	// 能力位 = 「允不允许这类操作」；破坏性 / 不可逆操作另外还要两段式确认
	// （先经独立用户审批再取得执行凭据）；终端命令按持续执行授权放行，
	// 任意 DOM/JS 还需完全信任权限，不能据此推断无持久化副作用。
	CapTerminalInput     bool `json:"capTerminalInput"` // terminal.input（向终端写入，默认关；不需要 token）
	CapRemoteExec        bool `json:"capRemoteExec"`
	CapRemoteDiagnostics bool `json:"capRemoteDiagnostics"`
	CapServiceRestart    bool `json:"capServiceRestart"`
	CapUIWrite           bool `json:"capUiWrite"`       // ui.write（改 CSS / 令牌 / store / 合成事件，默认关；不需要 token）
	CapConfigWrite       bool `json:"capConfigWrite"`   // config.write（服务器 / 隧道 / 设置写入，默认关；设置类改动需 token）
	CapSecretWrite       bool `json:"capSecretWrite"`   // secrets.write（凭据写入，默认关；与明文导出权限独立，需 token）
	CapRemoteFSWrite     bool `json:"capRemoteFsWrite"` // fs.remote.write（SFTP 写 / 删，默认关；需 token）
	CapLifecycle         bool `json:"capLifecycle"`     // lifecycle（reload / 退出 / 重启 / 清日志，默认关；需 token）

	// CapSudoCredential sudo.credential（用应用里保存的密码在当前会话的服务器上执行 sudo -i，默认关；需 token）。
	//
	// 前置条件：需要 credentials.use；内部使用凭据不要求明文导出权限。
	// 边界（详见 internal/debugsrv/sudo.go 与 README 的「sudo.credential」一节）：
	// 密码只从凭据库读、只经随机临时文件（chmod 600、用完即删）喂给 sudo -S，绝不进 MCP 参数 / 返回值 / 日志 / 审计；
	// 工具参数里永远没有 password 字段，也不接受调用方传入密码。
	CapSudoCredential bool `json:"capSudoCredential"`
	// SFTPWriteAllowlist 远端可写路径前缀白名单（默认空 = 不允许任何路径）。
	// 只有在 CapRemoteFSWrite 为 true 时才有意义，由后续 SFTP 写入实现逐条校验。
	SFTPWriteAllowlist []string `json:"sftpWriteAllowlist"`
}

// DefaultDebugPort 调试服务默认端口。
const DefaultDebugPort = 8765

// DefaultDebugSettings 调试模式默认值：关闭、仅本机、默认端口，
// 仅放开安全的基础元信息；新增读取与执行能力都需用户显式授权。
func DefaultDebugSettings() DebugSettings {
	return DebugSettings{Enabled: false, Port: DefaultDebugPort}
}

// DebugCapabilityKeys 能力位在 DebugSettings 里的字段名（JSON tag）。
//
// 用于识别旧配置。缺失字段保持默认关闭，不自动授予新增权限。
var DebugCapabilityKeys = []string{
	"capTerminalRead", "capRemoteFsRead", "capUiInspect", "capConnect", "capDisconnect",
	"capTransferCancel", "capLocalExec", "capCredentialUse", "trustedAutomation",
	"capTerminalInput", "capUiWrite", "capConfigWrite",
	"capSecretWrite", "capRemoteFsWrite", "capLifecycle", "capSudoCredential",
}

// HasDebugCapabilityFields 判断一段 JSON 里是否出现过任一能力位字段。
// 返回 false 表示这是旧数据（升级前的配置），调用方应补上 DefaultDebugSettings 的默认能力位。
func HasDebugCapabilityFields(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	s := string(raw)
	for _, k := range DebugCapabilityKeys {
		if strings.Contains(s, `"`+k+`"`) {
			return true
		}
	}
	return false
}

// NormalizeDebugSettings 校验调试模式设置：
//   - 端口为 0（自动）或 1024–65535，越界回落默认端口；
//   - 白名单去掉空白项与重复项（空项没有意义：前缀匹配空串等于允许一切）；
//   - 凭据内部使用、写入与明文导出独立授权，不互相隐含。
//
// 注意：这里**不**给能力位补默认值（false 是合法取值「用户明确关掉了」），
// 「旧配置缺字段」的默认值由存储层在反序列化时用 HasDebugCapabilityFields 判断后补齐。
func NormalizeDebugSettings(d DebugSettings) DebugSettings {
	if d.Port != 0 && (d.Port < 1024 || d.Port > 65535) {
		d.Port = DefaultDebugPort
	}
	d.SFTPWriteAllowlist = NormalizeSFTPWriteAllowlist(d.SFTPWriteAllowlist)
	return d
}

// NormalizeSFTPWriteAllowlist 规范化远端可写路径白名单：去空白、去重、保持原始顺序；
// 空列表返回 nil（JSON 序列化为 null，与「默认空 = 禁止任何路径」语义一致）。
func NormalizeSFTPWriteAllowlist(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, p := range paths {
		p = strings.TrimRight(strings.TrimSpace(p), "/")
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// 日志级别取值（对应 Settings.LogLevel，与 internal/logx 接受的取值一致）。
const (
	LogLevelDebug = "debug"
	LogLevelInfo  = "info"
	LogLevelWarn  = "warn"
	LogLevelError = "error"
)

// NormalizeLogLevel 校验日志级别：忽略大小写与首尾空白，未知/空值一律回落 info。
// 与 logx 的解析保持一致，避免设置页脏数据让日志全丢（error）或刷屏（debug）。
func NormalizeLogLevel(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case LogLevelDebug:
		return LogLevelDebug
	case LogLevelWarn:
		return LogLevelWarn
	case LogLevelError:
		return LogLevelError
	default:
		return LogLevelInfo
	}
}

// NormalizeLogTraceTabs 规范化跟踪会话列表：去掉空白项、去重，保持原始顺序。
// 空列表返回 nil，让 JSON 序列化为 null 而不是 []（与「默认空」语义一致）。
func NormalizeLogTraceTabs(tabs []string) []string {
	if len(tabs) == 0 {
		return nil
	}
	out := make([]string, 0, len(tabs))
	seen := make(map[string]bool, len(tabs))
	for _, t := range tabs {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// NormalizeLastOpenServers 规范化「上次打开的服务器 ID 列表」：去掉空白项，保持原始顺序与重复项。
// 重复项有意保留：同一台服务器可以同时开多个标签（如分屏），恢复时逐项重开才能还原标签数量。
// 空列表返回 nil，让 JSON 序列化为 null 而不是 []（与「默认空」语义一致）。
func NormalizeLastOpenServers(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// 左侧导航区段标识（对应 Settings.NavSectionOrder 的排列元素）。
const (
	NavSectionNav      = "nav"      // 导航：工作区 / 服务器 / 隧道 / 设置
	NavSectionSessions = "sessions" // 会话：本地终端 / 快速连接
	NavSectionTabs     = "tabs"     // 标签页：左侧纵向会话标签列表（仅侧栏模式存在）
)

// DefaultNavSectionOrder 默认区段顺序：导航 → 会话 → 标签页。
const DefaultNavSectionOrder = "nav,sessions,tabs"

// NormalizeNavSectionOrder 校验区段顺序：必须是 nav / sessions / tabs 三个键的排列，
// 未知 / 重复 / 缺项一律回落默认顺序。
func NormalizeNavSectionOrder(v string) string {
	parts := strings.Split(v, ",")
	if len(parts) == 3 {
		seen := map[string]bool{}
		ok := true
		for _, p := range parts {
			switch p {
			case NavSectionNav, NavSectionSessions, NavSectionTabs:
				if seen[p] {
					ok = false
				}
				seen[p] = true
			default:
				ok = false
			}
		}
		if ok && len(seen) == 3 {
			return v
		}
	}
	return DefaultNavSectionOrder
}

// SettingsPlacementSidebar / SettingsPlacementBottom 表示设置按钮位置（左侧栏 / 左下方）。
const (
	SettingsPlacementSidebar = "sidebar"
	SettingsPlacementBottom  = "bottom"
)

// NormalizeSettingsPlacement 校验设置按钮位置取值，未知/空值一律回落「左侧边栏」。
func NormalizeSettingsPlacement(v string) string {
	if v == SettingsPlacementBottom {
		return SettingsPlacementBottom
	}
	return SettingsPlacementSidebar
}

// 终端鼠标右键行为取值（对应 Settings.RightClickAction）。
const (
	RightClickMenu  = "menu"  // 打开右键选项栏（复制 / 粘贴 / 全屏等）
	RightClickPaste = "paste" // 直接粘贴剪贴板内容
)

// NormalizeRightClickAction 校验右键行为取值，未知/空值一律回落「打开选项栏」。
func NormalizeRightClickAction(v string) string {
	if v == RightClickPaste {
		return RightClickPaste
	}
	return RightClickMenu
}

// 终端输出语义着色档位（对应 Settings.TerminalColorMode）。
// 语义着色只在客户端注入颜色，远端自带 ANSI 颜色（ls --color 等）始终原样显示。
const (
	ColorModeOff   = "off"   // 不注入任何颜色
	ColorModeAuto  = "auto"  // 语义着色：错误红 / 警告黄 / 成功绿 / 信息青
	ColorModeVivid = "vivid" // auto + 数值、百分比、路径、键名强调
)

// NormalizeTerminalColorMode 校验语义着色档位，未知 / 空值一律回落「语义着色」。
func NormalizeTerminalColorMode(v string) string {
	if v == ColorModeOff {
		return ColorModeOff
	}
	if v == ColorModeVivid {
		return ColorModeVivid
	}
	return ColorModeAuto
}

// CommandHistory 命令历史记录（SQLite command_history 表）。
type CommandHistory struct {
	ID         int64  `json:"id"`
	ServerID   string `json:"serverId"`
	Command    string `json:"command"`
	ExecutedAt int64  `json:"executedAt"`
}

// CommandSuggestion 补全候选（含频次与来源，供前端排序展示）。
type CommandSuggestion struct {
	Command string `json:"command"`
	Count   int    `json:"count"`
	Source  string `json:"source"` // history | dict | screen
}

// Theme 终端主题设置。
type Theme struct {
	Background string `json:"background"` // 终端背景色（hex）
	Foreground string `json:"foreground"` // 文字颜色（hex）
	Cursor     string `json:"cursor"`     // 光标颜色（hex）
	Selection  string `json:"selection"`  // 选中背景色（hex，可带透明度）
	BgImage    string `json:"bgImage"`    // 背景图路径，空为不启用
	BlurAmount int    `json:"blurAmount"` // 背景图模糊强度(px)
	TextShadow bool   `json:"textShadow"` // 是否启用文字阴影
	ShadowBlur int    `json:"shadowBlur"` // 文字阴影模糊强度(px)

	// ANSI 16 色：终端内程序输出（ls / vim / 提示符等）的颜色映射。
	Black   string `json:"black"`
	Red     string `json:"red"`
	Green   string `json:"green"`
	Yellow  string `json:"yellow"`
	Blue    string `json:"blue"`
	Magenta string `json:"magenta"`
	Cyan    string `json:"cyan"`
	White   string `json:"white"`
	// 亮色变体（ANSI 90–97）。
	BrightBlack   string `json:"brightBlack"`
	BrightRed     string `json:"brightRed"`
	BrightGreen   string `json:"brightGreen"`
	BrightYellow  string `json:"brightYellow"`
	BrightBlue    string `json:"brightBlue"`
	BrightMagenta string `json:"brightMagenta"`
	BrightCyan    string `json:"brightCyan"`
	BrightWhite   string `json:"brightWhite"`
}

// UIAppearance UI 外观：配色种子、明暗模式与材质模式。
// 具体色板由前端 HCT 动态配色引擎从 Primary 种子派生。
type UIAppearance struct {
	Atmosphere             *int   `json:"atmosphere,omitempty"`        // 主题氛围强度 0–100
	SurfaceSeparation      *int   `json:"surfaceSeparation,omitempty"` // 区域层级差异 0–100
	MaterialMode           string `json:"materialMode,omitempty"`      // solid | soft | clear
	ColorIntensity         *int   `json:"colorIntensity,omitempty"`    // 旧字段：atmosphere 的兼容别名
	TerminalBackgroundMode string `json:"terminalBackgroundMode"`
	GlassEnabled           bool   `json:"glassEnabled"`
	Mode                   string `json:"mode"`         // preset | custom
	PresetID               string `json:"presetId"`     // 预设主题 ID（preset 模式）
	BaseTone               string `json:"baseTone"`     // auto | light | dark
	Primary                string `json:"primary"`      // custom：配色种子（hex）
	Secondary              string `json:"secondary"`    // custom：辅色（hex）
	UiText                 string `json:"uiText"`       // custom：界面主文字色（hex；旧字段）
	GlassOpacity           int    `json:"glassOpacity"` // 应用玻璃表面不透明度（60–100）
	GlassBlur              int    `json:"glassBlur"`    // 浮层对应用内容的模糊强度（0–60px），不影响原生桌面材质
}

// Fonts 字体设置。
type Fonts struct {
	UiFont           string `json:"uiFont"`           // UI 字体名（如 Inter / system）
	TerminalFont     string `json:"terminalFont"`     // 终端等宽字体名
	TerminalFontSize int    `json:"terminalFontSize"` // 终端字号（默认 13）
}

// DefaultAppearance 返回默认外观（天空蓝 + 深色 + 实色）。
func DefaultAppearance() UIAppearance {
	atmosphere := 75
	separation := 65
	return UIAppearance{
		Atmosphere:             &atmosphere,
		SurfaceSeparation:      &separation,
		MaterialMode:           "solid",
		TerminalBackgroundMode: "follow",
		GlassEnabled:           false,
		Mode:                   "preset",
		PresetID:               "sky",
		BaseTone:               "dark",
		Primary:                "#71B5D2",
		Secondary:              "#71B5D2",
		UiText:                 "#fafafa",
		GlassOpacity:           85,
		GlassBlur:              24,
	}
}

// DefaultFonts 返回默认字体设置。
func DefaultFonts() Fonts {
	return Fonts{
		UiFont:           "Geist Sans",
		TerminalFont:     "JetBrains Mono + Sarasa Mono SC",
		TerminalFontSize: 13,
	}
}

// DefaultTheme 返回默认终端主题。
func DefaultTheme() Theme {
	return Theme{
		Background: "#18252b",
		Foreground: "#fafafa",
		Cursor:     "#71B5D2",
		Selection:  "rgba(113, 181, 210, 0.28)",
		BgImage:    "",
		BlurAmount: 12,
		TextShadow: false,
		ShadowBlur: 3,

		Black:         "#09090b",
		Red:           "#ef4444",
		Green:         "#22c55e",
		Yellow:        "#f59e0b",
		Blue:          "#3b82f6",
		Magenta:       "#a855f7",
		Cyan:          "#06b6d4",
		White:         "#fafafa",
		BrightBlack:   "#52525b",
		BrightRed:     "#f87171",
		BrightGreen:   "#4ade80",
		BrightYellow:  "#fbbf24",
		BrightBlue:    "#60a5fa",
		BrightMagenta: "#c084fc",
		BrightCyan:    "#22d3ee",
		BrightWhite:   "#ffffff",
	}
}

// FillThemeAnsi 为缺失的 ANSI 16 色字段补齐默认值，保留用户已有的自定义值。
func FillThemeAnsi(t *Theme) {
	d := DefaultTheme()
	if t.Black == "" {
		t.Black = d.Black
	}
	if t.Red == "" {
		t.Red = d.Red
	}
	if t.Green == "" {
		t.Green = d.Green
	}
	if t.Yellow == "" {
		t.Yellow = d.Yellow
	}
	if t.Blue == "" {
		t.Blue = d.Blue
	}
	if t.Magenta == "" {
		t.Magenta = d.Magenta
	}
	if t.Cyan == "" {
		t.Cyan = d.Cyan
	}
	if t.White == "" {
		t.White = d.White
	}
	if t.BrightBlack == "" {
		t.BrightBlack = d.BrightBlack
	}
	if t.BrightRed == "" {
		t.BrightRed = d.BrightRed
	}
	if t.BrightGreen == "" {
		t.BrightGreen = d.BrightGreen
	}
	if t.BrightYellow == "" {
		t.BrightYellow = d.BrightYellow
	}
	if t.BrightBlue == "" {
		t.BrightBlue = d.BrightBlue
	}
	if t.BrightMagenta == "" {
		t.BrightMagenta = d.BrightMagenta
	}
	if t.BrightCyan == "" {
		t.BrightCyan = d.BrightCyan
	}
	if t.BrightWhite == "" {
		t.BrightWhite = d.BrightWhite
	}
}

// Credential 保存的常用凭证（用户名 + 密码）。
type Credential struct {
	SavedLogin *SavedLogin `json:"savedLogin,omitempty"`
	ID         string      `json:"id"`
	Name       string      `json:"name"` // 凭证名称，如「生产 root」
	User       string      `json:"user"`
	Password   string      `json:"password,omitempty"`
	AuthType   string      `json:"authType"` // password | privateKey
	KeyPath    string      `json:"keyPath,omitempty"`
	KeyContent string      `json:"keyContent,omitempty"`
}

// TunnelInfo SSH 隧道摘要信息。
type TunnelInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ServerID   string `json:"serverId"`
	ServerName string `json:"serverName"`
	ServerHost string `json:"serverHost,omitempty"`
	ListenHost string `json:"listenHost,omitempty"`
	Mode       string `json:"mode"`       // local | remote | dynamic
	LocalPort  int    `json:"localPort"`  // 本地监听端口（local/dynamic）或本地目标端口（remote）
	RemoteHost string `json:"remoteHost"` // 远程目标主机（local）或远程监听地址（remote）
	RemotePort int    `json:"remotePort"` // 远程目标/监听端口（dynamic 可为 0）
	Status     string `json:"status"`     // running | stopped | error
	Message    string `json:"message,omitempty"`
	StartedAt  int64  `json:"startedAt"`
}

// TunnelStatusEvent 隧道状态变更事件（事件名 tunnel:status）。
type TunnelStatusEvent struct {
	ID      string `json:"id"`
	Status  string `json:"status"` // running | stopped | error
	Message string `json:"message,omitempty"`
}

// SysInfoSnapshot 系统信息快照（SysInfo Dashboard / 状态栏）。
type TopProcess struct {
	PID      int     `json:"pid"`
	User     string  `json:"user"`
	CPU      float64 `json:"cpu"`
	Memory   float64 `json:"memory"`
	Resident string  `json:"resident"`
	State    string  `json:"state"`
	Time     string  `json:"time"`
	Command  string  `json:"command"`
}

type SysInfoSnapshot struct {
	TopAvailable   bool               `json:"topAvailable"`
	CPUDetail      map[string]float64 `json:"cpuDetail"`
	Load           []float64          `json:"load"`
	Processes      []TopProcess       `json:"processes"`
	SwapTotalMB    float64            `json:"swapTotalMb"`
	SwapUsedMB     float64            `json:"swapUsedMb"`
	MemAvailableMB float64            `json:"memAvailableMb"`

	DiskIncomplete bool       `json:"diskIncomplete"`
	OSName         string     `json:"osName"`
	Architecture   string     `json:"architecture"`
	CPUCount       int        `json:"cpuCount"`
	SessionID      string     `json:"sessionId"`
	CPUUsage       float64    `json:"cpuUsage"`
	MemUsedMB      uint64     `json:"memUsedMb"`
	MemTotalMB     uint64     `json:"memTotalMb"`
	DiskUsage      []DiskInfo `json:"diskUsage"`
	NetIfaces      []NetIface `json:"netIfaces"`
	Uptime         string     `json:"uptime"`
	CollectedAt    int64      `json:"collectedAt"`
	Error          string     `json:"error,omitempty"`
}

// DiskInfo 磁盘分区用量。
type DiskInfo struct {
	Device     string  `json:"device"`
	FSType     string  `json:"fsType"`
	Network    bool    `json:"network"`
	Uncertain  bool    `json:"uncertain"`
	TotalBytes uint64  `json:"totalBytes"`
	UsedBytes  uint64  `json:"usedBytes"`
	MountPoint string  `json:"mountPoint"`
	TotalGB    uint64  `json:"totalGb"`
	UsedGB     uint64  `json:"usedGb"`
	UsagePct   float64 `json:"usagePct"`
}

// NetIface 网卡流量（速率由相邻两次采样差分得到；可附带 IPv4）。
type NetIface struct {
	Name   string  `json:"name"`
	IP     string  `json:"ip,omitempty"`
	RxMbps float64 `json:"rxMbps"`
	TxMbps float64 `json:"txMbps"`
}

// SecurityStatus 敏感字段加密 / 主密码状态。
type SecurityStatus struct {
	RecoveryGuideID       string `json:"recoveryGuideId,omitempty"`
	SetupRequired         bool   `json:"setupRequired"`
	CanSkipSetup          bool   `json:"canSkipSetup"`
	RecoveryEnabled       bool   `json:"recoveryEnabled"`
	CanStoreSecrets       bool   `json:"canStoreSecrets"`
	DeviceAuthAvailable   bool   `json:"deviceAuthAvailable"`
	QuickUnlockAvailable  bool   `json:"quickUnlockAvailable"`
	QuickUnlockEnabled    bool   `json:"quickUnlockEnabled"`
	ServerMode            bool   `json:"serverMode"`
	DevProfile            bool   `json:"devProfile"`
	SerialEnabled         bool   `json:"serialEnabled,omitempty"`
	InitializationError   string `json:"initializationError,omitempty"`
	Unlocked              bool   `json:"unlocked"`
	MasterPasswordEnabled bool   `json:"masterPasswordEnabled"`
	KeyringAvailable      bool   `json:"keyringAvailable"`
	NeedsUnlock           bool   `json:"needsUnlock"`
}

// ImportConfigResult 配置导入结果。
type ImportConfigResult struct {
	Servers     int `json:"servers"`
	Credentials int `json:"credentials"`
	Groups      int `json:"groups"`
}

// SFTPEntry 远程目录条目。
type SFTPEntry struct {
	Revision string `json:"revision,omitempty"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	IsDir    bool   `json:"isDir"`
	Size     int64  `json:"size"`
	ModTime  int64  `json:"modTime"`
}

type SFTPFolderDestination struct {
	LocalPath string `json:"localPath"`
	Exists    bool   `json:"exists"`
}

// SFTPSkips bounds the detail stored with each transfer, even for huge trees.
type SFTPSkips struct {
	Skipped        int64  `json:"skipped,omitempty"`
	SkippedExample string `json:"skippedExample,omitempty"`
}

func (s *SFTPSkips) Add(name string) {
	if s == nil {
		return
	}
	s.Skipped++
	if s.Skipped == 1 {
		runes := []rune(name)
		if len(runes) > 160 {
			name = string(runes[:159]) + "…"
		}
		s.SkippedExample = name
	}
}

// SFTPTransferEvent SFTP 传输进度事件。
type SFTPTransferEvent struct {
	SFTPSkips
	Scanning    bool   `json:"scanning,omitempty"`
	Scanned     int64  `json:"scanned,omitempty"`
	TransferID  string `json:"transferId,omitempty"`
	SessionID   string `json:"sessionId"`
	Direction   string `json:"direction"` // upload | download
	Name        string `json:"name"`
	Transferred int64  `json:"transferred"`
	Total       int64  `json:"total"`
	Done        bool   `json:"done"`
	Error       string `json:"error,omitempty"`
}

// DirSyncEvent 终端与 SFTP 目录同步事件。
type DirSyncEvent struct {
	SessionID   string `json:"sessionId"`
	CurrentPath string `json:"currentPath"`
	Source      string `json:"source"` // "terminal" or "sftp"
}
