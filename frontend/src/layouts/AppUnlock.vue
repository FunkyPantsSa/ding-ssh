<script setup lang="ts">
import {t as $t} from '../i18n'

import {t} from '../i18n'

import {computed, ref, watch} from 'vue'
import MasterPasswordWarning from '../components/MasterPasswordWarning.vue'
import {Button, Dialog, Field, Input} from '@/components/ui'
import MasterPasswordHelp from '../components/MasterPasswordHelp.vue'
import appLogo from '@/assets/images/ding-logo.png'

const props = defineProps<{setupRequired?: boolean; unlocking: boolean; error: string; initializationError?: string}>()
const password = defineModel<string>({required: true})
const emit = defineEmits<{submit: []}>()
const confirmation = ref('')
const warning = ref(false)
const mismatch = computed(() => props.setupRequired && confirmation.value !== password.value)
const valid = computed(() => !props.unlocking && !!password.value &&
  (!props.setupRequired || (!!password.value.trim() && !mismatch.value)))

function submit() {
  if (props.unlocking) return
  if (!props.setupRequired) emit('submit')
  else if (valid.value) warning.value = true
}

function confirmSetup() {
  if (!props.setupRequired || !valid.value) return
  warning.value = false
  emit('submit')
}

watch(() => props.setupRequired, () => { confirmation.value = ''; warning.value = false })
</script>

<template>
  <div class="absolute inset-0 z-50 grid place-items-center overflow-auto p-8">
    <div class="w-full max-w-[880px] grid grid-cols-1 md:grid-cols-[1.05fr_1fr] gap-10 items-center">
      <section class="hidden md:flex flex-col gap-5">
        <div class="flex items-center gap-3">
          <div class="brand-mark">
            <img :src="appLogo" alt="" class="brand-logo" />
          </div>
          <div>
            <div class="brand-name">ding<span>-ssh</span></div>
          </div>
        </div>
        <h1 class="text-[30px] font-semibold tracking-[-0.03em] leading-[1.15] text-[var(--foreground)]">{{ setupRequired ? t('设置主密码') : t('解锁工作台') }}</h1>
        <p class="text-[13px] leading-relaxed text-mist max-w-[380px]">{{ initializationError ? $t('请检查本地安全配置后重启应用') : t('主密码用于加密服务器和凭证中保存的密码、私钥口令及内嵌私钥。') }}</p>
        <div class="panel p-4 flex flex-col gap-3 max-w-[400px]">
          <div class="flex items-baseline justify-between gap-4">
            <span class="text-[10.5px] uppercase tracking-[0.1em] text-mist">{{ $t('加密算法') }}</span>
            <span class="font-mono text-[12px] text-[var(--foreground)]">AES-256-GCM</span>
          </div>
          <div class="flex items-baseline justify-between gap-4">
            <span class="text-[10.5px] uppercase tracking-[0.1em] text-mist">{{ $t('密钥派生') }}</span>
            <span class="font-mono text-[12px] text-[var(--foreground)]">Argon2id</span>
          </div>
          <div class="flex items-baseline justify-between gap-4">
            <span class="text-[10.5px] uppercase tracking-[0.1em] text-mist">{{ $t('解锁方式') }}</span>
            <span class="font-mono text-[12px] text-[var(--foreground)]">{{ $t('主密码') }}</span>
          </div>
        </div>
      </section>

      <section v-if="initializationError" class="panel p-6 flex flex-col gap-4" role="alert">
        <h2 class="text-[17px] font-semibold">{{ $t('保险库未初始化') }}</h2>
        <p class="text-[12px] text-danger">{{ initializationError }}</p>
        <p class="text-[12px] text-mist">{{ $t('请检查本地安全配置后重启应用') }}</p>
      </section>
      <form v-else class="panel p-6 flex flex-col gap-4" @submit.prevent="submit">
        <div class="md:hidden flex items-center gap-3">
          <div class="brand-mark">
            <img :src="appLogo" alt="" class="brand-logo" />
          </div>
          <div class="brand-name">ding<span>-ssh</span></div>
        </div>
        <div>
          <h2 class="text-[17px] font-semibold text-[var(--foreground)]">{{ setupRequired ? t('设置主密码') : t('输入主密码') }}</h2>
          <p class="text-[12px] text-mist mt-1">{{ setupRequired ? t('首次使用或升级后，必须先设置主密码。已有凭证将自动重新加密。') : t('解密本地保险库后进入工作台。') }}</p>
        </div>
        <Field :label="$t('主密码')" html-for="masterPwd">
          <Input
            id="masterPwd"
            v-model="password"
            type="password"
            :placeholder="$t('输入主密码')"
            :autocomplete="setupRequired ? 'new-password' : 'current-password'"
            :disabled="unlocking" data-sensitive
            autofocus
          />
        </Field>
        <Field v-if="setupRequired" :label="t('确认主密码')" html-for="confirmMasterPwd">
          <Input id="confirmMasterPwd" v-model="confirmation" type="password" autocomplete="new-password"
            :disabled="unlocking" :placeholder="t('再次输入主密码')" data-sensitive />
        </Field>
        <p v-if="setupRequired" class="text-xs text-[var(--warning)]">{{ t('请务必牢记主密码') }} · {{ t('主密码无法找回') }}</p>
        <p class="text-[12px] text-danger min-h-4" role="alert">{{ mismatch && confirmation ? t('两次输入的主密码不一致') : error }}</p>
        <Button variant="primary" type="submit" class="w-full" style="height:36px" :loading="unlocking" :disabled="!valid">
          {{ setupRequired ? (unlocking ? t('处理中…') : t('设置并进入')) : unlocking ? t('解密中…') : t('解锁并进入') }}
        </Button>
        <MasterPasswordHelp v-if="!setupRequired" class="text-center" />
      </form>
      <Dialog v-if="setupRequired" v-model="warning" :title="t('确认设置主密码')" :width="440"
        :close-on-overlay="false" initial-focus="[data-back]" footer-navigation>
        <MasterPasswordWarning>
          <p>{{ t('启动、查看或复制已保存的密码和私钥、录制和配置备份都使用同一个主密码。') }}</p>
        </MasterPasswordWarning>
        <template #footer>
          <Button variant="ghost" data-back @click="warning = false">{{ t('返回检查') }}</Button>
          <Button variant="primary" :disabled="!valid" @click="confirmSetup">{{ t('我已牢记，确认设置') }}</Button>
        </template>
      </Dialog>
    </div>
  </div>
</template>

<style scoped>
.brand-mark { width: 52px; height: 52px; border-radius: var(--radius-window); }
.brand-name { font-size: 19px; }
</style>
