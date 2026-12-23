<script setup lang="ts">
import {computed} from 'vue'
import {recordingStatus, useRecordingsStore} from '../../stores/recordings'
import type {SessionTab} from '../../types'
import {t} from '../../i18n'
import {Tooltip} from '../ui'
import RecordingActions from './RecordingActions.vue'

const props = withDefaults(defineProps<{tab?: SessionTab | null; showPlayback?: boolean}>(), {showPlayback: true})
const recordings = useRecordingsStore()
const state = computed(() => recordings.get(props.tab))
const label = computed(() => recordings.label(props.tab))
const shortLabel = computed(() => {
  const status = state.value?.status ?? ''
  if (status === 'transfer') return t('录制已暂停')
  return t(recordingStatus[status] ?? '录制异常')
})
</script>

<template>
  <div v-if="tab && state" class="recording-status" data-ui="recording-status">
    <Tooltip :text="label" align="right">
      <span class="recording-label" role="status" :aria-label="label" tabindex="0">
        <span class="recording-indicator" :data-recording-state="state.status" aria-hidden="true"></span>
        {{ state.compactStatus ? t('录制') : shortLabel }}
      </span>
    </Tooltip>
    <RecordingActions v-if="!state.compactStatus" :tabs="[tab]" :show-playback="showPlayback" icons workspace />
  </div>
</template>

<style scoped>
.recording-status { display:flex; align-items:center; gap:4px; margin-inline-start:auto; flex-shrink:0; color:var(--text-secondary); font:500 11px var(--font-sans); }
.recording-label { display:flex; align-items:center; gap:6px; white-space:nowrap; padding:3px 2px; }
.recording-indicator { flex:none; width:6px; height:6px; border-radius:50%; border:1px solid currentColor; color:var(--text-muted); }
.recording-indicator[data-recording-state=recording] { color:var(--status-error); background:currentColor; }
.recording-indicator[data-recording-state=error],.recording-indicator[data-recording-state=transfer] { color:var(--status-warning); background:currentColor; }
</style>
