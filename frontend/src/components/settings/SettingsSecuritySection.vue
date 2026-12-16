<script lang="ts" setup>
import {t as $t} from '../../i18n'

import {ref} from 'vue'
import {ShieldAlert, Clock3, ChevronDown} from 'lucide-vue-next'
import {t, errorText} from '../../i18n'
import {isWebMode} from '../../services/web-runtime'
import {idleMinutes, saveIdleMinutes} from '../../composables/useIdleLock'

import {Button, Field, Input} from '../ui'
import HostTrustSection from './HostTrustSection.vue'
import {useSettingsSecurity} from '../../composables/useSettingsSecurity'

const {security, loading, statusError, refresh, form: secForm, error: secError, message: secMsg, busy: secBusy, enableMaster, disableMaster, changeMaster} = useSettingsSecurity()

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
  <section class="max-w-2xl space-y-6 fade-rise" data-section-content="security" aria-labelledby="settings-security-title">
    <div>
      <h3 id="settings-security-title" class="text-[18px] font-semibold text-white tracking-tight">{{ $t('安全') }}</h3>
      <p class="text-[13px] text-mist mt-1.5">{{ $t('敏感字段 AES-256-GCM 加密；可选启动主密码（Argon2id）。') }}</p>
    </div>

    <p v-if="loading" class="text-sm text-mist" role="status">{{ $t('正在读取安全状态…') }}</p>
    <div v-else-if="statusError" role="alert" class="text-sm space-y-2">
      <p>{{ $t('无法读取安全状态：') }}{{ statusError }}</p>
      <Button variant="ghost" size="sm" @click="refresh">{{ $t('重试') }}</Button>
    </div>
    <div v-else-if="security" class="rounded-lg border border-slate-700/60 bg-surface px-5 py-4 text-xs space-y-2">
      <p class="text-slate-300">{{ $t('状态：') }} <span :class="security?.unlocked ? 'text-emerald-400' : 'text-amber-400'">
          {{ security.unlocked ? t('保险库已解锁') : security.needsUnlock ? t('等待主密码解锁') : t('保险库不可用') }}
        </span>
      </p>
      <p class="text-slate-500">{{ $t('主密码：') }}{{ security?.masterPasswordEnabled ? t('已启用') : t('未启用') }}{{ $t('· 钥匙串：') }}{{ security?.keyringAvailable ? t('可用') : t('不可用（已回退本地密钥文件）') }}
      </p>
    </div>

    <aside v-if="security && !loading" class="password-note">
      <ShieldAlert :size="17" aria-hidden="true" />
      <div>
        <strong>{{ t('忘记主密码后，无法无损重置') }}</strong>
        <p>{{ t('建议用密码管理器保存主密码。更换或关闭主密码时，都需要输入当前密码。') }}</p>
        <p v-if="!isWebMode()">{{ t('解锁后可在「设置 → 导入导出」备份 SSH 连接、分组和凭证。请单独保存导出密码。') }}</p>
      </div>
    </aside>

    <div v-if="!isWebMode() && security && !loading" class="neo px-5 py-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <label for="idle-timeout" class="text-sm font-medium text-slate-200">{{ t('空闲自动锁屏') }}</label>
        <div class="timeout-field">
          <Clock3 :size="15" aria-hidden="true" />
          <select id="idle-timeout" :disabled="!security.masterPasswordEnabled || savingIdle || secBusy"
            :value="idleMinutes" @change="changeIdle">
            <option :value="0">{{ t('不自动锁屏') }}</option>
            <option v-for="n in [1, 5, 10, 15, 30, 60]" :key="n" :value="n">{{ n === 1 ? t('1 分钟') : n + ' ' + t('分钟') }}</option>
          </select>
          <ChevronDown :size="14" aria-hidden="true" />
        </div>
      </div>
      <p class="mt-2 text-xs text-mist">{{ security.masterPasswordEnabled
        ? t('所有窗口无操作时自动锁定，输入主密码即可继续。锁屏不会断开会话。')
        : t('请先启用启动主密码，再设置自动锁屏。') }}</p>
      <p v-if="idleError" class="mt-2 text-xs text-rose-400" role="alert">{{ idleError }}</p>
    </div>

    <div v-if="security && !loading && !security.masterPasswordEnabled" class="neo">
      <div class="px-5 py-4 border-b border-slate-800/60">
        <p class="text-sm font-medium text-slate-200">{{ $t('启用启动主密码') }}</p>
        <p class="text-xs text-slate-500 mt-1">{{ $t('开启后每次启动需输入密码才能访问服务器与凭证。') }}</p>
      </div>
      <div class="px-5 py-4 space-y-3">
        <Field :label="$t('新主密码')" html-for="settings-new-master">
          <Input id="settings-new-master" v-model="secForm.password" type="password" :placeholder="$t('新主密码')" autocomplete="new-password" />
        </Field>
        <Field :label="$t('确认主密码')" html-for="settings-confirm-master">
          <Input id="settings-confirm-master" v-model="secForm.confirm" type="password" :placeholder="$t('确认主密码')" autocomplete="new-password" />
        </Field>
        <div class="flex items-center justify-between gap-3">
          <p v-if="secError" class="text-xs text-rose-400" role="alert">{{ secError }}</p>
          <p v-else-if="secMsg" class="text-xs text-emerald-400" role="status">{{ secMsg }}</p>
          <Button variant="primary" size="sm" class="ml-auto" :loading="secBusy" @click="enableMaster">{{ secBusy ? t('处理中…') : t('启用') }}</Button>
        </div>
      </div>
    </div>

    <template v-else-if="security && !loading">
      <div class="neo">
        <div class="px-5 py-4 border-b border-slate-800/60">
          <p class="text-sm font-medium text-slate-200">{{ $t('更换主密码') }}</p>
        </div>
        <div class="px-5 py-4 space-y-3">
          <Field :label="$t('当前主密码')" html-for="settings-old-master">
            <Input id="settings-old-master" v-model="secForm.oldPassword" type="password" :placeholder="$t('当前主密码')" autocomplete="current-password" />
          </Field>
          <Field :label="$t('新主密码')" html-for="settings-change-master">
            <Input id="settings-change-master" v-model="secForm.newPassword" type="password" :placeholder="$t('新主密码')" autocomplete="new-password" />
          </Field>
          <Field :label="$t('确认新主密码')" html-for="settings-change-confirm">
            <Input id="settings-change-confirm" v-model="secForm.newConfirm" type="password" :placeholder="$t('确认新主密码')" autocomplete="new-password" />
          </Field>
          <div class="flex justify-end">
            <Button variant="primary" size="sm" :loading="secBusy" @click="changeMaster">{{ $t('更换') }}</Button>
          </div>
        </div>
      </div>

      <div class="neo">
        <div class="px-5 py-4 border-b border-slate-800/60">
          <p class="text-sm font-medium text-slate-200">{{ $t('关闭主密码') }}</p>
          <p class="text-xs text-slate-500 mt-1">{{ $t('关闭后主密钥改存系统钥匙串（失败时回退本地密钥文件）。') }}</p>
        </div>
        <div class="px-5 py-4 space-y-3">
          <Field :label="$t('当前主密码')" html-for="settings-disable-master">
            <Input id="settings-disable-master" v-model="secForm.oldPassword" type="password" :placeholder="$t('当前主密码')" autocomplete="current-password" />
          </Field>
          <div class="flex items-center justify-between gap-3">
            <p v-if="secError" class="text-xs text-rose-400" role="alert">{{ secError }}</p>
            <p v-else-if="secMsg" class="text-xs text-emerald-400" role="status">{{ secMsg }}</p>
            <Button variant="danger" size="sm" class="ml-auto" :loading="secBusy" @click="disableMaster">{{ $t('关闭主密码') }}</Button>
          </div>
        </div>
      </div>
    </template>
    <HostTrustSection />
  </section>
</template>

<style scoped>
.password-note {
  display: flex; gap: 10px; padding: 14px 18px; border-radius: var(--radius-card);
  background: rgba(239, 160, 30, .08); border: 1px solid rgba(213, 143, 28, .24);
  font-size: 12px; line-height: 1.65; color: var(--foreground);
}
.password-note svg { flex: none; margin-top: 2px; color: #d99323; }
.password-note strong { font-size: 13px; font-weight: 600; }
.password-note p { margin-top: 4px; opacity: .86; }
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
