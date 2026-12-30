<script setup lang="ts">
import '@xterm/xterm/css/xterm.css'
import {Terminal} from '@xterm/xterm'
import {SerializeAddon} from '@xterm/addon-serialize'
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {errorText, t} from '../../i18n'
import {Button, Checkbox, Input, Select, Tooltip} from '../ui'
import * as native from '../../../bindings/ding-ssh/internal/apphost/recordingservice'
import type {Event as RecordingEvent, Match, Playback} from '../../../bindings/ding-ssh/internal/recording/models'
import {durationText} from './recording-labels'
import {ReplayStream} from './replay-stream'
import {useSettingsStore} from '../../stores/settings'
import {monoFontStack} from '../../theme/engine'
import {loadTerminalFonts, terminalFontWeight} from '../../theme/terminal-fonts'
import {systemTone} from '../../composables/useSystemTone'

const props = defineProps<{playback: Playback}>()
defineEmits<{close: []}>()
const surface = ref<HTMLElement>()
const screen = ref<HTMLElement>()
const transcript = ref<HTMLElement>()
const follow = ref(true)
const idleSeconds = 3
const settings = useSettingsStore()
const fontSize = computed(() => Math.max(8, Math.min(40, settings.fonts.terminalFontSize || 13)))
const fontWeight = computed(() => terminalFontWeight(settings.theme.bgImage))
const fontFamily = computed(() => monoFontStack(settings.fonts.terminalFont))
const textShadow = computed(() => {
  const tone = settings.appearance.baseTone === 'auto' ? systemTone.value : settings.appearance.baseTone
  return settings.theme.textShadow && tone !== 'light' ? 'var(--terminal-text-shadow)' : 'none'
})
const mode = ref<'screen' | 'text' | 'input'>(props.playback.textOnly ? 'text' : 'screen')
const elapsed = ref(0)
const duration = ref(props.playback.duration)
const running = ref(false)
const seeking = ref(false)
const speed = ref(1)
const skip = ref(false)
const warning = ref(props.playback.incomplete)
const error = ref('')
const ended = ref(false)
const text = ref('')
const inputEvents = ref<RecordingEvent[]>([])
const inputsDone = ref(props.playback.metadata.outputOnly || props.playback.textOnly)
const inputsBusy = ref(false)
const inputError = ref('')
const currentEvent = ref<RecordingEvent>()
const canStepBack = ref(false)
const canStepForward = ref(false)
const query = ref('')
const results = ref<Match[]>([])
const searching = ref(false)
const searched = ref(false)
const jump = ref('')
const slider = ref<number>()
const marks = ref<RecordingEvent[]>([])
const metadata = props.playback.metadata
const token = props.playback.token
const stream = new ReplayStream(metadata.encoding)
const parts = computed(() => marks.value.filter(e => ['pause', 'resume', 'transfer', 'transfer-end', 'gap'].includes(e.kind)))
const searchable = computed(() => !!query.value.trim() && !searching.value)
const readableMarker: Record<string, string> = {
  pause:'录制已暂停', resume:'已继续录制', transfer:'检测到 Zmodem，录制已暂停',
  'transfer-end':'已继续录制', gap:'存在录制缺口',
}

type Position = {offset: number; sequence: number}
type Request = {position: Position; rebuild: boolean} | {direction: -1 | 1}
type Checkpoint = Position & {screen: string; cols: number; rows: number}
let term: Terminal | undefined
let serialize: SerializeAddon | undefined
let page: RecordingEvent[] = []
let index = 0
let eof = false
let last: Position = {offset: 0, sequence: -1}
let recent: RecordingEvent[] = []
let snapshots: Checkpoint[] = []
let resetRead = false
let requested: Request | undefined
let task: Promise<void> | undefined
let generation = 0
let frame = 0
let lastTick = 0
let tick = 0
let disposed = false
let inputTask: ReturnType<typeof native.ReadInputs> | undefined
let searchTask: ReturnType<typeof native.Search> | undefined

function followPosition() {
  if (!follow.value || seeking.value || disposed) return
  if (mode.value === 'text' && transcript.value) {
    transcript.value.scrollTop = transcript.value.scrollHeight
    return
  }
  const pane = screen.value
  if (mode.value !== 'screen' || !term || !pane) return
  const buffer = term.buffer.active
  if (buffer.viewportY !== buffer.baseY) term.scrollToBottom()
  if (buffer.cursorY === 0) {
    pane.scrollTop = 0
    return
  }
  // Recordings keep their original row count. xterm follows its own buffer,
  // but a tall screen also needs to scroll inside the smaller replay pane.
  const cells = surface.value?.querySelector<HTMLElement>('.xterm-screen')
  if (!cells?.offsetHeight || !pane.clientHeight) return
  const bounds = cells.getBoundingClientRect()
  if (!bounds.height) return
  // Rects may include CSS zoom, while scrollTop and offsetHeight use layout pixels.
  const line = cells.offsetHeight / term.rows
  const origin = (bounds.top - pane.getBoundingClientRect().top) * cells.offsetHeight / bounds.height
  const top = origin - pane.clientTop + buffer.cursorY * line
  if (top < 0) pane.scrollTop = Math.max(0, pane.scrollTop + Math.floor(top) - 8)
  else if (top + line > pane.clientHeight) pane.scrollTop += Math.ceil(top + line - pane.clientHeight) + 8
}

// Follow after writes and Vue DOM updates, not on idle animation frames.
watch([mode, follow, seeking, currentEvent, text], followPosition, {flush: 'post'})
watch([surface, screen, transcript], (elements, _, cleanup) => {
  if (typeof ResizeObserver === 'undefined') return
  const observer = new ResizeObserver(followPosition)
  for (const element of elements) if (element) observer.observe(element)
  cleanup(() => observer.disconnect())
}, {flush: 'post'})

function write(data: string) {
  return new Promise<void>(resolve => {
    if (term && data) term.write(data, resolve)
    else resolve()
  })
}

function append(current: string, next: string) {
  const max = 384 << 10
  if (next.length >= max) return next.slice(-max)
  return current.slice(-(max - next.length)) + next
}

async function peek() {
  while (!disposed && index >= page.length && !eof) {
    const result = await native.Read(token, resetRead)
    if (disposed) return undefined
    resetRead = false
    page = result.events
    index = 0
    eof = result.eof
    warning.value = warning.value || result.incomplete
    const tail = page.at(-1)
    if (tail) duration.value = Math.max(duration.value, tail.offset)
  }
  return page[index]
}

function before(a: Position, b: Position) {
  return a.offset < b.offset || (a.offset === b.offset && a.sequence <= b.sequence)
}

function snapshot(position: Position) {
  if (!term || !serialize || !stream.checkpoint || position.offset < (snapshots.at(-1)?.offset ?? 0) + 30_000) return
  const screen = serialize.serialize({scrollback: 300})
  if (screen.length > 240_000) return
  snapshots = [...snapshots.slice(-5), {...position, screen, cols: term.cols, rows: term.rows}]
}

async function restore(target: Position) {
  page = []
  index = 0
  eof = false
  resetRead = true
  ended.value = false
  text.value = ''
  transientMarks.length = 0
  recent = []
  last = {offset: 0, sequence: -1}
  stream.reset()
  term?.reset()
  term?.resize(80, 24)
  const checkpoint = snapshots.findLast(point => before(point, target))
  if (checkpoint) {
    term?.resize(checkpoint.cols, checkpoint.rows)
    await write(checkpoint.screen)
  }
  return checkpoint
}

const transientMarks: RecordingEvent[] = []

async function advance(target: Position, version: number, checkpoint?: Checkpoint) {
  let output = ''
  let readable = text.value
  let count = 0
  while (!disposed && version === generation) {
    const event = await peek()
    if (disposed || version !== generation) return
    if (!event || !before(event, target)) break
    index++
    last = event
    if (!checkpoint || !before(event, checkpoint)) {
      if (event.kind === 'output' && event.data) output += stream.feed(event.data)
      else if (event.kind === 'resize') {
        await write(output)
        output = ''
        if (disposed || version !== generation) return
        term?.resize(event.cols || 80, event.rows || 24)
      } else if (event.kind === 'gap') warning.value = true
      if (readableMarker[event.kind]) {
        transientMarks.push(event)
        if (transientMarks.length > 400) transientMarks.shift()
        stream.reset()
        output += '\x18'
      }
    }
    if (event.kind === 'text') readable = append(readable, event.text ?? '')
    if (isStepEvent(event)) {
      recent.push(event)
      if (recent.length > 1500) recent = recent.slice(-1000)
    }
    count++
    if (output.length >= 60_000 || count % 512 === 0) {
      await write(output)
      output = ''
      if (disposed || version !== generation) return
    }
  }
  await write(output)
  if (disposed || version !== generation) return
  text.value = readable
  marks.value = transientMarks.slice()
  elapsed.value = Math.max(last.offset, Math.min(target.offset, eof && index >= page.length ? last.offset : duration.value))
  currentEvent.value = recent.at(-1)
  canStepBack.value = recent.length > 1 || (currentEvent.value !== undefined && elapsed.value > currentEvent.value.offset)
  canStepForward.value = !!page[index] || !eof
  if (eof && index >= page.length) {
    duration.value = last.offset
    ended.value = true
    running.value = false
  }
  if (!seeking.value) snapshot(last)
}

function isStepEvent(event: RecordingEvent) {
  return props.playback.textOnly || event.kind !== 'text'
}

// Resolve steps and consume the sequential backend cursor in the same task.
async function nextPosition(): Promise<Position | undefined> {
  let event = await peek()
  while (event && !isStepEvent(event)) {
    // Keep the derived text in the views. Only the physical events are stops.
    text.value = append(text.value, event.text ?? '')
    last = event
    index++
    event = await peek()
  }
  return event
}

function previousPosition(): Position {
  const current = recent.at(-1)
  if (current && elapsed.value > current.offset) return current
  return recent.at(-2) ?? {offset: 0, sequence: -1}
}

function run() {
  if (task || disposed) return
  task = (async () => {
    while (!disposed && requested) {
      const version = generation
      const request = requested
      requested = undefined
      const target = 'position' in request ? request.position
        : request.direction > 0 ? await nextPosition() : previousPosition()
      if (disposed || version !== generation) continue
      if (target) {
        const rebuild = ('rebuild' in request && request.rebuild) || before(target, last)
        const checkpoint = rebuild ? await restore(target) : undefined
        if (version !== generation) continue
        await advance(target, version, checkpoint)
      } else {
        canStepForward.value = false
      }
      if (version === generation) {
        seeking.value = false
        tick = elapsed.value
        lastTick = performance.now()
      }
    }
  })().catch(e => {
    if (!disposed) {
      error.value = errorText(e)
      running.value = false
      seeking.value = false
    }
  }).finally(() => { task = undefined; if (requested && !disposed) run() })
}

function seek(offset: number, sequence = Number.MAX_SAFE_INTEGER) {
  if (!Number.isFinite(offset)) return
  requested = {position: {offset: Math.max(0, offset), sequence}, rebuild: true}
  slider.value = undefined
  seeking.value = true
  generation++
  run()
}

function step(direction: -1 | 1) {
  if (seeking.value) return
  running.value = false
  seeking.value = true
  requested = {direction}
  run()
}

async function loadInputs() {
  if (inputsDone.value || inputsBusy.value || disposed) return
  inputsBusy.value = true
  inputError.value = ''
  try {
    do {
      inputTask = native.ReadInputs(token)
      const result = await inputTask
      if (disposed) return
      warning.value ||= result.incomplete
      inputsDone.value = result.eof
      if (result.events.length) {
        inputEvents.value = [...inputEvents.value, ...result.events].slice(-600)
        break
      }
    } while (!inputsDone.value)
  } catch (e) {
    if (!disposed) inputError.value = errorText(e)
  } finally {
    inputsBusy.value = false
    inputTask = undefined
  }
}

watch(mode, value => {
  if (value === 'input' && !inputEvents.value.length) void loadInputs()
})

const eventLabels: Record<string, string> = {
  output: '终端输出', input: '终端输入', resize: '终端尺寸变更', end: '录制结束', rotate: '录制分段', text: '时间文本',
  filtered: '已自动过滤密码', ...readableMarker,
}
function goToTime() {
  const fields = jump.value.trim().split(':')
  if (!fields.length || fields.length > 3 || fields.some(field => !/^\d+(?:\.\d+)?$/.test(field))) return
  const ms = fields.reduce((total, field) => total * 60 + Number(field), 0) * 1000
  seek(ms)
}

function animate(now: number) {
  if (running.value && !task && !seeking.value && !error.value) {
    const next = page[index]
    if (skip.value && next && next.offset - last.offset >= idleSeconds * 1000) tick = next.offset
    else tick += Math.max(0, Math.min(250, now - lastTick)) * speed.value
    requested = {position: {offset: tick, sequence: Number.MAX_SAFE_INTEGER}, rebuild: false}
    run()
  }
  lastTick = now
  frame = requestAnimationFrame(animate)
}

function toggle() {
  if (ended.value) seek(0)
  running.value = !running.value
  lastTick = performance.now()
}

async function search() {
  if (!searchable.value) return
  searchTask?.cancel()
  const request = native.Search(token, query.value, mode.value === 'input')
  searchTask = request
  searching.value = true
  searched.value = false
  results.value = []
  try {
    const found = await request
    if (!disposed && searchTask === request) { results.value = found; searched.value = true }
  } catch (e) {
    if (!disposed && searchTask === request) error.value = errorText(e)
  } finally {
    if (searchTask === request) { searching.value = false; searchTask = undefined }
  }
}

function preciseTime(ms: number) {
  return `${durationText(ms)}.${String(Math.floor(Math.max(0, ms)) % 1000).padStart(3, '0')}`
}

function terminalColor(name: string, fallback: string) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback
}

function applyFontSettings() {
  if (!term) return
  const terminal = term
  terminal.options.fontSize = fontSize.value
  terminal.options.fontWeight = fontWeight.value
  const family = fontFamily.value
  // Assign the final stack after the fonts load so xterm remeasures the cells.
  terminal.options.fontFamily = `${family}, monospace`
  const restoreFont = () => {
    if (term === terminal && fontFamily.value === family) terminal.options.fontFamily = family
  }
  void loadTerminalFonts(settings.fonts.terminalFont, fontSize.value, fontWeight.value).then(restoreFont, restoreFont)
}

watch([fontFamily, fontSize, fontWeight], applyFontSettings)

onMounted(() => {
  if (surface.value && !props.playback.textOnly) {
    term = new Terminal({
      cols:80, rows:24, disableStdin:true, scrollback:1600, cursorBlink:false, screenReaderMode:false,
      allowProposedApi:false, linkHandler:{activate() {}},
      theme:{background: terminalColor('--terminal-bg', '#141821'), foreground: terminalColor('--terminal-fg', '#e4eaf3')},
      fontFamily:fontFamily.value, fontSize:fontSize.value, fontWeight:fontWeight.value, fontWeightBold:700,
      minimumContrastRatio:4.5,
    })
    serialize = new SerializeAddon()
    term.loadAddon(serialize)
    term.open(surface.value)
    applyFontSettings()
  }
  seek(0)
  frame = requestAnimationFrame(animate)
})

onBeforeUnmount(() => {
  disposed = true
  generation++
  cancelAnimationFrame(frame)
  searchTask?.cancel()
  inputTask?.cancel()
  term?.dispose()
  term = undefined
  page = []
  snapshots = []
  recent = []
  text.value = ''
  inputEvents.value = []
  currentEvent.value = undefined
  results.value = []
  void native.Close(token).catch(() => {})
})
</script>

<template>
  <article class="player" data-ui="recording-player">
    <header class="flex flex-wrap items-start justify-between gap-2">
      <div class="min-w-0">
        <h3 class="font-semibold break-words">{{ metadata.name || t('录制回放') }}<span v-if="metadata.number"> · {{ t('终端 {0}', [metadata.number]) }}</span></h3>
        <p class="text-xs text-[var(--text-muted)]">{{ new Date(metadata.started).toLocaleString() }} · {{ t('只读') }}
          <span v-if="playback.textOnly"> · {{ t('仅文本') }}</span><span v-if="metadata.midway"> · {{ t('中途开始') }}</span>
        </p>
      </div>
      <Button size="sm" variant="ghost" @click="$emit('close')">{{ t('关闭回放') }}</Button>
    </header>
    <p v-if="warning" role="status" class="text-sm text-[var(--status-warning)]">
      {{ t('录制不完整，部分画面可能缺失。') }}
    </p>
    <p v-if="error" role="alert" class="text-sm text-[var(--status-error)]">{{ error }}</p>
    <div class="player-controls">
      <Button size="sm" variant="secondary" :disabled="!!error" @click="toggle">{{ t(running ? '暂停' : '播放') }}</Button>
      <Button size="sm" variant="ghost" @click="seek(Math.max(0, elapsed - 10000))">{{ t('退 10 秒') }}</Button>
      <Button size="sm" variant="ghost" @click="seek(Math.min(duration, elapsed + 10000))">{{ t('进 10 秒') }}</Button>
      <Button size="sm" variant="ghost" :disabled="seeking || !canStepBack" @click="step(-1)">{{ t('上一事件') }}</Button>
      <Button size="sm" variant="ghost" :disabled="seeking || !canStepForward" @click="step(1)">{{ t('下一事件') }}</Button>
      <label class="flex items-center gap-1">
        <span class="sr-only">{{ t('播放速度') }}</span>
        <Select v-model="speed" class="playback-speed" :aria-label="t('播放速度')"><option v-for="rate in [0.5, 1, 2, 4, 8, 16]" :key="rate" :value="rate">{{ rate }}×</option></Select>
      </label>
      <Tooltip :text="t('相邻录制事件间隔达到 {0} 秒时，直接播放下一事件。输入、输出和终端尺寸变化都算事件。', [idleSeconds])" align="right">
        <Checkbox v-model="skip">{{ t('跳过空闲（≥ {0} 秒）', [idleSeconds]) }}</Checkbox>
      </Tooltip>
      <Checkbox v-if="mode !== 'input'" v-model="follow">{{ t('自动滚动') }}</Checkbox>
    </div>
    <div class="player-seek">
      <span class="tabular-nums">{{ preciseTime(slider ?? elapsed) }}</span>
      <div class="relative flex-1">
        <input class="w-full accent-[var(--accent-bg)]" type="range" min="0" :max="Math.max(1,duration)" :value="slider ?? elapsed" step="1"
          :aria-label="t('回放进度')" @input="slider = Number(($event.target as HTMLInputElement).value)"
          @change="seek(Number(($event.target as HTMLInputElement).value))">
        <span v-for="event in parts" :key="event.sequence" class="timeline-mark"
          :style="{left: Math.min(100, (event.offset / Math.max(1,duration)) * 100) + '%'}" :title="t(readableMarker[event.kind] ?? event.kind)"></span>
      </div>
      <span class="tabular-nums">{{ durationText(duration) }}</span>
      <form @submit.prevent="goToTime">
        <Input v-model="jump" class="w-24" :aria-label="t('跳到时间')" placeholder="00:00" />
        <Button size="sm" variant="ghost" type="submit">{{ t('跳转') }}</Button>
      </form>
    </div>
    <p v-if="currentEvent" class="text-xs text-[var(--text-muted)] tabular-nums" data-ui="recording-event-position">
      {{ preciseTime(currentEvent.offset) }} · {{ t(eventLabels[currentEvent.kind] ?? currentEvent.kind) }} · #{{ currentEvent.sequence + 1 }}
    </p>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex gap-1" :aria-label="t('回放视图')">
        <Button v-if="!playback.textOnly" size="sm" :variant="mode === 'screen' ? 'secondary' : 'ghost'" @click="mode = 'screen'">{{ t('终端画面') }}</Button>
        <Button size="sm" :variant="mode === 'text' ? 'secondary' : 'ghost'" @click="mode = 'text'">{{ t('时间文本') }}</Button>
        <Button v-if="!playback.textOnly" size="sm" :variant="mode === 'input' ? 'secondary' : 'ghost'" @click="mode = 'input'">{{ t('输入记录') }}</Button>
      </div>
      <form class="flex items-center gap-1" @submit.prevent="search">
        <Input v-model="query" class="w-36" :aria-label="t('查找录制文本')" :placeholder="t('查找录制文本')" />
        <Button size="sm" variant="secondary" type="submit" :disabled="!searchable">{{ t('查找') }}</Button>
      </form>
    </div>
    <p v-if="searched && !results.length" class="text-xs text-[var(--text-muted)]" role="status">{{ t('无匹配结果') }}</p>
    <div v-if="results.length" class="max-h-28 overflow-auto border border-[var(--border-subtle)] p-1">
      <button v-for="(match, i) in results" :key="i" class="block w-full truncate px-1 text-left text-xs hover:bg-[var(--sidebar-secondary-bg)]"
        type="button" @click="seek(match.offset, match.sequence)">{{ durationText(match.offset) }} · {{ match.text }}</button>
    </div>
    <div v-if="!playback.textOnly" v-show="mode === 'screen'" ref="screen" class="player-screen"
      :style="{'--replay-text-shadow': textShadow, '--terminal-shadow-blur': settings.theme.shadowBlur + 'px'}">
      <div ref="surface" :class="{invisible: seeking}" aria-label="Terminal replay"></div>
    </div>
    <pre v-if="mode === 'text'" ref="transcript" class="player-text" tabindex="0">{{ text }}</pre>
    <div v-else-if="mode === 'input'" class="input-events">
      <p v-if="inputError" role="alert" class="text-sm text-[var(--status-error)]">{{ inputError }}</p>
      <p v-else-if="inputsDone && !inputEvents.length" class="text-sm text-[var(--text-muted)]">
        {{ t(metadata.outputOnly ? '本次录制仅保存输出' : '此录制没有保存的输入记录') }}
      </p>
      <button v-for="event in inputEvents" :key="event.sequence" type="button" class="input-event"
        :aria-current="currentEvent?.sequence === event.sequence ? 'true' : undefined" @click="seek(event.offset, event.sequence)">
        <time class="tabular-nums">{{ preciseTime(event.offset) }}</time>
        <code>{{ event.kind === 'filtered' ? t('已自动过滤密码') : event.text }}</code>
      </button>
      <Button v-if="!inputsDone" size="sm" variant="ghost" :loading="inputsBusy" @click="loadInputs">{{ t('加载更多输入') }}</Button>
    </div>
    <p v-if="seeking" role="status" class="text-xs text-[var(--text-muted)]">{{ t('正在重建终端画面…') }}</p>
  </article>
</template>

<style scoped>
.player { min-height:0; min-width:0; display:flex; flex-direction:column; gap:10px; padding:14px; }
.player-controls,.player-seek { display:flex; flex-wrap:wrap; align-items:center; gap:6px; font-size:12px; }
.playback-speed { width:auto; }
.player-seek form { display:flex; gap:4px; }
.timeline-mark { position:absolute; bottom:0; height:4px; width:2px; background:var(--status-warning); pointer-events:none; }
.player-screen,.player-text,.input-events { flex:1; min-height:160px; overflow:auto; border:1px solid var(--border-subtle); border-radius:var(--radius-md); }
.player-screen { background:var(--terminal-bg, var(--surface-2)); padding:8px; }
.player-screen > div { width:max-content; min-width:100%; }
.player-screen :deep(.xterm .xterm-rows) { text-shadow:var(--replay-text-shadow); }
.input-events { padding:8px; }
.input-event { display:flex; align-items:baseline; gap:12px; width:100%; padding:6px 8px; text-align:left; border-radius:var(--radius-sm); }
.input-event:hover,.input-event[aria-current=true] { background:var(--interactive-hover-bg); }
.input-event time { flex-shrink:0; color:var(--text-muted); font-size:12px; }
.input-event code { overflow-wrap:anywhere; white-space:pre-wrap; }
.player-text { padding:12px; font-size:12px; white-space:pre-wrap; overflow-wrap:anywhere; }
</style>
