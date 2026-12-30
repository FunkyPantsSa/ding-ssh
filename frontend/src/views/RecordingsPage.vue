<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, shallowRef, watch} from 'vue'
import {protectionRevision, withoutMaster} from '../composables/securityState'
import {idleLocked} from '../composables/idleState'
import {errorText, t} from '../i18n'
import {Button, Dialog, Input, Select} from '../components/ui'
import Icon from '../components/Icon.vue'
import RecordingPlayer from '../components/recording/RecordingPlayer.vue'
import RecordingCleanup, {type CleanupTarget} from '../components/recording/RecordingCleanup.vue'
import {bytesText, durationText, entryState} from '../components/recording/recording-labels'
import {useUIStore} from '../stores/ui'
import * as native from '../../bindings/ding-ssh/internal/apphost/recordingservice'
import type {Entry, Library, Playback} from '../../bindings/ding-ssh/internal/recording/models'

const ui = useUIStore()
const library = ref<Library>()
const selected = ref('')
const playback = ref<Playback>()
const chosen = ref<Entry>()
const password = ref('')
const originalPassword = ref('')
const needsOriginal = ref(false)
const passwordDialog = ref(false)
const loading = ref(false)
const opening = ref(false)
const error = ref('')
const passwordError = ref('')
const format = ref(ui.recordingFormat)
const name = ref('')
const number = ref('')
const status = ref('')
const from = ref('')
const to = ref('')
const cleanup = ref(false)
const cleanupTarget = shallowRef<CleanupTarget>()
let disposed = false
let generation = 0
let pending: ReturnType<typeof native.OpenPlayback> | undefined
let pendingRefresh: Promise<void> | undefined

const entries = computed(() => library.value?.entries.filter(entry => entry.status !== 'active') ?? [])
const names = computed(() => {
  const values = new Map<string, string>()
  for (const entry of entries.value) {
    const key = entry.bucket || entry.name
    if (key && entry.name) values.set(key, entry.name)
  }
  return [...values].sort((a, b) => a[1].localeCompare(b[1]))
})
const filtered = computed(() => entries.value.filter(entry => (!name.value || (entry.bucket || entry.name) === name.value) &&
  (!format.value || (format.value === 'plain' ? entry.format !== 'dingrec' : entry.format === format.value)) &&
  (!status.value || entry.status === status.value) && (!number.value || entry.number === Number(number.value)) &&
  ((!from.value && !to.value) || entry.dates.some(date => (!from.value || date >= from.value) && (!to.value || date <= to.value)))))
const current = computed(() => filtered.value.find(entry => entry.id === selected.value))
const days = computed(() => {
  const groups = new Map<string, Entry[]>()
  for (const entry of filtered.value) {
    const day = entry.dates[0] ?? new Date(entry.started).toLocaleDateString()
    const previous = groups.get(day)
    if (previous) previous.push(entry)
    else groups.set(day, [entry])
  }
  return [...groups]
})

function refresh() {
  const scan = async () => {
    if (disposed) return
    error.value = ''
    try {
      const list = await native.Library()
      if (!disposed) library.value = list
    } catch (e) {
      if (!disposed) error.value = errorText(e)
    }
  }
  loading.value = true
  // A refresh after a mutation needs a new scan even if one is already running.
  const request = pendingRefresh ? pendingRefresh.then(scan) : scan()
  pendingRefresh = request
  return request.finally(() => {
    if (pendingRefresh !== request) return
    pendingRefresh = undefined
    if (!disposed) loading.value = false
  })
}

function cancelOpen() {
  generation++
  pending?.cancel()
  pending = undefined
  opening.value = false
  passwordError.value = ''
  password.value = originalPassword.value = ''
  needsOriginal.value = false
  chosen.value = undefined
  passwordDialog.value = false
}

async function open(entry: Entry, secret = '') {
  const version = ++generation
  pending?.cancel()
  const request = native.OpenPlayback(entry.id, secret, originalPassword.value)
  password.value = originalPassword.value = ''
  pending = request
  opening.value = true
  error.value = ''
  passwordError.value = ''
  try {
    const player = await request
    if (disposed || version !== generation) {
      void native.Close(player.token).catch(() => {})
      return
    }
    playback.value = player
    if (player.metadata.name && library.value) {
      library.value.entries = library.value.entries.map(item => item.id === entry.id ? {...item, name: player.metadata.name} : item)
    }
    passwordDialog.value = false
    chosen.value = undefined
  } catch (e) {
    if (!disposed && version === generation) {
      if (passwordDialog.value) {
        passwordError.value = errorText(e)
        if (passwordError.value.includes(t('文件解密失败，请检查文件是否完整，旧文件需提供原文件密码'))) needsOriginal.value = true
      } else error.value = errorText(e)
    }
  } finally {
    if (version === generation) {
      pending = undefined
      opening.value = false
    }
  }
}

function select(entry: Entry) {
  cancelOpen()
  selected.value = entry.id
  playback.value = undefined
  if (entry.format === 'dingrec') {
    if (withoutMaster.value) return
    chosen.value = entry
    passwordDialog.value = true
  } else void open(entry)
}

async function importFile() {
  try {
    const ids = await native.Import()
    if (!ids?.length || disposed) return
    await refresh()
    const entry = entries.value.find(item => item.id === ids[0])
    if (entry && !disposed) select(entry)
  } catch (e) {
    if (!disposed) error.value = errorText(e)
  }
}

async function protect() {
  const entry = current.value
  if (!entry) return
  try { await native.Protect(entry.id, !entry.protected); await refresh() }
  catch (e) { if (!disposed) error.value = errorText(e) }
}

function previewCleanup(single?: Entry) {
  // Freeze both scopes at open time so a rescan cannot expand the set being confirmed.
  cleanupTarget.value = single ? {single} : {all: entries.value, filtered: filtered.value}
  cleanup.value = true
}

async function cleanupChanged() {
  await refresh()
  if (!current.value) selected.value = ''
}

onMounted(refresh)
watch(idleLocked, locked => { if (locked) cancelOpen() })
watch(protectionRevision, () => { cancelOpen(); playback.value = undefined })
onBeforeUnmount(() => { disposed = true; cancelOpen() })
</script>

<template>
  <div class="recordings-shell" data-ui="recording-library">
    <div class="recordings-filters">
      <label>
        <span class="sr-only">{{ t('服务器') }}</span>
        <Select v-model="name" class="filter-server"><option value="">{{ t('全部服务器') }}</option><option v-for="[key, label] in names" :key="key" :value="key">{{ label }}</option></Select>
      </label>
      <label class="flex items-center gap-1"><span class="sr-only">{{ t('开始日期') }}</span><Input v-model="from" type="date" :aria-label="t('开始日期')" /> </label>
      <span aria-hidden="true">–</span>
      <label class="flex items-center gap-1"><span class="sr-only">{{ t('结束日期') }}</span><Input v-model="to" type="date" :aria-label="t('结束日期')" /> </label>
      <Select v-model="format" class="filter-select" :aria-label="t('保存格式')">
        <option value="">{{ t('全部格式') }}</option><option value="dingrec">{{ t('加密保存') }}</option>
        <option value="plain">{{ t('明文 TXT') }}</option><option value="txt">{{ t('仅文本') }}</option>
      </Select>
      <Select v-model="status" class="filter-select" :aria-label="t('完整性')">
        <option value="">{{ t('全部状态') }}</option>
        <option v-for="item in ['complete', 'incomplete', 'text', 'imported']" :key="item" :value="item">{{ entryState(item) }}</option>
      </Select>
      <Input v-model="number" type="number" min="1" class="filter-number" :aria-label="t('终端编号')" :placeholder="t('终端编号')" />
      <div class="flex grow flex-wrap justify-end gap-1.5">
        <Button size="sm" variant="ghost" :disabled="loading" @click="refresh">{{ t('刷新') }}</Button>
        <Button size="sm" variant="secondary" @click="importFile">{{ t('导入录制') }}</Button>
        <Button size="sm" variant="secondary" :disabled="!entries.length || loading" @click="previewCleanup()">
          <Icon name="folder-cog" :size="14" />{{ t('空间管理') }}
        </Button>
      </div>
    </div>
    <p v-if="error" role="alert" class="notice text-[var(--status-error)]">{{ error }}</p>
    <div class="recordings-layout">
      <aside class="recordings-list" :aria-label="t('录制列表')">
        <p v-if="loading && !entries.length" class="notice">{{ t('正在读取录制列表…') }}</p>
        <p v-else-if="!filtered.length" class="notice">{{ t('没有匹配的录制') }}</p>
        <template v-for="[date, list] in days" :key="date">
          <h3 class="list-day">{{ date }} · {{ t('{0} 条录制', [list.length]) }}</h3>
          <button v-for="entry in list" :key="entry.id" type="button" class="record-row" :aria-pressed="selected === entry.id"
            :class="{'active': selected === entry.id}" @click="select(entry)">
            <div class="flex items-center gap-1.5 min-w-0">
              <Icon :name="entry.format === 'dingrec' ? 'lock' : 'file'" :size="14" />
              <span class="truncate">{{ entry.name || t('解锁后显示服务器名称') }}</span>
              <Icon v-if="entry.protected" name="shield" :size="12" :title="t('已保护')" />
              <span v-if="entry.number" class="ml-auto shrink-0 text-xs">{{ t('终端 {0}', [entry.number]) }}</span>
            </div>
            <span class="record-detail">
              {{ new Date(entry.started).toLocaleTimeString(undefined, {hour:'2-digit', minute:'2-digit'}) }} ·
              {{ durationText(entry.ended - entry.started) }} · {{ bytesText(entry.bytes) }} · {{ entryState(entry.status) }}
            </span>
          </button>
        </template>
      </aside>
      <main class="recordings-main">
        <div v-if="current" class="flex flex-wrap justify-end gap-2 px-3 pt-2">
          <Button size="sm" variant="ghost" :disabled="current.imported" @click="protect">{{ t(current.protected ? '取消保护' : '保护录制') }}</Button>
          <Button size="sm" variant="ghost" :disabled="!!playback || opening" @click="previewCleanup(current)">{{ t('清理此录制') }}</Button>
        </div>
        <RecordingPlayer v-if="playback" :key="playback.token" :playback="playback" @close="playback = undefined" />
        <div v-else-if="withoutMaster && current?.format === 'dingrec'" class="flex-1 flex flex-col items-center justify-center gap-3 text-sm">
          <p>{{ t('这条录制已加密，请先开启主密码再回放。') }}</p>
          <Button variant="primary" size="sm" @click="ui.showSettings('security')">{{ t('前往安全设置') }}</Button>
        </div>
        <div v-else class="flex-1 grid place-items-center text-sm text-[var(--text-muted)]">
          {{ t(opening ? '正在打开录制…' : '选择录制开始回放') }}
        </div>
      </main>
    </div>

    <Dialog v-model="passwordDialog" :title="t('验证主密码以回放录制')" :close-disabled="opening" :width="400" @close="cancelOpen">
      <form class="space-y-2" @submit.prevent="chosen && password && !opening && open(chosen, password)">
        <label class="block">{{ t('主密码') }}<Input v-model="password" type="password" data-sensitive data-master-check autocomplete="current-password" /></label>
        <label v-if="needsOriginal" class="block">{{ t('原文件密码') }}
          <Input v-model="originalPassword" type="password" data-sensitive data-original-password autocomplete="off" />
          <span class="text-xs text-mist">{{ t('成功打开旧录制后，本机将使用主密码保护它的解密密钥。') }}</span>
        </label>
        <p v-if="passwordError" role="alert" class="text-[var(--status-error)]">{{ passwordError }}</p>
      </form>
      <template #footer>
        <Button variant="ghost" :disabled="opening" @click="cancelOpen">{{ t('取消') }}</Button>
        <Button variant="primary" :disabled="!password || opening" @click="chosen && open(chosen, password)">{{ t('开始回放') }}</Button>
      </template>
    </Dialog>
    <RecordingCleanup v-model="cleanup" :target="cleanupTarget" @changed="cleanupChanged" />
  </div>
</template>

<style scoped>
.recordings-shell { height:100%; min-height:0; display:flex; flex-direction:column; background:var(--surface-bg); border:1px solid var(--border-subtle); border-radius:var(--radius-layout); overflow:hidden; }
.recordings-filters { display:flex; flex-wrap:wrap; gap:6px; align-items:center; padding:10px; font-size:12px; border-bottom:1px solid var(--border-subtle); }
.filter-server { width:10rem; }
.filter-select { width:auto; }
.filter-number { width:6rem; }
.recordings-layout { flex:1; min-height:0; display:grid; grid-template-columns:clamp(176px, 24%, 246px) minmax(0,1fr); }
.recordings-list { overflow:auto; padding:6px; border-right:1px solid var(--border-subtle); background:var(--sidebar-secondary-bg); }
.recordings-main { min-height:0; display:flex; flex-direction:column; overflow:auto; }
.recordings-main > article { flex:1; }
.list-day,.notice { color:var(--text-muted); font-size:12px; padding:8px; }
.record-row { display:block; width:100%; text-align:left; padding:8px; border-radius:var(--radius-sm); font-size:13px; }
.record-row:hover,.record-row.active { background:var(--surface-bg); }
.record-row.active { box-shadow:inset 2px 0 var(--accent-bg); }
.record-detail { color:var(--text-muted); font-size:11px; margin-top:3px; display:block; }
@media (max-width: 800px) {.recordings-layout { grid-template-columns:minmax(145px, 34%) minmax(0,1fr); }}
</style>
