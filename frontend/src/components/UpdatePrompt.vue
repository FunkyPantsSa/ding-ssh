<script setup lang="ts">
import {t as $t} from '../i18n'
import {updateInfo, updateBusy, updateReady, updateMessage, updateProgress, dismissUpdate, downloadUpdate, installUpdateNow} from '../services/updates'
import {Button} from './ui'

withDefaults(defineProps<{inline?: boolean}>(), {inline: false})
</script>

<template>
  <div :role="inline ? 'region' : undefined" :aria-label="inline ? $t('应用更新') : undefined">
    <div class="flex items-center justify-between">
      <strong>{{ $t('发现新版本') }}</strong>
      <button :aria-label="$t('关闭更新提示')" @click="dismissUpdate">×</button>
    </div>
    <p v-if="updateInfo" class="mt-3 text-xs break-all text-[var(--foreground-secondary)]">{{ updateInfo.manifest.channel }} · {{ updateInfo.manifest.commit.slice(0, 12) }} · {{ new Date(updateInfo.manifest.builtAt).toLocaleString() }}</p>
    <p class="mt-3 text-sm" aria-live="polite">{{ updateMessage }} {{ updateBusy ? updateProgress : '' }}</p>
    <p class="mt-3 text-xs text-[var(--muted-foreground)]">{{ $t('下载遵循系统代理。安装会关闭 SSH 会话和文件传输，请先完成当前操作。Windows 安装目录权限不足时会请求管理员授权，取消授权将保留原版本。') }}</p>
    <div class="mt-4 flex flex-wrap gap-3">
      <Button v-if="!updateReady" size="sm" :disabled="updateBusy" @click="downloadUpdate(true)">{{ $t('立即更新') }}</Button>
      <Button v-if="!updateReady" variant="ghost" size="sm" :disabled="updateBusy" @click="downloadUpdate(false)">{{ $t('退出时更新') }}</Button>
      <Button v-if="updateReady" size="sm" @click="installUpdateNow">{{ $t('立即重启安装') }}</Button>
    </div>
  </div>
</template>
