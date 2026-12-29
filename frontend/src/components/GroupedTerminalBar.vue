<script setup lang="ts">
import {t} from '../i18n'
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch, type ComponentPublicInstance} from 'vue'
import Icon from './Icon.vue'
import GroupedTerminalTools from './GroupedTerminalTools.vue'
import {useSessionsStore} from '../stores/sessions'
import {getDisplayRect} from '../utils/dom'
import {requestTabContextMenu, requestTerminalGroupMenu} from '../utils/tab-context-menu'
import {terminalGroupKey, terminalName, terminalStatus, terminalStatusMark} from '../utils/terminal-groups'
import type {SessionTab} from '../types'

const props = defineProps<{
  tab: SessionTab
  tabs: SessionTab[]
  navCollapsed: boolean
  renameId?: string
  showRemoveDrop?: boolean
  stripDropActive?: boolean
}>()
const emit = defineEmits<{
  command: []
  expandNav: []
  add: [id: string]
  togglePanel: [panel: 'sftp' | 'sysinfo']
  rename: [id: string]
  removeDragOver: [event: DragEvent]
  removeDragLeave: [event: DragEvent]
  removeDrop: [event: DragEvent]
}>()
const sessions = useSessionsStore()
const SPLIT_TAB = 'split-group'
interface ToolbarTab {id: string; tab?: SessionTab}
const splitTabs = computed(() => props.tabs.filter(tab => sessions.leafByTabId(tab.clientId)))
const splitIds = computed(() => new Set(splitTabs.value.map(tab => tab.clientId)))
const items = computed<ToolbarTab[]>(() => {
  if (splitTabs.value.length < 2) return props.tabs.map(tab => ({id: tab.clientId, tab}))
  const first = splitTabs.value[0]!.clientId
  return props.tabs.flatMap<ToolbarTab>(tab => {
    if (tab.clientId === first) return [{id: SPLIT_TAB}]
    return splitIds.value.has(tab.clientId) ? [] : [{id: tab.clientId, tab}]
  })
})
const selectedId = computed(() => sessions.splitShown && splitTabs.value.length > 1 ? SPLIT_TAB : props.tab.clientId)
const splitName = computed(() => t('分屏 · {0}', [splitTabs.value.length]))
const splitTooltip = computed(() => [
  splitName.value, splitTabs.value.map(terminalName).join(' / '), t('拖到空白处取消分屏'),
].join('\n'))
const bar = ref<HTMLElement>()
const left = ref<HTMLElement>()
const prefix = ref<HTMLElement>()
const add = ref<HTMLElement>()
const probes = ref<HTMLElement>()
const editing = computed(() => props.tabs.find(tab => tab.clientId === props.renameId))
const renameText = ref('')
const renameStyle = ref<Record<string, string>>({})
const metrics = ref({width: 96, gap: 4, level: 0})
const popupEditor = computed(() => !!editing.value &&
  (metrics.value.width < 120 || splitIds.value.has(editing.value.clientId)))
const tabButtons = new Map<string, HTMLElement>()
function setTabButton(id: string, element: Element | ComponentPublicInstance | null) {
  if (element instanceof HTMLElement) tabButtons.set(id, element)
  else tabButtons.delete(id)
}
const sortTarget = ref<{id: string; after: boolean} | null>(null)
let observer: ResizeObserver | undefined

function measure() {
  if (!bar.value || !left.value || !probes.value || !items.value.length) return
  const box = getComputedStyle(bar.value)
  const leftGap = parseFloat(getComputedStyle(left.value).columnGap) || 0
  const prefixWidth = prefix.value ? prefix.value.offsetWidth + leftGap : 0
  const total = bar.value.clientWidth - parseFloat(box.paddingLeft) - parseFloat(box.paddingRight) -
    parseFloat(box.columnGap) - prefixWidth - (add.value?.offsetWidth ?? 0) - leftGap * 2
  const widths = Array.from(probes.value.children, el => (el as HTMLElement).offsetWidth)
  const count = items.value.length
  const level = widths.findIndex(width => (total - width - (count - 1) * 4) / count >= 96)
  const selected = level < 0 ? widths.length - 1 : level
  const available = total - (widths[selected] || 0)
  const gap = Math.min(4, Math.max(0, Math.floor((available / count - 14) / 2)))
  const usable = available - (count - 1) * gap
  // Keep the group close button reachable even when the remaining tabs only fit a number.
  const compactSplit = splitTabs.value.length > 1 && count > 1 && usable / count < 48
  const width = compactSplit ? (usable - 48) / (count - 1) : usable / count
  metrics.value = {level: selected, gap, width: Math.min(176, Math.max(0, width))}
  if (editing.value) positionEditor(editing.value.clientId)
}

onMounted(() => {
  observer = new ResizeObserver(measure)
  if (bar.value) observer.observe(bar.value)
  for (const child of Array.from(probes.value?.children ?? [])) observer.observe(child)
  void document.fonts?.ready.then(measure)
  window.addEventListener('blur', cancelDrag)
  window.addEventListener('keydown', cancelOnEscape, true)
  measure()
})
onBeforeUnmount(() => {
  observer?.disconnect()
  window.removeEventListener('blur', cancelDrag)
  window.removeEventListener('keydown', cancelOnEscape, true)
  cancelDrag()
})
watch(() => [items.value.length, splitTabs.value.length, props.navCollapsed], measure, {flush: 'post'})

function buttonFor(id: string) {
  return tabButtons.get(splitIds.value.has(id) ? SPLIT_TAB : id)
}

function positionEditor(id: string) {
  const button = buttonFor(id)
  if (!button) return
  const rect = getDisplayRect(button)
  renameStyle.value = {
    left: Math.max(4, Math.min(rect.left, window.innerWidth - 212)) + 'px',
    top: (rect.bottom + 4) + 'px',
  }
}

watch(() => editing.value?.clientId, async id => {
  if (!id || !editing.value) return
  renameText.value = editing.value.terminalAlias ?? terminalName(editing.value)
  positionEditor(id)
  await nextTick()
  const input = bar.value?.querySelector<HTMLInputElement>('.inline-rename') ??
    document.querySelector<HTMLInputElement>('[data-ui="group-rename-popover"]')
  input?.focus()
  input?.select()
})

function commitRename(event: KeyboardEvent, id: string) {
  if (event.isComposing || event.keyCode === 229) return
  sessions.renameTerminal(id, renameText.value)
  emit('rename', '')
  buttonFor(id)?.focus()
}
function cancelRename(id: string, focus = false) {
  emit('rename', '')
  if (focus) buttonFor(id)?.focus()
}
function openMenu(event: MouseEvent | KeyboardEvent, item: ToolbarTab) {
  const trigger = event.currentTarget as HTMLElement
  const rect = getDisplayRect(trigger)
  const point = {trigger, x: event instanceof MouseEvent ? event.clientX : rect.left,
    y: event instanceof MouseEvent ? event.clientY : rect.bottom}
  if (item.tab) requestTabContextMenu({...point, clientId: item.id})
  else requestTerminalGroupMenu({...point, key: terminalGroupKey(props.tab), split: true})
}

function selectItem(id: string) {
  if (id === SPLIT_TAB) sessions.showSplit()
  else sessions.activateTab(id)
}

function onKey(event: KeyboardEvent, item: ToolbarTab) {
  if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) {
    event.preventDefault()
    event.stopPropagation()
    openMenu(event, item)
  } else if (event.key === 'F2' && item.tab) {
    event.preventDefault()
    emit('rename', item.id)
  } else if (['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) {
    event.preventDefault()
    event.stopPropagation()
    const list = items.value
    const index = list.indexOf(item)
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? list.length - 1 :
      (index + list.length + (event.key === 'ArrowLeft' ? -1 : 1)) % list.length
    const id = list[next]?.id
    if (id) {
      selectItem(id)
      tabButtons.get(id)?.focus()
    }
  }
}

async function ungroup() {
  sessions.cancelSplit()
  await nextTick()
  tabButtons.get(props.tab.clientId)?.focus()
}

let gesture: {id: string; pointer: number; x: number; y: number; trigger: HTMLElement} | undefined
let pressTimer: ReturnType<typeof setTimeout> | undefined
let dropZone: HTMLElement | null = null
let suppressClick = false

function startGesture(event: PointerEvent, id: string) {
  if (event.pointerType === 'mouse' || event.button !== 0 || event.isPrimary === false || props.renameId) return
  finishGesture()
  suppressClick = false
  gesture = {id, pointer: event.pointerId, x: event.clientX, y: event.clientY, trigger: event.currentTarget as HTMLElement}
  pressTimer = setTimeout(beginDrag, 250)
  window.addEventListener('pointermove', moveGesture)
  window.addEventListener('pointerup', endGesture)
  window.addEventListener('pointercancel', finishGesture)
}

function onTabDragStart(event: DragEvent, id: string) {
  if (props.renameId || gesture) {
    event.preventDefault()
    return
  }
  suppressClick = false
  setDragSource(id)
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', id)
  }
}

function setDragSource(id: string) {
  sessions.draggingSplitGroup = id === SPLIT_TAB
  sessions.draggingTabId = id === SPLIT_TAB ? '' : id
}

function isDragging() {
  return sessions.draggingSplitGroup || !!sessions.draggingTabId
}

function cancelDrag() {
  finishGesture()
  sessions.draggingSplitGroup = false
  if (props.tabs.some(tab => tab.clientId === sessions.draggingTabId)) {
    sessions.draggingTabId = ''
  }
  sortTarget.value = null
}

function beginDrag() {
  if (!gesture || isDragging()) return
  gesture.trigger.setPointerCapture?.(gesture.pointer)
  setDragSource(gesture.id)
  suppressClick = true
}

function sendDrag(el: HTMLElement, type: string, event: PointerEvent, relatedTarget: EventTarget | null = null) {
  el.dispatchEvent(new DragEvent(type, {clientX: event.clientX, clientY: event.clientY, relatedTarget, bubbles: true, cancelable: true}))
}

function moveGesture(event: PointerEvent) {
  if (!gesture || event.pointerId !== gesture.pointer) return
  if (!isDragging() && Math.hypot(event.clientX - gesture.x, event.clientY - gesture.y) > 6) beginDrag()
  if (!isDragging()) return
  const next = document.elementFromPoint(event.clientX, event.clientY)?.closest<HTMLElement>('[data-group-drop]') ?? null
  if (dropZone && dropZone !== next) sendDrag(dropZone, 'dragleave', event, next)
  dropZone = next
  if (dropZone) sendDrag(dropZone, 'dragover', event)
}

function endGesture(event: PointerEvent) {
  if (!gesture || event.pointerId !== gesture.pointer) return
  if (isDragging()) {
    moveGesture(event)
    if (dropZone) sendDrag(dropZone, 'drop', event)
  }
  finishGesture()
}
function finishGesture() {
  clearTimeout(pressTimer)
  window.removeEventListener('pointermove', moveGesture)
  window.removeEventListener('pointerup', endGesture)
  window.removeEventListener('pointercancel', finishGesture)
  const completed = gesture
  gesture = undefined
  dropZone = null
  sortTarget.value = null
  if (completed && suppressClick) {
    if (completed.trigger.hasPointerCapture?.(completed.pointer)) completed.trigger.releasePointerCapture(completed.pointer)
    completed.trigger.dispatchEvent(new Event('dragend', {bubbles: true}))
  }
}
function cancelOnEscape(event: KeyboardEvent) {
  if (event.key !== 'Escape' || !gesture) return
  finishGesture()
  event.stopPropagation()
}
function activate(id: string) {
  if (suppressClick) { suppressClick = false; return }
  selectItem(id)
}

function onSortOver(event: DragEvent, id: string) {
  const source = sessions.draggingTabId
  if (!source || source === id || !props.tabs.some(tab => tab.clientId === source)) return
  if (id === SPLIT_TAB && splitIds.value.has(source)) return
  event.preventDefault()
  const rect = getDisplayRect(event.currentTarget as HTMLElement)
  sortTarget.value = {id, after: event.clientX > rect.left + rect.width / 2}
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
}
function onSortLeave(event: DragEvent) {
  if (event.relatedTarget instanceof Node && (event.currentTarget as HTMLElement).contains(event.relatedTarget)) return
  sortTarget.value = null
}
function sortTabs(event: DragEvent, id: string) {
  onSortOver(event, id)
  const target = sortTarget.value
  const sourceId = sessions.draggingTabId
  const anchorId = id === SPLIT_TAB ? splitTabs.value[0]?.clientId : id
  if (target?.id === id && anchorId) {
    if (splitIds.value.has(sourceId)) sessions.detachTabFromSplit(sourceId)
    sessions.moveGroupTab(sourceId, anchorId, target.after ? 'after' : 'before')
    cancelDrag()
  } else sortTarget.value = null
}
</script>

<template>
  <header ref="bar" class="group-terminal-bar" data-ui="topbar"
    :data-tab-width="metrics.width" :data-tool-level="metrics.level">
    <div ref="left" class="group-terminal-left">
      <button v-if="navCollapsed" ref="prefix" type="button" class="group-add group-expand"
        :title="t('展开导航')" :aria-label="t('展开导航')" @click="emit('expandNav')">
        <Icon name="chevrons-right" :size="14" />
      </button>
      <div class="group-tablist" role="tablist" :aria-label="t('会话')" :style="{gap: metrics.gap + 'px'}">
        <div v-for="item in items" :key="item.id" class="group-tab"
          :class="{selected: item.id === selectedId,
            dragging: item.tab ? item.id === sessions.draggingTabId : sessions.draggingSplitGroup,
            'sort-before': sortTarget?.id === item.id && !sortTarget.after,
            'sort-after': sortTarget?.id === item.id && sortTarget.after}"
          :data-tab-id="item.tab?.clientId" :data-ui="item.tab ? undefined : 'split-group-tab'"
          :style="{width: (item.tab ? metrics.width : Math.max(48, metrics.width)) + 'px'}" data-group-drop
          @dragover="onSortOver($event, item.id)" @dragleave="onSortLeave" @drop.prevent="sortTabs($event, item.id)">
          <button type="button" role="tab" class="group-tab-select" data-terminal-tab
            :ref="el => setTabButton(item.id, el)"
            :aria-controls="item.tab ? 'terminal-panel-' + item.id : splitTabs.map(tab => 'terminal-panel-' + tab.clientId).join(' ')"
            :tabindex="item.id === selectedId ? 0 : -1" :aria-selected="item.id === selectedId"
            :aria-label="item.tab ? [terminalName(item.tab), terminalStatus(item.tab)].filter(Boolean).join(' · ') : splitName"
            :title="item.tab ? [terminalName(item.tab), terminalStatus(item.tab)].filter(Boolean).join(' · ') : splitTooltip"
            @click="activate(item.id)" @dblclick="item.tab && emit('rename', item.id)"
            @keydown="onKey($event, item)" @pointerdown.right.prevent @contextmenu.prevent="openMenu($event, item)"
            :draggable="!renameId"
            @dragstart="onTabDragStart($event, item.id)" @dragend="cancelDrag"
            @pointerdown.left="startGesture($event, item.id)">
            <template v-if="item.tab">
              <span v-if="metrics.width >= 62" class="group-tab-status" :data-status="item.tab.status" aria-hidden="true">{{ terminalStatusMark(item.tab.status) }}</span>
              <span v-if="metrics.width >= 62" class="group-tab-text">{{ terminalName(item.tab) }}</span>
              <span v-else-if="metrics.width >= 17" class="group-tab-number">{{ item.tab.terminalNumber ?? 1 }}</span>
              <span v-else class="group-tab-mark" aria-hidden="true"></span>
            </template>
            <template v-else>
              <Icon name="columns" :size="13" />
              <span v-if="metrics.width >= 62" class="group-tab-text">{{ splitName }}</span>
              <span v-else class="group-tab-number">{{ splitTabs.length }}</span>
            </template>
          </button>
          <button v-if="item.tab && metrics.width >= 86" class="group-tab-close" type="button" :title="t('关闭')"
            :aria-label="t('关闭 {0}', [terminalName(item.tab)])" @click="sessions.closeTab(item.id)">
            <Icon name="close" :size="11" />
          </button>
          <button v-if="!item.tab && metrics.width >= 136" type="button" class="group-ungroup"
            :aria-label="t('取消分屏（保留终端）')" :title="t('取消分屏（保留终端）')" @click="ungroup">{{ t('取消分屏') }}</button>
          <button v-if="!item.tab" type="button" class="group-tab-close"
            :aria-label="t('关闭分屏组')" :title="t('关闭分屏组')" @click.stop="sessions.closeSplitGroup()">
            <Icon name="close" :size="11" />
          </button>
          <input v-if="item.tab && renameId === item.id && !popupEditor" v-model="renameText"
            class="inline-rename" data-terminal-rename :aria-label="t('重命名')" @blur="cancelRename(item.id)"
            @keydown.enter.prevent="commitRename($event, item.id)" @keydown.esc.stop.prevent="cancelRename(item.id, true)" />
        </div>
      </div>
      <button type="button" ref="add" class="group-add" data-ui="add-group-terminal" :title="t('新建终端')"
        :aria-label="t('新建终端')" @click="emit('add', tab.clientId)"><Icon name="plus" :size="15" /></button>
      <div class="group-strip-drop" :class="{active: stripDropActive}" :data-group-drop="showRemoveDrop ? 'strip' : undefined"
        @dragover="emit('removeDragOver', $event)" @dragleave="emit('removeDragLeave', $event)" @drop="emit('removeDrop', $event)">
        <span v-if="showRemoveDrop">{{ sessions.draggingSplitGroup ? t('取消分屏') : t('移出分屏') }}</span>
      </div>
    </div>
    <GroupedTerminalTools :tab="tab" :level="metrics.level" :panel-visible="sessions.sftpVisible" :panel="sessions.rightPanel"
      @command="emit('command')" @toggle-panel="emit('togglePanel', $event)" />
    <div ref="probes" class="group-tool-probes" inert aria-hidden="true">
      <GroupedTerminalTools v-for="level in 4" :key="level" :tab="tab" :level="level - 1" measuring />
    </div>
    <Teleport to="body">
      <input v-if="editing && popupEditor" v-model="renameText" class="neo group-rename-popup"
        data-ui="group-rename-popover" data-terminal-rename :style="renameStyle" :aria-label="t('重命名')"
        @blur="cancelRename(editing.clientId)" @keydown.enter.prevent="commitRename($event, editing.clientId)"
        @keydown.esc.stop.prevent="cancelRename(editing.clientId, true)" />
    </Teleport>
  </header>
</template>

<style scoped>
.group-terminal-bar { position:relative; display:grid; grid-template-columns:minmax(0, 1fr) auto; align-items:center; gap:5px; padding:0 6px; min-height:44px; background:var(--toolbar-bg); border-bottom:1px solid var(--line); flex-shrink:0; }
.group-terminal-left, .group-tablist, .group-tab, .group-tab-select { display:flex; align-items:center; min-width:0; }
.group-terminal-left { gap:3px; }
.group-tab { position:relative; flex:none; height:28px; border-radius:var(--radius-sm); overflow:hidden; }
.group-tab:not(.selected):hover { background:color-mix(in srgb, var(--accent-bg) 8%, transparent); }
.group-tab.selected { background:color-mix(in srgb, var(--accent-bg) 20%, transparent); font-weight:650; color:var(--foreground); }
.group-tab.dragging { opacity:.65; }
.group-tab-select { flex:1; height:100%; justify-content:center; gap:4px; overflow:hidden; cursor:grab; touch-action:none; }
.group-tab-select:focus-visible { outline:1px solid var(--primary); outline-offset:-1px; }
.group-tab-text { min-width:0; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; font-size:11px; }
.group-tab-status { font-size:10px; flex:none; }
.group-tab-status[data-status=connected] { color:var(--status-success); }
.group-tab-status[data-status=connecting] { color:var(--warning); }
.group-tab-status[data-status=error] { color:var(--destructive); }
.group-tab-number { font-size:10px; }
.group-tab-mark { height:9px; width:2px; max-width:100%; background:currentColor; opacity:.65; }
.group-tab-close, .group-add, .group-ungroup { display:grid; place-items:center; width:20px; height:26px; flex:none; border-radius:var(--radius-sm); }
.group-add { width:25px; }
.group-ungroup { width:auto; padding:0 5px; font-size:11px; white-space:nowrap; color:var(--text-secondary); }
.group-add:hover, .group-tab-close:hover, .group-ungroup:hover { background:var(--hover-strong); color:var(--foreground); }
.group-strip-drop { flex:1; min-width:0; height:28px; display:grid; place-items:center; overflow:hidden; border-radius:var(--radius-sm); }
.group-strip-drop span { font-size:11px; white-space:nowrap; color:var(--text-muted); pointer-events:none; }
.group-strip-drop.active { background:var(--accent-weak-bg); outline:1px solid var(--accent-border); outline-offset:-1px; }
.group-terminal-bar, .group-terminal-bar button, .group-terminal-bar input { --wails-draggable:no-drag; -webkit-app-region:no-drag; user-select:none; }
.group-tool-probes { position:absolute; display:grid; justify-items:start; width:max-content; visibility:hidden; pointer-events:none; }
.sort-before { box-shadow:inset 2px 0 var(--primary); }
.sort-after { box-shadow:inset -2px 0 var(--primary); }
.inline-rename { position:absolute; inset:0; width:100%; padding:0 5px; background:var(--surface-1); font-size:11px; }
.group-rename-popup { position:fixed; z-index:95; width:208px; padding:5px 8px; color:var(--foreground); }
</style>
