<script setup lang="ts">
import {onMounted, onBeforeUnmount, ref} from 'vue'
import AppUnlock from './AppUnlock.vue'
import {errorText, t} from '../i18n'
import {refreshIdleLock} from '../composables/useIdleLock'
import {securityService} from '../services/security'
import {securityStatus} from '../composables/securityState'

const props = defineProps<{onRecover?: (code: string, password: string) => Promise<void>}>()

const dialog = ref<HTMLDialogElement>()
function focusPassword() {
  dialog.value?.querySelector<HTMLInputElement>('input[type="password"]')?.focus()
}
const password = ref('')
const busy = ref(false)
const error = ref('')

onMounted(() => {
  if (dialog.value?.showModal) dialog.value.showModal()
  else dialog.value?.setAttribute('open', '')
  focusPassword()
})
onBeforeUnmount(() => dialog.value?.close?.())

async function unlock(action: 'password' | 'quick' | 'reset' = 'password', code = '', next = '') {
  if (busy.value || (action === 'password' && !password.value)) return
  busy.value = true
  error.value = ''
  try {
    if (action === 'quick') await securityService.quickUnlock()
    else if (action === 'reset') await props.onRecover?.(code, next)
    else await securityService.unlock(password.value)
    await refreshIdleLock()
  } catch (e) {
    error.value = errorText(e)
    focusPassword()
  } finally {
    password.value = ''
    busy.value = false
  }
}
</script>

<template>
  <Teleport to="body">
    <dialog ref="dialog" class="idle-lock" :aria-label="t('解锁工作台')" @cancel.prevent>
      <AppUnlock v-model="password" class="idle-content" :unlocking="busy" :error="error"
        :status="securityStatus" @update:model-value="error = ''" @submit="unlock()" @quick="unlock('quick')"
        @reset="(code, next) => unlock('reset', code, next)" @clear-error="error = ''" />
    </dialog>
  </Teleport>
</template>

<style scoped>
/* The shared window gradient can be translucent. Keep a solid layer underneath. */
.idle-lock[open] {
  position: fixed; inset: 0; z-index: 2147483647;
  margin: 0; padding: 0; border: none; overflow: hidden;
  width: 100%; height: 100%; max-width: none; max-height: none;
  background: #111116; color: var(--foreground);
}
html[data-tone="light"] .idle-lock[open] { background: #f7fafc; }
.idle-content {
  background: var(--arc-ambient-bg, var(--arc-ambient-gradient));
  zoom: var(--ui-zoom, 1);
}
</style>
