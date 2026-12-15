<script setup lang="ts">
import {t as $t} from '../../i18n'

import {t} from '../../i18n'

import {computed, ref, useId, watchPostEffect} from 'vue'
import {focusControl, focusableControls, navigateKeyboardFocus} from '../../utils/keyboard-navigation'
import Icon from '../Icon.vue'
import {Button} from '../ui'
import type {ServerSessionTab} from '../../types'

type Step = { status: 'pending' | 'running' | 'done' | 'error'; logs: string[]; expanded: boolean; message: string }
const props = defineProps<{
  tab: ServerSessionTab
  settings: { autoReconnect: boolean }
  steps: Record<string, Step>
  connectSteps: ReadonlyArray<{key: string; label: string}>
  activeStepLabel: string
  anyStepError: boolean
  autoReconnectCountdown: number
  autoReconnectAttempt: number
  reconnectMode: 'retry' | 'auto' | 'restart' | null
  recentlyReconnected: boolean
}>()
const emit = defineEmits<{
  close: []
  connect: []
  reconnect: []
  edit: []
  cancelAutoReconnect: []
  toggleStep: [key: string]
}>()
const statusPanel = ref<HTMLElement | null>(null)
const disconnectedPanel = ref<HTMLElement | null>(null)
const titleId = `connection-status-${useId()}`
const disconnected = computed(() => props.tab.status === 'disconnected' || props.tab.status === 'closed')
const waitingForRetry = computed(() => props.tab.status === 'disconnected' && props.settings.autoReconnect && props.autoReconnectCountdown > 0)
const showReconnectSuccess = computed(() => props.tab.status === 'connected' && props.recentlyReconnected && !props.reconnectMode)

function focus() {
  const panel = statusPanel.value ?? disconnectedPanel.value
  // Retain the user's selection when another connection-progress update arrives.
  if (!panel || showReconnectSuccess.value || (document.activeElement !== panel && panel.contains(document.activeElement))) return
  if (props.tab.status === 'connecting' || props.reconnectMode) { focusControl(panel); return }
  focusControl(panel.querySelector<HTMLElement>('[data-testid="terminal-retry"],[data-testid="terminal-reconnect"]')
    ?? focusableControls(panel)[0] ?? panel)
}

function onKey(event: KeyboardEvent) {
  const panel = statusPanel.value ?? disconnectedPanel.value
  if (!panel || event.isComposing || event.keyCode === 229 || event.ctrlKey || event.metaKey || event.altKey) return
  // Only the passive surface itself has a default action. A button keeps its
  // own Enter action (edit, cancel or close) without also reconnecting.
  if (event.key === 'Enter' && event.target === panel && props.tab.status !== 'connecting' && !props.reconnectMode) {
    event.preventDefault()
    event.stopPropagation()
    if (props.tab.kind === 'local' && props.tab.status === 'error') emit('connect')
    else emit('reconnect')
    return
  }
  navigateKeyboardFocus(event, panel)
}

// 等日志 DOM 更新后滚到底部，覆盖所有连接阶段及重新展开的日志。
watchPostEffect(() => {
  void props.tab.status
  for (const step of Object.values(props.steps)) {
    void step.status
    void step.expanded
    void step.logs.length
    void step.message
  }
  statusPanel.value?.querySelectorAll<HTMLElement>('.conn-step-logs').forEach((panel) => {
    panel.scrollTop = panel.scrollHeight
  })
})
defineExpose({focus})
</script>

<template>
  <div
    v-if="!reconnectMode && (tab.status === 'connecting' || tab.status === 'error')"
    ref="statusPanel"
    class="absolute inset-0 z-30 grid place-items-center pointer-events-auto overlay-backdrop"
    tabindex="0"
    data-terminal-focus-surface
    data-keyboard-nav="linear"
    role="dialog"
    :aria-labelledby="titleId"
    @keydown="onKey"
  >
    <div class="neo w-[min(460px,92%)] p-6 max-h-[86vh] overflow-y-auto">
      <div class="flex items-center justify-between gap-3 mb-1">
        <h3 :id="titleId" class="text-[15px] font-semibold text-[var(--foreground)] truncate">
          {{ tab.kind === 'local' ? (tab.status === 'connecting' ? t('正在打开 {0}', [tab.serverName]) : t('打开 {0} 失败', [tab.serverName])) : (tab.status === 'connecting' ? t('正在连接 {0}', [tab.serverName]) : t('连接 {0} 失败', [tab.serverName])) }}
        </h3>
        <Button variant="ghost" size="icon" class="shrink-0" :title="$t('关闭标签页')" :aria-label="$t('关闭标签页')" data-testid="terminal-close-session" @click.stop="emit('close')">
          <Icon name="close" :size="14" />
        </Button>
      </div>
      <p v-if="tab.status === 'error' && tab.message" class="text-xs text-[var(--destructive)] break-all mb-3">{{ tab.message }}</p>
      <template v-if="tab.kind === 'local'">
        <p class="text-xs text-mist mb-4">{{ tab.status === 'connecting' ? t('正在启动本机 Shell…') : t('可关闭后重试，或在设置中更换本机 Shell。') }}</p>
        <div class="flex gap-2" data-keyboard-nav="linear">
          <Button v-if="tab.status === 'error'" variant="primary" size="sm" data-testid="terminal-retry" @click="emit('connect')">{{ $t('重试') }}</Button>
          <Button variant="ghost" size="sm" @click="emit('close')">{{ $t('关闭') }}</Button>
        </div>
      </template>
      <template v-else>
        <p class="text-xs text-mist mb-4">
          <template v-if="activeStepLabel">{{ $t('当前：') }} <span class="text-[var(--foreground)]">{{ activeStepLabel }}</span><span v-if="anyStepError" class="text-[var(--destructive)]">{{ $t('· 已失败') }}</span></template>
          <template v-else-if="tab.status === 'connecting'">{{ $t('解析主机 → 鉴权 → 打开 PTY → 同步环境') }}</template>
        </p>
        <div class="conn-steps">
          <div v-for="(s, i) in connectSteps" :key="s.key" class="conn-step" :class="[steps[s.key].status, {open: steps[s.key].expanded}]">
            <button class="conn-step-head" type="button" @click="emit('toggleStep', s.key)" :aria-expanded="steps[s.key].expanded">
              <span class="n"><Icon v-if="steps[s.key].status === 'done'" name="check" :size="12" /><span v-else>{{ i + 1 }}</span></span>
              <span class="flex-1 min-w-0 text-left truncate">{{ s.label }}</span>
              <span v-if="steps[s.key].status === 'running'" class="badge run">{{ $t('进行中') }}</span>
              <span v-else-if="steps[s.key].status === 'error'" class="badge err">{{ $t('失败') }}</span>
              <span v-else-if="steps[s.key].status === 'done'" class="badge done">{{ $t('完成') }}</span>
              <Icon v-if="steps[s.key].logs.length" name="chevron-down" :size="14" extra-class="chev transition-transform" :class="steps[s.key].expanded ? 'open' : ''" />
            </button>
            <div v-if="steps[s.key].expanded && steps[s.key].logs.length" class="conn-step-logs">
              <p v-for="(l, j) in steps[s.key].logs" :key="j" class="log-line" :class="j === steps[s.key].logs.length - 1 && steps[s.key].status === 'error' ? 'err' : ''">{{ l }}</p>
              <p v-if="steps[s.key].status === 'error' && steps[s.key].message" class="log-line err">{{ steps[s.key].message }}</p>
              <p v-else-if="steps[s.key].status === 'running'" class="log-line hint">{{ $t('等待该步骤完成…') }}</p>
            </div>
          </div>
        </div>
        <div class="flex gap-2 mt-5" data-keyboard-nav="linear">
          <template v-if="tab.status === 'connecting'">
            <Button variant="ghost" size="sm" @click.stop="emit('close')">{{ $t('关闭标签页') }}</Button>
          </template>
          <template v-else>
            <Button variant="primary" size="sm" data-testid="terminal-retry" @click.stop="emit('reconnect')">{{ $t('重试连接') }}</Button>
            <Button variant="ghost" size="sm" data-testid="terminal-edit-server" @click.stop="emit('edit')">{{ $t('编辑服务器') }}</Button>
            <Button variant="ghost" size="sm" @click.stop="emit('close')">{{ $t('关闭标签页') }}</Button>
          </template>
        </div>
      </template>
    </div>
  </div>
  <div
    v-else-if="reconnectMode || disconnected || showReconnectSuccess"
    ref="disconnectedPanel"
    class="absolute inset-x-3 top-3 z-30 disconnect-banner flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5"
    :class="showReconnectSuccess ? 'is-reconnected pointer-events-none' : 'pointer-events-auto'"
    :tabindex="showReconnectSuccess ? undefined : 0"
    data-terminal-focus-surface
    data-keyboard-nav="linear"
    :role="showReconnectSuccess ? 'status' : 'group'"
    :aria-labelledby="titleId"
    @keydown="onKey"
  >
    <span class="banner-accent" aria-hidden="true"></span>
    <div class="min-w-[min(10rem,100%)] flex-1">
      <p :id="titleId" class="text-[14px] font-semibold leading-snug break-words text-[var(--connection-banner-accent)]" :aria-live="showReconnectSuccess ? undefined : 'polite'">
        <template v-if="showReconnectSuccess">{{ t('已恢复连接') }}</template>
        <template v-else-if="reconnectMode === 'auto'">{{ t('正在自动重连（第 {0} 次）', [autoReconnectAttempt]) }}</template>
        <template v-else-if="reconnectMode">{{ t('正在重连…') }}</template>
        <template v-else>{{ tab.kind === 'local' ? t('本机终端已结束') : t('连接已断开') }}</template>
        <span class="font-normal text-[12px] text-[var(--foreground)]"> · {{ tab.serverName }}</span>
      </p>
      <p v-if="reconnectMode && activeStepLabel" class="mt-0.5 text-xs text-[var(--foreground-secondary)]">{{ activeStepLabel }}</p>
      <template v-if="disconnected && !reconnectMode">
        <p v-if="tab.message" class="mt-0.5 max-h-16 overflow-y-auto break-all text-xs text-[var(--foreground-secondary)]">{{ tab.message }}</p>
        <p v-if="waitingForRetry" class="mt-0.5 text-xs text-[var(--warning)]">{{ t('{0} 秒后开始第 {1} 次自动重连', [autoReconnectCountdown, autoReconnectAttempt + 1]) }}</p>
        <p class="mt-0.5 text-xs text-[var(--foreground-secondary)]">{{ t('按 Enter 立即重连') }}</p>
      </template>
    </div>
    <div v-if="!showReconnectSuccess" class="flex flex-wrap items-center gap-2" data-keyboard-nav="linear">
      <Button v-if="!reconnectMode" variant="primary" size="sm" data-testid="terminal-reconnect" aria-keyshortcuts="Enter" @click.stop="emit('reconnect')">{{ $t('立即重连') }}</Button>
      <Button v-if="!reconnectMode && waitingForRetry" variant="ghost" size="sm" @click.stop="emit('cancelAutoReconnect')">{{ $t('取消自动重连') }}</Button>
      <Button variant="ghost" size="sm" @click.stop="emit('close')">{{ $t('关闭标签页') }}</Button>
    </div>
  </div>
</template>
