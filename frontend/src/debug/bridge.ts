import {errorText} from '../i18n'
// 调试模式：前端桥。
//
// 后端（internal/debugsrv + debug.go）通过 `debug:request` 事件下发操作，这里执行后调用
// Wails 绑定 DebugReply(id, payload) 回包；payload 形如 {"ok":true,"data":...}。
//
// 之所以需要桥：xterm 的缓冲区、滚动位置、DOM 几何只有页面里才知道；后端 API 负责鉴权、
// 会话管理与对外协议，前端桥负责「页面内视角」的能力（读状态 / 输入 / 滚动 / eval）。
import {nextTick} from 'vue'
import type {SplitDirection} from '../types'
import {EventsOn, isDesktop} from '../services/desktop'
import {DebugReply, GetServers} from '../services/backend'
import {buildCommands, runCommand} from '../commands'
import {useSessionsStore} from '../stores/sessions'
import {useServersStore} from '../stores/servers'
import {useSettingsStore} from '../stores/settings'
import {useUIStore} from '../stores/ui'
import {getDebugTerminal, listDebugTerminals, type DebugTerminalEntry} from './registry'
import {handleUIOp} from './ui'
import {debugRevision} from './observation'

interface DebugRequest {
  id: string
  op: string
  args?: Record<string, unknown>
}

const str = (v: unknown, fallback = ''): string => (typeof v === 'string' ? v : fallback)
const num = (v: unknown, fallback = 0): number => {
  const n = Number(v)
  return Number.isFinite(n) ? n : fallback
}

/** 读取缓冲区某段文本行。 */
function readLines(e: DebugTerminalEntry, from: unknown, lines: unknown) {
  const b = e.term.buffer.active
  const total = b.length
  const want = Math.max(1, Math.min(20000, num(lines, 200)))
  let start = Math.max(0, total - want)
  if (typeof from === 'number') {
    start = Math.max(0, Math.min(Math.max(0, total - 1), from))
  } else if (from === 'head') {
    start = 0
  }
  const out: string[] = []
  for (let i = start; i < Math.min(total, start + want); i++) {
    const line = b.getLine(i)
    out.push(line ? line.translateToString(true) : '')
  }
  return {start, total, baseY: b.baseY, viewportY: b.viewportY, count: out.length, lines: out, text: out.join('\n')}
}

/** 终端状态快照：xterm 内部状态 + 容器几何（排障「顶部截断」这类问题全靠这些数字）。 */
function terminalState(e: DebugTerminalEntry) {
  const t = e.term
  const b = t.buffer.active
  const el = e.container()
  const vp = el?.querySelector('.xterm-viewport') as HTMLElement | null
  const sc = el?.querySelector('.xterm-screen') as HTMLElement | null
  const sa = el?.querySelector('.xterm-scroll-area') as HTMLElement | null
  const cv = sc?.querySelector('canvas') as HTMLElement | null
  const cs = vp ? getComputedStyle(vp) : null
  return {
    clientId: e.clientId,
    title: e.title,
    kind: e.kind,
    rows: t.rows,
    cols: t.cols,
    bufferLength: b.length,
    baseY: b.baseY,
    viewportY: b.viewportY,
    cursorX: b.cursorX,
    cursorY: b.cursorY,
    scrollbackOption: t.options.scrollback,
    firstLines: readLines(e, 0, 6).lines,
    visibleText: readLines(e, b.viewportY, t.rows).text,
    // 诊断用聚合字段：回滚是否可达、视口是否在两端（"顶部截断"类问题一眼可判）
    hiddenAbove: b.baseY,
    atTop: b.viewportY === 0,
    atBottom: b.viewportY >= b.baseY,
    scrollable: (() => {
      const vpEl = el?.querySelector('.xterm-viewport') as HTMLElement | null
      return vpEl ? vpEl.scrollHeight > vpEl.clientHeight : null
    })(),
    geometry: el
      ? {
          container: el.clientHeight,
          viewport: vp?.clientHeight ?? null,
          viewportScrollH: vp?.scrollHeight ?? null,
          viewportScrollTop: vp?.scrollTop ?? null,
          screen: sc?.offsetHeight ?? null,
          scrollArea: sa?.offsetHeight ?? null,
          canvasH: cv?.offsetHeight ?? null,
          canvasW: cv?.offsetWidth ?? null,
          insetTop: cs?.top ?? null,
          insetBottom: cs?.bottom ?? null,
        }
      : null,
  }
}

function requireTerminal(id: unknown): DebugTerminalEntry {
  const e = getDebugTerminal(str(id))
  if (!e) throw new Error(`未找到终端: ${str(id) || '(空 id)'}`)
  return e
}

// ---- 应用控制面（M7）：内置命令清单与执行 ----
//
// 命令定义**不在这里**：唯一事实来源是 src/commands.ts 的 buildCommands（App.vue 的命令面板
// 也用它渲染）。这里只负责把清单/执行结果回给调试接口，因此不存在「两处清单漂移」的问题
//（M9 之前 bridge.ts 自己维护了一份同步清单，面板改了这里忘改就会报「未知命令」）。

/** app.commands 的返回形状：面板命令的对外视图（id / 标题 / 分区 / 影响范围）。 */
interface AppCommand {
  id: string
  title: string
  section?: string
  hotkey?: string
  note?: string
}

function listAppCommands(): {count: number; commands: AppCommand[]} {
  const items = buildCommands({sessions: useSessionsStore(), servers: useServersStore(), ui: useUIStore()})
  const commands: AppCommand[] = items.map(({id, title, section, hotkey, note}) => ({id, title, section, hotkey, note}))
  return {count: commands.length, commands}
}

async function runAppCommand(id: string, extra: unknown): Promise<unknown> {
  return runCommand({sessions: useSessionsStore(), servers: useServersStore(), ui: useUIStore()}, id, extra)
}

async function handle(req: DebugRequest): Promise<unknown> {
  if (useSessionsStore().tabs.some(tab => tab.kind === 'serial')) {
    throw new Error('SERIAL_PRIVACY: workspace observation and automation are disabled while serial tabs are present')
  }
  const args = req.args ?? {}

  // ---- UI 观测 / 实验域（M5+M6）：op 形如 ui.*，实现见 debug/ui.ts ----
  // Go 侧（internal/debugsrv/ui.go）负责裁剪 / 截图换算 / 像素差异 / 快照落盘，
  // 这里只执行页面内的读与动作，回包由 installDebugBridge 统一处理。
  if (req.op.startsWith('ui.')) {
    return handleUIOp(req.op, args)
  }

  const sessions = useSessionsStore()
  const ui = useUIStore()

  switch (req.op) {
    case 'tabs.activate': {
      const id = str(args.id).trim()
      if (!sessions.tabs.some(t => t.clientId === id)) throw new Error(`未找到标签: ${id}`)
      sessions.activateTab(id)
      ui.showWorkspace()
      await nextTick()
      return {activeId: sessions.activeId, splitShown: sessions.splitShown}
    }
    case 'panels.set': {
      const panel = str(args.panel).trim()
      if (panel === 'hidden') sessions.sftpVisible = false
      else if (panel === 'sftp' || panel === 'sysinfo' || panel === 'transfers') sessions.showRightPanel(panel)
      else throw new Error('panel 必须为 sftp | sysinfo | transfers | hidden')
      ui.showWorkspace()
      await nextTick()
      return {panel: sessions.rightPanel, visible: sessions.sftpVisible}
    }
    case 'workspace.split': {
      if (args.enabled !== undefined && typeof args.enabled !== 'boolean') throw new Error('enabled 必须为布尔值')
      if (args.enabled === false) sessions.cancelSplit()
      else {
        const sourceId = str(args.sourceId).trim(), targetId = str(args.targetId).trim()
        const direction = str(args.direction).trim() || 'right'
        if (!['left','right','up','down'].includes(direction)) throw new Error('分屏方向无效')
        if (sourceId === targetId || ![sourceId,targetId].every(id => sessions.tabs.some(t => t.clientId === id))) throw new Error('分屏需要两个不同的已有标签')
        sessions.mergeTabsForSplit(sourceId,targetId,direction as SplitDirection)
      }
      ui.showWorkspace()
      await nextTick()
      return {splitShown: sessions.splitShown, panes: sessions.panes}
    }
    case 'state': {
      const settings = useSettingsStore()
      return {
        view: ui.view,
        activeId: sessions.activeId,
        splitShown: sessions.splitShown,
        tabs: sessions.tabs.map((t) => ({
          clientId: t.clientId,
          name: t.serverName,
          status: t.status,
          kind: t.kind,
          sessionId: t.sessionId ?? '',
          sftpPath: t.kind === 'serial' ? '' : t.sftpPath ?? '',
        })),
        terminalIds: listDebugTerminals().map((e) => e.clientId),
        settings: {
          uiScale: settings.uiScale,
          webGLEnabled: settings.webGLEnabled,
          tabBarPlacement: settings.tabBarPlacement,
          mergeSameTerminals: settings.mergeSameTerminals,
          settingsPlacement: settings.settingsPlacement,
          navSectionOrder: settings.navSectionOrder,
          rightClickAction: settings.rightClickAction,
          terminalFontSize: settings.fonts.terminalFontSize,
        },
      }
    }

    case 'tabs':
      return sessions.tabs.map((t) => ({
        clientId: t.clientId,
        name: t.serverName,
        status: t.status,
        kind: t.kind,
        sessionId: t.sessionId ?? '',
        active: t.clientId === sessions.activeId,
      }))

    case 'terminals':
      return listDebugTerminals().map(terminalState)

    case 'terminal.buffer':
      return readLines(requireTerminal(args.id), args.from, args.lines)

    case 'terminal.input': {
      const e = requireTerminal(args.id)
      const b64 = str(args.base64)
      const data = b64 ? atob(b64) : str(args.data)
      if (!data) throw new Error('缺少 data / base64')
      e.write(data, !!b64)
      return {ok: true, bytes: data.length}
    }

    case 'terminal.scroll': {
      const e = requireTerminal(args.id)
      const to = str(args.to, 'bottom')
      const value = num(args.value)
      if (to === 'top') e.term.scrollToTop()
      else if (to === 'bottom') e.term.scrollToBottom()
      else if (to === 'line') e.term.scrollToLine(value)
      else if (to === 'lines') e.term.scrollLines(value)
      else throw new Error(`未知的滚动目标: ${to}（可用 top|bottom|line|lines）`)
      const b = e.term.buffer.active
      return {ok: true, viewportY: b.viewportY, baseY: b.baseY}
    }

    case 'terminal.resize': {
      const e = requireTerminal(args.id)
      const cols = Math.max(2, num(args.cols, e.term.cols))
      const rows = Math.max(1, num(args.rows, e.term.rows))
      e.term.resize(cols, rows)
      return {ok: true, cols: e.term.cols, rows: e.term.rows}
    }

    case 'session.reconnect': {
      const id = str(args.id)
      const tab = sessions.tabs.find(t => t.clientId === id || t.sessionId === id)
      if (!tab) throw new Error(`未找到会话: ${id}`)
      const e = requireTerminal(tab.clientId)
      e.reconnect()
      // Mark synchronously: a backend waiter must not mistake the old
      // connected state for the completion of this reconnect request.
      sessions.setStatus(tab.clientId, 'connecting')
      return {ok: true, sessionId: tab.sessionId || tab.clientId, tabId: tab.clientId, local: tab.kind === 'local', status: tab.status}
    }

    case 'session.describe': {
      const id = str(args.id)
      const tab = sessions.tabs.find(t => t.clientId === id || t.sessionId === id)
      if (!tab) return {sessionId: id, tabId: id, exists: false, tabExists: false, status: 'closed', closeState: 'closed'}
      return {
        sessionId: tab.sessionId || tab.clientId, tabId: tab.clientId, serverId: tab.kind === 'ssh' ? tab.node.id : undefined,
        exists: true, tabExists: true, local: tab.kind === 'local', kind: tab.kind, status: tab.status,
        message: tab.message || '', closeState: sessions.closeRequests[tab.clientId] || 'open',
      }
    }

    case 'tab.open': {
      ui.showWorkspace()
      if (args.local) {
        const tab = sessions.openLocalTab()
        return {ok: true, kind: 'local', local: true, sessionId: tab.clientId, tabId: tab.clientId, status: tab.status}
      }
      // 优先用 serverId：由页面自己去 Go 侧取完整节点，凭据不经过 API 调用方
      let node = args.node as {id?: string; name?: string} | undefined
      const serverId = str(args.serverId)
      if (!node && serverId) {
        const list = (await GetServers()) ?? []
        node = list.find((s) => s.id === serverId)
        if (!node) throw new Error(`未找到服务器: ${serverId}`)
      }
      if (!node || !node.id) throw new Error('tab.open 需要 serverId / node，或 local=true')
      const tab = sessions.openTab(node as never, false)
      return {ok: true, kind: 'ssh', local: false, node: node.id, serverId: node.id, sessionId: tab.clientId, tabId: tab.clientId, status: tab.status}
    }

    case 'tab.close': {
      const id = str(args.id)
      if (!id) throw new Error('缺少 id')
      const tab = sessions.tabs.find(t => t.clientId === id || t.sessionId === id)
      if (!tab) return {ok: true, sessionId: id, tabId: id, status: 'closed', closeState: 'closed', tabExists: false}
      const sessionId = tab.sessionId || tab.clientId
      sessions.closeTab(tab.clientId)
      const exists = sessions.tabs.some(t => t.clientId === tab.clientId)
      return {ok: true, sessionId, tabId: tab.clientId, status: exists ? tab.status : 'closed',
        tabExists: exists, closeState: exists ? sessions.closeRequests[tab.clientId] || 'open' : 'closed'}
    }

    // ---- 应用控制面（M7）：会话 → 服务器节点（建隧道时需要完整节点，只有标签里才有）----
    case 'session.node': {
      const id = str(args.id)
      if (!id) throw new Error('缺少 id')
      const tab = sessions.tabs.find((t) => t.clientId === id || t.sessionId === id)
      if (!tab) throw new Error(`未找到会话: ${id}`)
      if (tab.kind !== 'ssh') throw new Error('本机终端没有可用的服务器节点，无法据此建立 SSH 隧道')
      return tab.node
    }

    // ---- 应用控制面（M7）：内置命令面板的命令清单与执行 ----
    case 'app.commands':
      return listAppCommands()

    case 'app.command':
      return runAppCommand(str(args.id), args.args)

    case 'eval': {
      const js = str(args.js)
      if (!js.trim()) throw new Error('缺少 js')
      // 调试用逃生口：默认由后端开关控制（设置 → 调试模式 → 允许执行 JS）
      let out = (0, eval)(js) // eslint-disable-line no-eval
      if (out && typeof (out as Promise<unknown>).then === 'function') out = await out
      return {result: out === undefined ? null : out}
    }

    default:
      throw new Error(`未知操作: ${req.op}`)
  }
}

let uninstallBridge: (() => void) | undefined

/** 安装前端桥；热更新时同时清理旧事件监听器与心跳。 */
export function installDebugBridge(): void {
  uninstallBridge?.()
  uninstallBridge = undefined
  // Events are broadcast across Wails windows. Until each request is routed to
  // a native window ID, only the main surface may reply to the shared bridge.
  const mode = new URLSearchParams(location.search).get('mode')
  if (mode === 'detached-terminal' || mode === 'detached-sftp') return
  const off = EventsOn('debug:request', async (payload: DebugRequest) => {
    if (!payload || typeof payload.id !== 'string') return
    try {
      const data = await handle(payload)
      await DebugReply(payload.id, JSON.stringify({ok: true, data: data ?? null}))
    } catch (e) {
      const msg = e instanceof Error ? e.message : errorText(e)
      try {
        await DebugReply(payload.id, JSON.stringify({ok: false, error: msg}))
      } catch {
        /* 回包失败时无补救手段，交给后端超时 */
      }
    }
  })
  let heartbeat: ReturnType<typeof setInterval> | undefined
  let sending = false
  if (isDesktop()) {
    const send = async () => {
      if (sending) return
      sending = true
      try { await DebugReply('__heartbeat', JSON.stringify(debugRevision())) } catch { /* shutting down / bridge unavailable */ }
      finally { sending = false }
    }
    void send()
    heartbeat = setInterval(() => { void send() }, 1000)
  }
  uninstallBridge = () => { off(); if (heartbeat !== undefined) clearInterval(heartbeat) }
}

if (import.meta.hot) import.meta.hot.dispose(() => { uninstallBridge?.(); uninstallBridge = undefined })
