<script lang="ts" setup>
import {paneDropTarget} from './panes/drop'
import {ResolveAppClose, GetDesktopSession, OpenSFTPWindow} from './services/backend'
import {openWorkspace} from './services/workspace'
import {isDesktop} from './services/desktop-environment'
import {GetWebSessions} from './services/backend'
import {isWebMode} from './services/web-runtime'
import UpdatePanel from './components/UpdatePanel.vue'
import {checkUpdates} from './services/updates'
import {errorText} from './i18n'

import {t as $t} from './i18n'

import {t} from './i18n'

import {confirmAppClose} from './services/closeConfirmation'
import {EventsOn, WindowClose} from './services/desktop'
import {computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import Icon from './components/Icon.vue'
import {createWorkspaceCollectors, sysInfoService} from './services/sysinfo'
import {useWorkspaceLayout} from './composables/useWorkspaceLayout'
import {usePageMeta} from './composables/usePageMeta'
import {useTransfersStore} from './stores/transfers'
import SftpPanel from './components/SftpPanel.vue'
import SysInfoPanel from './components/SysInfoPanel.vue'
import TransferHistoryPanel from './components/TransferHistoryPanel.vue'
import ServerStatusBar from './components/ServerStatusBar.vue'
import TabBar from './components/TabBar.vue'
import GroupedTerminalBar from './components/GroupedTerminalBar.vue'
import TerminalGroupMenu from './components/TerminalGroupMenu.vue'
import {terminalAddress, terminalName, terminalStatus} from './utils/terminal-groups'
import TerminalView from './components/TerminalView.vue'
import SerialTerminalView from './components/terminal/SerialTerminalView.vue'
import {useSerialProfilesStore} from './stores/serialProfiles'
import {serialParameters} from './utils/serial'
import SplitView from './components/SplitView.vue'
import WidthResizer from './components/WidthResizer.vue'
import {layoutPanes} from './panes/layout'
import type {PaneRect, SplitDirection} from './types'
import QuickConnectPanel from './components/QuickConnectPanel.vue'
import {getStartupSecurityStatus, securityService} from './services/security'
import {getDisplayRect} from './utils/dom'
import {buildCommands} from './commands'
import type {AppCommand} from './commands'
import {useServersStore} from './stores/servers'
import {useSessionsStore} from './stores/sessions'
import {useSettingsStore} from './stores/settings'
import {useUIStore} from './stores/ui'
import {useCommandStore} from './stores/command'
import {useTheme} from './composables/useTheme'
import {useHotkeys} from './composables/useHotkeys'
import {HOTKEYS} from './hotkeys'
import {useToast} from './composables/useToast'
import {Button, Dialog, ToastProvider} from './components/ui'
import CommandPalette from './components/command/CommandPalette.vue'
import ServerList from './components/ServerList.vue'
import SettingsPage from './components/SettingsPage.vue'
import TunnelPage from './components/TunnelPage.vue'
import AppTopBar from './layouts/AppTopBar.vue'
import AppSidebar from './layouts/AppSidebar.vue'
import AppTitleBar from './layouts/AppTitleBar.vue'
import AppUnlock from './layouts/AppUnlock.vue'
import RecoveryCodeDialog from './components/RecoveryCodeDialog.vue'
import RecoveryGuide from './components/RecoveryGuide.vue'
import {securityStatus} from './composables/securityState'
import {dismissGuide, guideDismissed, useRecoveryCode} from './composables/useRecoveryCode'
import AppLayout from './layouts/AppLayout.vue'
import TerminalWorkspace from './views/TerminalWorkspace.vue'
import RecordingStatus from './components/recording/RecordingStatus.vue'
import {useRecordingsStore} from './stores/recordings'
import WorkspaceHome from './views/WorkspaceHome.vue'
import IdleLock from './layouts/IdleLock.vue'
import {idleLocked, useIdleLock, workspaceShielded} from './composables/useIdleLock'

useIdleLock()
const sessions = useSessionsStore()
const ui = useUIStore()
const settings = useSettingsStore()
let appEventDisposers: Array<() => void> = []

const queryParams = typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : null
const detachedMode = ref(queryParams?.get('mode') || '')
const detachedSession = ref(queryParams?.get('session') || '')

const SftpWindow = defineAsyncComponent(() => import('./components/sftp/SftpWindow.vue'))
const fileWindow = detachedMode.value === 'detached-sftp' && queryParams?.get('view') === 'files'
const independentSftp = computed(() => !isWebMode() && settings.independentSftp)

// Restoring a split also restores the previous sidebar state. Keep monitoring
// available, but don't reserve space or mount a second SFTP client in this mode.
watch([independentSftp, () => sessions.sftpVisible, () => sessions.rightPanel], ([independent, visible, panel]) => {
  if (independent && visible && panel === 'sftp') sessions.sftpVisible = false
}, {immediate: true})

function handleExternalUrl(urlString: string) {
  try {
    if (urlString.startsWith('ding-ssh://connect/')) {
      const serverId = urlString.replace('ding-ssh://connect/', '').trim()
      const server = servers.servers.find(s => s.id === serverId)
      if (server) {
        sessions.openTab(server)
        ui.showWorkspace()
        toast.show(t('已连接服务器: ') + (server.name || server.host), {tone: 'info'})
      } else {
        toast.error(t('未找到匹配的服务器 ID: ') + serverId)
      }
      return
    }

    if (urlString.startsWith('ssh://')) {
      const parsed = new URL(urlString)
      const host = parsed.hostname
      const port = Number(parsed.port) || 22
      const user = parsed.username || 'root'
      if (!host) return
      const existing = servers.servers.find(s => s.host === host && (s.port || 22) === port && (s.user || 'root') === user)
      if (existing) {
        sessions.openTab(existing)
      } else {
        sessions.openTab({
          id: 'temp-' + Date.now(),
          name: `${user}@${host}:${port}`,
          host,
          port,
          user,
          group: '',
          authType: 'password',
          bgImage: '',
          blurAmount: 0,
          envVars: {},
        })
      }
      ui.showWorkspace()
      toast.show(t('正在连接外部 URL: ') + `${user}@${host}:${port}`, {tone: 'info'})
    }
  } catch (err) {
    console.error('[App] Failed to parse external URL:', err)
  }
}

function handleImportFile(filePath: string) {
  toast.show(t('检测到配置包: ') + filePath, {tone: 'info'})
  ui.showSettings('migrate')
}

const detachedError = ref('')
async function initializeDetached() {
  if (!detachedMode.value || !detachedSession.value) return
  try {
    const info = await GetDesktopSession(detachedSession.value)
    const scoped = detachedMode.value === 'detached-sftp' && !fileWindow
    const tab = {...info, clientId: info.sessionId, attached: true,
      sftpPath: scoped ? '/tmp' : '/',
      sftpRoot: scoped ? '/tmp' as const : undefined}
    sessions.tabs = [tab]
    sessions.activeId = tab.clientId
    ui.showWorkspace()
  } catch (e) { detachedError.value = errorText(e) }
}

function onWorkspaceAction<T>(name: string, handler: (data: T) => void) {
  return EventsOn<T>(name, data => {
    if (needsUnlock.value === false && !workspaceShielded.value) handler(data)
  })
}

onMounted(() => {
  appEventDisposers = []
  if (detachedMode.value) {
    appEventDisposers.push(EventsOn('settings:appearance', () => { void settings.load() }))
    if (detachedMode.value === 'detached-sftp') return
  }
  appEventDisposers.push(
    onWorkspaceAction('settings:file-transfer', () => {
      if (detachedMode.value) return
      ui.showSettings('general')
      void nextTick(() => document.querySelector('[data-ui="independent-sftp"]')?.scrollIntoView({block: 'center'}))
    }),
    EventsOn('app:confirm-close', async () => {
      const confirmed = !workspaceShielded.value && await confirmAppClose()
      await ResolveAppClose(confirmed)
    }),
    onWorkspaceAction('app:external-url', (url: string) => {
      handleExternalUrl(url)
    }),
    onWorkspaceAction('app:import-file', (path: string) => {
      handleImportFile(path)
    }),
    onWorkspaceAction('menu:new-connection', () => {
      ui.requestNewServer()
    }),
    onWorkspaceAction('menu:quick-connect', () => {
      ui.openTerminalSidebar()
    }),
    onWorkspaceAction('menu:import-config', () => {
      ui.showSettings('migrate')
    }),
    onWorkspaceAction('menu:export-config', () => {
      ui.showSettings('migrate')
    }),
    onWorkspaceAction('menu:reconnect-current', () => {
      window.dispatchEvent(new CustomEvent('terminal:reconnect-active'))
    }),
    onWorkspaceAction('menu:disconnect-current', () => {
      if (sessions.activeId) sessions.closeTab(sessions.activeId)
    }),
    onWorkspaceAction('menu:open-debug', () => {
      ui.showSettings('debug')
    }),
    EventsOn<boolean>('mcp:permission-requested', fromOperation => {
      if (detachedMode.value) return
      toast.show(fromOperation ? t('已生成授权规则草稿') : t('收到客户端权限申请'), {
        key: 'mcp-permission-request', duration: 8000,
        action: {label: t('查看权限申请'), run: () => {
          ui.showSettings('debug')
          void nextTick(() => document.querySelector('[data-ui="debug-permission-requests"]')?.scrollIntoView({block: 'start'}))
        }},
      })
    }),
    onWorkspaceAction('menu:check-updates', () => {
      void checkUpdates(true)
    }),
    onWorkspaceAction('tray:open-session', (sessionId: string) => {
      if (detachedMode.value || !sessionId) return
      if (sessions.openSessionById(sessionId)) {
        ui.showWorkspace()
      }
    }),
    EventsOn('system:did-wake', () => {
      toast.show(t('系统已从休眠唤醒，正在校验连接状态'), {tone: 'info'})
    }),
    EventsOn('system:network-changed', () => {
      toast.show(t('系统网络状态已变更'), {tone: 'info'})
    }),
  )
})

onBeforeUnmount(() => {
  appEventDisposers.forEach(d => d())
  appEventDisposers = []
})

watch(() => settings.smoothAnimations, value => document.documentElement.toggleAttribute('data-smooth-animations', value), {immediate: true})
const servers = useServersStore()
const commandStore = useCommandStore()
const toast = useToast()
const isMacOS = navigator.userAgent.includes('Macintosh')
const isWindows = navigator.userAgent.includes('Windows')
document.documentElement.style.setProperty('--window-titlebar-h', !isWebMode() && (isMacOS || isWindows) ? '32px' : '0px')

// 左侧导航折叠状态：同时把导航宽度写到 <html>，供 Teleport 到 body 的浮层
// （快速连接侧栏、遮罩等）正确定位。
const NAV_COLLAPSED_KEY = 'ding-ssh:nav-collapsed'
// 启动恢复确认框：本次应用启动已提示过（sessionStorage 随进程重启重置）。
const RESTORE_PROMPT_SESSION_KEY = 'ding-ssh:restore-prompt-settled'

function readNavCollapsed(): boolean {
  try {
    return localStorage.getItem(NAV_COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}

const navCollapsed = ref(readNavCollapsed())
// 折叠状态落盘；导航宽度本身由下面的宽度逻辑驱动（--nav-w 见 watchEffect）
watch(navCollapsed, (v) => {
  try {
    localStorage.setItem(NAV_COLLAPSED_KEY, v ? '1' : '0')
  } catch {
    // 存储不可用时忽略：折叠状态仅影响本次会话
  }
})

// 顶栏标签模式下，工作区临时收窄主导航，让会话标签成为主要切换入口。
// 临时状态不写入用户的持久折叠偏好，离开该模式后自然恢复。
const mergedTerminals = computed(() => settings.mergeSameTerminals && !detachedMode.value)
const groupedWorkspace = computed(() => mergedTerminals.value && ui.view === 'workspace' && !!sessions.activeGroup)
const groupMenu = ref<InstanceType<typeof TerminalGroupMenu>>()
const renameId = ref('')
const hoveredTab = ref('')
watch(mergedTerminals, enabled => {
  sessions.setMergeTerminals(enabled)
  renameId.value = ''
}, {immediate: true})
watch(groupedWorkspace, visible => { if (!visible) renameId.value = '' })
const showTopTabs = computed(() => !mergedTerminals.value && settings.tabBarPlacement === 'top' && sessions.tabs.length > 0)
const topTabWorkspace = computed(() => showTopTabs.value && ui.view === 'workspace')
const topWorkspaceNavExpanded = ref(false)
// 切换标签位置时同步主导航；首次载入设置仍保留用户的手动折叠偏好。
watch(() => [settings.loaded, settings.tabBarPlacement] as const, ([loaded, placement], [previouslyLoaded, previousPlacement]) => {
  if (!loaded || !previouslyLoaded || placement === previousPlacement) return
  navCollapsed.value = placement === 'top'
  topWorkspaceNavExpanded.value = false
})
watch(topTabWorkspace, enabled => { if (!enabled) topWorkspaceNavExpanded.value = false })
function setNavCollapsed(collapsed: boolean) {
  if (topTabWorkspace.value) topWorkspaceNavExpanded.value = !collapsed
  else navCollapsed.value = collapsed
}
const effectiveNavCollapsed = computed({
  get: () => topTabWorkspace.value ? !topWorkspaceNavExpanded.value : navCollapsed.value,
  set: setNavCollapsed,
})

const {onSchemeChange} = useTheme(settings)

const needsUnlock = ref<boolean | null>(null)
watch(() => needsUnlock.value === false && !workspaceShielded.value, (ready, _, cleanup) => {
  if (ready && detachedMode.value !== 'detached-terminal') cleanup(useTransfersStore().observe())
})
const needsSetup = ref(false)
const recordings = useRecordingsStore()
let offRecordingScreen: (() => void) | undefined
onMounted(() => {
  if (!isWebMode()) offRecordingScreen = EventsOn<boolean>('recording:screen-lock', locked => { recordings.screenLocked = locked })
})
onBeforeUnmount(() => offRecordingScreen?.())
watch(() => !isWebMode() && needsUnlock.value === false && !workspaceShielded.value && !recordings.screenLocked, (ready, _, cleanup) => {
  if (!ready) {recordings.clear(); return}
  void recordings.refresh()
  const timer = window.setInterval(() => {
    if (sessions.tabs.length) void recordings.refresh()
  }, 1200)
  cleanup(() => {window.clearInterval(timer); recordings.clear()})
})
const initializationError = ref('')
const unlockPassword = ref('')
const unlockError = ref('')
const unlocking = ref(false)

watch(() => sessions.activeId, id => {
  if (id) ui.showWorkspace()
  else if (mergedTerminals.value && ui.view === 'workspace') ui.showHome()
})

const {pageTitle, pageSub} = usePageMeta(() => ui.view)

const onlineCount = computed(() => sessions.tabs.filter(tab => tab.status === 'connected').length)
const onlineNodeCount = computed(() => sessions.tabs.filter(tab => tab.kind !== 'serial' && tab.status === 'connected').length)

const activeConnected = computed(() => {
  const tab = sessions.activeTab
  if (!tab || tab.status !== 'connected' || tab.kind === 'local' || tab.kind === 'serial') return undefined
  return tab
})

const collectors = createWorkspaceCollectors()
watch(() => [
  mergedTerminals.value, settings.sysInfoCollectEnabled, settings.sysInfoRealtimeEnabled,
  sessions.tabs.map(tab => [tab.clientId, tab.status, tab.sessionId, tab.node, tab.kind === 'serial' ? undefined : [tab.connectionGeneration, tab.bindingPending, tab.sshTarget]]),
  servers.servers.slice(),
], () => {
  if (detachedMode.value) return
  void collectors.setSessions(sessions.tabs, mergedTerminals.value, settings.sysInfoCollectEnabled, settings.sysInfoRealtimeEnabled,
    tab => !tab.sshTarget || tab.sshTarget.key === sessions.targetFor(
      servers.servers.find(server => server.id === tab.node.id) ?? tab.node, tab.sshTarget.scopeId).key)
}, {immediate: true})
const activeMetrics = computed(() => collectors.metricsFor(sessions.activeTab, mergedTerminals.value))
const monitorTab = computed(() => sessions.activeTab?.kind !== 'local' && sessions.activeTab?.kind !== 'serial' &&
  (mergedTerminals.value || activeConnected.value) ? sessions.activeTab : undefined)
const contextTab = computed(() => sessions.rightPanel === 'sysinfo' ? monitorTab.value : activeConnected.value)
const updateCollectorVisibility = () => { void collectors.visibilityChanged(activeMetrics.value?.sessionId ?? '') }
watch(() => activeMetrics.value?.sessionId, updateCollectorVisibility, {immediate: true})
onMounted(() => document.addEventListener('visibilitychange', updateCollectorVisibility))
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', updateCollectorVisibility)
  void collectors.setSessions([], false, false, false, () => false)
})

const {shellEl, toolRowEl, resizing, effectiveNavW, navMaxW, effectiveToolW, toolMaxW, toolVisible, NAV_W_MIN, TOOL_W_MIN, onNavResize, onToolResize, onNavDrag, onToolDrag, resetNavWidth, resetToolWidth} = useWorkspaceLayout(effectiveNavCollapsed, contextTab, computed(() => sessions.sftpVisible))

// ---- 分屏：槽位显隐与定位 ----
// 所有标签的 TerminalView 常驻（不随分屏卸载/重挂，避免重连/断会话）。
// 未分屏：仅 activeId 可见（现状 v-show 逻辑）。
// 分屏：仅「当前绑定到某叶子」的标签可见，并按叶子矩形定位。
const terminalViewport = ref<HTMLElement | null>(null)
const terminalArea = ref<HTMLElement | null>(null)
const paneSize = ref({w: 0, h: 0})

function measurePanes() {
  const el = terminalViewport.value
  if (!el) return
  const width = el.clientWidth
  const height = el.clientHeight
  if (width <= 0 || height <= 0) return
  paneSize.value = {w: width, h: height}
  sessions.setPaneViewport(width, height, toolRowEl.value?.clientWidth ?? width)
}

// 分屏 / 右侧工具面板切换会改变终端区宽度，等 DOM 更新后强制重测，避免布局沿用旧尺寸。
watch(
  () => [sessions.splitShown, sessions.sftpVisible] as const,
  async () => {
    await nextTick()
    requestAnimationFrame(() => measurePanes())
  },
)

let paneRO: ResizeObserver | null = null
watch(terminalViewport, el => {
  paneRO?.disconnect()
  paneRO = null
  if (!el) return
  paneRO = new ResizeObserver(measurePanes)
  paneRO.observe(el)
  measurePanes()
}, {flush: 'post'})

onMounted(() => {
  measurePanes()
  // 窗口变窄时按可用空间重新收紧侧栏宽度（存的值保留，窗口变大后自动还原）

})

onBeforeUnmount(() => {
  paneRO?.disconnect()
  paneRO = null

})

/** 分屏布局（叶子 rect + 分隔条），由 App 统一计算供槽位与 SplitView 共用。 */
const paneLayout = computed(() => {
  const panes = sessions.panes
  if (!panes || !sessions.splitShown) return null
  if (sessions.paneZoomed) {
    const leaf = sessions.leafByTabId(sessions.activeId)
    const rect: PaneRect = {paneId: leaf?.id ?? '', left: 0, top: 0, width: paneSize.value.w, height: paneSize.value.h}
    return {leafRects: new Map(leaf ? [[leaf.id, rect]] : []), dividers: [], width: paneSize.value.w, height: paneSize.value.h}
  }
  return layoutPanes(panes, paneSize.value.w, paneSize.value.h)
})
const paneCanvasSize = computed(() => ({
  width: paneLayout.value?.width ?? paneSize.value.w,
  height: paneLayout.value?.height ?? paneSize.value.h,
}))
watch(() => sessions.splitNotice, () => {
  toast.show(t('空间不足，无法继续分屏'), {key: 'split-space'})
})

/** 标签是否应显示：显示分屏时该标签需绑定在某叶子中；否则只有 activeId 可见。 */
function tabVisible(tabId: string): boolean {
  if (!sessions.splitShown || sessions.paneZoomed) return tabId === sessions.activeId
  return sessions.leafByTabId(tabId) !== null
}

/** 该标签所在叶子 id（未显示分屏或不在格中返回 undefined）。 */
function paneIdForTab(tabId: string): string | undefined {
  if (!sessions.splitShown) return undefined
  return sessions.leafByTabId(tabId)?.id
}

/** 槽位定位：未分屏铺满全区域；分屏按叶子矩形（顶部让出格头高度）。 */
const PANE_HEADER_H = 28
const layoutAnimating = ref(false)
const droppedTabId = ref('')
let layoutAnimationTimer: ReturnType<typeof setTimeout> | undefined
let dropHighlightTimer: ReturnType<typeof setTimeout> | undefined
// Only structural changes animate; divider resizing keeps following the pointer directly.
watch(() => JSON.stringify(sessions.panes, (key, value) => key === 'size' ? undefined : value), () => {
  layoutAnimating.value = true
  clearTimeout(layoutAnimationTimer)
  layoutAnimationTimer = setTimeout(() => { layoutAnimating.value = false }, 220)
}, {flush: 'sync'})
onBeforeUnmount(() => { clearTimeout(layoutAnimationTimer); clearTimeout(dropHighlightTimer) })

function slotStyle(tabId: string) {
  if (!sessions.splitShown || !paneLayout.value) return {left: '0px', top: '0px', width: paneSize.value.w + 'px', height: paneSize.value.h + 'px'}
  const leaf = sessions.leafByTabId(tabId)
  if (!leaf) return {display: 'none'}
  const rect = paneLayout.value.leafRects.get(leaf.id)
  if (!rect) return {display: 'none'}
  const headerHeight = mergedTerminals.value ? 0 : PANE_HEADER_H
  return {
    left: rect.left + 'px',
    top: (rect.top + headerHeight) + 'px',
    width: rect.width + 'px',
    height: Math.max(0, rect.height - headerHeight) + 'px',
  }
}

/** 分屏下点击某格终端区域时，同步该格为焦点格（覆盖层已对终端区域穿透）。 */
function onPaneMousedown(tabId: string) {
  if (!sessions.splitShown) return
  const leaf = sessions.leafByTabId(tabId)
  if (leaf) sessions.setFocusedPane(leaf.id)
}

/** Shared target resolution keeps the preview and committed action consistent. */
const removeDropZone = ref('')
const terminalDropPreview = ref<{left: number; top: number; width: number; height: number; valid: boolean; label: string} | null>(null)

function terminalDropTarget(e: DragEvent) {
  const el = terminalArea.value
  const sourceId = sessions.draggingTabId
  if (!el || !sourceId) return null
  const display = getDisplayRect(el)
  if (!display.width || !display.height) return null
  const relativeX = (e.clientX - display.left) / display.width
  const relativeY = (e.clientY - display.top) / display.height
  if (relativeX < 0 || relativeX > 1 || relativeY < 0 || relativeY > 1) return null
  const x = relativeX * paneCanvasSize.value.width
  const y = relativeY * paneCanvasSize.value.height
  let direction: SplitDirection | null
  let paneId = ''
  let rect = {left: 0, top: 0, width: paneSize.value.w, height: paneSize.value.h}
  let targetId: string
  if (sessions.splitShown && paneLayout.value) {
    const target = paneDropTarget(paneLayout.value, x, y)
    if (!target) return null
    paneId = target.paneId
    direction = target.direction
    targetId = sessions.findPane(paneId)?.paneActiveId ?? ''
    rect = paneLayout.value.leafRects.get(paneId)!
  } else {
    const dx = x / rect.width - 0.5
    const dy = y / rect.height - 0.5
    direction = Math.abs(dx) >= Math.abs(dy) ? (dx < 0 ? 'left' : 'right') : (dy < 0 ? 'up' : 'down')
    targetId = sessions.singlePaneSplitTarget(sourceId)
  }
  // Returning a pane to itself never changes its branch or its saved proportions.
  if (!targetId || (paneId && sourceId === targetId)) return null
  if (!sessions.canGroupSplit(sourceId, targetId)) return null
  const replace = mergedTerminals.value && !!sessions.panes && !sessions.leafByTabId(targetId)
  const valid = direction === null || !!sessions.planSplit(sourceId, targetId, direction, false, replace)
  return {sourceId, targetId, paneId, direction, rect, valid, replace}
}

function onTerminalDragOver(e: DragEvent) {
  if (!sessions.draggingTabId) return
  e.preventDefault()
  const target = terminalDropTarget(e)
  if (!target) {
    terminalDropPreview.value = null
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'none'
    return
  }
  const rect = {...target.rect}
  if (target.direction === 'left' || target.direction === 'right') {
    rect.width /= 2
    if (target.direction === 'right') rect.left += rect.width
  } else if (target.direction === 'up' || target.direction === 'down') {
    rect.height /= 2
    if (target.direction === 'down') rect.top += rect.height
  }
  const centerLabel = sessions.leafByTabId(target.sourceId) ? t('交换终端位置') : t('替换此格终端')
  terminalDropPreview.value = {...rect, valid: target.valid,
    label: target.valid ? (target.direction === null ? centerLabel : t(({left: '放到左侧', right: '放到右侧', up: '放到上方', down: '放到下方'})[target.direction])) : t('空间不足，无法继续分屏')}
  if (e.dataTransfer) e.dataTransfer.dropEffect = target.valid ? 'move' : 'none'
}

function onTerminalDragLeave(e: DragEvent) {
  if (e.relatedTarget instanceof Node && terminalArea.value?.contains(e.relatedTarget)) return
  terminalDropPreview.value = null
}

function clearTerminalDrag() {
  terminalDropPreview.value = null
  removeDropZone.value = ''
  sessions.draggingTabId = ''
  sessions.draggingSplitGroup = false
}

function onTerminalDrop(e: DragEvent) {
  if (!sessions.draggingTabId) return
  e.preventDefault()
  const target = terminalDropTarget(e)
  if (target) {
    if (!target.valid) sessions.splitNotice++
    else if (target.replace && target.direction) groupMenu.value?.requestSplit(target.sourceId, target.targetId, target.direction)
    else if (target.paneId) sessions.dropTabOnPane(target.sourceId, target.paneId, target.direction)
    else if (target.direction) sessions.mergeTabsForSplit(target.sourceId, target.targetId, target.direction)
    if (target.valid && !target.replace) {
      droppedTabId.value = target.sourceId
      clearTimeout(dropHighlightTimer)
      dropHighlightTimer = setTimeout(() => { droppedTabId.value = '' }, 650)
    }
  }
  clearTerminalDrag()
}

const showRemoveDrop = computed(() => groupedWorkspace.value && !!sessions.panes &&
  (sessions.draggingSplitGroup || !!sessions.leafByTabId(sessions.draggingTabId)))
const removeDropLabel = computed(() => sessions.draggingSplitGroup ? t('取消分屏（保留终端）') : t('移出分屏 · 保留终端'))
function onRemoveDragOver(event: DragEvent) {
  if (!showRemoveDrop.value) return
  event.preventDefault()
  terminalDropPreview.value = null
  removeDropZone.value = (event.currentTarget as HTMLElement).dataset.groupDrop ?? ''
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
}
function onRemoveDragLeave(event: DragEvent) {
  const zone = event.currentTarget as HTMLElement
  if (zone.dataset.groupDrop !== removeDropZone.value) return
  if (event.relatedTarget instanceof Node && zone.contains(event.relatedTarget)) return
  removeDropZone.value = ''
}
function onRemoveDrop(event: DragEvent) {
  if (!showRemoveDrop.value || (event.currentTarget as HTMLElement).dataset.groupDrop !== removeDropZone.value) return
  event.preventDefault()
  if (sessions.draggingSplitGroup) sessions.cancelSplit()
  else sessions.detachTabFromSplit(sessions.draggingTabId)
  clearTerminalDrag()
}
function cancelDragOnEscape(event: KeyboardEvent) {
  if (event.key === 'Escape' && (sessions.draggingTabId || sessions.draggingSplitGroup)) clearTerminalDrag()
}
onMounted(() => {
  window.addEventListener('dragend', clearTerminalDrag)
  window.addEventListener('blur', clearTerminalDrag)
  window.addEventListener('keydown', cancelDragOnEscape)
})
onBeforeUnmount(() => {
  window.removeEventListener('dragend', clearTerminalDrag)
  window.removeEventListener('blur', clearTerminalDrag)
  window.removeEventListener('keydown', cancelDragOnEscape)
})
watch(mergedTerminals, clearTerminalDrag)
watch(() => ui.view, clearTerminalDrag)

const commands = computed<AppCommand[]>(() => {
  const available = buildCommands({sessions, servers, ui, openSftp: independentSftp.value ? () => handleTogglePanel('sftp') : undefined, serialProfiles: useSerialProfilesStore()})
  if (!mergedTerminals.value) return available
  return [...available, ...sessions.tabs.map<AppCommand>(tab => ({
    id: 'terminal-' + tab.clientId,
    title: `${tab.serverName} / ${terminalName(tab)}`,
    subtitle: `${terminalAddress(tab)} · ${terminalStatus(tab)}`,
    section: t('会话'),
    cap: '', confirm: false, note: t('切换会话'),
    run: () => {
      if (sessions.tabs.some(item => item.clientId === tab.clientId)) selectSession(tab.clientId)
      return {ok: true, view: ui.view}
    },
  }))]
})

function openCmd() {
  ui.openCommandPalette()
}

function closeCmd() {
  ui.closeCommandPalette()
}

async function runCmd(command: AppCommand) {
  try {
    await command.run()
    commandStore.record(command.id)
  } catch (error) {
    console.error(`[command] ${command.id} failed`, error)
    toast.error(t("命令执行失败"), error instanceof Error ? error.message : errorText(error), `command:${command.id}`)
  }
}

const hotkeyById = (id: string) => {
  const definition = HOTKEYS.find((item) => item.id === id)
  if (!definition) throw new Error(`Missing hotkey definition: ${id}`)
  return definition
}

const closeTabShortcut = {
  ...hotkeyById('close-tab'),
  enabled: () => needsUnlock.value === false && !workspaceShielded.value && ui.view === 'workspace' && !!sessions.activeId,
  run(event: KeyboardEvent) {
    event.preventDefault()
    if (!event.repeat) sessions.closeTab(sessions.activeId)
  },
}

useHotkeys(detachedMode.value ? [
  {...hotkeyById('close-tab'), keys: 'Mod+W', run: event => { event.preventDefault(); void WindowClose() }},
] : [
  {...hotkeyById('command-palette'), enabled: () => needsUnlock.value === false, run: (event) => { event.preventDefault(); ui.cmdOpen ? closeCmd() : openCmd() }},
  {...hotkeyById('close-overlay'), run: () => { closeCmd(); ui.closeTerminalSidebar() }},
  closeTabShortcut,
  // Desktop macOS reserves Command+W for the focused native window.
  ...(isWebMode() && closeTabShortcut.keys !== 'Mod+W' ? [{...closeTabShortcut, keys: 'Mod+W'}] : []),
  ...Array.from({length: 9}, (_, index) => ({
    ...hotkeyById(`switch-tab-${index + 1}`),
    enabled: () => sessions.tabs.length > index,
    run: (event: KeyboardEvent) => { event.preventDefault(); selectSession(sessions.tabs[index].clientId) },
  })),
  {...hotkeyById('toggle-sidebar'), enabled: () => needsUnlock.value === false, run: (event) => { event.preventDefault(); effectiveNavCollapsed.value = !effectiveNavCollapsed.value }},
  {
    ...hotkeyById('toggle-context'),
    enabled: () => ui.view === 'workspace' && !!activeConnected.value,
    run(event) {
      event.preventDefault()
      if (independentSftp.value) handleTogglePanel('sftp')
      else sessions.sftpVisible = !sessions.sftpVisible
    },
  },
])

// ---- 启动时恢复「上次关闭时仍在打开的服务器」 ----
// 工作区标签增删时（防抖）把当前打开的服务器 ID 写入设置；下次启动根据开关提示并恢复。
// restoreSettled 在启动恢复决策落定前为 false：避免启动瞬间（尚未提示）把历史列表误清空。
let restoreSettled = false
let lastServersSyncTimer: ReturnType<typeof setTimeout> | null = null

/** 当前打开的 SSH 服务器标签对应的节点 ID（保持标签顺序，重复标签 = 重复 ID）。 */
function currentOpenServerIds(): string[] {
  const ids: string[] = []
  for (const t of sessions.tabs) {
    if (t.kind === 'ssh' && t.node?.id) ids.push(t.node.id)
  }
  return ids
}

function sameIds(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false
  return true
}

/** 标签增删 → 防抖写入「上次打开的服务器列表」。 */
function scheduleSyncOpenServers() {
  if (!settings.loaded || !restoreSettled) return
  if (lastServersSyncTimer !== null) clearTimeout(lastServersSyncTimer)
  lastServersSyncTimer = setTimeout(() => {
    lastServersSyncTimer = null
    void syncOpenServers()
  }, 600)
}

async function syncOpenServers() {
  const ids = currentOpenServerIds()
  if (sameIds(ids, settings.lastOpenServers)) return
  await settings.setLastOpenServers(ids)
}

watch(() => sessions.tabs, scheduleSyncOpenServers, {deep: true})

const restorePromptVisible = ref(false)
const restorePromptCount = ref(0)

/**
 * 启动（或解锁）完成后调用：开关开启且有可恢复的服务器时弹确认框。
 * 已删除的服务器静默跳过；无任何可恢复项则不提示。
 * sessionStorage 标记保证「每次应用启动只提示一次」：开发时 HMR / 页面刷新不重复弹。
 */
async function maybeRestoreLastServers() {
  restoreSettled = true
  if (lastServersSyncTimer !== null) {
    clearTimeout(lastServersSyncTimer)
    lastServersSyncTimer = null
  }
  if (isWebMode()) {
    const webSessions = await GetWebSessions()
    if (mergedTerminals.value) {
      // A reloaded page can choose a different source from the unbound sessions.
      // Retire the previous page's collectors before attaching those sessions.
      await Promise.allSettled(webSessions.filter(session => session.kind !== 'local')
        .map(session => sysInfoService.stop(session.sessionId)))
    }
    for (const session of webSessions) {
      if (sessions.tabs.some(tab => tab.sessionId === session.sessionId)) continue
      const node = session.node ?? servers.servers.find(server => server.host === session.host && server.user === session.user)
      if (session.kind !== 'local' && !node) continue
      const saved = node && servers.servers.find(server => server.id === node.id)
      // Web metadata is redacted. The original credentials and resolved jump
      // targets of an attached connection cannot be reconstructed safely.
      const isolated = !session.node || !saved || !!node?.jumpServerIds?.length || !!node?.jumpServerMode
      const target = node && sessions.targetFor(node, session.sessionId, isolated)
      const tab = session.kind === 'local' ? sessions.openLocalTab(session.serverName, session.sessionId)
        : sessions.openTab(saved ?? node!, true, target, session.sessionId)
      tab.bindingPending = true
      tab.sessionId = session.sessionId
      tab.serverName = session.serverName
      tab.status = 'connected'
      sessions.activateTab(tab.clientId)
    }
    if (sessions.tabs.length) ui.showWorkspace()
    return
  }
  if (isDesktop()) {
    try {
      stopWorkspace = await openWorkspace(sessions, servers.servers, canRestore)
    } catch (error) {
      if (canRestore()) toast.error(t('恢复工作区失败'), errorText(error))
    }
    if (!canRestore()) {
      afterUnlock(maybeRestoreLastServers)
      return
    }
    if (!stopWorkspace) return
    if (sessions.tabs.length) {
      ui.showWorkspace()
      scheduleSyncOpenServers()
      return
    }
  }
  if (!settings.loaded || !settings.autoLoginLastServer) return
  try {
    if (sessionStorage.getItem(RESTORE_PROMPT_SESSION_KEY) === '1') return
  } catch {
    /* 存储不可用时忽略：本次仍提示 */
  }
  const ids = settings.lastOpenServers
  if (!ids.length) return
  const recoverable = ids.filter((id) => servers.servers.some((s) => s.id === id))
  if (!recoverable.length) return
  restorePromptCount.value = recoverable.length
  restorePromptVisible.value = true
}

/** 用户确认：按上次顺序逐个重新打开并连接（TerminalView 挂载即自动连接）。 */
function confirmRestore() {
  restorePromptVisible.value = false
  markRestorePromptSettled()
  ui.showWorkspace()
  for (const id of settings.lastOpenServers) {
    const node = servers.servers.find((s) => s.id === id)
    if (node) sessions.openTab(node).restored = true
  }
}

/** 用户取消：本次不恢复（历史列表保留，下次启动仍会提示）。 */
function cancelRestore() {
  restorePromptVisible.value = false
  markRestorePromptSettled()
}

/** 标记本次启动已处理过恢复提示（下次应用进程启动时自动重置）。 */
function markRestorePromptSettled() {
  try {
    sessionStorage.setItem(RESTORE_PROMPT_SESSION_KEY, '1')
  } catch {
    /* 存储不可用时忽略 */
  }
}

let stopWorkspace: (() => void) | undefined
let disposedWorkspace = false
onBeforeUnmount(() => {
  disposedWorkspace = true
  stopWorkspace?.()
})

function canRestore() {
  return !disposedWorkspace && !workspaceShielded.value && needsUnlock.value === false
}

function afterUnlock(initialize: () => Promise<void>) {
  if (disposedWorkspace) return
  if (canRestore()) return initialize()
  const stop = watch(canRestore, ready => {
    if (ready) { stop(); void initialize() }
  })
  stopWorkspace = stop
}

async function loadUnlockedWorkspace(serialEnabled?: boolean) {
  await settings.load()
  const loading = [servers.load()]
  if (serialEnabled && !detachedMode.value && !isWebMode()) loading.push(useSerialProfilesStore().init())
  await Promise.allSettled(loading)
  await afterUnlock(detachedMode.value ? initializeDetached : maybeRestoreLastServers)
}

const recoveryCode = useRecoveryCode(() => {
  if (!idleLocked.value && needsUnlock.value) void checkStartup(false)
})
const recoveryGuide = ref(false)
function needsRecoveryGuide() {
  const st = securityStatus.value
  if (detachedMode.value || !st?.masterPasswordEnabled || st.recoveryEnabled !== false) return false
  return !guideDismissed(st.recoveryGuideId)
}

async function finishGuide(code?: string) {
  dismissGuide(securityStatus.value?.recoveryGuideId)
  if (code) await showCode(code)
  recoveryGuide.value = false
  if (!code) await checkStartup(false)
}

async function showCode(code: string) {
  // Capture the issuing profile revision before observing subsequent changes.
  securityStatus.value = await getStartupSecurityStatus()
  needsSetup.value = false
  recoveryCode.value = code
}

async function finishRecovery() {
  recoveryCode.value = ''
  if (needsUnlock.value) await checkStartup(false)
}

async function checkStartup(offerGuide = true) {
  const st = await getStartupSecurityStatus()
  if (disposedWorkspace || needsUnlock.value === false) return
  securityStatus.value = st
  initializationError.value = st.initializationError ?? ''
  needsSetup.value = !!st.setupRequired && !initializationError.value
  if (needsSetup.value || !st.unlocked || st.needsUnlock || initializationError.value) {
    needsUnlock.value = true
    return
  }
  if (offerGuide && needsRecoveryGuide()) {
    needsUnlock.value = true
    recoveryGuide.value = true
    return
  }
  needsUnlock.value = false
  await loadUnlockedWorkspace(st.serialEnabled)
}

onMounted(async () => {
  appEventDisposers.push(EventsOn('security:changed', () => {
    // Never let a broadcast bypass the one-time recovery code acknowledgement.
    if (unlocking.value) return
    if (needsUnlock.value && !recoveryCode.value && !recoveryGuide.value) void checkStartup()
    else void securityService.getStatus().then(st => { securityStatus.value = st }).catch(() => {})
  }))
  await checkStartup()
  window.matchMedia?.('(prefers-color-scheme: light)').addEventListener?.('change', onSchemeChange)
})

// Reloads while idle-locked use the shared native lock. Other windows may also unlock it.
watch(idleLocked, async (locked, wasLocked) => {
  if (locked || !wasLocked || unlocking.value || !needsUnlock.value || needsSetup.value ||
      recoveryCode.value || recoveryGuide.value) return
  await checkStartup()
})

async function doUnlock(action: 'password' | 'quick' | 'skip' | 'reset' = 'password', code = '', next = '') {
  if (initializationError.value || unlocking.value || (action === 'password' && !unlockPassword.value)) return
  unlockError.value = ''
  unlocking.value = true
  try {
    if (action === 'reset') await showCode(await securityService.resetWithRecoveryCode(code, next))
    else if (action === 'quick') await securityService.quickUnlock()
    else if (action === 'skip') await securityService.skipMasterSetup()
    else if (needsSetup.value) await showCode(await securityService.enableWithRecovery(unlockPassword.value))
    else await securityService.unlock(unlockPassword.value)
    unlockPassword.value = ''
    if (recoveryCode.value) return
    await checkStartup()
    if (needsUnlock.value && !recoveryGuide.value) unlockError.value = t('请先解锁主密码')
  } catch (e) {
    unlockError.value = errorText(e)
  } finally {
    unlocking.value = false
  }
}

async function resetWhileIdle(code: string, password: string) {
  // The native idle-lock event may unmount IdleLock before the RPC returns.
  await showCode(await securityService.resetWithRecoveryCode(code, password))
  recoveryGuide.value = false
}

function handleTogglePanel(panel: 'sftp' | 'sysinfo' | 'transfers') {
  if (panel === 'sftp' && independentSftp.value) {
    const tab = activeConnected.value
    if (!tab?.sessionId) {
      toast.error(t('SFTP 需要已连接的远端会话'))
      return
    }
    void OpenSFTPWindow(tab.sessionId, tab.serverName + ' · SFTP')
      .catch(e => toast.error(t('打开 SFTP 窗口失败'), errorText(e)))
    return
  }
  if (!sessions.sftpVisible) {
    sessions.sftpVisible = true
    sessions.rightPanel = panel
  } else if (sessions.rightPanel === panel) {
    sessions.sftpVisible = false
  } else {
    sessions.rightPanel = panel
  }
}

/** 从任意页面通过全局会话切换器返回并激活指定终端。 */
function selectSession(clientId: string) {
  ui.showWorkspace()
  sessions.activateTab(clientId)
}

onBeforeUnmount(() => {
  window.matchMedia?.('(prefers-color-scheme: light)').removeEventListener?.('change', onSchemeChange)
})
</script>

<template>
  <IdleLock v-if="idleLocked" :on-recover="resetWhileIdle" />
  <Teleport v-else-if="workspaceShielded" to="body">
    <div class="fixed inset-0 z-[2147483647] bg-slate-950" />
  </Teleport>
  <RecoveryCodeDialog v-if="recoveryCode && !idleLocked" :code="recoveryCode" @done="finishRecovery" />
  <RecoveryGuide v-else-if="recoveryGuide && !idleLocked" @done="finishGuide" />
  <UpdatePanel v-if="!isWebMode() && detachedMode !== 'detached-sftp'" :suppressed="needsUnlock !== false || workspaceShielded" />
  <div class="app-shell" :class="{'smooth-animations': settings.smoothAnimations, 'platform-macos': isMacOS, 'platform-windows': isWindows}" :style="{zoom: (settings.uiScale || 100) / 100}" data-ui="app" :data-view="ui.view">
    <AppTitleBar v-if="!isWebMode() && (isMacOS || isWindows)" :windows="isWindows" :online-count="onlineNodeCount" />

    <div v-if="needsUnlock === null || (needsUnlock && (idleLocked || recoveryCode || recoveryGuide))" aria-busy="true" />
    <AppUnlock v-else-if="needsUnlock" :setup-required="needsSetup" v-model="unlockPassword" :unlocking="unlocking" :error="unlockError" :initialization-error="initializationError" :status="securityStatus"
      @submit="doUnlock()" @skip="doUnlock('skip')" @quick="doUnlock('quick')"
      @reset="(code, next) => doUnlock('reset', code, next)" @clear-error="unlockError = ''" />
    <div v-else-if="detachedError" class="p-6 text-danger" role="alert">{{ detachedError }}</div>
    <!-- 独立终端窗口模式 -->
    <div v-else-if="detachedMode === 'detached-terminal'" class="detached-workspace detached-terminal">
      <div v-for="tab in sessions.tabs" :key="tab.clientId" class="flex-1 w-full h-full min-h-0 flex flex-col">
        <TerminalView class="min-h-0 flex-1" v-if="tab.kind !== 'serial' && (tab.clientId === detachedSession || tab.sessionId === detachedSession)" :tab="tab" />
        <footer v-if="!workspaceShielded && recordings.get(tab)" class="status-bar">
          <RecordingStatus :tab="tab" :show-playback="false" />
        </footer>
      </div>
    </div>

    <!-- 独立 SFTP 窗口模式 -->
    <div v-else-if="detachedMode === 'detached-sftp'" class="detached-workspace detached-sftp">
      <SftpWindow v-if="fileWindow && sessions.activeTab && sessions.activeTab.kind !== 'serial'" :tab="sessions.activeTab" />
      <SftpPanel v-else-if="sessions.activeTab && sessions.activeTab.kind !== 'serial'" :tab="sessions.activeTab" class="flex-1 w-full h-full min-h-0" />
    </div>

    <!-- 主壳 -->
    <AppLayout
      v-else
      ref="shellEl"
      class="shell"
      :collapsed="effectiveNavCollapsed"
      :resizing="resizing"
    >
      <template #sidebar>
        <AppSidebar v-model:collapsed="effectiveNavCollapsed" :online-count="onlineCount" />
      </template>

      <!-- 导航宽度分隔条：拖动改宽度，双击复位；折叠态与快速连接面板打开时不显示 -->
      <template #resizer>
      <WidthResizer
        v-if="!effectiveNavCollapsed && !ui.terminalSidebarOpen"
        side="left"
        :inset="`calc(${effectiveNavW}px - 4px)`"
        :width="effectiveNavW"
        :min="NAV_W_MIN"
        :max="navMaxW"
        :label="$t('导航栏')"
        @resize="onNavResize"
        @drag="onNavDrag"
        @reset="resetNavWidth"
      />
      </template>

      <template #topbar>
        <!-- 顶栏模式：工作区会话标签优先于工具栏，工具栏不再重复会话名和状态。 -->
        <TabBar v-if="showTopTabs" />
        <GroupedTerminalBar v-if="groupedWorkspace && sessions.activeTab && sessions.activeGroup"
          :tab="sessions.activeTab" :tabs="sessions.activeGroup.tabs" :nav-collapsed="effectiveNavCollapsed" :rename-id="renameId"
          @command="openCmd" @toggle-panel="handleTogglePanel" @expand-nav="effectiveNavCollapsed = false"
          :show-remove-drop="showRemoveDrop" :strip-drop-active="removeDropZone === 'strip'"
          @add="groupMenu?.addTerminal($event)" @rename="renameId = $event"
          @remove-drag-over="onRemoveDragOver" @remove-drag-leave="onRemoveDragLeave" @remove-drop="onRemoveDrop" />
        <AppTopBar v-else
          :merged="mergedTerminals"
          :title="pageTitle"
          :subtitle="topTabWorkspace ? '' : pageSub"
          :nav-collapsed="effectiveNavCollapsed"
          :workspace="ui.view === 'workspace'"
          :show-session-context="mergedTerminals || settings.tabBarPlacement === 'side'"
          :online-count="onlineCount"
          :context-visible="sessions.sftpVisible"
          :independent-sftp="independentSftp"
          :tab="sessions.activeTab"
          :session-tabs="sessions.tabs"
          :right-panel="sessions.rightPanel"
          @expand-nav="effectiveNavCollapsed = false"
          @command="openCmd"
          @toggle-context="handleTogglePanel('sftp')"
          @toggle-panel="handleTogglePanel"
          @select-session="selectSession"
        />
      </template>

      <div class="flex-1 min-h-0 flex">
          <section class="flex-1 min-w-0 min-h-0 overflow-hidden flex flex-col" data-ui="main">
            <ServerList v-show="ui.view === 'servers'" />
            <SettingsPage v-show="ui.view === 'settings'" />
            <TunnelPage v-show="ui.view === 'tunnel'" />

                  <WorkspaceHome
                    v-show="ui.view === 'home' || (ui.view === 'workspace' && !sessions.tabs.length)"
                    @quick-connect="ui.openTerminalSidebar()"
                    @manage-servers="ui.showServers()"
                  />
            <TerminalWorkspace :active="ui.view === 'workspace' && sessions.tabs.length > 0">
              <div ref="toolRowEl" class="flex-1 min-h-0 flex relative">
                <div ref="terminalViewport" class="flex-1 min-w-0 min-h-0 overflow-auto relative terminal-bg" data-ui="terminal">
                <div
                  ref="terminalArea"
                  class="relative terminal-drop"
                  :data-group-drop="mergedTerminals ? 'canvas' : undefined"
                  :class="{'pane-layout-animating': layoutAnimating}"
                  :style="{width: paneCanvasSize.width + 'px', height: paneCanvasSize.height + 'px'}"
                  @dragover="onTerminalDragOver"
                  @dragleave="onTerminalDragLeave"
                  @drop="onTerminalDrop"
                >
                  <!-- 终端槽位：所有标签的 TerminalView 常驻；分屏时按叶子 rect 摆位 -->
                  <template v-for="tab in sessions.tabs" :key="tab.clientId">
                    <div
                      v-show="tabVisible(tab.clientId)"
                      class="terminal-slot"
                      :id="mergedTerminals ? 'terminal-panel-' + tab.clientId : undefined"
                      :role="mergedTerminals ? 'tabpanel' : undefined"
                      :data-tab-id="tab.clientId"
                      :data-state="tab.status"
                      :class="{split: !!paneIdForTab(tab.clientId), 'pane-drop-landed': droppedTabId === tab.clientId}"
                      :style="slotStyle(tab.clientId)"
                      @mousedown="onPaneMousedown(tab.clientId)"
                      @pointerenter="hoveredTab = tab.clientId" @pointerleave="hoveredTab = ''"
                    >
                      <SerialTerminalView v-if="tab.kind === 'serial'" :tab="tab" :pane-id="paneIdForTab(tab.clientId)" />
                      <TerminalView v-else :tab="tab" :pane-id="paneIdForTab(tab.clientId)" />
                    </div>
                  </template>

                  <!-- 分屏覆盖层：格头 + 分隔条 + 拖放热区 -->
                  <SplitView v-if="sessions.splitShown" :layout="paneLayout!" :floating="mergedTerminals" :hovered-tab="hoveredTab" />
                  <Transition name="pane-preview">
                  <div v-if="terminalDropPreview" class="pane-drop-preview" :class="{'is-blocked': !terminalDropPreview.valid}"
                    :style="{left: terminalDropPreview.left + 'px', top: terminalDropPreview.top + 'px', width: terminalDropPreview.width + 'px', height: terminalDropPreview.height + 'px'}"
                    role="status"><span>{{ terminalDropPreview.label }}</span></div>
                  </Transition>
                </div>
                </div>

                <SftpPanel
                  v-if="activeConnected && sessions.sftpVisible && !independentSftp"
                  v-show="sessions.rightPanel === 'sftp'"
                  :key="activeConnected.clientId"
                  :tab="activeConnected"
                />
                <SysInfoPanel
                  v-if="monitorTab && sessions.sftpVisible && sessions.rightPanel === 'sysinfo'"
                  :tab="monitorTab" :metrics="activeMetrics"
                />
                <!-- 传输记录：上传 / 下载历史（下载可从记录里直接打开本地文件夹）。
                     与 SFTP 面板同为常驻挂载 + v-show 切换，避免切换页签时重建面板
                     （重建会丢掉「进行中的传输」进度行）。 -->
                <TransferHistoryPanel
                  v-if="activeConnected && sessions.sftpVisible"
                  v-show="sessions.rightPanel === 'transfers'"
                />

                <!-- 右侧面板宽度分隔条：SFTP / 看板 / 传输记录 共用一个宽度 -->
                <WidthResizer
                  v-if="toolVisible && !ui.terminalSidebarOpen"
                  side="right"
                  :inset="`calc(${effectiveToolW}px - 4px)`"
                  :width="effectiveToolW"
                  :min="TOOL_W_MIN"
                  :max="toolMaxW"
                  :label="$t('右侧面板')"
                  @resize="onToolResize"
                  @drag="onToolDrag"
                  @reset="resetToolWidth"
                />
              </div>
            </TerminalWorkspace>
          </section>
      </div>

      <template #statusbar>
        <div class="workspace-status" :data-group-drop="showRemoveDrop ? 'statusbar' : undefined"
          @dragover="onRemoveDragOver" @dragleave="onRemoveDragLeave" @drop="onRemoveDrop">
        <footer v-if="sessions.activeTab?.kind === 'serial'" class="status-bar flex items-center gap-2 px-3" data-ui="statusbar">
          <Icon name="terminal" :size="13" />
          <span>{{ $t(sessions.activeTab.status === 'connected' ? '串口已打开' : sessions.activeTab.status === 'connecting' ? '正在打开串口' : '串口已断开') }}</span>
          <span class="font-mono truncate">{{ serialParameters(sessions.activeTab.options) }}</span>
          <RecordingStatus v-if="!workspaceShielded && ui.view === 'workspace'" :tab="sessions.activeTab" />
        </footer>
        <ServerStatusBar v-else :tab="sessions.activeTab" :metrics="activeMetrics">
          <RecordingStatus v-if="!workspaceShielded && ui.view === 'workspace'" :tab="sessions.activeTab" />
        </ServerStatusBar>
        <div v-if="showRemoveDrop" class="remove-drop" :class="{active: removeDropZone === 'statusbar'}"
          role="status">{{ removeDropLabel }}</div>
        </div>
      </template>
    </AppLayout>

    <TerminalGroupMenu v-if="mergedTerminals && needsUnlock === false" ref="groupMenu" @rename="renameId = $event" />
    <QuickConnectPanel v-if="needsUnlock === false && detachedMode !== 'detached-sftp'" />

    <!-- 启动恢复确认框 -->
    <Dialog :close-on-overlay="false" :close-on-escape="false" :show-close="false" v-model="restorePromptVisible" :title="$t('恢复上次的会话')" :width="460" @close="cancelRestore">
      <p class="text-[12.5px] text-mist leading-relaxed">{{ $t('检测到上次关闭应用时有') }} {{ restorePromptCount }} {{ $t('台服务器仍在连接，是否自动重新连接？') }}</p>
      <template #footer>
        <Button variant="ghost" size="sm" @click="cancelRestore">{{ $t('取消') }}</Button>
        <Button variant="primary" size="sm" @click="confirmRestore">{{ $t('自动连接') }}</Button>
      </template>
    </Dialog>

    <CommandPalette v-if="needsUnlock === false"
      v-model="ui.cmdOpen"
      :commands="commands"
      :recent-ids="commandStore.recentIds"
      @close="closeCmd"
      @run="runCmd"
      @edit-server="ui.requestEditServer($event)"
      @duplicate-server="ui.requestDuplicateServer($event)"
      @clear-recent="commandStore.clear()"
    />
    <ToastProvider :top="fileWindow" />
  </div>
</template>

<style scoped>
.workspace-status { position:relative; flex-shrink:0; }
.remove-drop { position:absolute; inset:0; display:grid; place-items:center; pointer-events:none; background:var(--toolbar-bg); border:1px dashed var(--primary-border); color:var(--foreground); font-size:12px; }
.remove-drop.active { background:var(--hover-strong); border-color:var(--primary); }
</style>
