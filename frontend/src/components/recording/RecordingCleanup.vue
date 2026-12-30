<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {Button, Checkbox, Dialog} from '../ui'
import {errorText, t} from '../../i18n'
import * as native from '../../../bindings/ding-ssh/internal/apphost/recordingservice'
import {Filter, type Entry, type Preview, type CleanupResult} from '../../../bindings/ding-ssh/internal/recording/models'
import {bytesText, skipLabel} from './recording-labels'

export type CleanupTarget = {all: Entry[]; filtered: Entry[]} | {single: Entry}
const open = defineModel<boolean>({default:false})
const props = defineProps<{target?: CleanupTarget; automatic?: {days: number; limit: number}}>()
const emit = defineEmits<{changed: []; confirmAutomatic: []}>()
const preview = ref<Preview>()
const result = ref<CleanupResult>()
const error = ref('')
const busy = ref(false)
const incomplete = ref(false)
const scope = ref<'all' | 'filtered'>('all')
const library = computed(() => props.target && 'all' in props.target ? props.target : undefined)
const canFilter = computed(() => library.value && library.value.filtered.length < library.value.all.length)
const scoped = computed(() => {
  if (!props.target) return undefined // The settings page previews the entire managed library.
  return 'single' in props.target ? [props.target.single] : props.target[scope.value]
})
const localBytes = computed(() => scoped.value?.reduce((n, item) => n + (item.imported ? 0 : item.bytes), 0) ?? 0)
const namedEntries = computed(() => new Map(scoped.value?.map(entry => [entry.id, entry.name])))
const title = computed(() => {
  if (props.automatic) return t('自动清理预览')
  if (library.value) return t('空间管理')
  return t(props.target ? '清理此录制' : '清理录制')
})
const confirmLabel = computed(() => {
  if (props.automatic) return t('使用自动清理规则')
  const count = preview.value?.entries.length
  return count ? t('确认清理 {0} 条', [count]) : t('确认清理')
})
let generation = 0

async function scan() {
  const id = ++generation
  error.value = ''
  busy.value = true
  result.value = undefined
  preview.value = undefined
  try {
    // An empty IDs array means unrestricted cleanup to the native service.
    if (scoped.value?.length === 0) return
    const data = await native.Preview(new Filter({ids: scoped.value?.map(item => item.id) ?? [], allowIncomplete: incomplete.value}),
      props.automatic?.days ?? 0, props.automatic?.limit ?? 0)
    if (id === generation) preview.value = data
  } catch (e) {
    if (id === generation) error.value = errorText(e)
  } finally {
    if (id === generation) busy.value = false
  }
}

function changeScope(value: 'all' | 'filtered') {
  scope.value = value
  incomplete.value = false
  void scan()
}

watch(open, value => {
  if (value) {
    changeScope(canFilter.value ? 'filtered' : 'all')
  } else {
    generation++
    busy.value = false
    preview.value = undefined
    result.value = undefined
  }
}, {immediate:true})

async function confirm() {
  if (!preview.value || busy.value) return
  if (props.automatic) {
    open.value = false
    emit('confirmAutomatic')
    return
  }
  const id = generation
  busy.value = true
  error.value = ''
  try {
    const summary = await native.Delete(preview.value.token)
    emit('changed')
    if (id === generation) {
      result.value = summary
      preview.value = undefined
    }
  } catch (e) {
    if (id === generation) error.value = errorText(e)
  } finally {
    if (id === generation) busy.value = false
  }
}
</script>

<template>
  <Dialog v-model="open" :title="title" initial-focus="[data-cleanup-cancel]"
    :close-disabled="busy" :width="580">
    <div class="space-y-3 text-sm">
      <div v-if="library && !result" class="space-y-2">
        <fieldset v-if="canFilter" class="scope-options" :disabled="busy">
          <legend class="sr-only">{{ t('清理范围') }}</legend>
          <label v-for="option in (['all', 'filtered'] as const)" :key="option">
            <input name="recording-cleanup-scope" type="radio" :checked="scope === option" :value="option" @change="changeScope(option)">
            {{ t(option === 'all' ? '全部录制（{0}）' : '当前筛选（{0}）', [library[option].length]) }}
          </label>
        </fieldset>
        <p v-else class="font-medium">{{ t('全部录制（{0}）', [library.all.length]) }}</p>
        <p class="text-xs text-[var(--text-muted)]">{{ t('本地占用 {0}，不含正在录制的文件。', [bytesText(localBytes)]) }}</p>
      </div>
      <p v-if="scoped?.length === 0">{{ t('没有匹配的录制') }}</p>
      <p v-if="busy">{{ t('正在处理录制文件…') }}</p>
      <p v-if="error" role="alert" class="text-[var(--status-error)]">{{ error }}</p>
      <Checkbox v-if="!automatic && !result && scoped?.length !== 0" v-model="incomplete" :disabled="busy" @update:model-value="scan">
        {{ t('包括不完整的录制') }}
      </Checkbox>
      <template v-if="preview">
        <p aria-live="polite">{{ t('可清理 {0} 条，预计释放 {1}。', [preview.entries.length, bytesText(preview.bytes)]) }}</p>
        <p v-if="preview.entries.some(entry => entry.imported)" class="text-xs text-[var(--text-muted)]">{{ t('导入的录制只从列表移除，原文件会保留。') }}</p>
        <ul v-if="preview.entries.length" class="max-h-44 overflow-auto rounded border border-[var(--border-subtle)] p-2">
          <li v-for="entry in preview.entries" :key="entry.id" class="py-1 break-words">
            {{ namedEntries.get(entry.id) || entry.name || t('加密录制') }} · {{ t('终端 {0}', [entry.number]) }} · {{ entry.dates.join(' / ') }} · {{ bytesText(entry.bytes) }}
          </li>
        </ul>
        <p v-if="preview.skipped.length">{{ t('跳过 {0} 条', [preview.skipped.length]) }}</p>
        <ul v-if="preview.skipped.length" class="max-h-28 overflow-auto text-[var(--text-muted)]">
          <li v-for="item in preview.skipped" :key="item.id">{{ namedEntries.get(item.id) || item.id.slice(0, 8) }} · {{ skipLabel(item.reason) }}</li>
        </ul>
        <p class="text-[var(--text-muted)]">{{ t('清理仅影响本机录制目录。系统备份和同步副本需要单独处理。') }}</p>
      </template>
      <template v-if="result">
        <p role="status">{{ t('已处理 {0} 条，实际释放 {1}。', [result.deleted, bytesText(result.bytes)]) }}</p>
        <ul v-if="result.failed.length">
          <li v-for="item in result.failed" :key="item.id">{{ item.id.slice(0, 8) }} · {{ skipLabel(item.reason) }}</li>
        </ul>
      </template>
    </div>
    <template #footer>
      <Button data-cleanup-cancel variant="ghost" :disabled="busy" @click="open = false">{{ t(result ? '关闭' : '取消') }}</Button>
      <Button v-if="result?.failed.length || error" variant="secondary" :disabled="busy" @click="scan">{{ t('重新预览') }}</Button>
      <Button v-if="!result" :variant="automatic ? 'primary' : 'danger'" :disabled="busy || !preview || (!automatic && !preview.entries.length)"
        @click="confirm">{{ confirmLabel }}</Button>
    </template>
  </Dialog>
</template>

<style scoped>
.scope-options { display:flex; flex-wrap:wrap; gap:8px; }
.scope-options label { display:flex; gap:8px; align-items:center; padding:7px 12px; cursor:pointer; border:1px solid var(--border); border-radius:var(--radius-md); }
.scope-options label:has(:checked) { border-color:var(--accent-bg); background:var(--interactive-hover-bg); }
.scope-options input { accent-color:var(--accent-bg); }
</style>
