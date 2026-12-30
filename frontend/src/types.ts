import type {SerialOptions} from './services/serial'

// 与 Go 端 models 包对应的类型定义。

export interface SavedLogin {
  source: string
  id: string
  hasPassword: boolean
  hasKey: boolean
}

export interface ServerNode {
  savedLogin?: SavedLogin | null
  kind?: never
  sudoAutoFill?: boolean
  sudoAutoSubmitDelaySeconds?: number
  jumpServerMode?: boolean
  identityFiles?: string[]
  identityAgent?: string
  identitiesOnly?: boolean
  jumpServerIds?: string[]
  hostKeyAlias?: string
  knownHostsSources?: string[]
  importAlias?: string
  importSource?: string
  credentialId?: string

  id: string
  name: string
  group: string // 分组完整路径（如 生产环境/华东），空为未分组
  host: string
  port: number
  user: string
  authType: string // 'password' | 'privateKey'
  password?: string
  keyPath?: string
  keyContent?: string // 直接粘贴的私钥内容，优先于 keyPath
  bgImage: string
  blurAmount: number
  envVars: Partial<Record<string, string>>
}

export type GroupSelection =
  | {kind: 'all'}
  | {kind: 'ungrouped'}
  | {kind: 'group'; path: string}

export interface ConnectResult {
  terminalGeneration?: number
  sessionId: string
  server: string
}

// 服务器在线状态测试结果（对应 Go 端 models.ServerTestResult）。
export interface ServerTestResult {
  nodeId: string
  latencyMs: number // -1 表示连接失败
  reachable: boolean // SSH 端口是否畅通
  error?: string
}

export type SessionStatus = 'connecting' | 'connected' | 'closed' | 'error' | 'disconnected'

export interface SessionInfo {
  sessionId: string
  serverName: string
  host: string
  user: string
  status: string
  createdAt: number
}

export interface OutputEvent {
  sessionId: string
  data: string // base64
}

export interface StatusEvent {
  sessionId: string
  status: SessionStatus
  message?: string
}

export interface SudoPromptEvent {
  sequence: number
  requestId: string
  state: 'prompt' | 'input' | 'close'
  user: string
  hasSavedPassword: boolean
  autoSubmitDelaySeconds?: number
  retry: boolean
  sensitive: boolean
  expiresAt: number
}

// 前端会话标签（连接建立前尚无后端 sessionId）。
export interface SSHTarget {
  key: string
  scopeId: string
  host: string
  port: number
  user: string
  jumpIds: readonly string[]
}

interface SessionTabBase {
  terminalAlias?: string
  terminalNumber?: number
  clientId: string
  sessionId: string
  serverName: string
  status: SessionStatus
  message?: string
  createdAt: number
}

export type ServerSessionTab = SessionTabBase & {
  kind?: 'ssh' | 'local'
  node: ServerNode
  sshTarget?: SSHTarget
  connectionGeneration?: number
  bindingPending?: boolean
  host: string
  user: string
  securityPrompts?: boolean
  restored?: boolean // 启动时恢复的会话不计入常用服务器次数
  /** A detached desktop view owns no connection lifecycle. */
  attached?: boolean
  recovered?: boolean
  sftpRoot?: '/tmp'
  sftpPath: string
  sftpSyncPath?: string
}
export type SerialSessionTab = SessionTabBase & {
  kind: 'serial'
  node?: never
  profileId?: string
  group: string
  options: Readonly<SerialOptions>
}
export type SessionTab = ServerSessionTab | SerialSessionTab

// 终端主题设置（对应 Go 端 models.Theme）。
export interface Theme {
  background: string
  foreground: string
  cursor: string
  selection: string
  bgImage: string
  blurAmount: number
  textShadow: boolean
  shadowBlur: number
  // ANSI 16 色：终端内程序输出（ls / vim / 提示符等）的颜色映射
  black: string
  red: string
  green: string
  yellow: string
  blue: string
  magenta: string
  cyan: string
  white: string
  brightBlack: string
  brightRed: string
  brightGreen: string
  brightYellow: string
  brightBlue: string
  brightMagenta: string
  brightCyan: string
  brightWhite: string
}

// UI 外观（对应 Go 端 models.UIAppearance）：配色种子 + 明暗模式 + 材质。
export type MaterialMode = 'solid' | 'soft' | 'clear'

export interface UIAppearance {
  terminalBackgroundMode?: string
  /** 主题氛围强度 0–100；旧字段 colorIntensity 作为兼容别名保留。 */
  atmosphere?: number
  /** 区域层级差异 0–100。 */
  surfaceSeparation?: number
  /** 材质模式：实色 / 柔和毛玻璃 / 通透毛玻璃。 */
  materialMode?: MaterialMode
  /** @deprecated 使用 atmosphere；旧配置迁移时自动同步。 */
  colorIntensity?: number
  glassEnabled?: boolean
  mode: 'preset' | 'custom' // preset 预设 / custom 自定义
  presetId: string // 预设主题 ID（preset 模式）
  baseTone: 'auto' | 'light' | 'dark' // 明暗模式
  primary: string // custom：主色 / 配色种子（hex）
  secondary: string // custom：辅色（hex）
  uiText: string // custom：界面主文字色（hex；旧字段，仅兼容）
  glassOpacity: number // 应用玻璃表面不透明度（60–100）
  glassBlur: number // 浮层对应用内容的模糊强度（0–60px），不影响原生桌面材质
}

// 字体设置（对应 Go 端 models.Fonts）。
export interface Fonts {
  uiFont: string // UI 字体名（如 Geist Sans / system）
  terminalFont: string // 终端等宽字体名
  terminalFontSize: number // 终端字号（默认 13）
}

// 应用设置（对应 Go 端 models.Settings）。
export interface Settings {
  autoStart?: boolean
  trayIconEnabled?: boolean
  confirmTerminalUpload?: boolean
  confirmCloseTab?: boolean
  confirmCloseApp?: boolean
  smoothAnimations?: boolean

  uiSchema?: number // UI presentation schema; 2 = Geist design system
  logEnabled: boolean
  copyOnSelect: boolean // 终端选中内容自动复制到剪贴板
  webGLEnabled: boolean // 优先 WebGL 渲染
  completionEnabled: boolean // 智能命令补全
  completionNavHotkey: string // 补全导航开/关热键，如 Alt+ArrowDown
  completionPanelLimit: number // 补全面板最多条数，默认 8
  sftpToTerminalSync: boolean // SFTP 目录变化是否同步到终端（发 cd 命令），默认开启
  independentSftp?: boolean
  terminalToSftpSync: boolean // 终端目录变化是否同步到 SFTP 面板，默认开启
  uiScale: number // 界面缩放百分比，默认 100（80–150）
  theme: Theme
  appearance: UIAppearance
  fonts: Fonts
  autoReconnect: boolean // 断开后自动重连，默认开启
  keepAliveEnabled: boolean // 心跳包防终端超时，默认开启
  // 登录 SSH 服务器后是否自动采集系统指标（默认开启）。关闭后连接服务器不会向远端执行任何采集命令。
  sysInfoRealtimeEnabled?: boolean
  sysInfoCollectEnabled: boolean
  localShell: string // 本机终端：darwin zsh|bash；windows powershell|cmd；linux default
  // 启动（解锁）后自动重新连接「上次关闭时仍在打开的服务器」（默认关闭）
  autoLoginLastServer: boolean
  // 上次关闭应用时仍在打开的服务器 ID 列表（按打开顺序，可重复 = 同一服务器开了多个标签）
  lastOpenServers: string[]
  mergeSameTerminals?: boolean
  tabBarPlacement: TabBarPlacement // 会话标签页位置：top 顶栏横向 | side 左侧导航纵向（默认 side）
  settingsPlacement: SettingsPlacement // 设置按钮位置：sidebar 左侧导航栏（默认） | bottom 左下方底栏
  rightClickAction: RightClickAction // 终端鼠标右键行为：menu 打开选项栏（默认）| paste 直接粘贴
  navSectionOrder: NavSectionOrder // 左侧导航区段顺序：nav / sessions / tabs 的排列（默认 "nav,sessions,tabs"）
  terminalColorMode: TerminalColorMode // 终端输出语义着色：off 关 | auto 语义（默认）| vivid 语义 + 数值/路径强调
  debug: DebugSettings // 调试模式（本地控制面，供 AI / 自动化调用）
  logToFile: boolean // 是否把运行日志写入日志文件（默认 false）
  logLevel: LogLevel // 日志级别（默认 info）
  logApiCalls: boolean // 是否记录 MCP / 调试 API 调用明细（默认 false）
  logTraceTabs: string[] // 需要逐条记录会话日志的标签页 clientId 列表（默认 []）
}

// 日志级别（对应 Go 端日志设置 LogLevel）。
export type LogLevel = 'debug' | 'info' | 'warn' | 'error'

// 终端输出语义着色档位（对应 Go 端 Settings.TerminalColorMode）。
// 语义着色只在客户端注入颜色，远端自带 ANSI 颜色（ls --color 等）始终原样显示。
export type TerminalColorMode = 'off' | 'auto' | 'vivid'

// 调试模式设置（对应 Go 端 models.DebugSettings）。
export interface DebugSettings {
  capTerminalRead?: boolean
  capRemoteFsRead?: boolean
  capUiInspect?: boolean
  capConnect?: boolean
  capDisconnect?: boolean
  capTransferCancel?: boolean
  capLocalExec?: boolean
  capCredentialUse?: boolean
  trustedAutomation?: boolean
  auditPersistent?: boolean
  enabled: boolean // 总开关（默认关）
  port: number // HTTP 端口；0 = 自动挑空闲端口
  bindLan: boolean // false: 仅 127.0.0.1；true: 0.0.0.0
  allowEval: boolean // 允许在页面执行 JS（危险）
  allowSecrets: boolean // 允许读取敏感数据
  cdpEnabled: boolean // WebView2 CDP 配置预留
  // ---- 能力位（权限内核，对应 Go 端 internal/debugsrv 的 Capability）----
  capTerminalInput: boolean // terminal.input：向终端写入（默认关）
  capRemoteExec?: boolean
  capRemoteDiagnostics?: boolean
  capServiceRestart?: boolean
  capUiWrite: boolean // ui.write：改 CSS / 令牌 / store / 合成事件（默认关）
  capConfigWrite: boolean // config.write：服务器 / 隧道 / 设置写入（默认关）
  capSecretWrite: boolean // secrets.write：凭据写入（默认关；与明文导出独立）
  capRemoteFsWrite: boolean // fs.remote.write：SFTP 写 / 删（默认关）
  // sudo.credential：用应用里保存的密码执行 sudo -i（默认关；与明文导出独立，且每次执行仍需两段式确认）
  capSudoCredential: boolean
  capLifecycle: boolean // lifecycle：reload / 退出 / 重启（默认关）
  sftpWriteAllowlist: string[] // 远端可写路径前缀白名单（默认空 = 禁止任何写入路径）
}

// 审计记录（对应 Go 端 debugsrv.AuditRecord，用于「AI 记录」页签）。
export interface AuditRecordView {
  id: string
  ts: number // 毫秒时间戳
  source: string // mcp | http | ui
  tool: string
  cap: string // 主要能力位（读类为空）
  args: string // 已脱敏的规范化参数 JSON
  ok: boolean
  error?: string
  durationMs: number
  reversible: boolean
  revertHint?: string
}

// MCP 能力快照（GetCapabilities 的返回）。
export interface CapabilitiesView {
  caps: Record<string, boolean>
  descriptions: Record<string, string>
  labels: Record<string, string>
  requiresConfirm: string[]
  confirmActions: string[]
  sftpWriteAllowlist: string[]
  readAlwaysAllowed: boolean
  confirmNote: string
}

// 会话标签页位置（对应 Go 端 Settings.TabBarPlacement）。
export type TabBarPlacement = 'top' | 'side'

// 设置按钮位置（对应 Go 端 Settings.SettingsPlacement）。
export type SettingsPlacement = 'sidebar' | 'bottom'

// 终端鼠标右键行为（对应 Go 端 Settings.RightClickAction）。
export type RightClickAction = 'menu' | 'paste'

// 左侧导航区段标识（对应 Go 端 models.NavSectionNav 等）。
export type NavSectionKey = 'nav' | 'sessions' | 'tabs'

// 左侧导航区段顺序（对应 Go 端 Settings.NavSectionOrder）：nav / sessions / tabs 三键的排列。
export type NavSectionOrder =
  | 'nav,sessions,tabs'
  | 'nav,tabs,sessions'
  | 'sessions,nav,tabs'
  | 'sessions,tabs,nav'
  | 'tabs,nav,sessions'
  | 'tabs,sessions,nav'

// 本机 Shell 选项（对应 Go 端 localterm.ShellOption）。
export interface LocalShellOption {
  value: string
  label: string
}

// 命令补全候选（对应 Go 端 models.CommandSuggestion）。
export interface CommandSuggestion {
  command: string
  count: number
  source: string // history | dict | screen
}

// 常用凭证（对应 Go 端 models.Credential）。
export interface Credential {
  savedLogin?: SavedLogin | null
  id: string
  name: string
  user: string
  password?: string
  authType: string // 'password' | 'privateKey'
  keyPath?: string
  keyContent?: string
}

// SFTP 远程目录条目（对应 Go 端 models.SFTPEntry）。
export interface SFTPEntry {
  revision?: string
  name: string
  path: string
  isDir: boolean
  size: number
  modTime: number
}

export interface SFTPSkips {
  skipped?: number
  skippedExample?: string
}

// SFTP 传输进度事件（对应 Go 端 models.SFTPTransferEvent）。
export interface SFTPTransferEvent extends SFTPSkips {
  scanning?: boolean
  scanned?: number
  transferId?: string
  sessionId: string
  direction: 'upload' | 'download'
  name: string
  transferred: number
  total: number
  done: boolean
  error?: string
}

// 本机传输记录只包含元数据。
export type TransferStatus = 'done' | 'error' | 'cancelled'

export interface TransferRecord extends SFTPSkips {
  isDir?: boolean
  endpoint?: string
  id: string
  direction: 'upload' | 'download'
  name: string
  size: number // 文件总字节数（0 = 未知）
  transferred: number // 实际传输字节数
  startedAt: number // 毫秒时间戳
  finishedAt: number
  durationMs: number
  avgBytesPerSec: number // 平均速度（字节/秒）
  serverName: string // 会话所属服务器名
  host: string
  remotePath: string // 远端路径（上传为写入目标，下载为来源）
  localPath: string // 本地路径（上传为来源，下载为写入目标）
  status: TransferStatus
  error: string
}

// SSH 连接过程进度事件：每个事件代表一次步骤状态变更或一条步骤内详细日志，
// 前端按 step 聚合日志，支持展开排查卡住原因。
export interface ProgressEvent {
  sessionId: string
  step: string // dns | tcp | auth | pty | ready
  status: string // running | done | error
  log?: string // 追加到该步骤的一条详细日志
  message?: string // 步骤结束/失败时的摘要（错误时用于错误提示）
}

// SSH 隧道信息（对应 Go 端 models.TunnelInfo）。
export interface TunnelInfo {
  id: string
  name: string
  serverId: string
  serverName: string
  serverHost?: string
  listenHost?: string
  mode: string // local | remote | dynamic | reverse-dynamic
  localPort: number
  remoteHost: string
  remotePort: number
  status: string // running | stopped | error
  message?: string
  startedAt: number
}

// SSH 隧道状态事件（对应 Go 端 models.TunnelStatusEvent）。
export interface TunnelStatusEvent {
  id: string
  status: string // running | stopped | error
  message?: string
}

// 系统监控快照。
export interface DiskInfo {
 device?: string
 fsType?: string
 network?: boolean
 uncertain?: boolean
 totalBytes?: number
 usedBytes?: number
  mountPoint: string
  totalGb: number
  usedGb: number
  usagePct: number
}

export interface NetIface {
  name: string
  ip?: string
  rxMbps: number
  txMbps: number
}

export interface TopProcess {
  pid: number
  user: string
  cpu: number
  memory: number
  resident: string
  state: string
  time: string
  command: string
}

export interface SysInfoSnapshot {
  topAvailable?: boolean
  cpuDetail?: Record<string, number>
  load?: number[]
  processes?: TopProcess[]
  swapTotalMb?: number
  swapUsedMb?: number
  memAvailableMb?: number

 diskIncomplete?: boolean
  osName?: string
  architecture?: string
  cpuCount?: number
  sessionId: string
  cpuUsage: number
  memUsedMb: number
  memTotalMb: number
  diskUsage: DiskInfo[]
  netIfaces: NetIface[]
  uptime: string
  collectedAt: number
  error?: string
}

// 安全状态。
export interface SecurityStatus {
  setupRequired?: boolean
  canSkipSetup?: boolean
  recoveryEnabled?: boolean
  recoveryGuideId?: string
  canStoreSecrets?: boolean
  deviceAuthAvailable?: boolean
  quickUnlockAvailable?: boolean
  quickUnlockEnabled?: boolean
  serverMode?: boolean
  devProfile?: boolean
  serialEnabled?: boolean
  initializationError?: string
  unlocked: boolean
  masterPasswordEnabled: boolean
  keyringAvailable: boolean
  needsUnlock: boolean
}

export interface ImportConfigResult {
  servers: number
  credentials: number
  groups: number
}

// ---- Phase 2 增量类型 ----

// 目录同步事件（Shell <-> SFTP 双向联动）
export interface DirSyncEvent {
  sessionId: string
  currentPath: string
  source: string // "terminal" or "sftp"
}

// 缓存目录更新事件（SWR 增量推送）
export interface DirCacheUpdateEvent {
  sessionId: string
  path: string
  entries: SFTPEntry[]
}

// 限速配置
export interface RateLimitConfig {
  enabled: boolean
  bytesPerSec: number // 字节/秒，默认 10MB = 10 * 1024 * 1024
}

// ---- 分屏 (Split Panes) ----

// 分屏方向：row = 左右分屏；column = 上下分屏
export type PaneDirection = 'row' | 'column'

// 分屏相对方向（以锚点格为基准，tab 出现在所指一侧）
export type SplitDirection = 'left' | 'right' | 'up' | 'down'

// 分屏树节点：递归结构，支持任意深度左右/上下嵌套。
// - 非叶子：direction + children（children 非空）
// - 叶子：paneActiveId（该格显示/绑定的标签，可为空 = 空格占位）
export interface PaneNode {
  id: string
  direction: PaneDirection
  children: PaneNode[]
  // —— 叶子专属 ——
  paneActiveId?: string // 该格显示哪个标签
  size?: number // 在父方向中的占比权重（分隔条拖拽调整）
}

// 分屏格在终端容器中的像素矩形（布局引擎由 panes 树 + 容器尺寸推导）。
export interface PaneRect {
  left: number
  top: number
  width: number
  height: number
  paneId: string
}
