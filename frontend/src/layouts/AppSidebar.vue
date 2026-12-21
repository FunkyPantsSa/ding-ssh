<script setup lang="ts">
import {t as $t} from '../i18n'

import {t} from '../i18n'
import {localTerminalLabel, serverTerminalEnabled} from '../services/web-runtime'

import {computed, onBeforeUnmount, ref, watch} from 'vue'
import Icon from '@/components/Icon.vue'
import TerminalGroupList from '@/components/TerminalGroupList.vue'
import TabBar from '@/components/TabBar.vue'
import {Button} from '@/components/ui'
import {useConnectionCatalog} from '@/composables/useConnectionCatalog'
import {useSessionsStore} from '@/stores/sessions'
import {useSettingsStore} from '@/stores/settings'
import {useUIStore} from '@/stores/ui'
import type {NavSectionKey} from '@/types'
import appLogo from '@/assets/images/ding-logo.png'

const props = defineProps<{collapsed: boolean; onlineCount: number}>()
const emit = defineEmits<{'update:collapsed': [value: boolean]}>()

const sessions = useSessionsStore()
const {items: connections} = useConnectionCatalog()
const settings = useSettingsStore()
const ui = useUIStore()

const sideTabs = computed(() => (settings.mergeSameTerminals || settings.tabBarPlacement === 'side') && sessions.tabs.length > 0)
const settingsPlacement = computed(() => settings.settingsPlacement === 'bottom' ? 'bottom' : 'sidebar')
// 左侧导航区段（导航 / 会话 / 标签页）按用户配置的顺序渲染；「标签页」仅在侧栏模式下存在
const navSections = computed<NavSectionKey[]>(() => {
  const order = settings.navSectionOrder.split(',').filter(Boolean) as NavSectionKey[]
  return order.filter((key) => key !== 'tabs' || sideTabs.value)
})

const preview = ref(false)
const sidebar = ref<HTMLElement | null>(null)
let openTimer: ReturnType<typeof setTimeout> | undefined
let closeTimer: ReturnType<typeof setTimeout> | undefined
let dragging = false
let pointerInside = false
let keyboardFocus = false
const visuallyCollapsed = computed(() => props.collapsed && !preview.value)
function cancelOpen() { clearTimeout(openTimer) }
function clearTimers() { clearTimeout(openTimer); clearTimeout(closeTimer) }
function scheduleOpen() {
  clearTimers()
  if (props.collapsed && !preview.value) openTimer = setTimeout(() => { preview.value = true }, 500)
}
function enterSidebar() { pointerInside = true; clearTimeout(closeTimer) }
function scheduleClose() {
  clearTimeout(openTimer); clearTimeout(closeTimer)
  if (!preview.value) return
  closeTimer = setTimeout(() => {
    if (pointerInside) return
    if (dragging || (keyboardFocus && sidebar.value?.contains(document.activeElement)) || document.querySelector('.menu-pop, [role="menu"], .ui-dialog-root')) { scheduleClose(); return }
    preview.value = false
  }, 250)
}
function leaveSidebar() { pointerInside = false; scheduleClose() }
function finishDrag() { dragging = false; if (!pointerInside) scheduleClose() }
function focusTrigger(event: FocusEvent) { keyboardFocus = (event.target as HTMLElement).matches(':focus-visible'); scheduleOpen() }
function leaveFocus(event: FocusEvent) {
  if (!sidebar.value?.contains(event.relatedTarget as Node | null) && !pointerInside) scheduleClose()
}
watch(() => props.collapsed, () => { clearTimers(); preview.value = false })
onBeforeUnmount(clearTimers)

function toggleCollapsed() {
  emit('update:collapsed', !props.collapsed)
}

function onBrandClick() {
  if (props.collapsed) emit('update:collapsed', false)
  else if (sessions.tabs.length) ui.showWorkspace()
  else ui.showHome()
}
</script>

<template>
  <aside ref="sidebar" class="nav" data-keyboard-nav="vertical" :class="{'nav-collapsed': visuallyCollapsed, 'nav-preview': collapsed && preview}" @pointerdown="keyboardFocus = false" @keydown.tab="keyboardFocus = true" @pointerenter="enterSidebar" @pointerleave="leaveSidebar" @focusout="leaveFocus" @dragstart="dragging = true" @dragend="finishDrag" @drop="finishDrag" @keydown.esc="preview = false" :aria-label="$t('主导航')" data-ui="sidebar">
    <div class="nav-brand">
      <button
        class="nav-mark"
        @pointerenter="scheduleOpen"
        @pointerleave="cancelOpen"
        @focus="focusTrigger"
        :aria-expanded="!visuallyCollapsed"
        :title="collapsed ? t('展开导航') : sessions.tabs.length ? t('返回工作区') : t('首页')"
        :aria-label="collapsed ? t('展开导航') : sessions.tabs.length ? t('返回工作区') : t('首页')"
        @click="onBrandClick"
      >
        <img :src="appLogo" alt="" class="brand-logo nav-logo" />
      </button>
      <span class="nav-word"><span>DING</span>-SSH</span>
      <Button
        v-if="!visuallyCollapsed"
        variant="ghost"
        size="icon"
        class="ml-auto"
        :title="collapsed ? t('固定展开导航') : t('收起导航')"
        :aria-label="collapsed ? t('固定展开导航') : t('收起导航')"
        @click.stop="toggleCollapsed"
      >
        <Icon name="chevrons-left" :size="14" />
      </Button>
    </div>

    <!-- 三个区段按「设置 → 左侧导航区段顺序」排列：导航 / 会话 / 标签页 -->
    <nav class="nav-body">
      <section v-for="sec in navSections" :key="sec" class="nav-sec" :class="{'nav-sec-tabs': sec === 'tabs'}" :aria-label="sec === 'nav' ? $t('导航') : $t('会话')">
        <template v-if="sec === 'nav'">
          <button
            class="nav-item"
            data-ui="nav-item-workspace"
            :class="ui.view === 'home' ? 'active' : ''"
            :aria-current="ui.view === 'home' ? 'page' : undefined"
            :title="$t('首页')"
            @click="ui.showHome()"
          >
            <Icon name="terminal" :size="15" extra-class="nav-ico" />
            <span class="nav-text">{{ $t('首页') }}</span>
            <span v-if="onlineCount" class="nav-count">{{ onlineCount }}</span>
          </button>
          <button
            v-if="serverTerminalEnabled()"
            class="nav-item"
            data-ui="nav-item-local"
            :title="$t(localTerminalLabel())"
            @click="ui.showWorkspace(); sessions.openLocalTab()"
          >
            <Icon name="monitor" :size="15" extra-class="nav-ico" />
            <span class="nav-text">{{ $t(localTerminalLabel()) }}</span>
          </button>
          <button
            class="nav-item"
            data-ui="nav-item-servers"
            :class="ui.view === 'servers' ? 'active' : ''"
            :aria-current="ui.view === 'servers' ? 'page' : undefined"
            :title="$t('会话管理')"
            @click="ui.showServers()"
          >
            <Icon name="server" :size="15" extra-class="nav-ico" />
            <span class="nav-text">{{ $t('会话管理') }}</span>
            <span v-if="connections.length" class="nav-count">{{ connections.length }}</span>
          </button>
          <button
            class="nav-item"
            data-ui="nav-item-tunnel"
            :class="ui.view === 'tunnel' ? 'active' : ''"
            :aria-current="ui.view === 'tunnel' ? 'page' : undefined"
            :title="$t('SSH 隧道')"
            @click="ui.showTunnel()"
          >
            <Icon name="tunnel" :size="15" extra-class="nav-ico" />
            <span class="nav-text">{{ $t('隧道') }}</span>
          </button>
          <button
            v-if="settingsPlacement === 'sidebar'"
            class="nav-item"
            data-ui="nav-item-settings"
            :class="ui.view === 'settings' ? 'active' : ''"
            :aria-current="ui.view === 'settings' ? 'page' : undefined"
            :title="$t('设置')"
            @click="ui.showSettings()"
          >
            <Icon name="settings" :size="15" extra-class="nav-ico" />
            <span class="nav-text">{{ $t('设置') }}</span>
          </button>
        </template>

        <template v-else-if="sec === 'sessions'">
          <button
            class="nav-item"
            data-ui="nav-item-quick-connect"
            :title="$t('快速连接')"
            :class="ui.terminalSidebarOpen ? 'active' : ''"
            :aria-expanded="ui.terminalSidebarOpen"
            @click="ui.toggleQuickConnect()"
          >
            <Icon name="panel-left" :size="15" extra-class="nav-ico" />
            <span class="nav-text">{{ $t('快速连接') }}</span>
          </button>
          <button
            class="nav-item"
            data-ui="nav-item-new-server"
            :title="$t('新建会话')"
            @click="ui.requestNewServer()"
          >
            <Icon name="plus" :size="15" extra-class="nav-ico" />
            <span class="nav-text">{{ $t('新建会话') }}</span>
          </button>
        </template>

        <!-- 标签页并入左侧导航：纵向列表，与顶部标签栏互斥 -->
        <template v-else>
          <TerminalGroupList v-if="settings.mergeSameTerminals" />
          <TabBar v-else side />
        </template>
      </section>
    </nav>

    <div v-if="settingsPlacement === 'bottom' && !visuallyCollapsed" class="nav-foot-capsule">
      <button class="nav-foot-link" data-ui="nav-item-settings-bottom" :class="ui.view === 'settings' ? 'active' : ''" :aria-current="ui.view === 'settings' ? 'page' : undefined" @click="ui.showSettings()" :title="$t('设置')">
        <Icon name="settings" :size="15" />
        <span>{{ $t('设置') }}</span>
      </button>
    </div>

    <div v-if="settingsPlacement === 'bottom' && visuallyCollapsed" class="nav-foot">
      <button
        class="nav-item"
        data-ui="nav-item-settings"
        :class="ui.view === 'settings' ? 'active' : ''"
        :aria-current="ui.view === 'settings' ? 'page' : undefined"
        :title="$t('设置')"
        @click="ui.showSettings()"
      >
        <Icon name="settings" :size="15" extra-class="nav-ico" />
        <span class="nav-text">{{ $t('设置') }}</span>
      </button>
    </div>
  </aside>
</template>

<style scoped>
.nav-foot-capsule {
  box-sizing: border-box;
  min-height: 44px;
  padding: 6px 8px;
  border-top: 1px solid var(--border-subtle);
  display: flex;
  align-items: center;
  font-size: 13px;
  color: var(--text-muted);
  flex-shrink: 0;
}
.nav-foot-link {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  height: 32px;
  padding: 0 8px;
  border-radius: var(--radius-nav-active);
  color: var(--text-muted);
  transition: color var(--dur-base) var(--ease);
  cursor: pointer;
}
.nav-foot-link:hover,
.nav-foot-link.active {
  color: var(--primary);
  background: var(--interactive-hover-bg);
}
.nav-preview{position:absolute;inset:0 auto 0 0;width:var(--nav-expanded-w,188px);max-width:calc(100% - 48px);z-index:60;box-shadow:var(--shadow-pop);animation:sidebar-preview-in 160ms var(--ease-out)}
@keyframes sidebar-preview-in{from{opacity:.7;transform:translateX(-6px)}to{opacity:1;transform:translateX(0)}}
@media(prefers-reduced-motion:reduce){.nav-preview{animation:none}}
</style>
