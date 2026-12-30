<script lang="ts" setup>
import {errorText} from '../i18n'

import {t as $t} from '../i18n'

import {t} from '../i18n'

import {temporarySecretsOnly} from '../composables/securityState'
import {computed, reactive, ref, watch} from 'vue'
import Icon from './Icon.vue'
import {sshService} from '../services/ssh'
import {isWebMode} from '../services/web-runtime'
import {chooseBrowserFiles} from '../services/browser-files'
import {useCredentialsStore} from '../stores/credentials'
import type {Credential, SavedLogin} from '../types'
import {Button, Dialog, Field, Input, PasswordInput, Textarea} from './ui'

const props = defineProps<{editing: Credential | null}>()
const show = defineModel<boolean>({required: true})

const credentials = useCredentialsStore()
const saving = ref(false)
const errorMsg = ref('')
const keySource = ref<'file' | 'content'>('file')

const form = reactive({
  savedLogin: undefined as SavedLogin | null | undefined,
  id: '',
  name: '',
  user: '',
  password: '',
  authType: 'password',
  keyPath: '',
  keyContent: '',
})

watch(
  () => [show.value, props.editing] as const,
  ([open, editing]) => {
    if (!open) {
      form.savedLogin = undefined
      form.password = ''
      form.keyContent = ''
      return
    }
    errorMsg.value = ''
    keySource.value = editing?.keyContent || editing?.savedLogin?.hasKey ? 'content' : 'file'
    Object.assign(form, {
      id: editing?.id ?? '',
      savedLogin: editing?.savedLogin,
      name: editing?.name ?? '',
      user: editing?.user ?? '',
      password: editing?.password ?? '',
      authType: editing?.authType ?? 'password',
      keyPath: editing?.keyPath ?? '',
      keyContent: editing?.keyContent ?? '',
    })
  },
  {immediate: true},
)

function editPassword() {
  if (form.savedLogin) form.savedLogin = form.savedLogin.hasKey ? {...form.savedLogin, hasPassword: false} : undefined
}

function changeKey() {
  form.savedLogin = undefined
  form.keyContent = ''
  form.keyPath = ''
  form.password = ''
}

function changeAuth(type: string) {
  if (form.authType === type) return
  changeKey()
  form.authType = type
}

function switchKeySource(source: 'file' | 'content') {
  if (source === keySource.value) return
  if (form.savedLogin) changeKey()
  keySource.value = source
}

async function pickKeyFile() {
  try {
    if (isWebMode()) {
      const [file] = await chooseBrowserFiles()
      if (file) {
        const key = await file.text()
        if (form.savedLogin) changeKey()
        form.keyContent = key
        form.keyPath = ''
        keySource.value = 'content'
      }
      return
    }
    const path = await sshService.selectKeyFile()
    if (path && path !== form.keyPath) {
      if (form.savedLogin) changeKey()
      form.keyPath = path
    }
  } catch (e) {
    errorMsg.value = errorText(e)
  }
}

const savingBlocked = computed(() => temporarySecretsOnly.value &&
  (form.authType === 'password' || keySource.value === 'content' || !!form.password))

async function save() {
  if (savingBlocked.value || saving.value) return
  if (!form.name.trim() || !form.user.trim()) {
    errorMsg.value = t("请填写凭证名称和用户名")
    return
  }
  if (form.authType === 'password' && !form.password && !form.savedLogin?.hasPassword) {
    errorMsg.value = t("请填写密码")
    return
  }
  if (form.authType === 'privateKey') {
    if (keySource.value === 'file') {
      if (!form.keyPath.trim()) {
        errorMsg.value = t("请选择私钥文件")
        return
      }
      form.keyContent = ''
    } else {
      if (!form.keyContent.trim() && !form.savedLogin?.hasKey) {
        errorMsg.value = t("请粘贴私钥内容")
        return
      }
      form.keyPath = ''
    }
  }
  saving.value = true
  errorMsg.value = ''
  try {
    await credentials.save({...form})
    show.value = false
  } catch (e) {
    errorMsg.value = errorText(e)
  } finally {
    saving.value = false
  }
}

function close() {
  if (!saving.value) show.value = false
}
</script>

<template>
  <Dialog v-model="show" :title="editing ? t('编辑凭证') : t('新建凭证')" :width="520" :close-disabled="saving">
    <div class="flex flex-col gap-4">
      <p class="text-[12px] text-mist">{{ $t('保存常用用户名、密码或私钥，新建 SSH 会话时可选用。') }}</p>

      <div class="grid grid-cols-2 gap-3">
        <Field :label="$t('名称 *')" html-for="credential-name">
          <Input id="credential-name" v-model="form.name" :placeholder="$t('例如：生产 root')" autocomplete="off" />
        </Field>
        <Field :label="$t('用户名 *')" html-for="credential-user">
          <Input id="credential-user" v-model="form.user" placeholder="root" autocomplete="off" />
        </Field>
      </div>

      <div>
        <span class="field-label">{{ $t('认证方式') }}</span>
        <div class="seg mt-1">
          <button type="button" :class="form.authType === 'password' ? 'active' : ''" :aria-pressed="form.authType === 'password'" @click="changeAuth('password')">{{ $t('密码') }}</button>
          <button type="button" :class="form.authType === 'privateKey' ? 'active' : ''" :aria-pressed="form.authType === 'privateKey'" @click="changeAuth('privateKey')">{{ $t('私钥') }}</button>
        </div>
      </div>

      <Field v-if="form.authType === 'password'" :label="$t('密码 *')" html-for="credential-password">
        <PasswordInput :key="form.id" id="credential-password" v-model="form.password" :saved-login="form.savedLogin" @update:model-value="editPassword" :placeholder="$t('登录密码')" />
      </Field>

      <template v-else>
        <div v-if="form.savedLogin?.hasKey" class="flex items-center gap-2 text-sm">
          <Icon name="lock" :size="14" />{{ t('已使用保存的私钥') }}
          <Button size="sm" variant="ghost" @click="changeKey">{{ t('更换私钥') }}</Button>
        </div>
        <template v-else>
        <div>
          <span class="field-label">{{ $t('私钥来源') }}</span>
          <div class="mt-1 flex gap-2">
            <Button class="flex-1" :variant="keySource === 'file' ? 'secondary' : 'ghost'" :aria-pressed="keySource === 'file'" @click="switchKeySource('file')">{{ $t('密钥文件') }}</Button>
            <Button class="flex-1" :variant="keySource === 'content' ? 'secondary' : 'ghost'" :aria-pressed="keySource === 'content'" @click="switchKeySource('content')">{{ $t('粘贴内容') }}</Button>
          </div>
        </div>

        <Field v-if="keySource === 'file'" :label="$t('私钥文件 *')" html-for="credential-key-path">
          <div class="flex gap-2">
            <Input id="credential-key-path" v-model="form.keyPath" readonly class="flex-1" placeholder="~/.ssh/id_rsa" />
            <Button variant="secondary" size="sm" @click="pickKeyFile">{{ $t('选择…') }}</Button>
          </div>
        </Field>

        <div v-else>
          <span class="field-label">{{ $t('私钥内容 *') }}</span>
          <Textarea
            v-model="form.keyContent" data-sensitive
            rows="7"
            spellcheck="false"
            class="mt-1 font-mono"
            :aria-label="$t('私钥内容')"
            placeholder="-----BEGIN OPENSSH PRIVATE KEY-----&#10;...&#10;-----END OPENSSH PRIVATE KEY-----"
          />
        </div>

        </template>
        <Field :label="$t('私钥口令（可选）')" html-for="credential-key-passphrase">
          <PasswordInput :key="form.id" id="credential-key-passphrase" v-model="form.password" :saved-login="form.savedLogin" @update:model-value="editPassword" passphrase :placeholder="$t('加密私钥的 passphrase')" />
        </Field>
      </template>

      <p v-if="savingBlocked" class="text-xs text-mist">{{ t('请先到「设置 → 安全」开启主密码，才能保存密码或私钥。') }}</p>
      <p v-if="errorMsg" class="text-xs text-rose-400 break-all" role="alert">{{ errorMsg }}</p>
    </div>

    <template #footer>
      <Button variant="ghost" :disabled="saving" @click="close">{{ $t('取消') }}</Button>
      <Button variant="primary" :loading="saving" :disabled="saving || savingBlocked" @click="save">
        {{ saving ? t('保存中…') : editing ? t('保存修改') : t('创建凭证') }}
      </Button>
    </template>
  </Dialog>
</template>
