<script setup lang="ts">
import {ref, watch} from 'vue'
import {errorText, t} from '../i18n'
import {idleLocked} from '../composables/idleState'
import {protectionRevision} from '../composables/securityState'
import Dialog from './ui/dialog/Dialog.vue'
import Button from './ui/button/Button.vue'
import Input from './ui/input/Input.vue'

const props = defineProps<{purpose: string; run: (password: string, originalPassword: string) => Promise<void>}>()
const emit = defineEmits<{cancel: []}>()
const password = ref('')
const originalPassword = ref('')
const needsOriginal = ref(false)
const error = ref('')
const busy = ref(false)

watch(protectionRevision, () => emit('cancel'))
watch(idleLocked, locked => {
  if (locked) emit('cancel')
})

async function submit() {
  if (busy.value || !password.value || idleLocked.value) return
  busy.value = true
  error.value = ''
  try {
    const request = props.run(password.value, originalPassword.value)
    password.value = originalPassword.value = ''
    await request
  } catch (cause) {
    error.value = errorText(cause)
    if (error.value.includes(t('文件解密失败，请检查文件是否完整，旧文件需提供原文件密码'))) needsOriginal.value = true
  } finally {
    password.value = originalPassword.value = ''
    busy.value = false
  }
}
</script>

<template>
  <Dialog :model-value="true" :title="t('验证主密码')" :width="400" :close-disabled="busy" @close="emit('cancel')">
    <form class="space-y-3" @submit.prevent="submit">
      <p class="text-sm">{{ purpose }}</p>
      <Input v-model="password" type="password" data-sensitive data-master-check :disabled="busy"
        :placeholder="t('输入主密码')" :aria-label="t('主密码')" autocomplete="current-password" />
      <label v-if="needsOriginal" class="block text-sm">{{ t('原文件密码') }}
        <Input v-model="originalPassword" data-original-password data-sensitive type="password" :disabled="busy" autocomplete="off" />
      </label>
      <p v-if="error" role="alert" class="text-xs text-danger break-words">{{ error }}</p>
    </form>
    <template #footer>
      <Button variant="ghost" :disabled="busy" @click="emit('cancel')">{{ t('取消') }}</Button>
      <Button variant="primary" :disabled="!password || busy" :loading="busy" @click="submit">{{ t('验证') }}</Button>
    </template>
  </Dialog>
</template>
