<script setup lang="ts">
import {ref, watch} from 'vue'
import {Button, Checkbox, Dialog} from '../ui'
import {errorText, t} from '../../i18n'
import * as native from '../../../bindings/ding-ssh/internal/apphost/recordingservice'
import {Filter, type Preview, type CleanupResult} from '../../../bindings/ding-ssh/internal/recording/models'
import {bytesText, skipLabel} from './recording-labels'

const open = defineModel<boolean>({default:false})
const props = defineProps<{filter: Filter; automatic?: {days: number; limit: number}}>()
const emit = defineEmits<{changed: []; confirmAutomatic: []}>()
const preview = ref<Preview>()
const result = ref<CleanupResult>()
const error = ref('')
const busy = ref(false)
const incomplete = ref(false)
let generation = 0

async function scan() {
  const id = ++generation
  error.value = ''
  busy.value = true
  result.value = undefined
  preview.value = undefined
  try {
    const data = await native.Preview(new Filter({...props.filter, allowIncomplete: incomplete.value}),
      props.automatic?.days ?? 0, props.automatic?.limit ?? 0)
    if (id === generation) preview.value = data
  } catch (e) {
    if (id === generation) error.value = errorText(e)
  } finally {
    if (id === generation) busy.value = false
  }
}

watch(open, value => {
  if (value) {
    incomplete.value = false
    void scan()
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
  <Dialog v-model="open" :title="automatic ? t('自动清理预览') : t('清理录制')" initial-focus="[data-cleanup-cancel]"
    :close-disabled="busy" :width="580">
    <div class="space-y-3 text-sm">
      <p v-if="busy">{{ t('正在处理录制文件…') }}</p>
      <p v-if="error" role="alert" class="text-[var(--status-error)]">{{ error }}</p>
      <Checkbox v-if="!automatic && !result" v-model="incomplete" :disabled="busy" @update:model-value="scan">
        {{ t('包括不完整的录制') }}
      </Checkbox>
      <template v-if="preview">
        <p>{{ t('共 {0} 条，可释放 {1}。导入项只移除列表引用。', [preview.entries.length, bytesText(preview.bytes)]) }}</p>
        <ul v-if="preview.entries.length" class="max-h-44 overflow-auto rounded border border-[var(--border-subtle)] p-2">
          <li v-for="entry in preview.entries" :key="entry.id" class="py-1 break-words">
            {{ entry.name || t('加密录制') }} · {{ t('终端 {0}', [entry.number]) }} · {{ entry.dates.join(' / ') }} · {{ bytesText(entry.bytes) }}
          </li>
        </ul>
        <p v-if="preview.skipped.length">{{ t('跳过 {0} 条', [preview.skipped.length]) }}</p>
        <ul v-if="preview.skipped.length" class="max-h-28 overflow-auto text-[var(--text-muted)]">
          <li v-for="item in preview.skipped" :key="item.id">{{ item.id.slice(0, 8) }} · {{ skipLabel(item.reason) }}</li>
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
        @click="confirm">{{ t(automatic ? '使用自动清理规则' : '确认清理') }}</Button>
    </template>
  </Dialog>
</template>
