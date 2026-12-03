<script lang="ts" setup>
import {t as $t} from '../../i18n'

import {t} from '../../i18n'

import {copyText as ClipboardSetText} from '../../utils/clipboard'
import {computed, onBeforeUnmount, onMounted, ref} from 'vue'
import Icon from '../Icon.vue'
import ToggleSwitch from '../ToggleSwitch.vue'
import UpdatePrompt from '../UpdatePrompt.vue'
import {Button, Input, Select} from '../ui'
import {sshService} from '../../services/ssh'
import {APP_COMMIT, APP_TAG, APP_VERSION, buildDateLabel, buildTimeLabel, detectPlatform, platformLabel} from '../../version'
import {isWebMode} from '../../services/web-runtime'

import {DEFAULT_UPDATE_PROXY_URL, updateChannel, checkUpdatesOnStartup, updateProxyEnabled, updateProxyURL, updateSourceLabel, updateBusy, updateReady, updateMessage, updateVisible, updatePresentation, setUpdateChannel, setStartupCheck, setUpdateProxyEnabled, setUpdateProxyURL, checkUpdates} from '../../services/updates'

import appLogo from '../../assets/images/ding-logo.png'

const showInlineUpdate = computed(() => updateVisible.value && updatePresentation.value === 'about')

const platform = ref('')
const copied = ref(false)
let copiedTimer: number | undefined

const rows = computed(() => [
  {get label() { return t("版本标签") }, value: APP_VERSION || 'dev'},
  {get label() { return t("Git 标签") }, value: APP_TAG || t("未知")},
  {get label() { return t("构建日期") }, value: buildDateLabel()},
  {get label() { return t("构建时间") }, value: buildTimeLabel()},
  {get label() { return t("代码提交") }, value: APP_COMMIT || t("未知")},
  {get label() { return t("运行平台") }, value: platformLabel(platform.value || detectPlatform())},
])

async function copyAbout() {
  const text = ['ding-ssh', ...rows.value.map((r) => `${r.label}: ${r.value}`)].join('\n')
  try {
    await ClipboardSetText(text)
    copied.value = true
    window.clearTimeout(copiedTimer)
    copiedTimer = window.setTimeout(() => {
      copied.value = false
    }, 1600)
  } catch {
    /* clipboard unavailable */
  }
}

onMounted(async () => {
  try {
    platform.value = await sshService.getPlatform()
  } catch {
    platform.value = ''
  }
})

onBeforeUnmount(() => {
  window.clearTimeout(copiedTimer)
})
</script>

<template>
  <section class="max-w-2xl space-y-6 fade-rise" data-section-content="about" aria-labelledby="settings-about-title">
    <div>
      <h3 id="settings-about-title" class="text-[18px] font-semibold text-white tracking-tight">{{ $t('关于') }}</h3>
      <p class="text-[13px] text-mist mt-1.5">{{ $t('版本信息与构建详情，反馈问题时请一并附上。') }}</p>
    </div>

    <div v-if="!isWebMode()" class="neo px-5 py-4 space-y-4">
      <h4 class="text-sm font-medium text-slate-200">{{ $t('应用更新') }}</h4>
      <div class="flex items-center justify-between gap-4 text-sm text-slate-300">
        <label for="update-channel">{{ $t('更新渠道') }}</label>
        <Select id="update-channel" :model-value="updateChannel" :disabled="updateBusy || updateReady" class="update-channel-select" @update:model-value="setUpdateChannel(String($event))">
          <option value="main">{{ $t('main（稳定版）') }}</option><option value="dev">{{ $t('dev（测试版）') }}</option>
        </Select>
      </div>
      <div class="flex items-center justify-between gap-4">
        <div><p id="startup-update-label" class="text-sm text-slate-300">{{ $t('启动时检查更新') }}</p><p class="mt-1 text-xs text-slate-500">{{ $t('发现新版本后显示更新提示，确认后才下载安装。') }}</p></div>
        <ToggleSwitch :model-value="checkUpdatesOnStartup" aria-labelledby="startup-update-label" @update:model-value="setStartupCheck" />
      </div>
      <div class="flex items-center justify-between gap-4">
        <div>
          <p id="update-proxy-label" class="text-sm text-slate-300">{{ $t('使用公共 GitHub 加速') }}</p>
          <p id="update-proxy-description" class="mt-1 text-xs text-slate-500">{{ $t('加速检查更新和安装包下载，失败时自动尝试 GitHub 直连。') }}</p>
        </div>
        <ToggleSwitch :model-value="updateProxyEnabled" :disabled="updateBusy || updateReady" aria-labelledby="update-proxy-label" aria-describedby="update-proxy-description" @update:model-value="setUpdateProxyEnabled" />
      </div>
      <div v-if="updateProxyEnabled" class="space-y-2" data-ui="update-proxy-settings">
        <label for="update-proxy-url" class="text-xs text-slate-400">{{ $t('加速源地址') }}</label>
        <Input id="update-proxy-url" :model-value="updateProxyURL" :disabled="updateBusy || updateReady" type="url" spellcheck="false" autocomplete="off" :placeholder="DEFAULT_UPDATE_PROXY_URL" aria-describedby="update-proxy-help" @update:model-value="setUpdateProxyURL(String($event))" />
        <div class="flex flex-wrap items-center gap-2">
          <Button variant="ghost" size="sm" :disabled="updateBusy || updateReady" @click="setUpdateProxyURL(DEFAULT_UPDATE_PROXY_URL)">{{ $t('恢复默认源') }}</Button>
          <Button variant="ghost" size="sm" :disabled="updateBusy || updateReady" @click="checkUpdates(true, 'about')">{{ $t('测试连接') }}</Button>
        </div>
        <p id="update-proxy-help" class="text-xs text-slate-500">{{ $t('公共第三方源可能失效，可更换 HTTPS 地址。更新包仍需通过发布签名和完整性校验。') }}</p>
      </div>
      <div class="flex items-center gap-3">
        <Button variant="ghost" size="sm" :disabled="updateBusy || updateReady" @click="checkUpdates(true, 'about')">{{ $t('检查更新') }}</Button>
        <p v-if="!showInlineUpdate" class="text-xs text-slate-500" aria-live="polite">{{ updateMessage }}</p>
      </div>
      <p v-if="updateSourceLabel" class="text-xs text-slate-500 break-all" aria-live="polite">{{ updateSourceLabel }}</p>
      <UpdatePrompt v-if="showInlineUpdate" inline class="border-t border-[var(--border-subtle)] pt-4 text-[var(--foreground)]" data-ui="about-update-prompt" />
    </div>
    <div class="neo">
      <div class="flex items-center gap-3 px-5 py-4 border-b border-slate-800/60">
        <div class="brand-mark">
          <img :src="appLogo" alt="" class="brand-logo" />
        </div>
        <div class="min-w-0">
          <div class="brand-name">ding<span>-ssh</span></div>
          <p class="text-xs text-slate-500 mt-0.5">{{ $t('本地优先的 SSH 工作台') }}</p>
        </div>
        <span class="chip ml-auto">{{ rows[0].value }}</span>
      </div>
      <div class="px-5 py-2">
        <div
          v-for="row in rows"
          :key="row.label"
          class="flex items-center justify-between gap-4 py-2.5 border-b border-slate-800/40 last:border-b-0"
        >
          <span class="text-xs text-slate-500 shrink-0">{{ row.label }}</span>
          <span class="font-mono text-xs text-slate-200 text-right break-all">{{ row.value }}</span>
        </div>
      </div>
    </div>

    <div class="flex items-center gap-3">
      <Button variant="ghost" size="sm" @click="copyAbout">
        <Icon name="copy" :size="14" />
        {{ copied ? t('已复制') : t('复制版本信息') }}
      </Button>
      <p class="text-xs text-slate-500">{{ $t('构建时间取本次打包时的时间戳，可用于确认是否运行了最新版本。性能数据请查看“设置 → 性能”。') }}</p>
    </div>
  </section>
</template>

<style scoped>
.update-channel-select{width:176px;max-width:65%;flex-shrink:0;cursor:pointer}
</style>
