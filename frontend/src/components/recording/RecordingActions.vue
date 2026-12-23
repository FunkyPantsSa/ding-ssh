<script setup lang="ts">
import {computed} from 'vue'
import {useRecordingsStore} from '../../stores/recordings'
import type {SessionTab} from '../../types'
import {t} from '../../i18n'
import {Tooltip} from '../ui'
import Icon from '../Icon.vue'

const props = withDefaults(defineProps<{
  tabs: SessionTab[]; menuRole?: boolean; showPlayback?: boolean; workspace?: boolean; icons?: boolean
}>(), {showPlayback: true})
const emit = defineEmits<{done: []}>()
const recordings = useRecordingsStore()
const eligible = computed(() => props.tabs.filter(tab => {
  const state = recordings.get(tab)
  return state && !(props.workspace && state.compactStatus)
}))
const tab = computed(() => props.tabs.length === 1 ? eligible.value[0] : undefined)
const activeTabs = computed(() => eligible.value.filter(tab => recordings.get(tab)?.status === 'recording'))
const resumableTabs = computed(() => eligible.value.filter(tab => {
  const status = recordings.get(tab)?.status
  return status === 'paused' || status === 'error'
}))
const pause = computed(() => activeTabs.value.length > 0)
const unlock = computed(() => !pause.value && !resumableTabs.value.length &&
  eligible.value.some(tab => recordings.get(tab)?.status === 'locked'))
const targets = computed(() => pause.value ? activeTabs.value : resumableTabs.value)
const label = computed(() => pause.value
  ? (tab.value ? t('暂停录制') : t('暂停录制（{0} 个终端）', [targets.value.length]))
  : unlock.value ? t('解锁录制') : (tab.value ? t('继续录制') : t('继续录制（{0} 个终端）', [targets.value.length])))
const canToggle = computed(() => unlock.value || targets.value.length > 0)

function toggle() {
  const requested = unlock.value ? eligible.value.filter(tab => recordings.get(tab)?.status === 'locked') : targets.value
  const shouldPause = pause.value
  emit('done')
  void recordings.pause(requested, shouldPause)
}

function open() {
  if (!tab.value) return
  const target = tab.value
  emit('done')
  recordings.open(target)
}
</script>

<template>
  <template v-if="icons">
    <Tooltip v-if="canToggle" :text="label" align="right">
      <button type="button" class="recording-icon" :aria-label="label" @click="toggle">
        <Icon :name="pause ? 'pause' : unlock ? 'lock' : 'play'" :size="13" />
      </button>
    </Tooltip>
    <Tooltip v-if="showPlayback && tab && recordings.get(tab)?.id" :text="t('查看本次录制')" align="right">
      <button type="button" class="recording-icon" :aria-label="t('查看本次录制')" @click="open">
        <Icon name="history" :size="13" />
      </button>
    </Tooltip>
  </template>
  <template v-else>
    <button v-if="canToggle" type="button" :role="menuRole ? 'menuitem' : undefined"
      class="recording-action" @click="toggle">{{ label }}</button>
    <button v-if="showPlayback && tab && recordings.get(tab)?.id" type="button" :role="menuRole ? 'menuitem' : undefined"
      class="recording-action" @click="open">{{ t('查看本次录制') }}</button>
  </template>
</template>


<style scoped>
.recording-action { cursor:pointer; }
.recording-action:hover { text-decoration:underline; }
.recording-icon { display:grid; place-items:center; width:20px; height:20px; border-radius:var(--radius-small); }
.recording-icon:hover { background:var(--hover-strong); color:var(--foreground); }
</style>
