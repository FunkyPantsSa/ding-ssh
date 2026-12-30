<script setup lang="ts">
import {t as $t} from '../i18n'

import {nextTick, onBeforeUnmount, onMounted, ref} from 'vue'
import Icon from '@/components/Icon.vue'
import {Button} from '@/components/ui'
import {isWebMode, logoutWeb} from '../services/web-runtime'
import {useMenuKeyboard} from '../composables/useMenuKeyboard'
import {useMenuPlacement} from '../composables/useMenuPlacement'
import {getDisplayRect} from '../utils/dom'
import {terminalAddress, terminalName} from '../utils/terminal-groups'
import {serialParameters} from '../utils/serial'
import type {SessionTab} from '@/types'

const props = withDefaults(defineProps<{
  title: string
  subtitle: string
  navCollapsed: boolean
  workspace: boolean
  onlineCount: number
  contextVisible: boolean
  independentSftp?: boolean
  tab?: SessionTab
  sessionTabs: SessionTab[]
  showSessionContext?: boolean
  merged?: boolean
  rightPanel?: string
}>(), {sessionTabs: () => [], showSessionContext: true})
const emit = defineEmits<{
  expandNav: []
  command: []
  toggleContext: []
  togglePanel: [panel: 'sftp' | 'sysinfo' | 'transfers']
  selectSession: [clientId: string]
}>()

const sessionSwitcherRoot = ref<HTMLElement | null>(null)
const sessionSwitcherTrigger = ref<HTMLButtonElement | null>(null)
const sessionSwitcherMenuOpen = ref(false)
const {menuEl: sessionMenuEl, menuStyle: sessionMenuStyle, place: placeSessionMenu} = useMenuPlacement()

function closeSessionMenu() {
  sessionSwitcherMenuOpen.value = false
}

const {onKeydown: onSessionMenuKeydown, focusAt: focusSessionMenuItem} = useMenuKeyboard(
  sessionMenuEl,
  closeSessionMenu,
  {initialFocus: false, trigger: () => sessionSwitcherTrigger.value},
)

async function toggleSessionMenu() {
  if (sessionSwitcherMenuOpen.value) {
    closeSessionMenu()
    return
  }
  sessionSwitcherMenuOpen.value = true
  await nextTick()
  const trigger = sessionSwitcherTrigger.value
  if (!trigger) return
  const rect = getDisplayRect(trigger)
  await placeSessionMenu(rect.left, rect.bottom + 6, {flipX: false})
  await nextTick()
  focusSessionMenuItem(0)
}

function returnToCurrentSession() {
  const session = currentSession()
  if (session) chooseSession(session.clientId)
}

function chooseSession(clientId: string) {
  closeSessionMenu()
  emit('selectSession', clientId)
}

function onDocumentPointerDown(event: PointerEvent) {
  if (!sessionSwitcherMenuOpen.value) return
  const target = event.target
  if (target instanceof Node && (sessionSwitcherRoot.value?.contains(target) || sessionMenuEl.value?.contains(target))) return
  closeSessionMenu()
}

onMounted(() => document.addEventListener('pointerdown', onDocumentPointerDown))
onBeforeUnmount(() => document.removeEventListener('pointerdown', onDocumentPointerDown))

function sessionAddress(session: SessionTab): string {
  if (props.merged) return terminalAddress(session)
  if (session.kind === 'local') return $t('本地终端')
  if (session.kind === 'serial') return serialParameters(session.options)
  const host = session.host || session.node?.host || ''
  const user = session.user || session.node?.user || ''
  const port = session.node?.port
  return `${user ? `${user}@` : ''}${host}${port ? `:${port}` : ''}`
}

function sessionStatusText(session: SessionTab): string {
  switch (session.status) {
    case 'connected': return $t(session.kind === 'serial' ? '串口已打开' : '已连接')
    case 'connecting': return $t('连接中…')
    case 'error': return $t('连接异常')
    case 'closed': return $t('已关闭')
    default: return $t('已断开')
  }
}

function sessionDescription(session: SessionTab): string {
  const name = props.merged ? `${session.serverName} / ${terminalName(session)}` : session.serverName
  return `${name} · ${sessionAddress(session)} · ${sessionStatusText(session)}`
}

function currentSessionDescription(): string {
  const session = currentSession()
  return session ? `${$t('返回会话')} · ${sessionDescription(session)}` : $t('返回会话')
}

function currentSession(): SessionTab | undefined {
  return props.tab ?? props.sessionTabs[0]
}

function isCurrentSession(session: SessionTab): boolean {
  return session.clientId === currentSession()?.clientId
}

function sessionStatusClass(session: SessionTab): string {
  switch (session.status) {
    case 'connected': return 'bg-emerald-400'
    case 'connecting': return 'bg-[var(--warning)]'
    case 'error': return 'bg-[var(--destructive)]'
    default: return 'bg-[var(--muted-foreground)]'
  }
}

function activeSessionStatusClass(): string {
  const session = currentSession()
  return session ? sessionStatusClass(session) : 'bg-[var(--muted-foreground)]'
}
</script>

<template>
  <header class="topbar" data-ui="topbar">
    <Button v-if="navCollapsed" variant="ghost" size="icon" :title="$t('展开导航')" :aria-label="$t('展开导航')" @click="emit('expandNav')">
      <Icon name="chevrons-right" :size="14" />
    </Button>

    <!-- 工作区有会话时：微型上下文状态 (标题 + 主机 + 状态指示) -->
    <div v-if="workspace && tab && showSessionContext" class="flex items-center gap-2 min-w-0">
      <template v-if="tab.kind === 'serial'">
        <span class="font-semibold text-[var(--foreground)] text-xs truncate max-w-[160px] md:max-w-[240px]">{{ tab.serverName }}</span>
        <span class="text-[11px] text-mist font-mono truncate hidden sm:inline">{{ tab.options.portName }}</span>
      </template>
      <template v-else-if="tab.kind === 'local'">
        <span class="font-semibold text-[var(--foreground)] text-xs truncate max-w-[160px] md:max-w-[240px]">
          {{ tab.serverName || $t('本地终端') }}
        </span>
      </template>
      <template v-else-if="tab.serverName && tab.serverName !== tab.host">
        <span class="font-semibold text-[var(--foreground)] text-xs truncate max-w-[140px] md:max-w-[200px]">
          {{ tab.serverName }}
        </span>
        <span v-if="tab.host" class="text-[11px] text-[var(--muted-foreground)] font-mono truncate hidden sm:inline">
          {{ tab.user ? `${tab.user}@` : '' }}{{ tab.host }}{{ tab.node?.port ? `:${tab.node.port}` : '' }}
        </span>
      </template>
      <template v-else>
        <span class="font-semibold text-[var(--foreground)] text-xs font-mono truncate max-w-[220px] md:max-w-[320px]">
          {{ tab.user ? `${tab.user}@` : '' }}{{ tab.host || tab.serverName || title }}{{ tab.node?.port ? `:${tab.node.port}` : '' }}
        </span>
      </template>
      <span v-if="tab.status === 'connected'" class="px-1.5 py-0.5 rounded-[6px] text-[10px] bg-emerald-500/15 text-emerald-400 border border-emerald-500/20 font-mono shrink-0 flex items-center gap-1">
        <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 animate-pulse"></span>
        {{ $t(tab.kind === 'serial' ? '串口已打开' : '已连接') }}
      </span>
      <span v-else-if="tab.status === 'connecting'" class="px-1.5 py-0.5 rounded-[6px] text-[10px] bg-amber-500/15 text-amber-400 border border-amber-500/20 font-mono shrink-0">
        {{ $t('连接中…') }}
      </span>
      <span v-else-if="tab.status === 'error'" class="px-1.5 py-0.5 rounded-[6px] text-[10px] bg-rose-500/15 text-rose-400 border border-rose-500/20 font-mono shrink-0">
        {{ $t('连接异常') }}
      </span>
    </div>

    <!-- 普通页面标题 -->
    <div v-else class="flex items-center gap-2 min-w-0">
      <h1>{{ title }}</h1>
      <span v-if="subtitle" class="topbar-sep"></span>
      <span v-if="subtitle" class="topbar-sub">{{ subtitle }}</span>
    </div>

    <!-- 居中全局搜索胶囊 -->
    <div class="flex-1 min-w-0 flex justify-center px-2">
      <button class="searchbtn topbar-search" data-ui="command-trigger" :aria-label="$t('打开命令面板')" :title="$t('打开命令面板')" @click="emit('command')">
        <Icon name="search" :size="13" extra-class="text-[var(--primary)] shrink-0" />
        <span class="grow truncate">{{ $t('搜索连接、隧道与命令…') }}</span>
      </button>
    </div>

    <!-- 右侧上下文操作胶囊 -->
    <div class="flex items-center gap-1.5 shrink-0">
      <Button v-if="isWebMode()" variant="ghost" size="sm" @click="logoutWeb">{{ $t('退出登录') }}</Button>
      <div
        v-if="!workspace && showSessionContext && sessionTabs.length"
        ref="sessionSwitcherRoot"
        class="session-switcher"
        data-ui="session-switcher"
      >
        <button
          type="button"
          class="session-switcher-main"
          :title="currentSessionDescription()"
          :aria-label="currentSessionDescription()"
          @click="returnToCurrentSession"
        >
          <Icon name="terminal" :size="13" extra-class="shrink-0 text-[var(--primary)]" />
          <span class="session-switcher-dot" :class="activeSessionStatusClass()" aria-hidden="true"></span>
          <span class="session-switcher-name">{{ merged && tab ? terminalName(tab) : tab?.serverName || sessionTabs[0]?.serverName || $t('会话') }}</span>
          <span class="session-switcher-count">{{ sessionTabs.length }}</span>
        </button>
        <button
          ref="sessionSwitcherTrigger"
          type="button"
          class="session-switcher-toggle"
          :aria-label="$t('切换会话')"
          aria-haspopup="menu"
          :aria-expanded="sessionSwitcherMenuOpen"
          @click="toggleSessionMenu"
        >
          <Icon name="chevron-down" :size="12" />
        </button>
      </div>
      <Teleport to="body">
        <div
          v-if="sessionSwitcherMenuOpen"
          ref="sessionMenuEl"
          class="menu-pop neo session-switcher-menu fixed"
          role="menu"
          :aria-label="$t('会话')"
          data-ui="session-switcher-menu"
          data-keyboard-nav="vertical"
          :style="sessionMenuStyle"
          @keydown="onSessionMenuKeydown"
          @click.stop
        >
          <div class="session-switcher-heading" role="presentation">
            <span>{{ $t('会话') }}</span>
            <span>{{ sessionTabs.length }}</span>
          </div>
          <button
            v-for="session in sessionTabs"
            :key="session.clientId"
            type="button"
            role="menuitemradio"
            class="session-switcher-item"
            :aria-checked="isCurrentSession(session)"
            :title="sessionDescription(session)"
            :aria-label="sessionDescription(session)"
            @click="chooseSession(session.clientId)"
          >
            <span class="session-switcher-dot" :class="sessionStatusClass(session)" aria-hidden="true"></span>
            <span class="session-switcher-item-text">
              <span class="session-switcher-item-name">{{ merged ? terminalName(session) + ' · ' + session.serverName : session.serverName }}</span>
              <span class="session-switcher-item-address">{{ sessionAddress(session) }}</span>
            </span>
            <Icon v-if="isCurrentSession(session)" name="check" :size="13" extra-class="shrink-0 text-[var(--primary)]" />
          </button>
        </div>
      </Teleport>

      <button
        v-if="workspace && tab?.kind !== 'serial' && tab?.kind !== 'local'"
        class="topbar-chip-btn"
        :class="contextVisible && (!rightPanel || rightPanel === 'sftp') ? 'active' : ''"
        :aria-label="independentSftp ? $t('独立 SFTP 窗口') : $t('侧栏工具（SFTP / 运行状态）')"
        :title="independentSftp ? $t('独立 SFTP 窗口') : $t('侧栏工具（SFTP / 运行状态）')"
        :aria-pressed="contextVisible && (!rightPanel || rightPanel === 'sftp')"
        @click="emit('toggleContext')"
      >
        <Icon name="folder" :size="12" />
        <span>{{ independentSftp ? 'SFTP' : $t('SFTP 抽屉') }}</span>
      </button>

      <button
        v-if="workspace && tab?.kind !== 'serial' && tab?.kind !== 'local'"
        class="topbar-chip-btn"
        :class="contextVisible && rightPanel === 'sysinfo' ? 'active' : ''"
        :aria-pressed="contextVisible && rightPanel === 'sysinfo'"
        :title="$t('监控看板')"
        @click="emit('togglePanel', 'sysinfo')"
      >
        <Icon name="activity" :size="12" />
        <span>{{ $t('监控看板') }}</span>
      </button>

      <span v-if="workspace && !tab" class="chip"><span class="dot"></span> {{ onlineCount }} {{ $t('会话在线') }}</span>
    </div>
  </header>
</template>

<style scoped>
.topbar-search {
  max-width: 320px;
  height: 26px;
  padding: 0 10px;
  gap: 6px;
  border-radius: var(--radius-control, 8px);
}
.session-switcher {
  display: inline-flex;
  align-items: center;
  height: 28px;
  max-width: 220px;
  border: var(--glass-border-subtle);
  border-radius: var(--radius-control, 8px);
  background: var(--interactive-hover-bg);
  color: var(--text-secondary);
  overflow: hidden;
}
.session-switcher-main,
.session-switcher-toggle {
  height: 100%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: inherit;
  transition: background var(--dur-base) var(--ease), color var(--dur-base) var(--ease);
}
.session-switcher-main { min-width: 0; padding: 0 8px; }
.session-switcher-toggle { width: 27px; flex: 0 0 27px; border-left: 1px solid var(--border-subtle); }
.session-switcher-main:hover,
.session-switcher-toggle:hover { color: var(--foreground); background: var(--interactive-hover-bg); }
.session-switcher-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; }
.session-switcher-dot { width: 6px; height: 6px; flex: 0 0 6px; border-radius: 50%; }
.session-switcher-count {
  min-width: 16px;
  height: 16px;
  display: inline-grid;
  place-items: center;
  border-radius: 999px;
  padding: 0 4px;
  background: var(--interactive-active-bg);
  color: var(--text-muted);
  font-size: 9px;
  line-height: 1;
}
.session-switcher-menu { width: min(300px, calc(100vw - 16px)); max-height: min(60vh, 420px); overflow-y: auto; }
.session-switcher-heading {
  display: flex;
  justify-content: space-between;
  padding: 5px 9px 7px;
  color: var(--text-muted);
  font-size: 10px;
  letter-spacing: .04em;
}
.session-switcher-item { gap: 9px; min-width: 0; padding: 7px 9px !important; }
.session-switcher-item[aria-checked="true"] { background: var(--interactive-active-bg); color: var(--foreground); }
.session-switcher-item-text { min-width: 0; flex: 1; display: flex; flex-direction: column; gap: 2px; }
.session-switcher-item-name,
.session-switcher-item-address { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.session-switcher-item-name { color: var(--text-primary); font-size: 11px; }
.session-switcher-item-address { color: var(--text-muted); font-family: var(--font-mono); font-size: 9px; }
</style>
