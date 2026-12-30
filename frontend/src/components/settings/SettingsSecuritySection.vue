<script lang="ts" setup>
import {computed, ref} from 'vue'
import {Clock3, ChevronDown, Fingerprint, KeyRound, ShieldCheck} from 'lucide-vue-next'
import {t, errorText} from '../../i18n'
import {isWebMode} from '../../services/web-runtime'
import {idleLocked, idleMinutes, saveIdleMinutes} from '../../composables/useIdleLock'
import {Button, Dialog, Field, Input, Switch} from '../ui'
import MasterPasswordWarning from '../MasterPasswordWarning.vue'
import RecoveryCodeDialog from '../RecoveryCodeDialog.vue'
import HostTrustSection from './HostTrustSection.vue'
import {useSettingsSecurity} from '../../composables/useSettingsSecurity'

const {
  security, loading, statusError, refresh, form, error, message, busy, action, title,
  creating, valid, begin, clearForm, submit, recoveryCode,
} = useSettingsSecurity()
const server = computed(() => isWebMode() || security.value?.serverMode)
const normal = computed(() => security.value?.unlocked && !security.value.needsUnlock)
const savingIdle = ref(false)
const idleError = ref('')
async function changeIdle(event: Event) {
  const select = event.target as HTMLSelectElement
  savingIdle.value = true
  idleError.value = ''
  try {
    await saveIdleMinutes(Number(select.value))
  } catch (e) {
    idleError.value = errorText(e)
    select.value = String(idleMinutes.value)
  } finally {
    savingIdle.value = false
  }
}
</script>

<template>
  <section class="max-w-2xl space-y-4 fade-rise" data-section-content="security" aria-labelledby="settings-security-title">
    <h3 id="settings-security-title" class="text-[18px] font-semibold tracking-tight">{{ t('安全') }}</h3>
    <p v-if="loading" class="text-sm text-mist" role="status">{{ t('正在读取安全状态…') }}</p>
    <div v-else-if="statusError" role="alert" class="text-sm space-y-2">
      <p>{{ t('无法读取安全状态：') }}{{ statusError }}</p>
      <Button variant="ghost" size="sm" @click="refresh">{{ t('重试') }}</Button>
    </div>
    <template v-else-if="security">
      <p v-if="message" role="status" class="text-sm text-[var(--success)]">{{ message }}</p>
      <div class="neo">
        <div class="security-option">
          <div class="flex items-center gap-2">
            <ShieldCheck :size="17" class="text-[var(--primary)]" aria-hidden="true" />
            <label for="master-protection" class="text-sm font-semibold">{{ t('主密码保护') }}</label>
            <span class="ml-auto text-xs text-mist">{{ security.masterPasswordEnabled ? t('已启用') : t('未启用') }}</span>
            <Switch v-if="!server" id="master-protection" :model-value="security.masterPasswordEnabled"
              :disabled="busy || !normal || savingIdle" :label="t('主密码保护')" @update:model-value="begin($event ? 'enable' : 'disable')" />
          </div>
          <p v-if="!normal" role="status">{{ t('等待主密码解锁') }}</p>
          <template v-else-if="security.masterPasswordEnabled">
            <p v-if="server">{{ t('服务器版必须使用主密码。它与网页登录密码分开使用。') }}</p>
            <p>{{ t('已保存的登录密码、私钥口令和内嵌私钥会加密。查看或复制它们时，需要再次输入主密码。') }}</p>
            <p>{{ t('服务器名称、地址和外部私钥文件不受主密码保护。') }}</p>
            <Button size="sm" :disabled="busy" data-change-master @click="begin('change')">{{ t('更换主密码') }}</Button>
          </template>
          <template v-else>
            <p v-if="!security.canStoreSecrets" class="text-[var(--status-warning)]">
              {{ t('这台电脑暂时无法安全保存密码和私钥。可以临时连接，开启主密码后就能保存。') }}
            </p>
            <p v-else-if="security.devProfile">{{ t('当前为测试环境，数据与日常使用的配置分开保存。') }}</p>
            <p v-else>{{ t('由系统保管加密密钥。能使用此电脑账户的人也能用你的连接登录服务器。') }}</p>
            <p v-if="security.canStoreSecrets">
              {{ security.deviceAuthAvailable ? t('查看或复制密码时，需要通过本机验证。') : t('这台电脑不支持身份验证。要查看或复制密码，请先开启主密码。') }}
            </p>
            <p>{{ t('开启主密码后，还可以使用加密录制、配置备份和自动锁屏。') }}</p>
          </template>
          <div v-if="normal && security.canStoreSecrets" class="text-xs text-mist">AES-256-GCM
            <span v-if="security.masterPasswordEnabled"> · Argon2id</span>
          </div>
        </div>
        <div v-if="security.masterPasswordEnabled && normal" class="security-option">
          <div class="flex flex-wrap gap-2 items-center">
            <KeyRound :size="16" aria-hidden="true" />
            <strong class="text-sm font-medium">{{ t('恢复码') }}</strong>
            <span class="text-xs" :class="security.recoveryEnabled ? 'text-mist' : 'text-[var(--status-warning)]'">
              {{ security.recoveryEnabled ? t('已生成') : t('尚未生成') }}
            </span>
            <Button size="sm" class="ml-auto" data-regenerate-code :disabled="busy" @click="begin('regenerate')">
              {{ security.recoveryEnabled ? t('重新生成恢复码') : t('生成恢复码') }}
            </Button>
          </div>
          <p role="note">{{ t('忘记主密码后，只能用恢复码重设。两者都丢失时，保存的密码和私钥将无法恢复。') }}</p>
          <p v-if="!security.recoveryEnabled">{{ t('建议现在生成一份，和主密码分开保存。') }}</p>
        </div>
      </div>
      <div v-if="!server && normal && security.masterPasswordEnabled" class="neo">
        <div v-if="security.quickUnlockAvailable || security.quickUnlockEnabled" class="security-option">
          <div class="flex items-center gap-2">
            <Fingerprint :size="16" aria-hidden="true" />
            <label for="quick-unlock" class="text-sm font-medium">{{ t('快捷解锁') }}</label>
            <Switch id="quick-unlock" class="ml-auto" :model-value="!!security.quickUnlockEnabled" :disabled="busy" :label="t('快捷解锁')"
              @update:model-value="begin($event ? 'quick-on' : 'quick-off')" />
          </div>
          <p>{{ t('通过本机验证即可打开工作台。查看密码仍需输入主密码，忘记密码只能用恢复码重设。') }}</p>
          <p v-if="!security.quickUnlockAvailable">{{ t('快捷解锁暂时不可用，请使用主密码。') }}</p>
        </div>
        <div class="security-option">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <label for="idle-timeout" class="text-sm font-medium">{{ t('空闲自动锁屏') }}</label>
            <div class="timeout-field">
              <Clock3 :size="15" aria-hidden="true" />
              <select id="idle-timeout" :disabled="savingIdle || busy" :value="idleMinutes" @change="changeIdle">
                <option :value="0">{{ t('不自动锁屏') }}</option>
                <option v-for="n in [1, 5, 10, 15, 30, 60]" :key="n" :value="n">{{ n === 1 ? t('1 分钟') : n + ' ' + t('分钟') }}</option>
              </select>
              <ChevronDown :size="14" aria-hidden="true" />
            </div>
          </div>
          <p>{{ t('一段时间没有操作时自动锁定工作台，已连接的会话会保留。') }}</p>
          <p v-if="idleError" class="text-danger" role="alert">{{ idleError }}</p>
        </div>
      </div>
    </template>
    <HostTrustSection />

    <Dialog v-if="action" :model-value="true" :title="title" :width="460" :close-disabled="busy"
      :close-on-overlay="false" @close="clearForm">
      <form id="master-security" class="space-y-3 text-sm leading-relaxed" @submit.prevent="submit">
        <template v-if="action === 'disable'">
          <p>{{ t('关闭后，系统会保管密钥。能使用此电脑账户的人，也能用你的连接登录服务器。') }}</p>
          <ul class="list-disc pl-5 space-y-1 text-xs text-mist">
            <li>{{ t('保留所有连接和凭据。如果系统无法安全保存，主密码会保持开启。') }}</li>
            <li>{{ t('加密录制会停止，不会改成明文录制。重新开启主密码后可查看已关联的历史录制。') }}</li>
            <li>{{ t('自动锁屏和快捷解锁会关闭，恢复码作废。') }}</li>
            <li>{{ t('暂时不能导入或导出配置包。旧备份仍需要导出时的密码。') }}</li>
          </ul>
        </template>
        <MasterPasswordWarning v-if="action === 'enable'" />
        <template v-if="action === 'change'">
          <p>{{ t('请保留旧备份的密码，更换后建议重新导出备份。') }}</p>
          <p v-if="security?.quickUnlockEnabled">{{ t('更换后需要重新开启快捷解锁。') }}</p>
        </template>
        <p v-if="action === 'regenerate'">{{ security?.recoveryEnabled ? t('生成新码后，旧恢复码立即失效。请及时保存新码。') : t('输入主密码生成恢复码。恢复码只显示一次。') }}</p>
        <p v-if="action === 'quick-on'">{{ t('允许使用本机验证解锁工作台。只有恢复码可以重设主密码。') }}</p>
        <p v-if="action === 'quick-off'">{{ t('关闭后每次解锁都需要输入主密码。') }}</p>
        <Field v-if="action !== 'enable'" :label="t('当前主密码')" html-for="settings-old-master">
          <Input id="settings-old-master" v-model="form.oldPassword" type="password" data-sensitive :disabled="busy" autocomplete="current-password" />
        </Field>
        <template v-if="creating">
          <Field :label="t('新主密码')" html-for="settings-change-master">
            <Input id="settings-change-master" v-model="form.newPassword" type="password" data-sensitive :disabled="busy" autocomplete="new-password" />
          </Field>
          <Field :label="t('确认新主密码')" html-for="settings-change-confirm">
            <Input id="settings-change-confirm" v-model="form.newConfirm" type="password" data-sensitive :disabled="busy" autocomplete="new-password" />
          </Field>
          <p v-if="form.newConfirm && form.newConfirm !== form.newPassword" class="text-xs text-danger">{{ t('两次输入的主密码不一致') }}</p>
        </template>
        <p v-if="error" class="text-xs text-danger" role="alert">{{ error }}</p>
      </form>
      <template #footer>
        <Button variant="ghost" :disabled="busy" @click="clearForm">{{ t('取消') }}</Button>
        <Button type="submit" form="master-security" :variant="action === 'disable' ? 'danger' : 'primary'" :loading="busy" :disabled="!valid">
          {{ action === 'disable' ? t('确认关闭') : title }}
        </Button>
      </template>
    </Dialog>
    <RecoveryCodeDialog v-if="recoveryCode && !idleLocked" :code="recoveryCode" @done="recoveryCode = ''" />
  </section>
</template>

<style scoped>
.security-option { padding: 16px 20px; display: grid; gap: 10px; justify-items: start; }
.security-option > div { width: 100%; }
.security-option + .security-option { border-top: 1px solid var(--border-subtle); }
.security-option > p { color: var(--text-muted); font-size: 12px; line-height: 1.6; }
.timeout-field { position: relative; display: flex; align-items: center; color: var(--foreground); }
.timeout-field svg { position: absolute; pointer-events: none; opacity: .72; }
.timeout-field svg:first-child { left: 11px; }
.timeout-field svg:last-child { right: 10px; }
.timeout-field select {
  appearance: none; -webkit-appearance: none; cursor: pointer; font: inherit; font-size: 13px;
  height: 35px; min-width: 148px; padding: 0 33px; color: inherit;
  background: var(--input-bg); border: 1px solid var(--input-border); border-radius: var(--radius-control);
}
.timeout-field select:hover:enabled { border-color: var(--border-strong); }
.timeout-field select:focus-visible { outline: 2px solid var(--primary); outline-offset: 2px; }
.timeout-field select:disabled { cursor: not-allowed; opacity: .55; }
.timeout-field option { background: var(--surface-2); }
</style>
