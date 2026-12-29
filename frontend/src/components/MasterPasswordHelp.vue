<script setup lang="ts">
import {t} from '../i18n'
</script>

<template>
  <details class="master-help">
    <summary>{{ t('忘记主密码？') }}</summary>
    <p>{{ t('主密码无法找回。更换主密码需要验证当前密码。') }}</p>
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
