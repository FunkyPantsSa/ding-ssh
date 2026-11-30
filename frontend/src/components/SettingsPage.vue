<script lang="ts" setup>
import {t} from '../i18n'

import {computed, onMounted, ref, watch, nextTick} from 'vue'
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
import {useSettingsStore} from '../stores/settings'

const settings = useSettingsStore()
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
  {key: 'audit', get label() { return t("AI 记录") }, icon: 'activity'},
  {key: 'migrate', get label() { return t("导入导出") }, icon: 'package'},
  {key: 'about', get label() { return t("关于") }, icon: 'info'},
] as const
const menuItems = computed(() => allMenuItems.filter(item => !isWebMode() || !['debug', 'audit'].includes(item.key)))
const {settingsSection: section, view} = storeToRefs(useUIStore())

watch(section, () => {
  if (isWebMode() && ['debug', 'audit'].includes(section.value)) {section.value = 'general'; return}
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
      <SettingsNavigation :items="menuItems" :model-value="section" @update:model-value="section = $event as SettingsSection" />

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
        <SettingsAuditSection v-else-if="!isWebMode() && section === 'audit'" />
        <SettingsMigrateSection v-else-if="section === 'migrate'" />
        <SettingsAboutSection v-else :active="view === 'settings'" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.settings-shell{background:transparent}
.settings-workspace{overflow:hidden;border-radius:var(--radius-layout);background:transparent}
.settings-content{border-radius:var(--radius-layout);background:transparent}
:deep(.set-nav){background:var(--sidebar-secondary-bg)}
:deep([data-section-content] > .neo){border:1px solid var(--border-subtle);border-radius:var(--radius-card);box-shadow:none;background:var(--surface-bg)}
:deep([data-section-content] > :not(:first-child)){margin-top:var(--space-4)}
@media(max-width:760px){.settings-content{padding:var(--space-4)}.settings-shell :deep(.set-nav){width:156px;padding:var(--space-2)}}
</style>
