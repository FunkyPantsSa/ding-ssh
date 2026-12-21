<script setup lang="ts">
import {t} from '../i18n'
import Icon from './Icon.vue'
import {useSessionsStore} from '../stores/sessions'
import {useUIStore} from '../stores/ui'
import {getDisplayRect} from '../utils/dom'
import {requestTerminalGroupMenu} from '../utils/tab-context-menu'
import {terminalAddress, type TerminalGroup} from '../utils/terminal-groups'

const sessions = useSessionsStore()
const ui = useUIStore()

function state(group: TerminalGroup) {
  const {tabs} = group
  const online = tabs.filter(tab => tab.status === 'connected').length
  const pending = tabs.filter(tab => tab.status === 'connecting').length
  const offline = tabs.length - online - pending
  const failed = tabs.some(tab => tab.status === 'error')
  const mark = online === tabs.length ? 'online' : failed || (offline && (online || pending)) ? 'warning' : pending ? 'pending' : 'offline'
  const label = [
    group.name,
    terminalAddress(tabs[0]!),
    t('{0} 个终端 · {1} 个在线', [tabs.length, online]),
    ...(pending ? [t('{0} 个连接中', [pending])] : []),
    ...(offline ? [t('{0} 个已断开', [offline])] : []),
  ].join(' · ')
  return {mark, label, offline}
}

function openMenu(event: MouseEvent | KeyboardEvent, group: TerminalGroup, issues = false) {
  const trigger = (event.currentTarget as HTMLElement).closest('button')
  if (!trigger) return
  const rect = getDisplayRect(trigger)
  requestTerminalGroupMenu({key: group.key, trigger, issues, x: event instanceof MouseEvent ? event.clientX : rect.left,
    y: event instanceof MouseEvent ? event.clientY : rect.bottom})
}
function openIssues(event: MouseEvent, group: TerminalGroup) {
  if (state(group).mark !== 'warning') return
  event.stopPropagation()
  openMenu(event, group, true)
}
function onKey(event: KeyboardEvent, group: TerminalGroup) {
  if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return
  event.preventDefault()
  event.stopPropagation()
  openMenu(event, group)
}
</script>

<template>
  <div class="side-tabs" data-ui="terminal-groups" data-keyboard-nav="vertical" role="group" :aria-label="t('会话')">
    <div class="nav-label side-tabs-label">
      <span>{{ t('会话') }}</span>
      <span class="nav-count">{{ sessions.tabs.length }}</span>
      <button type="button" class="side-tab-add" data-ui="new-session" :title="t('新建会话…')" :aria-label="t('新建会话…')"
        @click="ui.openTerminalSidebar()"><Icon name="plus" :size="13" /></button>
    </div>
    <button v-for="group in sessions.groups" :key="group.key" type="button" class="nav-item terminal-group-row"
      data-ui="terminal-group" :data-count="group.tabs.length"
      :class="{active: ui.view === 'workspace' && sessions.activeGroup?.key === group.key}"
      :aria-pressed="ui.view === 'workspace' && sessions.activeGroup?.key === group.key"
      :title="state(group).label" :aria-label="state(group).label"
      @click="ui.showWorkspace(); sessions.activateGroup(group.key)" @keydown="onKey($event, group)"
      @mousedown.right.prevent @contextmenu.prevent="openMenu($event, group)">
      <span class="nav-ico group-dot" :data-status="state(group).mark" aria-hidden="true"
        :title="state(group).mark === 'warning' ? t('查看异常终端（{0}）', [state(group).offline]) : undefined"
        @click="openIssues($event, group)">{{ state(group).mark === 'warning' ? '⚠' : state(group).mark === 'pending' ? '◌' : '●' }}</span>
      <span class="nav-text truncate">{{ group.name }}</span>
      <span class="nav-count group-count">{{ group.tabs.length > 99 ? '99+' : group.tabs.length }}</span>
    </button>
  </div>
</template>

<style scoped>
.terminal-group-row { width:100%; min-width:0; text-align:left; gap:7px; }
.group-dot { color:var(--text-muted); font-size:10px; }
.group-dot[data-status=online] { color:var(--status-success); }
.group-dot[data-status=warning], .group-dot[data-status=pending] { color:var(--warning); }
.group-count { flex:none; margin-left:auto; }
:global(.nav-collapsed) .terminal-group-row { gap:3px; padding-inline:3px; }
:global(.nav-collapsed) .group-count { display:inline-flex; font-size:9px; }
</style>
