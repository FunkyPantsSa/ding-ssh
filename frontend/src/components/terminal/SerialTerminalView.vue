<script setup lang="ts">
import '@xterm/xterm/css/xterm.css'
import {SerialSize} from '../../../bindings/ding-ssh/internal/apphost/recordingservice'
import {Terminal} from '@xterm/xterm'
import {FitAddon} from '@xterm/addon-fit'
import {SearchAddon} from '@xterm/addon-search'
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {t} from '../../i18n'
import {useSerialSession} from '../../composables/useSerialSession'
import {useSessionsStore} from '../../stores/sessions'
import {useSerialProfilesStore} from '../../stores/serialProfiles'
import {useSettingsStore} from '../../stores/settings'
import {useUIStore} from '../../stores/ui'
import {ClipboardGetText, ClipboardSetText} from '../../services/desktop'
import {hasOpenModal, shouldFocusTerminal} from '../../utils/terminal-focus'
import {handleTerminalPasteEvent, handleTerminalPasteShortcut, isTerminalCopyShortcut} from '../../utils/terminal-clipboard'
import {isTerminalSearchShortcut} from '../../utils/terminal-search'
import {shouldBypassXtermKey} from '../../utils/terminal-input'
import {serialParameters, serialText} from '../../utils/serial'
import {monoFontStack} from '../../theme/engine'
import type {SerialSessionTab} from '../../types'
import {Button, Dialog, Input} from '../ui'
import TerminalContextMenu from './TerminalContextMenu.vue'
import TerminalPasteDialog from './TerminalPasteDialog.vue'

const props = defineProps<{tab: SerialSessionTab; paneId?: string}>()
const sessions = useSessionsStore()
const profiles = useSerialProfilesStore()
const settings = useSettingsStore()
const ui = useUIStore()
const root = ref<HTMLElement>()
const surface = ref<HTMLElement>()
const searchRoot = ref<HTMLElement>()
const searchOpen = ref(false)
const searchQuery = ref('')
const searchStatus = ref('')
const menu = ref<{x: number; y: number}>()
const pasteDialog = ref(false)
const multiline = ref(false)
const latestDialog = ref(false)
const fontOffset = ref(0)
let pendingPaste = ''
let term: Terminal | undefined
let observer: ResizeObserver | undefined
let fit: FitAddon | undefined
let search: SearchAddon | undefined

const active = computed(() => props.paneId ? sessions.focusedPaneId === props.paneId : sessions.activeId === props.tab.clientId)
const canInteract = () => active.value && ui.view === 'workspace' && !ui.cmdOpen && !ui.terminalSidebarOpen && !hasOpenModal()
const canPaste = () => canInteract() && props.tab.status === 'connected'
const {connect, send, dispose, inputNotice, hasOutput} = useSerialSession(props.tab, bytes =>
  new Promise(resolve => term ? term.write(bytes, resolve) : resolve()))
const latest = computed(() => {
  const saved = profiles.profiles.find(profile => profile.id === props.tab.profileId)
  if (!saved) return
  const previous = props.tab.options
  const next = saved.options
  if (serialParameters(previous) !== serialParameters(next) ||
      ['vid', 'pid', 'serialNumber'].some(field => previous.deviceHint[field as keyof typeof previous.deviceHint] !== next.deviceHint[field as keyof typeof next.deviceHint])) return saved
})

function focus(intent: 'background' | 'activate' = 'background') {
  if (props.tab.status === 'connected' && shouldFocusTerminal({
    root: root.value, terminal: surface.value, active: active.value, workspace: ui.view === 'workspace',
    overlayOpen: ui.cmdOpen || ui.terminalSidebarOpen || searchOpen.value, intent,
  })) term?.focus()
}

function paste(text: string) {
  if (!text || props.tab.status !== 'connected' || !active.value) return
  if (/[\r\n]/.test(text)) {
    if (serialText(text, props.tab.options.enterMode, true).length > 64 * 1024) {
      inputNotice.value = t('输入队列最多 64 KiB，请分段粘贴')
      return
    }
    pendingPaste = text
    multiline.value = true
    return
  }
  send(serialText(text, props.tab.options.enterMode, true))
  void nextTick(() => focus('activate'))
}

function confirmPaste() {
  const text = pendingPaste
  multiline.value = false
  pendingPaste = ''
  send(serialText(text, props.tab.options.enterMode, true))
  void nextTick(() => focus('activate'))
}

async function pasteClipboard() {
  menu.value = undefined
  if (!canPaste()) return
  const id = props.tab.sessionId
  try {
    const text = await ClipboardGetText()
    if (id === props.tab.sessionId && canPaste()) paste(text)
  } catch {
    if (id === props.tab.sessionId && canPaste()) pasteDialog.value = true
  }
}

function onPaste(event: ClipboardEvent) {
  if (canPaste()) handleTerminalPasteEvent(event, paste)
  else {
    event.preventDefault()
    event.stopPropagation()
  }
}

function copy() {
  menu.value = undefined
  const selection = term?.getSelection()
  if (selection) void ClipboardSetText(selection).catch(() => {})
  focus('activate')
}

function find(previous = false) {
  if (!searchQuery.value) {
    search?.clearDecorations()
    term?.clearSelection()
    searchStatus.value = ''
    return
  }
  const options = {decorations: {
    matchBackground: '#73551a', matchBorder: '#efbf52', matchOverviewRuler: '#efbf52',
    activeMatchBackground: '#175a88', activeMatchBorder: '#70c8ff', activeMatchColorOverviewRuler: '#70c8ff',
  }}
  const found = previous ? search?.findPrevious(searchQuery.value, options) : search?.findNext(searchQuery.value, options)
  if (!found) searchStatus.value = t('无匹配结果')
}

function closeSearch() {
  searchOpen.value = false
  search?.clearDecorations()
  term?.clearSelection()
  focus('activate')
}

function onSearch(event: KeyboardEvent) {
  if (!canInteract() || !isTerminalSearchShortcut(event, true, searchRoot.value)) return
  event.preventDefault()
  event.stopImmediatePropagation()
  searchOpen.value = true
  void nextTick(() => searchRoot.value?.querySelector('input')?.focus())
}

function onReconnect(event: Event) {
  const detail = (event as CustomEvent<string | {clientId: string; temporary: boolean}>).detail
  const id = typeof detail === 'string' ? detail : detail?.clientId
  if (id === props.tab.clientId && props.tab.status !== 'connecting') {
    void connect(typeof detail === 'object' && detail.temporary ? null : undefined)
  }
}

function reopenLatest() {
  const profile = latest.value
  if (!profile) return
  latestDialog.value = false
  props.tab.options = {...profile.options, deviceHint: {...profile.options.deviceHint}}
  void connect(profile.id)
}

function editParameters() {
  ui.requestSerialParameters(props.tab, 'modify')
}

function openMenu(event: MouseEvent) {
  if (settings.rightClickAction === 'paste' && canPaste()) void pasteClipboard()
  else menu.value = {x: event.clientX, y: event.clientY}
}
function closeMenu() { menu.value = undefined }
function fullscreen() {
  closeMenu()
  if (document.fullscreenElement) void document.exitFullscreen().catch(() => {})
  else if (root.value?.requestFullscreen) void root.value.requestFullscreen().catch(() => {})
}

const theme = computed(() => ({
  ...settings.theme,
  background: settings.theme.background,
  foreground: settings.theme.foreground,
  selectionBackground: settings.theme.selection,
}))
const fontSize = computed(() => Math.max(8, (settings.fonts.terminalFontSize || 13) + fontOffset.value))
function fitSurface() {
  if (surface.value?.clientWidth && surface.value.clientHeight) fit?.fit()
}

onMounted(() => {
  if (!surface.value) return
  term = new Terminal({
    theme: theme.value, fontSize: fontSize.value, fontFamily: monoFontStack(settings.fonts.terminalFont),
    scrollback: 5000, cursorBlink: true, allowProposedApi: true,
  })
  fit = new FitAddon()
  search = new SearchAddon()
  term.loadAddon(fit)
  term.loadAddon(search)
  term.open(surface.value)
  term.onResize(({cols, rows}) => {
    if (props.tab.sessionId) void SerialSize(props.tab.sessionId, cols, rows).catch(() => {})
  })
  watch(() => props.tab.sessionId, id => {
    if (id && term) void SerialSize(id, term.cols, term.rows).catch(() => {})
  })
  search.onDidChangeResults(({resultCount, resultIndex}) => {
    searchStatus.value = resultCount ? `${resultIndex + 1}/${resultCount}` : t('无匹配结果')
  })
  term.attachCustomKeyEventHandler(event => {
    if (event.type !== 'keydown' || event.isComposing) return !shouldBypassXtermKey(event)
    if (isTerminalCopyShortcut(event) && term?.hasSelection()) {
      event.preventDefault()
      copy()
      return false
    }
    if (canPaste() && handleTerminalPasteShortcut(event, false, () => { void pasteClipboard() })) return false
    if (shouldBypassXtermKey(event)) return false
    if (event.key === 'Enter' && !event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
      event.preventDefault()
      if (canPaste()) send(serialText('\n', props.tab.options.enterMode, true))
      return false
    }
    return true
  })
  term.onData(data => { if (canInteract()) send(serialText(data, props.tab.options.enterMode)) })
  term.onBinary(data => { if (canInteract()) send(Uint8Array.from(data, character => character.charCodeAt(0))) })
  surface.value.addEventListener('paste', onPaste, true)
  observer = new ResizeObserver(fitSurface)
  observer.observe(surface.value)
  fitSurface()
  window.addEventListener('keydown', onSearch, true)
  window.addEventListener('click', closeMenu)
  window.addEventListener('terminal:reconnect-active', onReconnect)
  void connect()
})

watch([theme, fontSize, () => settings.fonts.terminalFont], () => {
  if (!term) return
  term.options.theme = theme.value
  term.options.fontSize = fontSize.value
  term.options.fontFamily = monoFontStack(settings.fonts.terminalFont)
  fitSurface()
})
watch([active, () => ui.view], () => {
  if (active.value && ui.view === 'workspace') void nextTick(() => focus('activate'))
}, {flush: 'post'})
watch(() => props.tab.status, status => {
  if (status === 'connected') void nextTick(() => focus())
  else {
    pendingPaste = ''
    multiline.value = false
    pasteDialog.value = false
    term?.blur()
  }
})
watch(searchQuery, () => find())
watch(multiline, open => { if (!open) pendingPaste = '' })
onBeforeUnmount(() => {
  dispose()
  observer?.disconnect()
  window.removeEventListener('keydown', onSearch, true)
  window.removeEventListener('click', closeMenu)
  window.removeEventListener('terminal:reconnect-active', onReconnect)
  surface.value?.removeEventListener('paste', onPaste, true)
  term?.dispose()
  term = undefined
})
</script>

<template>
  <section ref="root" class="relative h-full min-h-0 flex flex-col overflow-hidden" :style="{background: theme.background}" :aria-label="t('串口终端')">
    <div v-if="tab.status !== 'connected'" class="flex flex-wrap items-center gap-2 px-3 py-2 border-b border-[var(--line)] bg-[var(--panel)]">
      <div class="grow min-w-0">
        <p class="text-sm font-semibold" role="status">
          {{ tab.status === 'connecting' ? t('正在打开 {0}', [serialParameters(tab.options)]) : t('串口已断开') }}
        </p>
        <p v-if="tab.message" class="text-xs text-mist">{{ tab.message }}</p>
      </div>
      <template v-if="tab.status !== 'connecting'">
        <Button size="sm" variant="primary" @click="connect()">{{ t('重新打开') }}</Button>
        <Button v-if="latest" size="sm" variant="ghost" @click="latestDialog = true">{{ t('使用最新配置') }}</Button>
        <Button size="sm" variant="ghost" @click="editParameters">{{ t('修改参数') }}</Button>
      </template>
      <Button size="sm" variant="ghost" @click="sessions.closeTab(tab.clientId)">{{ t('关闭标签') }}</Button>
    </div>
    <div v-else-if="inputNotice || !hasOutput" class="px-3 py-1.5 text-xs text-mist bg-[var(--panel)]" role="status">
      {{ inputNotice || t('设备暂无输出，可按 Enter 唤醒，或核对波特率。') }}
    </div>
    <div v-if="searchOpen" ref="searchRoot" class="terminal-search" role="search" :aria-label="t('搜索终端输出')" @keydown.esc.stop.prevent="closeSearch">
      <Input v-model="searchQuery" :aria-label="t('搜索终端输出')" :placeholder="t('搜索终端输出')" @keydown.enter.stop.prevent="find($event.shiftKey)" />
      <span class="text-xs shrink-0" role="status">{{ searchStatus }}</span>
      <Button size="icon" variant="ghost" :aria-label="t('上一个匹配')" @click="find(true)">↑</Button>
      <Button size="icon" variant="ghost" :aria-label="t('下一个匹配')" @click="find()">↓</Button>
      <Button size="icon" variant="ghost" :aria-label="t('关闭搜索')" @click="closeSearch">×</Button>
    </div>
    <div ref="surface" class="flex-1 min-h-0 p-2" :class="{'serial-readonly': tab.status !== 'connected'}" @contextmenu.prevent.stop="openMenu" />
    <TerminalContextMenu v-if="menu" :position="menu" :log-tracking="false" serial
      @copy="copy" @paste="pasteClipboard" @select-all="term?.selectAll(); closeMenu()"
      @clear="term?.clear(); closeMenu()" @font="fontOffset += $event; closeMenu()" @fullscreen="fullscreen" @close="closeMenu" />
    <TerminalPasteDialog v-model="pasteDialog" @paste="paste" />
    <Dialog v-model="multiline" :title="t('粘贴多行文本')" :width="420">
      <p class="text-sm text-mist">{{ t('按 {0} 发送换行，并将文本写入当前串口？', [tab.options.enterMode.toUpperCase()]) }}</p>
      <template #footer>
        <Button variant="ghost" @click="multiline = false">{{ t('取消') }}</Button>
        <Button variant="primary" @click="confirmPaste">{{ t('发送到终端') }}</Button>
      </template>
    </Dialog>
    <Dialog v-model="latestDialog" :title="t('使用最新配置')" :width="460">
      <div v-if="latest" class="space-y-2 text-sm break-all">
        <p>{{ t('当前参数') }}　{{ serialParameters(tab.options) }}</p>
        <p>{{ t('已保存参数') }}　{{ serialParameters(latest.options) }}</p>
        <p v-if="latest.options.deviceHint.vid !== tab.options.deviceHint.vid || latest.options.deviceHint.pid !== tab.options.deviceHint.pid">
          VID/PID　{{ tab.options.deviceHint.vid || '—' }}:{{ tab.options.deviceHint.pid || '—' }} →
          {{ latest.options.deviceHint.vid || '—' }}:{{ latest.options.deviceHint.pid || '—' }}
        </p>
        <p v-if="latest.options.deviceHint.serialNumber !== tab.options.deviceHint.serialNumber">
          {{ t('设备序列号') }}　{{ tab.options.deviceHint.serialNumber || '—' }} → {{ latest.options.deviceHint.serialNumber || '—' }}
        </p>
      </div>
      <template #footer>
        <Button variant="ghost" @click="latestDialog = false">{{ t('取消') }}</Button>
        <Button variant="primary" @click="reopenLatest">{{ t('重新打开') }}</Button>
      </template>
    </Dialog>
  </section>
</template>

<style scoped>
.serial-readonly :deep(.xterm-helper-textarea) { pointer-events: none; }
</style>
