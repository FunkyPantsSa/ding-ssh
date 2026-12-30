<script setup lang="ts">
import {t} from '../i18n'
import {Button} from './ui'
defineProps<{recoveryEnabled?: boolean; disabled?: boolean}>()
defineEmits<{reset: []}>()
</script>

<template>
  <details class="master-help">
    <summary>{{ t('忘记主密码？') }}</summary>
    <template v-if="recoveryEnabled">
      <p>{{ t('用之前保存的恢复码重设主密码。指纹和系统密码不能用于重设。') }}</p>
      <Button size="sm" class="mt-2" :disabled="disabled" @click="$emit('reset')">{{ t('使用恢复码重设') }}</Button>
    </template>
    <p v-else>{{ t('你还没有生成恢复码。请先用主密码解锁，再到「设置 → 安全」生成恢复码。') }}</p>
    <p>{{ t('请保留原数据目录。恢复 .dingpack 备份需要创建备份时使用的密码。') }}</p>
  </details>
</template>

<style scoped>
.master-help { font-size: 12px; line-height: 1.7; color: var(--lock-muted, var(--muted-foreground)); }
summary { cursor: pointer; list-style: none; color: var(--lock-link, var(--foreground)); }
summary::-webkit-details-marker { display: none; }
summary:hover { text-decoration: underline; }
p { margin-top: 6px; text-align: left; }
</style>
