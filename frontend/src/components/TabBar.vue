<script lang="ts" setup>
import {t as $t} from '../i18n'

import {t} from '../i18n'

import {copyText as ClipboardSetText} from '../utils/clipboard'
import {computed, nextTick, onBeforeUnmount, onMounted, ref} from 'vue'
import {OpenTerminalWindow, OpenSFTPWindow} from '../services/backend'
import {isWebMode} from '../services/web-runtime'
import Icon from './Icon.vue'
import SessionTabLabel from './SessionTabLabel.vue'
import {useSessionsStore} from '../stores/sessions'
import {useUIStore} from '../stores/ui'
import {getDisplayRect, getElementRect} from '../utils/dom'
import {useMenuPlacement} from '../composables/useMenuPlacement'
import {TAB_CONTEXT_MENU_REQUEST, type TabContextMenuRequest} from '../utils/tab-context-menu'

import type {SessionTab, SplitDirection} from '../types'

const sessions = useSessionsStore()
const ui = useUIStore()

// side=true：渲染为左侧导航内的纵向标签列表（设置项「会话标签页位置」）
const props = defineProps<{side?: boolean}>()

type TabDropPosition = 'before' | 'after'

interface TabDropState {
  clientId: string
  position: TabDropPosition
}

const statusDot: Record<string, string> = {
  connecting: 'bg-[var(--warning)]',
  connected: 'bg-emerald-400',
  closed: 'bg-[var(--muted-foreground)]',
  error: 'bg-[var(--destructive)]',
}
// 侧栏折叠态：状态点改为首字母着色，颜色语义与状态点一致
const statusInk: Record<string, string> = {
  connecting: 'text-[var(--warning)]',
  connected: 'text-emerald-400',
  closed: 'text-[var(--muted-foreground)]',
  error: 'text-[var(--destructive)]',
}

interface SplitGroupItem {
  key: string
  kind: 'split'
  tabIds: string[]
  title: string
  status: string
}
type TabBarItem = {key: string; kind: 'tab'; tab: SessionTab} | SplitGroupItem

/** 分屏组内所有叶子绑定的标签 id（分屏状态下这些标签在 TabBar 合并为一个标签）。 */
const splitTabIds = computed<Set<string>>(() => {
  if (!sessions.panes) return new Set<string>()
  const set = new Set<string>()
  for (const leaf of sessions.collectLeaves(sessions.panes)) {
    if (leaf.paneActiveId) set.add(leaf.paneActiveId)
  }
  return set
})

/** 分屏组标签（按 tabs 原顺序）。 */
const splitGroupTabs = computed<SessionTab[]>(() =>
  sessions.tabs.filter((t) => splitTabIds.value.has(t.clientId)),
)

function groupStatus(tabs: SessionTab[]): string {
  const order: SessionTab['status'][] = ['error', 'connecting', 'closed', 'connected']
  for (const s of order) {
    if (tabs.some((t) => t.status === s)) return s
  }
  return tabs[0]?.status ?? 'connecting'
}

/** 供模板渲染：分屏组折叠为单个合并标签，其余标签保持独立。 */
const tabItems = computed<TabBarItem[]>(() => {
  const ids = splitTabIds.value
  const items: TabBarItem[] = []
  let inserted = false
  for (const t of sessions.tabs) {
    if (ids.has(t.clientId)) {
      if (!inserted) {
        const group = splitGroupTabs.value
        items.push({
          key: 'split',
          kind: 'split',
          tabIds: group.map((x) => x.clientId),
          title: group.map((x) => x.serverName).join(' ｜ '),
          status: groupStatus(group),
        })
        inserted = true
      }
      continue
    }
    items.push({key: 'tab-' + t.clientId, kind: 'tab', tab: t})
  }
  return items
})

/** 分屏组标签是否处于「工作区正在显示分屏」状态（用于高亮合并标签）。 */
const splitActive = computed(() => sessions.splitShown)

/** 点击合并标签：回到分屏布局并聚焦当前焦点格。 */
function activateSplitGroup() {
  ui.showWorkspace()
  sessions.showSplit()
}

const tabMenu = ref<{x: number; y: number; clientId: string; splitGroup?: boolean} | null>(null)
const {menuEl: tabMenuEl, menuStyle: tabMenuStyle, place: placeTabMenu} = useMenuPlacement()
const {menuEl: splitMenuEl, menuStyle: splitMenuStyle, place: placeSplitMenu} = useMenuPlacement()
const splitSubmenu = ref(false)
const splitCloseTimer = ref<ReturnType<typeof setTimeout> | null>(null)
const draggingId = ref('')
const dropState = ref<TabDropState | null>(null)
let menuTrigger: HTMLElement | null = null

function cancelSplitClose() {
  if (splitCloseTimer.value) {
    clearTimeout(splitCloseTimer.value)
    splitCloseTimer.value = null
  }
}

/** 鼠标离开分屏项后延迟关闭子菜单，给「移动到子菜单」留出时间；进入子菜单则取消关闭。 */
function scheduleSplitClose() {
  cancelSplitClose()
  splitCloseTimer.value = setTimeout(() => {
    splitSubmenu.value = false
    splitCloseTimer.value = null
  }, 150)
}

function close(clientId: string) {
  sessions.closeTab(clientId)
}

/** 激活标签：侧栏模式下可能停留在其他视图，先切回工作区。 */
function activate(clientId: string) {
  ui.showWorkspace()
  sessions.activateTab(clientId)
}

function clearTabSelection(trigger: HTMLElement | null) {
  const tab = trigger?.closest<HTMLElement>('.tab, .side-tab')
  const selection = window.getSelection()
  if (!tab || !selection) return
  // Only remove ranges contained in this tab; keep terminal/other-page selections.
  for (let index = selection.rangeCount - 1; index >= 0; index--) {
    const range = selection.getRangeAt(index)
    if (tab.contains(range.startContainer) && tab.contains(range.endContainer)) {
      selection.removeRange(range)
    }
  }
}

function openTabMenu(e: MouseEvent, clientId: string, trigger = e.currentTarget as HTMLElement | null, splitGroup = false) {
  e.preventDefault()
  clearTabSelection(trigger)
  menuTrigger = trigger?.querySelector<HTMLElement>('.tab-main') ?? trigger
  tabMenu.value = {x: e.clientX, y: e.clientY, clientId, splitGroup}
  splitSubmenu.value = false
  // 渲染后按真实高度/宽度贴边或上移，避免贴底时被窗口裁掉
  void placeTabMenu(e.clientX, e.clientY)
  const selection = window.getSelection()
  const ranges = selection ? Array.from({length: selection.rangeCount}, (_, index) => selection.getRangeAt(index).cloneRange()) : []
  void nextTick(() => {
    tabMenuEl.value?.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({preventScroll: true})
    // Focusing a menu can collapse an unrelated terminal selection in WebViews.
    if (selection && ranges.length) {
      selection.removeAllRanges()
      for (const range of ranges) selection.addRange(range)
    }
  })
}

function onTabMenuRequest(event: Event) {
  const {clientId, x, y, trigger} = (event as CustomEvent<TabContextMenuRequest>).detail
  openTabMenu(new MouseEvent('contextmenu', {clientX: x, clientY: y}), clientId, trigger)
}

function openSplitGroupMenu(e: MouseEvent, item: SplitGroupItem) {
  const clientId = item.tabIds.includes(sessions.activeId) ? sessions.activeId : item.tabIds[0]
  if (!clientId) return
  openTabMenu(e, clientId, e.currentTarget as HTMLElement, true)
}

function onTabKeydown(event: KeyboardEvent, clientId: string, splitGroup = false) {
  if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return
  event.preventDefault()
  event.stopPropagation()
  const trigger = event.currentTarget as HTMLElement
  const rect = getDisplayRect(trigger)
  openTabMenu(new MouseEvent('contextmenu', {clientX: rect.left, clientY: rect.bottom}), clientId, trigger, splitGroup)
}

function dismissTabMenu() {
  closeTabMenu()
  menuTrigger?.focus()
}

/** 展开分屏子菜单：贴主菜单右侧，放不下时翻到左侧/上方。 */
function openSplitSubmenu(e: Event) {
  cancelSplitClose()
  splitSubmenu.value = true
  const row = e.currentTarget as HTMLElement | null
  if (!row) return
  const anchor = row.getBoundingClientRect()
  void placeSplitMenu(anchor.right + 4, anchor.top, {anchor})
  if (e.type !== 'mouseenter') {
    void nextTick(() => splitMenuEl.value?.querySelector<HTMLButtonElement>('button')?.focus())
  }
}

function closeTabMenu() {
  cancelSplitClose()
  tabMenu.value = null
  splitSubmenu.value = false
}

/** 右键分屏：把右键标签合并到当前活跃标签，direction 表示右键标签位于活跃标签的哪一侧。 */
function splitTab(clientId: string, dir: SplitDirection) {
  if (!sessions.tabs.some((t) => t.clientId === clientId)) {
    closeTabMenu()
    return
  }
  const targetId = sessions.activeId && sessions.activeId !== clientId
    ? sessions.activeId
    : sessions.tabs.find((t) => t.clientId !== clientId)?.clientId
  if (!targetId) {
    closeTabMenu()
    return
  }
  sessions.mergeTabsForSplit(clientId, targetId, dir)
  closeTabMenu()
}

function duplicateTab(clientId: string) {
  const tab = sessions.tabs.find((t) => t.clientId === clientId)
  if (!tab) {
    closeTabMenu()
    return
  }
  if (tab.kind === 'local') sessions.openLocalTab()
  else sessions.openTab(tab.node)
  closeTabMenu()
}

// ---- 复制标签对应服务器 IP ----
const copiedTabId = ref('')
let copiedTimer: number | undefined

/** 复制当前标签对应服务器的主机地址/IP（纯 IP，不含端口）。 */
async function copyTabHost(clientId: string) {
  const tab = sessions.tabs.find((t) => t.clientId === clientId)
  const host = (tab?.host || tab?.node.host || '').trim()
  if (!host) {
    closeTabMenu()
    return
  }
  try {
    await ClipboardSetText(host)
    copiedTabId.value = clientId
    window.clearTimeout(copiedTimer)
    copiedTimer = window.setTimeout(() => {
      copiedTabId.value = ''
    }, 1600)
  } catch (e) {
    console.warn(t("[tabs] 复制 IP 失败"), e)
  }
  closeTabMenu()
}

async function copyTabName(clientId: string) {
  const name = sessions.tabs.find((tab) => tab.clientId === clientId)?.serverName
  if (!name) {
    closeTabMenu()
    return
  }
  try {
    await ClipboardSetText(name)
  } catch (e) {
    console.warn(t('[tabs] 复制名字失败'), e)
  }
  closeTabMenu()
}

function closeOthers(clientId: string) {
  if (sessions.tabs.length <= 1) { closeTabMenu(); return }
  sessions.closeTabs(sessions.tabs.filter(tab => tab.clientId !== clientId).map(tab => tab.clientId))
  closeTabMenu()
}

function closeAll() {
  sessions.closeAll()
  closeTabMenu()
}

/** 右键菜单当前对应的标签（用于文案/禁用态判断）。 */
const tabMenuTab = computed<SessionTab | undefined>(() =>
  tabMenu.value ? sessions.tabs.find((t) => t.clientId === tabMenu.value!.clientId) : undefined,
)

function openDetachedTerminal(tab?: SessionTab) {
  if (!tab || !tab.sessionId) return
  closeTabMenu()
  void OpenTerminalWindow(tab.sessionId, tab.serverName || tab.node?.name || 'Terminal')
}

function openDetachedSFTP(tab?: SessionTab) {
  if (!tab || !tab.sessionId) return
  closeTabMenu()
  void OpenSFTPWindow(tab.sessionId, (tab.serverName || tab.node?.name || 'SFTP') + ' - SFTP')
}

function clearDragState() {
  draggingId.value = ''
  sessions.draggingTabId = ''
  sessions.draggingSplitGroup = false
  dropState.value = null
}

function onTabDragStart(e: DragEvent, clientId: string) {
  draggingId.value = clientId
  sessions.draggingTabId = clientId
  sessions.draggingSplitGroup = false
  dropState.value = null
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', clientId)
  }
}

function onTabDragOver(e: DragEvent, clientId: string) {
  if (!draggingId.value || draggingId.value === clientId) return
  const el = e.currentTarget as HTMLElement | null
  if (!el) return
  // 落点比较需在同一坐标系：clientX 含 zoom，rect 用 getElementRect 折算为布局像素。
  const rect = getElementRect(el)
  // 顶栏标签栏按横向中点判断，侧栏纵向列表按纵向中点判断。
  const position: TabDropPosition = props.side
    ? (e.clientY < rect.top + rect.height / 2 ? 'before' : 'after')
    : (e.clientX < rect.left + rect.width / 2 ? 'before' : 'after')
  dropState.value = {clientId, position}
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
}

function onTabDrop(e: DragEvent, clientId: string) {
  if (!draggingId.value) return
  const position = dropState.value?.clientId === clientId ? dropState.value.position : 'before'
  sessions.moveTab(draggingId.value, clientId, position)
  clearDragState()
}

/** 拖拽「合并标签」到 TabBar 空白处：取消分屏，恢复独立标签。 */
function onSplitGroupDragStart(e: DragEvent) {
  sessions.draggingSplitGroup = true
  draggingId.value = ''
  sessions.draggingTabId = ''
  dropState.value = null
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', '__split-group__')
  }
}

function onTabBarDrop() {
  if (sessions.draggingSplitGroup) {
    sessions.cancelSplit()
  } else {
    const sourceId = sessions.draggingTabId || draggingId.value
    if (sourceId) {
      if (sessions.leafByTabId(sourceId)) sessions.detachTabFromSplit(sourceId)
      sessions.moveTabToEnd(sourceId)
    }
  }
  clearDragState()
}

onMounted(() => {
  window.addEventListener('click', closeTabMenu)
  window.addEventListener(TAB_CONTEXT_MENU_REQUEST, onTabMenuRequest)
})

onBeforeUnmount(() => {
  cancelSplitClose()
  window.clearTimeout(copiedTimer)
  window.removeEventListener('click', closeTabMenu)
  window.removeEventListener(TAB_CONTEXT_MENU_REQUEST, onTabMenuRequest)
})
</script>

<template>
  <!-- 顶栏横向标签栏（默认） -->
  <div v-if="!side" class="tabs no-scrollbar" data-ui="tabbar" data-keyboard-nav="horizontal" role="group" :aria-label="$t('会话')">
    <template v-for="item in tabItems" :key="item.key">
      <!-- 独立标签：点击切换、拖拽排序或拖到另一个标签上重合分屏 -->
      <div
        v-if="item.kind === 'tab'"
        class="tab group"
        :data-tab-id="item.tab.clientId"
        :data-state="item.tab.status"
        :class="[
          item.tab.clientId === sessions.activeId ? 'active' : '',
          draggingId === item.tab.clientId ? 'dragging' : '',
          dropState?.clientId === item.tab.clientId && dropState.position === 'before' ? 'drop-before' : '',
          dropState?.clientId === item.tab.clientId && dropState.position === 'after' ? 'drop-after' : '',
        ]"
        @click="activate(item.tab.clientId)"
        @auxclick.middle="close(item.tab.clientId)"
        @pointerdown.right.prevent
        @mousedown.right.prevent
        @contextmenu.prevent="openTabMenu($event, item.tab.clientId)"
        @keydown="onTabKeydown($event, item.tab.clientId)"
        draggable="true"
        @dragstart="onTabDragStart($event, item.tab.clientId)"
        @dragend="clearDragState"
        @dragover.prevent="onTabDragOver($event, item.tab.clientId)"
        @drop.prevent="onTabDrop($event, item.tab.clientId)"
      >
        <button type="button" class="tab-main" :aria-pressed="item.tab.clientId === sessions.activeId" :aria-label="item.tab.serverName">
          <span aria-hidden="true" class="w-1.5 h-1.5 rounded-full shrink-0" :class="statusDot[item.tab.status] ?? 'bg-[var(--muted-foreground)]'"></span>
          <span class="truncate">{{ item.tab.serverName }}</span>
        </button>
        <button
          type="button"
          class="tab-close"
          :title="$t('关闭')"
          :aria-label="$t('关闭标签') + ': ' + item.tab.serverName"
          @click.stop="close(item.tab.clientId)"
        >
          <Icon name="close" :size="10" />
        </button>
      </div>

      <!-- 合并标签：代表整个分屏组；拖到空白处取消分屏 -->
      <div
        v-else
        class="tab group split-tab"
        :class="[splitActive ? 'active' : '']"
        :title="$t('拖到空白处取消分屏')"
        @click="activateSplitGroup"
        @keydown="onTabKeydown($event, item.tabIds.includes(sessions.activeId) ? sessions.activeId : item.tabIds[0]!, true)"
        @pointerdown.right.prevent
        @mousedown.right.prevent
        @contextmenu.prevent="openSplitGroupMenu($event, item)"
        draggable="true"
        @dragstart="onSplitGroupDragStart"
        @dragend="clearDragState"
      >
        <button type="button" class="tab-main" :aria-pressed="ui.view === 'workspace' && splitActive" :aria-label="item.title">
          <Icon name="columns" :size="12" class="shrink-0 text-signal" />
          <span aria-hidden="true" class="w-1.5 h-1.5 rounded-full shrink-0" :class="statusDot[item.status] ?? 'bg-[var(--muted-foreground)]'"></span>
          <span class="truncate">{{ item.title }}</span>
        </button>
        <button
          type="button"
          class="tab-close"
          :title="$t('关闭分屏组')"
          :aria-label="$t('关闭分屏组') + ': ' + item.title"
          @click.stop="sessions.closeSplitGroup()"
        >
          <Icon name="close" :size="10" />
        </button>
      </div>
    </template>

    <div class="flex-1" @dragover.prevent @drop.prevent="onTabBarDrop"></div>
  </div>

  <!-- 左侧导航纵向标签列表 (Arc 风格会话树) -->
  <div v-else class="side-tabs" data-ui="tabbar" data-keyboard-nav="vertical" role="group" :aria-label="$t('会话')">
    <div class="nav-label side-tabs-label">
      <span>{{ $t('会话') }}</span>
      <span v-if="sessions.tabs.length" class="nav-count">{{ sessions.tabs.length }}</span>
      <button
        type="button"
        class="side-tab-add"
        data-ui="new-session"
        :title="$t('新建会话…')"
        :aria-label="$t('新建会话…')"
        @click="ui.showWorkspace(); ui.openTerminalSidebar()"
      ><Icon name="plus" :size="13" /></button>
    </div>
    <template v-for="item in tabItems" :key="item.key">
      <div
        v-if="item.kind === 'tab'"
        class="nav-item side-tab group"
        :data-tab-id="item.tab.clientId"
        :data-state="item.tab.status"
        :class="[
          ui.view === 'workspace' && item.tab.clientId === sessions.activeId ? 'active' : '',
          draggingId === item.tab.clientId ? 'dragging' : '',
          dropState?.clientId === item.tab.clientId && dropState.position === 'before' ? 'drop-before' : '',
          dropState?.clientId === item.tab.clientId && dropState.position === 'after' ? 'drop-after' : '',
        ]"
        :title="item.tab.serverName"
        @click="activate(item.tab.clientId)"
        @auxclick.middle="close(item.tab.clientId)"
        @pointerdown.right.prevent
        @mousedown.right.prevent
        @contextmenu.prevent="openTabMenu($event, item.tab.clientId)"
        @keydown="onTabKeydown($event, item.tab.clientId)"
        draggable="true"
        @dragstart="onTabDragStart($event, item.tab.clientId)"
        @dragend="clearDragState"
        @dragover.prevent="onTabDragOver($event, item.tab.clientId)"
        @drop.prevent="onTabDrop($event, item.tab.clientId)"
      >
        <button type="button" class="tab-main" :aria-pressed="ui.view === 'workspace' && item.tab.clientId === sessions.activeId" :aria-label="item.tab.serverName">
        <span class="nav-ico side-dot" aria-hidden="true">
          <span class="w-1.5 h-1.5 rounded-full" :class="statusDot[item.tab.status] ?? 'bg-[var(--muted-foreground)]'"></span>
        </span>
        <span class="side-initial" :class="statusInk[item.tab.status] ?? 'text-[var(--muted-foreground)]'">
          {{ item.tab.serverName.slice(0, 1) }}
        </span>
        <SessionTabLabel :text="item.tab.serverName" />
        </button>
        <button type="button" class="tab-close" :title="$t('关闭')" :aria-label="$t('关闭标签') + ': ' + item.tab.serverName" @click.stop="close(item.tab.clientId)">
          <Icon name="close" :size="10" />
        </button>
      </div>

      <!-- 分屏组：合并为一个条目；拖到列表空白处取消分屏 -->
      <div
        v-else
        class="nav-item side-tab group"
        :class="[splitActive ? 'active' : '']"
        :title="item.title + ' · ' + $t('拖到列表空白处取消分屏')"
        @click="activateSplitGroup"
        @keydown="onTabKeydown($event, item.tabIds.includes(sessions.activeId) ? sessions.activeId : item.tabIds[0]!, true)"
        @pointerdown.right.prevent
        @mousedown.right.prevent
        @contextmenu.prevent="openSplitGroupMenu($event, item)"
        draggable="true"
        @dragstart="onSplitGroupDragStart"
        @dragend="clearDragState"
      >
        <button type="button" class="tab-main" :aria-pressed="ui.view === 'workspace' && splitActive" :aria-label="item.title">
          <Icon name="columns" :size="15" extra-class="nav-ico text-signal" />
          <SessionTabLabel :text="item.title" />
        </button>
        <button type="button" class="tab-close" :title="$t('关闭分屏组')" :aria-label="$t('关闭分屏组') + ': ' + item.title" @click.stop="sessions.closeSplitGroup()">
          <Icon name="close" :size="10" />
        </button>
      </div>
    </template>
    <div class="side-tabs-fill" @dragover.prevent @drop.prevent="onTabBarDrop"></div>
  </div>

  <Teleport to="body">
    <div
      v-if="tabMenu"
      ref="tabMenuEl"
      class="menu-pop neo fixed"
      data-ui="context-menu"
      data-keyboard-nav="vertical"
      :style="tabMenuStyle"
      @contextmenu.prevent
      @click.stop
      @keydown.esc.stop.prevent="dismissTabMenu"
    >
      <button class="!flex items-center gap-1.5" @click="duplicateTab(tabMenu.clientId)">
        <Icon name="copy" :size="13" />{{ $t('复制终端') }}</button>
      <button
        class="!flex items-center gap-1.5"
        :disabled="tabMenuTab?.kind === 'local'"
        :title="tabMenuTab?.kind === 'local' ? t('本机终端没有远程 IP') : t('复制 IP {0}', [tabMenuTab?.host ?? ''])"
        @click="copyTabHost(tabMenu.clientId)"
      >
        <Icon :name="copiedTabId === tabMenu.clientId ? 'check' : 'clipboard-copy'" :size="13" />
        {{ copiedTabId === tabMenu.clientId ? t('已复制 IP') : t('复制IP') }}
      </button>
      <button class="!flex items-center gap-1.5" @click="copyTabName(tabMenu.clientId)">
        <Icon name="clipboard-copy" :size="13" />{{ $t('复制名称') }}
      </button>
      <div class="divider-h my-1"></div>
      <!-- 分屏子菜单 -->
      <div v-if="!tabMenu.splitGroup" class="relative" @mouseenter="openSplitSubmenu" @mouseleave="scheduleSplitClose">
        <button class="!flex items-center gap-1.5 justify-between w-full" type="button" aria-haspopup="true" :aria-expanded="splitSubmenu" @click="openSplitSubmenu" @keydown.right.stop.prevent="openSplitSubmenu">
          <span class="flex items-center gap-1.5">
            <Icon name="columns" :size="13" />{{ $t('分屏') }}</span>
          <Icon name="chevron-right" :size="12" class="text-mist" />
        </button>
        <div
          v-if="splitSubmenu"
          ref="splitMenuEl"
          class="menu-pop neo fixed split-submenu"
          data-ui="context-menu"
          data-keyboard-nav="vertical"
          :style="splitMenuStyle"
          @mouseenter="cancelSplitClose()"
          @mouseleave="scheduleSplitClose"
          @keydown.left.stop.prevent="splitSubmenu = false; ($event.currentTarget as HTMLElement).parentElement?.querySelector<HTMLButtonElement>('button')?.focus()"
        >
          <button @click="splitTab(tabMenu.clientId, 'left')">{{ $t('分屏到左侧') }}</button>
          <button @click="splitTab(tabMenu.clientId, 'right')">{{ $t('分屏到右侧') }}</button>
          <button @click="splitTab(tabMenu.clientId, 'up')">{{ $t('分屏到上方') }}</button>
          <button @click="splitTab(tabMenu.clientId, 'down')">{{ $t('分屏到下方') }}</button>
        </div>
      </div>
      <div class="divider-h my-1"></div>
      <button v-if="!isWebMode() && tabMenuTab?.sessionId" class="!flex items-center gap-1.5" @click="openDetachedTerminal(tabMenuTab)">
        <Icon name="terminal" :size="13" />
        {{ $t('独立窗口终端') }}
      </button>
      <button v-if="!isWebMode() && tabMenuTab?.sessionId && tabMenuTab?.kind !== 'local'" class="!flex items-center gap-1.5" @click="openDetachedSFTP(tabMenuTab)">
        <Icon name="folder" :size="13" />
        {{ $t('独立窗口 SFTP') }}
      </button>
      <div class="divider-h my-1"></div>
      <button v-if="tabMenu.splitGroup" @click="activateSplitGroup(); closeTabMenu()">{{ $t('显示分屏') }}</button>
      <button v-else @click="sessions.activateTab(tabMenu.clientId); closeTabMenu()">{{ $t('切换到此标签') }}</button>
      <template v-if="tabMenu.splitGroup">
        <button @click="sessions.reorientSplit('row'); closeTabMenu()">{{ $t('整个分屏组横排') }}</button>
        <button @click="sessions.reorientSplit('column'); closeTabMenu()">{{ $t('整个分屏组竖排') }}</button>
        <button @click="sessions.equalizeSplit(); closeTabMenu()">{{ $t('均分面板') }}</button>
      </template>
      <button v-if="splitTabIds.has(tabMenu.clientId)" @click="sessions.togglePaneFocus(tabMenu.clientId); closeTabMenu()">{{ sessions.paneZoomed ? $t('退出聚焦') : $t('聚焦当前终端') }}</button>
      <button v-if="sessions.panes" @click="sessions.cancelSplit(); closeTabMenu()">{{ $t('取消分屏') }}</button>
      <button v-if="tabMenu.splitGroup" @click="sessions.closeSplitGroup(); closeTabMenu()">{{ $t('关闭分屏组') }}</button>
      <template v-else>
        <button @click="close(tabMenu.clientId); closeTabMenu()">{{ $t('关闭标签') }}</button>
        <button @click="closeOthers(tabMenu.clientId)">{{ $t('关闭其他标签') }}</button>
      </template>
      <button class="danger" @click="closeAll">{{ $t('关闭全部标签') }}</button>
    </div>
  </Teleport>
</template>

<style scoped>
.tab, .side-tab {
  -webkit-user-select: none;
  user-select: none;
}
.tab-main {
  display: flex;
  flex: 1;
  min-width: 0;
  align-items: center;
  align-self: stretch;
  gap: inherit;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;
}
.tab-close { padding: 0; border: 0; }
:is(.tab, .side-tab):focus-within .tab-close { opacity: 1; }
</style>
