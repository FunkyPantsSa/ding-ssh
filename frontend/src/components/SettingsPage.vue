<script lang="ts" setup>
import {t} from '../i18n'

import {computed, defineAsyncComponent, onMounted, ref, watch, nextTick} from 'vue'
import {isWebMode} from '../services/web-runtime'
import {storeToRefs} from 'pinia'
import {useUIStore, type SettingsSection} from '../stores/ui'
import SettingsNavigation from './settings/SettingsNavigation.vue'
import HotkeysSection from './settings/HotkeysSection.vue'
import ConnectionInfoSection from './ConnectionInfoSection.vue'
import SettingsGeneralSection from './settings/SettingsGeneralSection.vue'
import SettingsThemeSection from './settings/SettingsThemeSection.vue'
import SettingsCredentialsSection from './settings/SettingsCredentialsSection.vue'
import SettingsSecuritySection from './settings/SettingsSecuritySection.vue'
import SettingsDebugSection from './settings/SettingsDebugSection.vue'
import SettingsLogsSection from './settings/SettingsLogsSection.vue'
import SettingsAuditSection from './settings/SettingsAuditSection.vue'
import SettingsMigrateSection from './settings/SettingsMigrateSection.vue'
import SettingsAboutSection from './settings/SettingsAboutSection.vue'
import SettingsPerformanceSection from './settings/SettingsPerformanceSection.vue'
import {workspaceShielded} from '../composables/useIdleLock'
import {useRecordingsStore} from '../stores/recordings'
import {useSettingsStore} from '../stores/settings'
import {Button} from './ui'
import Icon from './Icon.vue'

const SettingsRecordingSection = defineAsyncComponent(() => import('./settings/SettingsRecordingSection.vue'))
const RecordingsPage = defineAsyncComponent(() => import('../views/RecordingsPage.vue'))

const settings = useSettingsStore()
const recordings = useRecordingsStore()
const contentRef = ref<HTMLElement | null>(null)

// 一级菜单：通用 / 快捷键 / 连接说明 / 外观 / 凭证 / 安全 / 性能 / 调试 / 日志 / AI 记录 / 导入导出 / 关于
const allMenuItems = [
  {key: 'general', get label() { return t("通用") }, icon: 'clock'},
  {key: 'hotkeys', get label() { return t("快捷键") }, icon: 'command'},
  {key: 'connectionInfo', get label() { return t("连接说明") }, icon: 'info'},
  {key: 'theme', get label() { return t("外观") }, icon: 'palette'},
  {key: 'credentials', get label() { return t("保存的凭证") }, icon: 'key'},
  {key: 'security', get label() { return t("安全") }, icon: 'lock'},
  {key: 'performance', get label() { return t("性能") }, icon: 'activity'},
  {key: 'debug', get label() { return t("调试模式") }, icon: 'terminal'},
  {key: 'logs', get label() { return t("日志") }, icon: 'file'},
  {key: 'recording', get label() { return t('终端录制') }, icon: 'video'},
  {key: 'audit', get label() { return t("AI 记录") }, icon: 'activity'},
  {key: 'migrate', get label() { return t("导入导出") }, icon: 'package'},
  {key: 'about', get label() { return t("关于") }, icon: 'info'},
] as const
const menuItems = computed(() => allMenuItems.filter(item => !isWebMode() || !['debug', 'audit', 'recording'].includes(item.key)))
const ui = useUIStore()
const {settingsSection: section, view} = storeToRefs(ui)
const recordingSectionVisible = computed(() => !isWebMode() && view.value === 'settings' && !workspaceShielded.value && !recordings.screenLocked)
const recordingTabs = computed(() => [
  {value: 'settings', label: t('录制设置'), icon: 'settings'},
  {value: 'playback', label: t('录制回放'), icon: 'play'},
])

function switchRecordingPanel(panel: string) {
  if (ui.recordingPanel === panel) return
  if (panel === 'playback') ui.showRecordings()
  else ui.recordingPanel = 'settings'
}

watch([section, () => ui.recordingPanel], () => {
  if (isWebMode() && ['debug', 'audit', 'recording'].includes(section.value)) {section.value = 'general'; return}
  nextTick(() => {
    if (contentRef.value) {
      contentRef.value.scrollTop = 0
    }
  })
})

onMounted(() => {
  if (!settings.loaded) void settings.load()
})
</script>

<template>
  <div class="settings-shell h-full flex min-h-0" data-ui="settings">
    <div class="settings-workspace flex flex-1 min-w-0 min-h-0">
      <SettingsNavigation :items="menuItems" :model-value="section" @update:model-value="ui.showSettings($event as SettingsSection)" />

      <div ref="contentRef" class="settings-content flex-1 min-w-0 overflow-y-auto px-6 py-6" :data-ui="`settings-section-${section}`" :data-section="section">
        <SettingsGeneralSection v-if="section === 'general'" />
        <HotkeysSection v-else-if="section === 'hotkeys'" />
        <div v-else-if="section === 'connectionInfo'" class="max-w-3xl fade-rise">
          <ConnectionInfoSection />
        </div>
        <SettingsThemeSection v-else-if="section === 'theme'" />
        <SettingsCredentialsSection v-else-if="section === 'credentials'" />
        <SettingsSecuritySection v-else-if="section === 'security'" />
        <SettingsPerformanceSection v-else-if="section === 'performance'" :active="view === 'settings'" />
        <SettingsDebugSection v-else-if="!isWebMode() && section === 'debug'" />
        <SettingsLogsSection v-else-if="section === 'logs'" />
        <div v-else-if="section === 'recording'" class="recording-section">
          <template v-if="recordingSectionVisible">
            <header class="recording-heading">
              <h2 class="text-lg font-semibold">{{ t('终端录制') }}</h2>
              <div class="recording-tabs" role="tablist" :aria-label="t('终端录制')" data-keyboard-nav="horizontal">
                <Button v-for="tab in recordingTabs" :key="tab.value" role="tab" :aria-selected="ui.recordingPanel === tab.value"
                  :variant="ui.recordingPanel === tab.value ? 'primary' : 'ghost'" @click="switchRecordingPanel(tab.value)">
                  <Icon :name="tab.icon" :size="15" />{{ tab.label }}
                </Button>
              </div>
            </header>
            <SettingsRecordingSection v-if="ui.recordingPanel === 'settings'" />
            <RecordingsPage v-else class="recording-library" :key="ui.recordingVisit" />
          </template>
        </div>
        <SettingsAuditSection v-else-if="!isWebMode() && section === 'audit'" />
        <SettingsMigrateSection v-else-if="section === 'migrate'" />
        <SettingsAboutSection v-else />
      </div>
    </div>
  </div>
</template>

<style scoped>
.settings-shell{background:transparent}
.settings-workspace{overflow:hidden;border-radius:var(--radius-layout);background:transparent}
.settings-content{border-radius:var(--radius-layout);background:transparent}
.recording-section{min-height:100%;height:100%;display:flex;flex-direction:column;gap:var(--space-4)}
.recording-heading{display:flex;flex-wrap:wrap;align-items:center;gap:var(--space-2) var(--space-4)}
.recording-tabs{display:flex;gap:3px;max-width:100%;padding:3px;border:1px solid var(--border);border-radius:var(--radius-lg);background:var(--surface-2)}
.recording-tabs .ui-button{flex:1 1 auto;min-width:0;font-size:13px;font-weight:600;white-space:normal;height:auto;min-height:32px}
.recording-library{flex:1;min-height:320px}
:deep(.set-nav){background:var(--sidebar-secondary-bg)}
:deep([data-section-content] > .neo){border:1px solid var(--border-subtle);border-radius:var(--radius-card);box-shadow:none;background:var(--surface-bg)}
:deep([data-section-content] > :not(:first-child)){margin-top:var(--space-4)}
@media(max-width:760px){.settings-content{padding:var(--space-4)}.settings-shell :deep(.set-nav){width:156px;padding:var(--space-2)}}
</style>
