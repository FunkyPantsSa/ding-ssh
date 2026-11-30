<script setup lang="ts">
import {ref, watch} from 'vue'
import {t} from '../../i18n'
import {Button, Dialog, Textarea} from '../ui'

const open = defineModel<boolean>({required: true})
const emit = defineEmits<{paste: [text: string]}>()
const text = ref('')
watch(open, () => { text.value = '' })

function submit() {
  if (!text.value) return
  const value = text.value
  text.value = ''
  open.value = false
  emit('paste', value)
}
</script>

<template>
  <Dialog v-model="open" :title="t('粘贴到终端')" :width="540">
    <p class="text-sm text-mist mb-3">{{ t('浏览器无法直接读取剪贴板，请在下方按 Ctrl+V / ⌘V 粘贴，再发送到终端。') }}</p>
    <Textarea v-model="text" :aria-label="t('待粘贴文本')" rows="7" spellcheck="false" autocomplete="off" class="font-mono" />
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('取消') }}</Button>
      <Button :disabled="!text" @click="submit">{{ t('发送到终端') }}</Button>
    </template>
  </Dialog>
</template>
