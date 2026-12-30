<script setup lang="ts">
import {ref, watch} from 'vue'
import {securityStatus} from '../composables/securityState'
import {Button, Dialog, Field, Input} from './ui'
import {securityService} from '../services/security'
import {errorText, t} from '../i18n'

const emit = defineEmits<{done: [code?: string]}>()
const password = ref('')
const error = ref('')
const busy = ref(false)

// A separate window may have just created the first code. Never offer to
// silently replace it from the now outdated upgrade prompt.
watch(securityStatus, status => {
  if (!busy.value && status && (status.recoveryEnabled || !status.masterPasswordEnabled)) emit('done')
})

async function create() {
  if (busy.value || !password.value) return
  busy.value = true
  error.value = ''
  try {
    const request = securityService.regenerateRecoveryCode(password.value)
    password.value = ''
    emit('done', await request)
  } catch (cause) {
    error.value = errorText(cause)
    busy.value = false
  }
}
</script>

<template>
  <Dialog :model-value="true" :width="460" :title="t('为主密码添加恢复码')" :close-disabled="busy"
    :close-on-overlay="false" @close="emit('done')">
    <form id="create-recovery" class="space-y-3 text-sm leading-relaxed" @submit.prevent="create">
      <p>{{ t('升级后，你的主密码和连接都没变。现在可以生成恢复码，以后忘记主密码也能重设。') }}</p>
      <p class="text-xs text-mist">{{ t('只有恢复码能重设主密码。现在跳过，以后也能在「设置 → 安全」生成。') }}</p>
      <Field :label="t('当前主密码')" html-for="guide-password">
        <Input id="guide-password" v-model="password" type="password" data-sensitive autocomplete="current-password"
          :disabled="busy" :placeholder="t('再次输入主密码')" />
      </Field>
      <p v-if="error" class="text-xs text-danger" role="alert">{{ error }}</p>
    </form>
    <template #footer>
      <Button variant="ghost" :disabled="busy" @click="emit('done')">{{ t('稍后再说') }}</Button>
      <Button type="submit" form="create-recovery" variant="primary" :disabled="!password" :loading="busy">{{ t('生成恢复码') }}</Button>
    </template>
  </Dialog>
</template>
