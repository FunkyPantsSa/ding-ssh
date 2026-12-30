<script setup lang="ts">
import {computed, nextTick, ref, watch} from 'vue'
import {Download, Upload} from 'lucide-vue-next'
import {t} from '../../i18n'
import type {SFTPEntry} from '../../types'
import Icon from '../Icon.vue'
import {Button} from '../ui'
import {breadcrumbs, bytes, dateTime, type Directory} from './files'

const props = defineProps<{
  pane: Directory
  address: string
  writable: boolean
  canTransfer: boolean
  canDrop: boolean
}>()
const emit = defineEmits<{
  navigate: [path: string]
  select: [entry: SFTPEntry]
  transfer: []
  dropFile: []
  dragFile: [entry?: SFTPEntry]
  remove: []
  mkdir: []
}>()
const local = computed(() => props.pane.side === 'local')
const title = computed(() => local.value ? t('本机') : t('远端'))
const label = computed(() => local.value ? t('上传') : t('下载'))
const sort = ref<'name' | 'size' | 'modTime'>('name')
const reverse = ref(false)
const columns = computed(() => [
  {key: 'name', label: t('名称')}, {key: 'size', label: t('大小')}, {key: 'modTime', label: t('修改时间')},
] as const)
const collator = new Intl.Collator(undefined, {numeric: true, sensitivity: 'base'})
const rows = computed(() => [...props.pane.entries].sort((a, b) => {
  if (a.isDir !== b.isDir) return a.isDir ? -1 : 1
  const diff = sort.value === 'name' ? 0 : a[sort.value] - b[sort.value]
  return (diff || collator.compare(a.name, b.name)) * (reverse.value ? -1 : 1)
}))
const crumbList = computed(() => breadcrumbs(props.pane.path))
const crumbs = ref<HTMLElement>()
const input = ref<HTMLInputElement>()
const list = ref<HTMLElement>()
const editing = ref(false)
const value = ref('')
const over = ref(false)
watch(() => props.pane.path, async () => {
  await nextTick()
  if (crumbs.value) crumbs.value.scrollLeft = crumbs.value.scrollWidth
  if (list.value) list.value.scrollTop = 0
})
watch(() => props.canDrop, can => { if (!can) over.value = false })

async function edit() {
  value.value = props.pane.path
  editing.value = true
  await nextTick()
  input.value?.focus()
  input.value?.select()
}
function submit() {
  editing.value = false
  if (value.value) emit('navigate', value.value)
}
function drag(event: DragEvent, entry: SFTPEntry) {
  if (!event.dataTransfer || !props.canTransfer) return event.preventDefault()
  event.dataTransfer.setData('text/plain', entry.name)
  event.dataTransfer.effectAllowed = 'copy'
  emit('dragFile', entry)
}
function dragLeave(event: DragEvent) {
  if (!(event.relatedTarget instanceof Node && (event.currentTarget as HTMLElement).contains(event.relatedTarget))) {
    over.value = false
  }
}
function dragOver(event: DragEvent) {
  if (!props.canDrop) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy'
  over.value = true
}
function changeSort(field: typeof sort.value) {
  reverse.value = field === sort.value && !reverse.value
  sort.value = field
}
function move(index: number) {
  const row = rows.value[index]
  if (!row) return
  emit('select', row)
  list.value?.querySelectorAll('button')[index]?.focus()
}
</script>

<template>
  <section class="file-pane" :class="{over}" :data-side="pane.side" :aria-label="title"
    @dragover="dragOver" @dragleave="dragLeave"
    @drop.prevent="canDrop && emit('dropFile'); over = false">
    <header>
      <Icon :name="local ? 'monitor' : 'server'" :size="17" class="accent" />
      <strong>{{ title }}</strong>
      <span class="address" :title="address">{{ address }}</span>
      <Button variant="ghost" size="icon" :title="t('新建文件夹')" :aria-label="t('新建文件夹')"
        :disabled="!writable" @click="emit('mkdir')"><Icon name="folder-plus" /></Button>
      <Button variant="ghost" size="icon" class="remove" :title="t('删除')" :aria-label="t('删除')"
        :disabled="!writable || !pane.selected" @click="emit('remove')"><Icon name="trash" /></Button>
      <Button variant="primary" size="sm" :disabled="!canTransfer || !pane.selected" @click="emit('transfer')">
        <Upload v-if="local" :size="14" /><Download v-else :size="14" />{{ label }}
      </Button>
    </header>
    <nav>
      <Button variant="ghost" size="icon" :title="t('上级目录')" :aria-label="t('上级目录')"
        :disabled="crumbList.length < 2 || pane.loading" @click="emit('navigate', crumbList.at(-2)!.path)">
        <Icon name="up" :size="15" />
      </Button>
      <input v-if="editing" ref="input" v-model="value" :aria-label="t('路径')" spellcheck="false"
        @keydown.enter.prevent="submit" @keydown.esc.stop="editing = false" @blur="editing = false" />
      <div v-else ref="crumbs" class="crumbs" :title="pane.path" @click.self="edit">
        <template v-for="(crumb, i) in crumbList" :key="crumb.path">
          <Icon v-if="i" name="chevron-right" :size="12" />
          <button @click="i === crumbList.length - 1 ? edit() : emit('navigate', crumb.path)">{{ crumb.name }}</button>
        </template>
      </div>
      <Button variant="ghost" size="icon" :title="t('编辑路径')" :aria-label="t('编辑路径')" @click="edit"><Icon name="pencil" :size="13" /></Button>
      <Button variant="ghost" size="icon" :title="t('刷新')" :aria-label="t('刷新')" :disabled="pane.loading"
        @click="emit('navigate', pane.path)"><Icon name="refresh" :size="14" /></Button>
    </nav>
    <div class="row columns">
      <button v-for="column in columns" :key="column.key" @click="changeSort(column.key)">
        {{ column.label }}<Icon v-if="sort === column.key" name="up" :size="11" :class="{reverse}" />
      </button>
    </div>
    <p v-if="pane.error" role="alert">{{ pane.error }}</p>
    <div ref="list" class="entries" :aria-busy="pane.loading">
      <button v-for="(row, index) in rows" :key="row.path" class="row entry"
        :aria-pressed="row.path === pane.selected?.path" :title="row.name"
        :tabindex="pane.selected ? (row.path === pane.selected.path ? 0 : -1) : (index === 0 ? 0 : -1)"
        :draggable="canTransfer" @dragstart="drag($event, row)" @dragend="emit('dragFile')"
        @click="emit('select', row)" @dblclick="row.isDir && emit('navigate', row.path)"
        @keydown.down.prevent="move(index + 1)" @keydown.up.prevent="move(index - 1)"
        @keydown.enter.prevent="row.isDir ? emit('navigate', row.path) : emit('select', row)">
        <span class="filename">
          <Icon :name="row.isDir ? 'folder' : 'file'" :class="row.isDir ? 'folder' : 'muted'" :size="16" />
          <span>{{ row.name }}</span><Icon v-if="pane.selected?.path === row.path" name="check" class="accent" :size="13" />
        </span>
        <span>{{ row.isDir ? '—' : bytes(row.size) }}</span>
        <time>{{ dateTime(row.modTime) }}</time>
      </button>
      <div v-if="!rows.length && !pane.error" class="empty">{{ pane.loading ? t('加载中…') : t('空文件夹') }}</div>
    </div>
    <footer>
      <span>{{ t('共 {0} 项', [rows.length]) }}</span>
      <span v-if="pane.selected" class="selection" :title="pane.selected.name">
        {{ t('已选中') }} · {{ pane.selected.name }}{{ pane.selected.isDir ? '' : ' · ' + bytes(pane.selected.size) }}
      </span>
    </footer>
  </section>
</template>

<style scoped>
.file-pane {display:flex;flex-direction:column;min-width:0;min-height:0;container-type:inline-size;overflow:hidden}
.over {outline:2px dashed var(--accent-bg);outline-offset:-3px;background:var(--accent-weak-bg)}
header,nav,footer,.filename,.columns button {display:flex;align-items:center;gap:7px}
header,nav,footer,.columns {flex-shrink:0}
header {padding:10px 13px 7px;gap:4px}
strong {margin-inline:3px;font-size:14px;white-space:nowrap;font-weight:600}
.address,.filename span,.selection {overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-width:0}
.address {flex:1;color:var(--text-muted);margin-left:4px;font-size:12px}
.accent,.folder,.columns button:hover {color:var(--accent-bg)}
.folder {fill:var(--accent-weak-bg)}
.remove:not(:disabled):hover,[role=alert] {color:var(--status-error)}
nav {margin:0 12px 10px;border-radius:var(--radius-md);background:var(--field-bg);border:1px solid var(--border-default);gap:1px;padding:2px}
nav .ui-button,header .ui-button-icon {width:27px;height:27px}
.crumbs,input {flex:1;min-width:0;font-size:12px;color:var(--text-primary)}
.crumbs {display:flex;align-items:center;white-space:nowrap;overflow:auto;scrollbar-width:none;cursor:text}
.crumbs::-webkit-scrollbar {display:none}
.crumbs button,input {padding:3px 5px;border-radius:var(--radius-sm)}
.crumbs button:hover,.entry:hover {background:var(--interactive-hover-bg)}
.crumbs button:last-child {font-weight:550}
input {background:var(--surface-bg);font-family:var(--font-mono)}
.row {display:grid;grid-template-columns:minmax(0,1fr) 75px 112px;align-items:center;column-gap:14px;padding:0 15px;font-size:12px;text-align:left;width:100%;font-variant-numeric:tabular-nums}
.columns,footer {height:32px;color:var(--text-muted);font-size:11px;background:var(--toolbar-bg)}
.columns {border-block:1px solid var(--border-default)}
.columns button {gap:4px;height:100%}
.reverse {transform:rotate(180deg)}
.entries {overflow:auto;min-height:0;flex:1;user-select:none}
.entry {height:34px;color:var(--text-secondary);font-size:11px;white-space:nowrap}
.entry:focus-visible {outline-offset:-2px}
.entry[aria-pressed=true] {background:var(--interactive-active-bg);box-shadow:inset 2px 0 var(--accent-bg);color:var(--text-primary)}
.entry span:nth-child(2),.columns button:nth-child(2) {justify-self:end}
.filename {min-width:0;color:var(--text-primary);font-size:12px;text-align:left}
.muted,.empty {color:var(--text-muted)}
.empty {padding:30px 10px;text-align:center}
[role=alert] {padding:8px 14px;max-height:68px;overflow:auto;overflow-wrap:anywhere;font-size:12px}
footer {justify-content:space-between;border-top:1px solid var(--border-default);padding:0 15px;gap:14px}
footer span:first-child {flex-shrink:0}
@container (max-width: 420px) {
  .row {grid-template-columns:minmax(0,1fr) 72px;gap:6px;padding-inline:10px}
  time,.columns button:last-child {display:none}
  header {padding-inline:8px}
  nav {margin-inline:8px}
}
</style>
