<script setup lang="ts">
import {computed, ref, watch} from 'vue'
import {Fingerprint, ShieldCheck} from 'lucide-vue-next'
import {t} from '../i18n'
import MasterPasswordWarning from '../components/MasterPasswordWarning.vue'
import {Button, Dialog, Field, Input} from '@/components/ui'
import MasterPasswordHelp from '../components/MasterPasswordHelp.vue'
import appLogo from '@/assets/images/ding-logo.png'
import type {SecurityStatus} from '../types'
import {isWebMode} from '../services/web-runtime'

const props = defineProps<{
  status?: SecurityStatus; setupRequired?: boolean; unlocking: boolean; error: string; initializationError?: string
}>()
const password = defineModel<string>({required: true})
const emit = defineEmits<{submit: []; skip: []; quick: []; reset: [code: string, password: string]; clearError: []}>()
const confirmation = ref('')
const resetting = ref(false)
const recovery = ref('')
const warning = ref(false)
const server = computed(() => isWebMode() || props.status?.serverMode)
const canSkip = computed(() => props.setupRequired && !server.value && props.status?.canSkipSetup)
const canQuickUnlock = computed(() => !server.value && props.status?.quickUnlockEnabled && props.status.quickUnlockAvailable)
const newPassword = computed(() => props.setupRequired || resetting.value)
const mismatch = computed(() => newPassword.value && confirmation.value !== password.value)
const valid = computed(() => !props.unlocking && !!password.value &&
  (!newPassword.value || (!!password.value.trim() && !mismatch.value)) && (!resetting.value || !!recovery.value.trim()))
const setupHint = computed(() => {
  if (server.value) return t('服务器版需要设置主密码来保护连接信息。请与网页登录密码分开保管。')
  if (!canSkip.value) return t('为了继续使用已保存的密码和私钥，请设置主密码。原有连接和分组会保留。')
  if (!props.status?.canStoreSecrets) return t('这台电脑暂时无法安全保存密码和私钥。跳过后仍可临时连接，想保存密码时再设置主密码。')
  if (props.status.devProfile) return t('当前为测试环境，数据与日常使用的配置分开保存。')
  return t('建议设置主密码。跳过后由系统保管密钥，能使用此电脑账户的人也能用你的连接登录服务器。')
})

function resetForm(reset: boolean) {
  resetting.value = reset
  confirmation.value = recovery.value = password.value = ''
  warning.value = false
  emit('clearError')
}
function submit() {
  if (props.unlocking) return
  if (!newPassword.value) {
    emit('submit')
    return
  }
  if (!valid.value) return
  if (resetting.value) {
    emit('reset', recovery.value.trim(), password.value)
    recovery.value = confirmation.value = password.value = ''
  } else warning.value = true
}
function confirmSetup() {
  if (!props.setupRequired || !valid.value) return
  warning.value = false
  emit('submit')
}
watch(() => props.setupRequired, () => resetForm(false))
</script>

<template>
  <div class="absolute inset-0 z-50 grid place-items-center overflow-auto p-6">
    <div class="w-full max-w-[880px] grid grid-cols-1 md:grid-cols-[1fr_1.1fr] gap-10 items-center">
      <section class="hidden md:flex flex-col gap-5">
        <div class="flex items-center gap-3">
          <div class="brand-mark"><img :src="appLogo" alt="" class="brand-logo" /></div>
          <div class="brand-name">ding<span>-ssh</span></div>
        </div>
        <h1 class="text-[30px] font-semibold tracking-[-0.03em] leading-[1.15] text-[var(--foreground)]">
          {{ setupRequired ? t('保护你的连接') : resetting ? t('重设主密码') : t('解锁工作台') }}
        </h1>
        <p class="text-[13px] leading-relaxed text-mist max-w-[380px]">
          {{ initializationError ? t('请保留原来的数据目录，切勿删除或替换里面的文件。') : t('主密码能保护你保存的登录密码、私钥和私钥口令。服务器名称和地址仍然可见。') }}
        </p>
        <div v-if="!initializationError" class="panel p-4 flex flex-col gap-3 max-w-[400px] text-xs">
          <div class="flex items-center gap-2 font-medium"><ShieldCheck :size="16" aria-hidden="true" />
            {{ setupRequired ? t('设置主密码后') : t('解锁方式') }}
          </div>
          <p v-if="setupRequired" class="leading-relaxed text-mist">
            {{ server ? t('你可以加密导出配置。查看或复制密码时，需要再验证主密码。') :
              t('你可以使用加密录制、配置备份和自动锁屏。查看或复制密码时，需要再验证主密码。') }}
          </p>
          <p v-else class="leading-relaxed text-mist">
            {{ resetting ? t('重设密码只接受恢复码。') : canQuickUnlock ? t('输入主密码，也可以使用本机验证快速解锁。') : t('输入主密码即可继续。') }}
          </p>
        </div>
      </section>
      <section v-if="initializationError" class="panel p-6 flex flex-col gap-4" role="alert">
        <h2 class="text-[17px] font-semibold">{{ t('无法打开工作台') }}</h2>
        <p class="text-[12px] text-danger">{{ initializationError }}</p>
        <p class="text-[12px] text-mist">{{ server ? t('请检查服务器的数据目录和访问权限，再重启服务。') : t('请确认已登录原来的电脑账户，系统密钥库已解锁，数据目录完整，然后重启应用。') }}</p>
      </section>
      <form v-else class="panel p-6 flex flex-col gap-4" @submit.prevent="submit">
        <div class="md:hidden flex items-center gap-3">
          <div class="brand-mark"><img :src="appLogo" alt="" class="brand-logo" /></div>
          <div class="brand-name">ding<span>-ssh</span></div>
        </div>
        <div>
          <h2 class="text-[17px] font-semibold text-[var(--foreground)]">
            {{ setupRequired ? t('设置主密码') : resetting ? t('使用恢复码重设') : t('输入主密码') }}
          </h2>
          <p class="text-xs text-mist mt-2 leading-relaxed">
            {{ setupRequired ? setupHint : resetting ? t('重设后会生成新恢复码，旧码立即失效。之前的备份仍需要导出时的密码。') : t('解锁后即可使用保存的连接。') }}
          </p>
        </div>
        <Field v-if="resetting" :label="t('恢复码')" html-for="recoveryCode">
          <Input id="recoveryCode" v-model="recovery" type="password" data-sensitive autocomplete="off" :disabled="unlocking"
            autocapitalize="off" autocorrect="off" spellcheck="false" :placeholder="t('粘贴之前保存的恢复码')" />
        </Field>
        <Field :label="resetting ? t('新主密码') : t('主密码')" html-for="masterPwd">
          <Input id="masterPwd" v-model="password" type="password" :placeholder="resetting ? t('输入新主密码') : t('输入主密码')"
            :autocomplete="newPassword ? 'new-password' : 'current-password'" :disabled="unlocking" data-sensitive autofocus />
        </Field>
        <Field v-if="newPassword" :label="resetting ? t('确认新主密码') : t('确认主密码')" html-for="confirmMasterPwd">
          <Input id="confirmMasterPwd" v-model="confirmation" type="password" autocomplete="new-password"
            :disabled="unlocking" :placeholder="t('再次输入主密码')" data-sensitive />
        </Field>
        <p v-if="newPassword" class="text-xs text-[var(--warning)]">{{ t('请牢记主密码，并单独保存下一步显示的恢复码。') }}</p>
        <p class="text-xs text-danger" role="alert">{{ mismatch && confirmation ? t('两次输入的主密码不一致') : error }}</p>
        <Button variant="primary" type="submit" class="w-full" style="height:36px" :loading="unlocking" :disabled="!valid">
          {{ resetting ? t('重设并生成新恢复码') : setupRequired ? t('设置主密码') : t('解锁并进入') }}
        </Button>
        <Button v-if="canSkip" data-skip-master variant="ghost" :disabled="unlocking" @click="emit('skip')">{{ t('暂时跳过') }}</Button>
        <Button v-if="resetting" variant="ghost" :disabled="unlocking" @click="resetForm(false)">{{ t('返回解锁') }}</Button>
        <template v-else-if="!setupRequired">
          <Button v-if="canQuickUnlock" data-quick-unlock :disabled="unlocking" @click="emit('quick')">
            <Fingerprint :size="16" aria-hidden="true" />{{ t('使用本机验证解锁') }}
          </Button>
          <MasterPasswordHelp :recovery-enabled="status?.recoveryEnabled" :disabled="unlocking" class="text-center" @reset="resetForm(true)" />
        </template>
      </form>
      <Dialog v-if="setupRequired" v-model="warning" :title="t('确认设置主密码')" :width="440"
        :close-on-overlay="false" initial-focus="[data-back]" footer-navigation>
        <MasterPasswordWarning />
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
