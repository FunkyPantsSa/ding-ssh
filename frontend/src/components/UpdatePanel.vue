<script setup lang="ts">
import {t as $t} from '../i18n'
import {onMounted, onBeforeUnmount} from 'vue'
import {updateVisible, updatePresentation, startUpdateChecks} from '../services/updates'
import UpdatePrompt from './UpdatePrompt.vue'
defineProps<{suppressed?: boolean}>()
let off: (() => void) | undefined
let disposed = false
onMounted(async () => { const cleanup = await startUpdateChecks(); if (disposed) cleanup(); else off = cleanup })
onBeforeUnmount(() => { disposed = true; off?.() })
</script>
<template>
  <div v-if="!suppressed && updateVisible && updatePresentation === 'floating'" class="update-panel fixed bottom-5 right-5 z-[100] w-96 max-w-[calc(100vw-2.5rem)] p-5 text-[var(--foreground)]" role="dialog" :aria-label="$t('应用更新')">
    <UpdatePrompt />
  </div>
</template>
