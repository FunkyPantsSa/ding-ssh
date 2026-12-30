<script setup lang="ts">
import {ref} from 'vue'
import {Copy, Download} from 'lucide-vue-next'
import {Button, Dialog, Checkbox} from './ui'
import {securityService} from '../services/security'
import {copyText} from '../utils/clipboard'
import {t} from '../i18n'

const props = defineProps<{code: string}>()
const emit = defineEmits<{done: []}>()
const confirmed = ref(false)
const saving = ref(false)
const message = ref('')
const error = ref('')

async function save(copy: boolean) {
  if (saving.value) return
  error.value = message.value = ''
  saving.value = true
  try {
    if (copy) {
      await copyText(props.code)
      message.value = t('已复制，请粘贴到安全的地方，随后清空剪贴板。')
    } else if (await securityService.saveRecoveryCode(props.code)) {
      message.value = t('请确认文件已保存，并把它放到只有你能访问的地方。')
    }
  } catch {
    error.value = copy ? t('复制失败，请手动抄下恢复码。') : t('保存失败，请换个位置或手动抄下恢复码。')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog :model-value="true" :width="480" :title="t('请保存恢复码')" :close-disabled="true" :show-close="false"
    :close-on-overlay="false" :close-on-escape="false" initial-focus="[data-copy-code]">
    <div class="space-y-3 text-sm leading-relaxed">
      <p>{{ t('忘记主密码时，只有这份恢复码能帮你重设密码。它只显示这一次。') }}</p>
      <code class="block select-text rounded-md bg-[var(--surface-2)] p-3 text-center font-mono text-base font-semibold tracking-wide break-words"
        data-sensitive>{{ code }}</code>
      <div class="flex flex-wrap gap-2">
        <Button size="sm" data-copy-code :disabled="saving" @click="save(true)"><Copy :size="14"/>{{ t('复制恢复码') }}</Button>
        <Button size="sm" :disabled="saving" @click="save(false)"><Download :size="14"/>{{ t('保存到文件') }}</Button>
      </div>
      <p v-if="message" class="text-xs text-mist" role="status">{{ message }}</p>
      <p v-if="error" class="text-xs text-danger" role="alert">{{ error }}</p>
      <p class="text-xs text-[var(--status-warning)]">{{ t('拿到恢复码和你的数据的人也能重设密码。请单独保管，别发给任何人。') }}</p>
      <Checkbox v-model="confirmed">{{ t('我已妥善保存恢复码') }}</Checkbox>
    </div>
    <template #footer>
      <Button variant="primary" :disabled="!confirmed || saving" @click="emit('done')">{{ t('完成') }}</Button>
    </template>
  </Dialog>
</template>
