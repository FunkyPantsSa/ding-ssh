<script lang="ts" setup>
import {t} from '../i18n'

import {computed} from 'vue'
import SplitDivider from './SplitDivider.vue'
import Icon from './Icon.vue'
import {useSessionsStore} from '../stores/sessions'
import {getDisplayRect} from '../utils/dom'
import {requestTabContextMenu} from '../utils/tab-context-menu'
import type {PaneLayout} from '../panes/layout'
import type {PaneRect, SessionTab} from '../types'

defineOptions({name: 'SplitView'})

const props = defineProps<{layout: PaneLayout}>()
const sessions = useSessionsStore()

// 叶子 rect 列表（供模板遍历）：依赖 props.layout，随 App 重算更新
const leafList = computed(() => Array.from(props.layout.leafRects.entries()).map(([paneId, rect]) => ({paneId, rect})))

function rectStyle(rect: PaneRect | undefined) {
  if (!rect) return {display: 'none'}
  return {
    left: rect.left + 'px',
    top: rect.top + 'px',
    width: rect.width + 'px',
    height: rect.height + 'px',
  }
}

function statusDot(status: string): string {
  const map: Record<string, string> = {
    connecting: 'bg-[var(--warning)]',
    connected: 'bg-[var(--primary-hover)]',
    closed: 'bg-[var(--muted-foreground)]',
    error: 'bg-[var(--destructive)]',
  }
  return map[status] ?? 'bg-[var(--muted-foreground)]'
}

/** 叶子当前绑定的标签（模板中按 paneId 取）。 */
function paneTab(paneId: string): SessionTab | undefined {
  const leaf = sessions.findPane(paneId)
  const id = leaf?.paneActiveId
  return id ? sessions.tabs.find((t) => t.clientId === id) : undefined
}

/** A pane header moves only its own terminal. */
function onHeaderDragStart(e: DragEvent, paneId: string) {
  sessions.setFocusedPane(paneId)
  sessions.draggingSplitGroup = false
  sessions.draggingTabId = paneTab(paneId)?.clientId ?? ''
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', sessions.draggingTabId)
  }
}

function openPaneTabMenu(e: MouseEvent, paneId: string) {
  const clientId = sessions.findPane(paneId)?.paneActiveId
  if (!clientId) return
  requestTabContextMenu({
    clientId,
    x: e.clientX,
    y: e.clientY,
    trigger: e.currentTarget as HTMLElement,
  })
}

function onHeaderKeydown(e: KeyboardEvent, paneId: string) {
  if (e.key !== 'ContextMenu' && !(e.shiftKey && e.key === 'F10')) return
  e.preventDefault()
  e.stopPropagation()
  const rect = getDisplayRect(e.currentTarget as HTMLElement)
  const clientId = sessions.findPane(paneId)?.paneActiveId
  if (!clientId) return
  requestTabContextMenu({clientId, x: rect.left, y: rect.bottom, trigger: e.currentTarget as HTMLElement})
}
</script>

<template>
  <div class="split-root" data-keyboard-nav="grid">
    <!-- 叶子格子：纯标题栏格头（可拖拽改方向）+ 分隔条 -->
    <template v-for="leafItem in leafList" :key="leafItem.paneId">
      <div
        class="split-leaf"
        :class="sessions.focusedPaneId === leafItem.paneId ? 'focused' : ''"
        :style="rectStyle(leafItem.rect)"
      >
        <div class="split-pane-toolbar">
        <button
          type="button"
          class="split-pane-header"
          :aria-pressed="sessions.focusedPaneId === leafItem.paneId"
          draggable="true"
          @click="sessions.setFocusedPane(leafItem.paneId)"
          @pointerdown.right.prevent
          @mousedown.right.prevent
          @contextmenu.prevent="openPaneTabMenu($event, leafItem.paneId)"
          @keydown="onHeaderKeydown($event, leafItem.paneId)"
          @dragstart="onHeaderDragStart($event, leafItem.paneId)"
          @dragend="sessions.draggingTabId = ''; sessions.draggingSplitGroup = false"
        >
          <span class="w-1.5 h-1.5 rounded-full shrink-0" :class="statusDot(paneTab(leafItem.paneId)?.status ?? 'closed')"></span>
          <span class="truncate" :title="paneTab(leafItem.paneId)?.serverName">{{ paneTab(leafItem.paneId)?.serverName ?? t('（空）') }}</span>
        </button>
        <button type="button" class="split-pane-focus" :aria-label="sessions.paneZoomed ? t('退出聚焦') : t('聚焦当前终端')"
          :title="sessions.paneZoomed ? t('退出聚焦') : t('聚焦当前终端')" :aria-pressed="!!sessions.paneZoomed"
          @click="sessions.togglePaneFocus(paneTab(leafItem.paneId)?.clientId ?? '')">
          <Icon :name="sessions.paneZoomed ? 'minimize' : 'maximize'" :size="12" />
        </button>
        </div>
      </div>
    </template>

    <!-- 分隔条 -->
    <template v-for="d in layout.dividers" :key="d.key">
      <div
        class="split-divider"
        :class="d.direction === 'row' ? 'v' : 'h'"
        :style="{left: d.x + 'px', top: d.y + 'px', width: d.w + 'px', height: d.h + 'px'}"
      >
        <SplitDivider
          :direction="d.direction"
          :parent-id="d.parentId"
          :index="d.index"
          :axis-total="d.axisTotal"
          :pair-pixels="d.pairPixels"
          :ratio="d.ratio"
          :min-ratio="d.minRatio"
          :max-ratio="d.maxRatio"
        />
      </div>
    </template>
  </div>
</template>

<style scoped>
.split-root {
  position: absolute;
  inset: 0;
  overflow: hidden;
  pointer-events: none;
}
.split-leaf {
  position: absolute;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border-radius: var(--radius-sm);
  pointer-events: none;
}
.split-leaf.focused {
  box-shadow: inset 0 0 0 1px var(--primary-border);
}
.split-pane-toolbar { display:flex; height:28px; flex-shrink:0; background:var(--surface-1); pointer-events:auto; }
.split-pane-focus { display:grid; place-items:center; width:28px; height:28px; flex-shrink:0; color:var(--text-secondary); border-bottom:1px solid var(--line); }
.split-pane-focus:hover { background:var(--hover-strong); color:var(--foreground); }
.split-pane-header {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 0 10px;
  width: 100%;
  border: 0;
  background: var(--surface-1);
  border-bottom: 1px solid var(--line);
  flex-shrink: 0;
  height: 28px;
  border-radius: var(--radius-sm) var(--radius-sm) 0 0;
  pointer-events: auto;
  font-size: 11.5px;
  color: var(--foreground);
  text-align: left;
  cursor: grab;
  user-select: none;
}
.split-pane-header:hover { background: var(--hover-strong); }
.split-divider {
  position: absolute;
  z-index: 5;
  pointer-events: auto;
}
</style>
