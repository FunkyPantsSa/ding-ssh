<script setup lang="ts">
import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {Check, CircleAlert, Copy, Eye, EyeOff} from 'lucide-vue-next'
import {t} from '../../../i18n'
import type {SavedLogin} from '../../../types'
import {requestSecret} from '../../../services/masterPrompt'
import {idleLocked} from '../../../composables/idleState'
import {protectionRevision} from '../../../composables/securityState'
import {copyText} from '../../../utils/clipboard'
import Button from '../button/Button.vue'
import Input from './Input.vue'

defineOptions({inheritAttrs: false})
const props = defineProps<{passphrase?: boolean; savedLogin?: SavedLogin | null; placeholder?: string}>()
const model = defineModel<string>()
const visible = ref(false)
const revealed = ref('')
const saved = computed(() => props.savedLogin?.hasPassword && !model.value ? props.savedLogin : null)
const present = computed(() => !!saved.value || !!model.value)
const feedback = ref<'success' | 'error'>()
const toggleLabel = computed(() => props.passphrase
  ? visible.value ? t('隐藏私钥口令') : t('查看私钥口令')
  : visible.value ? t('隐藏密码') : t('查看密码'))
const copyLabel = computed(() => props.passphrase ? t('复制私钥口令') : t('复制密码'))
let timer: number | undefined

let revision = 0
let hideTimer: number | undefined
function hide() {
  revision++
  window.clearTimeout(hideTimer)
  visible.value = false
  revealed.value = ''
}

watch([saved, idleLocked, protectionRevision], hide)
watch(model, value => {
  if (!value) hide()
  feedback.value = undefined
})
onBeforeUnmount(() => { hide(); window.clearTimeout(timer) })

async function toggle() {
  if (visible.value) { hide(); return }
  if (saved.value) {
    const current = revision
    const text = await requestSecret(saved.value, 'password', toggleLabel.value)
    if (!text || current !== revision) return
    revealed.value = text
    hideTimer = window.setTimeout(hide, 30000)
  }
  visible.value = true
}

async function copy() {
  const current = revision
  const text = saved.value ? await requestSecret(saved.value, 'password', copyLabel.value) : model.value
  if (!text || current !== revision) return
  try {
    await copyText(text)
    feedback.value = 'success'
  } catch {
    feedback.value = 'error'
  }
  window.clearTimeout(timer)
  timer = window.setTimeout(() => { feedback.value = undefined }, 1600)
}
</script>

<template>
  <div class="flex min-w-0 items-center gap-1">
    <Input v-bind="$attrs" :model-value="revealed || model" :readonly="!!revealed" :placeholder="saved ? '••••••••' : placeholder"
      @update:model-value="model = String($event ?? '')" :type="visible ? 'text' : 'password'" class="flex-1" data-sensitive
      autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" />
    <Button size="icon" variant="ghost" :title="toggleLabel" :aria-label="toggleLabel" :aria-pressed="visible"
      :disabled="!present" @click="toggle">
      <EyeOff v-if="visible" :size="16" aria-hidden="true" />
      <Eye v-else :size="16" aria-hidden="true" />
    </Button>
    <Button size="icon" variant="ghost" :title="copyLabel" :aria-label="copyLabel" :disabled="!present" @click="copy">
      <Check v-if="feedback === 'success'" :size="16" class="text-[var(--success)]" aria-hidden="true" />
      <CircleAlert v-else-if="feedback === 'error'" :size="16" class="text-[var(--destructive)]" aria-hidden="true" />
      <Copy v-else :size="16" aria-hidden="true" />
    </Button>
  </div>
</template>
