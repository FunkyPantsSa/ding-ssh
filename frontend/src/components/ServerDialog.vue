<script lang="ts" setup>
import {temporarySecretsOnly} from '../composables/securityState'
import {GetAgentIdentities} from '../services/backend'
import {isWebMode} from '../services/web-runtime'
import {chooseBrowserFiles} from '../services/browser-files'
import {errorText, t} from '../i18n'

import {computed, onMounted, reactive, ref, watch} from 'vue'
import Icon from './Icon.vue'
import {KeyRound, Route, Server, ShieldCheck, SlidersHorizontal} from 'lucide-vue-next'
import {sshService} from '../services/ssh'
import {useCredentialsStore} from '../stores/credentials'
import {useServersStore} from '../stores/servers'
import SerialFields from './servers/SerialFields.vue'
import {useSerialProfilesStore} from '../stores/serialProfiles'
import {useConnectionCatalog, type ConnectionItem} from '../composables/useConnectionCatalog'
import {serialErrorText, type SerialProfile} from '../services/serial'
import {defaultSerialOptions} from '../utils/serial'
import {useGroupsStore} from '../stores/groups'
import {normalizeGroupPath, validateGroupNameInput} from '../utils/groupTree'
import {MIN_SUDO_AUTO_SUBMIT_DELAY_SECONDS, MAX_SUDO_AUTO_SUBMIT_DELAY_SECONDS, normalizeSudoAutoSubmitDelaySeconds} from '../utils/sudo'
import {useSessionsStore} from '../stores/sessions'
import {useUIStore} from '../stores/ui'
import type {Credential, ServerNode} from '../types'
import SearchSelect from './ui/select/SearchSelect.vue'
import {Button, Dialog, Field, Input, PasswordInput, Switch, Textarea} from './ui'

/**
 * editing：编辑对象（null = 新建）。
 * defaultGroup：新建时的默认分组（来自会话管理左栏当前选中的分组）。
 */
const props = defineProps<{editing: ConnectionItem | null; defaultGroup?: string}>()
const show = defineModel<boolean>({required: true})

const servers = useServersStore()
const groupStore = useGroupsStore()
const credentials = useCredentialsStore()
const sessions = useSessionsStore()
const ui = useUIStore()
const serial = useSerialProfilesStore()
const {items} = useConnectionCatalog()
const protocol = ref<'ssh' | 'serial'>('ssh')
const serialOptions = ref(defaultSerialOptions())
const serialIntent = computed(() => ui.serialDialog)
let testRevision = 0
const saving = ref(false)
const testing = ref(false)
const errorMsg = ref('')
const testMsg = ref('')
const testOk = ref(false)
const agentIdentities = ref<Array<{keyType: string; fingerprint: string}>>([])
async function inspectAgent() {
 try { agentIdentities.value = await GetAgentIdentities({...form}); errorMsg.value = '' }
 catch (e) { errorMsg.value = errorText(e) }
}
const keySource = ref<'file' | 'content' | 'stored'>('file')
// 已保存的私钥只用于构造连接参数，不绑定到文本框。
const storedKeyContent = ref('')
const loginEdited = ref(false)
// 切换连接或主动选择凭证时重建密码框，避免沿用上一次的明文显示状态。
const passwordFieldKey = ref(0)

const groupOptions = computed(() => {
  const set = new Set<string>()
  for (const group of groupStore.list) {
    const path = normalizeGroupPath(group)
    if (path) set.add(path)
  }
  for (const server of items.value) {
    const path = normalizeGroupPath(server.group)
    if (path) set.add(path)
  }
  // 左栏选中的分组可能还没有任何服务器（手动建的空分组/隐式父级），也要出现在可选项里。
  // 'all' 是旧版「全部连接」的哨兵值，不是真实分组，不能出现在下拉选项里。
  const current = normalizeGroupPath(props.defaultGroup ?? '')
  if (current && current !== 'all') set.add(current)
  return [...set].sort((a, b) => a.localeCompare(b, 'zh-Hans-CN', {numeric: true}))
})

/** select = 从已有分组选择；create = 手动输入新建分组名 */
const groupMode = ref<'select' | 'create'>('select')
const selectedGroup = ref('')
const newGroupName = ref('')

/** 高级连接配置（跳板机 / 主机密钥别名 / known_hosts）默认折叠，已有配置时自动展开。 */
const advancedOpen = ref(false)

const form = reactive<ServerNode>({
  id: '',
  name: '',
  group: '',
  host: '',
  port: 22,
  user: 'root',
  authType: 'password',
  password: '',
  keyPath: '',
  keyContent: '',
  bgImage: '',
  blurAmount: 12,
  envVars: {},
})

const jumpOptions = computed(() => [
  {value: '', label: t('请选择跳板机')},
  ...servers.servers.filter(s => s.id !== form.id).map(s => ({
    value: s.id, label: `${s.name} · ${s.host}`, keywords: `${s.user} ${s.group}`,
  })),
])

function moveHopUp(index: number) {
  const items = form.jumpServerIds
  if (!items || index < 1 || index >= items.length) return
  const previous = items[index - 1]!
  items[index - 1] = items[index]!
  items[index] = previous
}

const suggestSudo = computed(() => {
  const user = form.user.trim()
  return !!user && user !== 'root' && !form.sudoAutoFill && !form.jumpServerMode
})

const configuredAdvanced = computed(() => !!(
  form.jumpServerMode ||
  form.jumpServerIds?.length ||
  form.hostKeyAlias?.trim() ||
  form.knownHostsSources?.some(Boolean)
))

function syncGroupFromForm(group: string) {
  const g = (group || '').trim()
  if (!g) {
    groupMode.value = 'select'
    selectedGroup.value = ''
    newGroupName.value = ''
    return
  }
  if (groupOptions.value.includes(g)) {
    groupMode.value = 'select'
    selectedGroup.value = g
    newGroupName.value = ''
  } else {
    groupMode.value = 'create'
    selectedGroup.value = ''
    newGroupName.value = g
  }
}

function applyGroupToForm() {
  if (groupMode.value === 'create') {
    form.group = newGroupName.value.trim()
  } else {
    form.group = selectedGroup.value.trim()
  }
}

watch(groupMode, (mode) => {
  if (mode === 'select') {
    newGroupName.value = ''
    form.group = selectedGroup.value.trim()
  } else {
    form.group = newGroupName.value.trim()
  }
})

watch(selectedGroup, () => {
  if (groupMode.value === 'select') form.group = selectedGroup.value.trim()
})

watch(newGroupName, () => {
  if (groupMode.value === 'create') form.group = newGroupName.value.trim()
})

watch(
  () => [show.value, props.editing, serialIntent.value] as const,
  ([open, item, intent]) => {
    if (!open) {
      form.credentialId = undefined
      form.savedLogin = undefined
      form.password = ''
      form.keyContent = ''
      form.envVars = {}
      storedKeyContent.value = ''
      serialOptions.value = defaultSerialOptions()
      return
    }
    const editing = item?.kind === 'serial' ? null : item
    const serialItem = item?.kind === 'serial' ? item : undefined
    protocol.value = serialItem || intent ? 'serial' : 'ssh'
    const snapshot = serialItem?.options ?? intent?.tab.options
    serialOptions.value = snapshot
      ? {...snapshot, deviceHint: {...snapshot.deviceHint}}
      : defaultSerialOptions()
    if (intent?.mode === 'duplicate') {
      serialOptions.value.portName = ''
      serialOptions.value.deviceHint = {}
    }
    errorMsg.value = ''
    testMsg.value = ''
    testOk.value = false
    loginEdited.value = false
    passwordFieldKey.value++
    storedKeyContent.value = editing?.keyContent ?? ''
    keySource.value = storedKeyContent.value || editing?.savedLogin?.hasKey ? 'stored' : 'file'
    agentIdentities.value = []
    const preset = (props.defaultGroup ?? '').trim()
    const presetGroup = preset === 'all' ? '' : preset
    Object.assign(form, {
      id: editing?.id ?? '',
      name: item?.name ?? intent?.tab.serverName ?? '',
      group: item?.group ?? intent?.tab.group ?? presetGroup,
      host: editing?.host ?? '',
      port: editing?.port ?? 22,
      user: editing?.user ?? 'root',
      authType: editing?.authType || 'password',
      credentialId: editing?.credentialId,
      savedLogin: editing?.savedLogin,
      sudoAutoFill: editing?.sudoAutoFill ?? false,
      sudoAutoSubmitDelaySeconds: normalizeSudoAutoSubmitDelaySeconds(editing?.sudoAutoSubmitDelaySeconds),
      identityFiles: [...(editing?.identityFiles ?? [])],
      identityAgent: editing?.identityAgent ?? '',
      identitiesOnly: editing?.identitiesOnly ?? false,
      jumpServerMode: editing?.jumpServerMode ?? false,
      jumpServerIds: [...(editing?.jumpServerIds ?? [])],
      hostKeyAlias: editing?.hostKeyAlias ?? '',
      knownHostsSources: [...(editing?.knownHostsSources ?? [])],
      importAlias: editing?.importAlias,
      importSource: editing?.importSource,
      password: editing?.password ?? '',
      keyPath: editing?.keyPath ?? '',
      keyContent: '',
      bgImage: editing?.bgImage ?? '',
      blurAmount: editing?.blurAmount ?? 12,
      envVars: {...editing?.envVars},
    })
    syncGroupFromForm(form.group)
    advancedOpen.value = configuredAdvanced.value
  },
  {immediate: true},
)

async function pickKeyFile() {
  try {
    if (isWebMode()) {
      const [file] = await chooseBrowserFiles()
      if (file) {
        form.keyContent = await file.text()
        if (form.credentialId) form.password = ''
        form.savedLogin = undefined
        form.keyPath = ''
        keySource.value = 'content'
        clearCredentialRef()
      }
      return
    }
    const path = await sshService.selectKeyFile()
    if (path && path !== form.keyPath) {
      if (form.credentialId) form.password = ''
      form.savedLogin = undefined
      form.keyPath = path
      clearCredentialRef()
    }
  } catch (e) {
    errorMsg.value = errorText(e)
  }
}

// 保存和测试使用同一份登录信息，凭证库的修改不会自动覆盖连接。
function buildPayload(requireName: boolean): ServerNode | null {
  if (requireName && !form.name.trim()) {
    errorMsg.value = t("请填写名称")
    return null
  }
  if (!form.host.trim()) {
    errorMsg.value = t("请填写主机")
    return null
  }
  if (!form.user.trim()) {
    errorMsg.value = t("请填写用户名")
    return null
  }
  const sudoDelay = form.sudoAutoSubmitDelaySeconds
  if (form.sudoAutoFill && !form.jumpServerMode && (
    typeof sudoDelay !== 'number' || !Number.isInteger(sudoDelay) ||
    sudoDelay < MIN_SUDO_AUTO_SUBMIT_DELAY_SECONDS ||
    sudoDelay > MAX_SUDO_AUTO_SUBMIT_DELAY_SECONDS
  )) {
    errorMsg.value = t('自动提交等待时间须为 {0}–{1} 秒的整数', [MIN_SUDO_AUTO_SUBMIT_DELAY_SECONDS, MAX_SUDO_AUTO_SUBMIT_DELAY_SECONDS])
    return null
  }
  const groupPath = normalizeGroupPath(form.group)
  if (groupPath) {
    const groupError = validateGroupNameInput(groupPath, groupMode.value === 'create' ? 6 : 8)
    if (groupError) {
      errorMsg.value = groupError
      return null
    }
    form.group = groupPath
  }
  const node: ServerNode = {
    ...form,
    knownHostsSources: form.knownHostsSources?.filter(Boolean),
    sudoAutoSubmitDelaySeconds: normalizeSudoAutoSubmitDelaySeconds(form.sudoAutoSubmitDelaySeconds),
  }
  if (form.authType === 'password' && !form.password && !form.savedLogin?.hasPassword) {
    errorMsg.value = t("请填写密码")
    return null
  }
  if (form.authType === 'privateKey') {
    if (keySource.value === 'file') {
      if (!(form.keyPath ?? '').trim()) {
        errorMsg.value = t("请选择私钥文件")
        return null
      }
      // 文件来源：清掉可能残留的粘贴内容，优先用文件。
      node.keyContent = ''
    } else {
      const content = keySource.value === 'stored' ? storedKeyContent.value : form.keyContent?.trim()
      if (!content?.trim() && !(keySource.value === 'stored' && form.savedLogin?.hasKey)) {
        errorMsg.value = keySource.value === 'stored'
          ? t("所选凭证的私钥内容为空，请重新选择或粘贴私钥")
          : t("请粘贴私钥内容")
        return null
      }
      node.keyContent = content
      node.keyPath = ''
    }
  } else {
    node.keyPath = ''
    node.keyContent = ''
    if (form.authType !== 'password') node.password = ''
  }
  return node
}

function switchProtocol(kind: 'ssh' | 'serial') {
  if (protocol.value === kind) return
  protocol.value = kind
  testRevision++
  testing.value = false
  errorMsg.value = ''
  testMsg.value = ''
  testOk.value = false
}

async function submitSerial(mode: 'save' | 'connect' | 'both') {
  if (saving.value) return
  const name = form.name.trim()
  if ((mode !== 'connect' && !name) || [...name].length > 80 || /\p{Cc}/u.test(form.name)) {
    errorMsg.value = t('名称须为 1 到 80 个字符，且不能包含控制字符')
    return
  }
  const group = normalizeGroupPath(form.group)
  const groupError = group ? validateGroupNameInput(group, groupMode.value === 'create' ? 6 : 8) : ''
  if (groupError) {
    errorMsg.value = groupError
    return
  }
  const options = {...serialOptions.value, portName: serialOptions.value.portName.trim(), deviceHint: {...serialOptions.value.deviceHint}}
  if (!options.portName || !Number.isInteger(options.baudRate) || options.baudRate < 300 || options.baudRate > 4000000) {
    errorMsg.value = t('请选择端口，并填写 300 到 4,000,000 之间的整数波特率')
    return
  }
  const intent = serialIntent.value
  if (mode === 'connect') {
    if (intent?.mode === 'modify') {
      const tab = sessions.tabs.find(tab => tab.clientId === intent.tab.clientId)
      if (tab?.kind === 'serial') {
        tab.options = options
        sessions.activateTab(tab.clientId)
        window.dispatchEvent(new CustomEvent('terminal:reconnect-active', {detail: {clientId: tab.clientId, temporary: true}}))
      }
    } else sessions.openSerialTab(name, options, undefined, group)
    show.value = false
    ui.showWorkspace()
    return
  }
  const draft: SerialProfile = {
    id: props.editing?.kind === 'serial' ? props.editing.id : '',
    name, group, options, createdAt: 0, updatedAt: 0, lastOpenedAt: 0,
  }
  saving.value = true
  errorMsg.value = ''
  try {
    const saved = await serial.save(draft)
    show.value = false
    if (mode === 'both') {
      ui.showWorkspace()
      sessions.openSerialTab(saved.name, saved.options, saved.id, saved.group)
    }
  } catch (e) {
    errorMsg.value = serialErrorText(e)
  } finally {
    saving.value = false
  }
}

const temporaryOnly = computed(() => temporarySecretsOnly.value && protocol.value === 'ssh' &&
  (form.authType === 'password' || (form.authType === 'privateKey' && (keySource.value !== 'file' || !!form.password))))

function connectOnce() {
  if (saving.value || testing.value || !temporaryOnly.value) return
  const payload = buildPayload(false)
  if (!payload) return
  sessions.openTab({...payload, id: 'temp-' + Date.now()})
  show.value = false
  ui.showWorkspace()
}

async function submit(connect: boolean) {
  if (saving.value || testing.value) return
  applyGroupToForm()
  if (protocol.value === 'serial') return submitSerial(connect ? 'both' : 'save')
  const payload = buildPayload(true)
  if (!payload) return
  saving.value = true
  errorMsg.value = ''
  try {
    const saved = await servers.save({...payload, group: payload.group.trim()})
    sessions.syncServerNode(saved)
    show.value = false
    if (connect) {
      ui.showWorkspace()
      sessions.openTab(saved)
    }
  } catch (e) {
    errorMsg.value = errorText(e)
  } finally {
    saving.value = false
  }
}

/** 测试连接：用当前表单的凭据实际完成一次 SSH 登录，不写入服务器列表。 */
async function testConnection() {
  if (testing.value || saving.value) return
  applyGroupToForm()
  if (protocol.value === 'serial') return submitSerial('connect')
  const current = ++testRevision
  const payload = buildPayload(false)
  if (!payload) return
  testing.value = true
  errorMsg.value = ''
  testMsg.value = ''
  testOk.value = false
  try {
    const res = await sshService.testServerLogin(payload)
    if (current !== testRevision) return
    if (res.reachable) {
      testOk.value = true
      testMsg.value = t("登录成功，耗时 {0}ms", [res.latencyMs])
    } else {
      testOk.value = false
      testMsg.value = t("登录失败：{0}", [res.error || t('未知错误')])
    }
  } catch (e) {
    if (current !== testRevision) return
    testOk.value = false
    testMsg.value = t("登录失败：{0}", [errorText(e)])
  } finally {
    if (current === testRevision) testing.value = false
  }
}

const selectedCredential = computed(() => credentials.list.find(c => c.id === form.credentialId))
const credentialOptions = computed(() => [
  {value: '', label: t('手动输入')},
  ...(form.credentialId && !selectedCredential.value ? [{
    value: form.credentialId, label: credentials.loaded ? t('原凭证不可用') : t('加载中…'), disabled: true,
  }] : []),
  ...credentials.list.map(c => ({
    value: c.id, label: `${c.name}（${c.user} · ${c.authType === 'privateKey' ? t('私钥') : t('密码')}）`,
  })),
])

function matchesLogin(c: Credential) {
  if (form.savedLogin || c.savedLogin) {
    return form.savedLogin?.source === 'credential' && form.savedLogin.id === c.id
  }
  if (form.user !== c.user || form.authType !== (c.authType || 'password') || (form.password ?? '') !== (c.password ?? '')) return false
  if (form.authType === 'password') return !!c.password
  if (c.keyPath) return keySource.value === 'file' && form.keyPath === c.keyPath
  return keySource.value === 'stored' && !!storedKeyContent.value && storedKeyContent.value.trim() === c.keyContent?.trim()
}

const credentialHint = computed(() => {
  if (!credentials.loaded) return ''
  if (form.credentialId) {
    if (!selectedCredential.value) return t('原凭证不可用，仍使用此连接保存的登录信息。')
    if (form.savedLogin?.source === 'server') return t('此连接使用保存时的登录信息。重新选择凭证可更新登录信息。')
    if (!matchesLogin(selectedCredential.value)) return t('凭证与此连接保存的登录信息不同。重新选择凭证可更新登录信息。')
  } else if (form.id && !loginEdited.value) {
    // 旧版只存了副本，值相同也不能证明用户选择过该凭证。
    const matches = credentials.list.filter(matchesLogin)
    if (matches.length === 1) return t('登录信息与「{0}」一致。选择该凭证可记录来源。', [matches[0]!.name])
  }
  return ''
})

function editPassword() {
  const login = form.savedLogin
  if (login) form.savedLogin = login.hasKey ? {...login, hasPassword: false} : undefined
  clearCredentialRef()
}

function clearCredentialRef() {
  form.credentialId = undefined
  loginEdited.value = true
}

function applyCredential(id: string) {
  if (!id && !form.credentialId) return
  const c = id ? credentials.list.find(item => item.id === id) : undefined
  if (id && !c) return
  passwordFieldKey.value++
  loginEdited.value = true
  form.savedLogin = c?.savedLogin
  form.credentialId = c?.id
  form.user = c?.user ?? form.user
  if (c) form.authType = c.authType || 'password'
  form.password = c?.password ?? ''
  form.keyPath = c?.authType === 'privateKey' ? c.keyPath ?? '' : ''
  form.keyContent = ''
  const inlineKey = c?.authType === 'privateKey' && !c.keyPath
  storedKeyContent.value = inlineKey ? c.keyContent?.trim() ?? '' : ''
  keySource.value = inlineKey ? 'stored' : 'file'
}

function setAuthType(type: string) {
  if (type === form.authType) return
  clearCredentialRef()
  form.savedLogin = undefined
  form.authType = type
  form.password = ''
  form.keyPath = ''
  form.keyContent = ''
  storedKeyContent.value = ''
  keySource.value = 'file'
}

function setKeySource(source: 'file' | 'content') {
  if (source === keySource.value) return
  form.savedLogin = undefined
  if (form.credentialId) form.password = ''
  clearCredentialRef()
  storedKeyContent.value = ''
  keySource.value = source
}

function close() {
  if (!saving.value) show.value = false
}

onMounted(() => {
  if (!credentials.loaded) void credentials.load()
})
</script>

<template>
  <Dialog v-model="show" initial-focus="#server-name" :title="serialIntent ? t(serialIntent.mode === 'modify' ? '修改参数' : '复制连接参数') : editing ? t('编辑连接') : t('新建会话')" :width="608" scroll-body :close-disabled="saving || testing">
    <div class="server-editor">
      <section class="editor-section" aria-labelledby="server-connection-title">
        <div class="section-header">
          <h3 id="server-connection-title" class="section-heading">
            <Server :size="16" aria-hidden="true" />{{ t('连接信息') }}
          </h3>
          <fieldset v-if="serial.enabled && !serialIntent && !editing" class="protocol-picker">
            <legend class="sr-only">{{ t('连接类型') }}</legend>
            <label>
              <input name="connection-protocol" type="radio" value="ssh" :checked="protocol === 'ssh'" :disabled="saving" @change="switchProtocol('ssh')" />
              SSH
            </label>
            <label>
              <input name="connection-protocol" type="radio" value="serial" :checked="protocol === 'serial'" :disabled="saving" @change="switchProtocol('serial')" />
              {{ t('串口') }}
            </label>
          </fieldset>
          <span v-else class="section-note">{{ protocol === 'ssh' ? 'SSH' : t('串口') }}</span>
          <span class="section-hint">{{ t('带 * 的项目为保存时必填') }}</span>
        </div>

        <div class="paired-fields">
          <Field :label="t('名称')" html-for="server-name" required>
            <Input id="server-name" v-model="form.name" required :placeholder="t(protocol === 'serial' ? '例如：设备控制台' : '例如：生产服务器')" autocomplete="off" />
          </Field>
          <div class="grid min-w-0 gap-2">
            <div class="flex items-center justify-between gap-2">
              <label class="field-caption" for="server-group">{{ t('分组（可选）') }}</label>
              <button type="button" class="text-action" @click="groupMode = groupMode === 'select' ? 'create' : 'select'">
                {{ groupMode === 'select' ? t('新建分组') : t('选择已有') }}
              </button>
            </div>
            <SearchSelect
              v-if="groupMode === 'select'"
              id="server-group"
              v-model="selectedGroup"
              :aria-label="t('连接分组')"
              :options="[{value: '', label: t('未分组')}, ...groupOptions.map(g => ({value: g, label: g}))]"
            />
            <Input
              v-else
              id="server-group"
              v-model="newGroupName"
              autocomplete="off"
              autocorrect="off"
              autocapitalize="off"
              spellcheck="false"
              name="ding-ssh-new-group"
              :aria-label="t('新分组名称')"
              :placeholder="t('输入新分组名称')"
            />
          </div>
        </div>
        <SerialFields v-if="protocol === 'serial'" v-model="serialOptions" />
        <div v-else class="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
          <Field :label="t('主机 / IP')" html-for="server-host" required>
            <Input id="server-host" v-model="form.host" required placeholder="example.com" autocomplete="off" />
          </Field>
          <Field :label="t('端口')" html-for="server-port">
            <Input id="server-port" :model-value="form.port" type="number" min="1" max="65535" @update:model-value="form.port = Number($event)" />
          </Field>
        </div>
      </section>

      <template v-if="protocol === 'ssh'">
      <section class="editor-section" aria-labelledby="server-login-title">
        <div class="section-header">
          <h3 id="server-login-title" class="section-heading">
            <KeyRound :size="16" aria-hidden="true" />{{ t('登录认证') }}
          </h3>
          <span v-if="selectedCredential" class="section-note">{{ t('已保存凭证') }}</span>
          <span v-else-if="!form.credentialId && !credentials.list.length && (form.authType === 'password' || form.authType === 'privateKey')" class="section-note">{{ t('手动输入') }}</span>
        </div>
        <div class="paired-fields">
          <Field v-if="credentials.list.length || form.credentialId" :label="t('凭证来源')" html-for="server-credential">
            <SearchSelect id="server-credential" :model-value="form.credentialId ?? ''" :options="credentialOptions"
              :aria-describedby="credentialHint ? 'credential-hint' : undefined" @update:model-value="applyCredential" />
          </Field>
          <Field :label="t('用户名')" html-for="server-user" required>
            <Input id="server-user" v-model="form.user" required placeholder="root" autocomplete="off" @update:model-value="clearCredentialRef" />
          </Field>
        </div>
        <p v-if="credentialHint" id="credential-hint" class="text-xs text-mist break-words" role="status">{{ credentialHint }}</p>

        <div class="method-row">
          <span class="field-caption">{{ t('认证方式') }}</span>
          <div class="seg" role="group" :aria-label="t('认证方式')">
            <button type="button" :class="{active: form.authType === 'password'}" :aria-pressed="form.authType === 'password'" @click="setAuthType('password')">{{ t('密码') }}</button>
            <button type="button" :class="{active: form.authType === 'privateKey'}" :aria-pressed="form.authType === 'privateKey'" @click="setAuthType('privateKey')">{{ t('私钥') }}</button>
            <button v-if="!isWebMode()" type="button" :class="{active: form.authType === 'agent'}" :aria-pressed="form.authType === 'agent'" @click="setAuthType('agent')">SSH Agent</button>
            <button v-if="!isWebMode()" type="button" :class="{active: form.authType === 'auto'}" :aria-pressed="form.authType === 'auto'" @click="setAuthType('auto')">{{ t('自动选择') }}</button>
          </div>
        </div>

        <div v-if="!isWebMode() && (form.authType === 'agent' || form.authType === 'auto')" class="space-y-3">
          <Field :label="t('Agent 地址（留空使用系统默认）')"><Input v-model="form.identityAgent" placeholder="SSH_AUTH_SOCK / Windows OpenSSH Agent" /></Field>
          <Field :label="t('身份文件（每行一个路径）')"><Textarea :model-value="(form.identityFiles ?? []).join('\n')" @update:model-value="value => form.identityFiles = String(value).split('\n').filter(Boolean)" /></Field>
          <Button size="sm" @click="inspectAgent">{{ t('查看 Agent 公钥') }}</Button>
          <p v-for="identity in agentIdentities" :key="identity.fingerprint" class="text-xs break-all select-text">{{ identity.keyType }} · {{ identity.fingerprint }}</p>
          <label class="flex items-center gap-2 text-sm"><input v-model="form.identitiesOnly" type="checkbox" />{{ t('仅使用指定身份（IdentitiesOnly）') }}</label>
        </div>

        <template v-if="form.authType === 'privateKey'">
          <div v-if="keySource === 'stored'" class="stored-key">
            <Icon name="lock" :size="14" />{{ t('已使用保存的私钥') }}
            <button class="text-action ml-auto" type="button" @click="setKeySource('content')">{{ t('更换私钥') }}</button>
          </div>
          <template v-else>
            <div class="method-row">
              <span class="field-caption">{{ t('私钥来源') }}</span>
              <div class="seg" role="group" :aria-label="t('私钥来源')">
                <button type="button" :class="{active: keySource === 'file'}" :aria-pressed="keySource === 'file'" @click="setKeySource('file')">{{ t('密钥文件') }}</button>
                <button type="button" :class="{active: keySource === 'content'}" :aria-pressed="keySource === 'content'" @click="setKeySource('content')">{{ t('粘贴内容') }}</button>
              </div>
            </div>
            <Field v-if="keySource === 'file'" :label="t('私钥文件')" html-for="server-key-path" required>
              <div class="flex gap-2">
                <Input id="server-key-path" aria-required="true" v-model="form.keyPath" readonly class="flex-1" placeholder="~/.ssh/id_rsa" />
                <Button variant="secondary" size="sm" @click="pickKeyFile">{{ t('选择…') }}</Button>
              </div>
            </Field>
            <Field v-else :label="t('私钥内容')" html-for="server-key-content" required>
              <Textarea
                id="server-key-content" data-sensitive
                required
                v-model="form.keyContent"
                rows="5"
                spellcheck="false"
                autocomplete="off"
                class="font-mono"
                :aria-label="t('私钥内容')"
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----&#10;...&#10;-----END OPENSSH PRIVATE KEY-----"
                @update:model-value="clearCredentialRef"
              />
            </Field>
          </template>
          <Field :label="t('私钥口令（可选）')" html-for="server-key-passphrase">
            <PasswordInput :key="passwordFieldKey" id="server-key-passphrase" v-model="form.password" :saved-login="form.savedLogin" passphrase
              :placeholder="t('加密私钥的 passphrase')" @update:model-value="editPassword" />
          </Field>
        </template>
        <Field v-else-if="form.authType === 'password'" :label="t('密码')" html-for="server-password" required>
          <PasswordInput :key="passwordFieldKey" id="server-password" v-model="form.password" :saved-login="form.savedLogin" :required="!form.savedLogin?.hasPassword"
            :placeholder="t('登录密码')" @update:model-value="editPassword" />
        </Field>
      </section>

      <section class="editor-section sudo-setting" aria-labelledby="sudo-title">
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <label id="sudo-title" for="server-sudo-autofill" class="section-heading"><ShieldCheck :size="16" aria-hidden="true" />{{ t('sudo 自动填写密码') }}</label>
            <p v-if="suggestSudo" id="server-sudo-suggestion" class="text-xs">
              {{ t('使用 {0} 登录。要为 sudo -i 开启密码助手吗？', [form.user.trim()]) }}
            </p>
            <p v-else-if="form.sudoAutoFill && !form.jumpServerMode" class="text-xs text-mist">
              {{ form.authType === 'password' ? t('下次连接后，sudo 向当前用户询问密码时可自动填入登录密码。') : t('下次连接后，可在 sudo 提示框中手动输入密码。') }}
            </p>
          </div>
          <Switch id="server-sudo-autofill" v-model="form.sudoAutoFill" :label="t('sudo 自动填写密码')" :aria-describedby="suggestSudo ? 'server-sudo-suggestion' : undefined" :disabled="form.jumpServerMode" />
        </div>
        <div v-if="form.sudoAutoFill" class="flex flex-wrap items-center gap-2">
          <label class="text-xs text-mist" for="server-sudo-delay">{{ t('自动提交等待时间（秒）') }}</label>
          <Input id="server-sudo-delay" v-model.number="form.sudoAutoSubmitDelaySeconds" type="number" :min="MIN_SUDO_AUTO_SUBMIT_DELAY_SECONDS" :max="MAX_SUDO_AUTO_SUBMIT_DELAY_SECONDS" :step="1" :disabled="form.jumpServerMode" aria-describedby="server-sudo-delay-hint" class="max-w-16" />
          <span id="server-sudo-delay-hint" class="text-xs text-mist">{{ t('{0}–{1} 秒', [MIN_SUDO_AUTO_SUBMIT_DELAY_SECONDS, MAX_SUDO_AUTO_SUBMIT_DELAY_SECONDS]) }}</span>
        </div>
      </section>

      <div class="editor-section server-advanced">
        <button type="button" class="server-advanced-toggle" aria-controls="ssh-advanced" :aria-expanded="advancedOpen" @click="advancedOpen = !advancedOpen">
          <span class="section-heading"><SlidersHorizontal :size="16" aria-hidden="true" />{{ t('高级设置') }}</span>
          <span v-if="!advancedOpen" class="server-advanced-hint">{{ t('跳板机 · 主机密钥') }}</span>
          <span v-if="!advancedOpen && configuredAdvanced" class="section-note">{{ t('已配置') }}</span>
          <Icon name="chevron-down" :size="14" extra-class="advanced-chevron" />
        </button>
        <div id="ssh-advanced" v-show="advancedOpen" class="server-advanced-body">
          <section class="advanced-group" aria-labelledby="jumpserver-title">
            <div class="advanced-header">
              <label id="jumpserver-title" for="server-jumpserver" class="advanced-title cursor-pointer">
                <Server :size="16" aria-hidden="true" />{{ t('JumpServer 模式') }}
              </label>
              <Switch id="server-jumpserver" v-model="form.jumpServerMode" data-testid="jumpserver-mode"
                :label="t('JumpServer 模式')" aria-describedby="jumpserver-help" />
            </div>
            <p id="jumpserver-help" class="advanced-note">
              {{ t('连接 JumpServer 堡垒机时开启。与 SSH 跳板机独立，保存并重连后生效。') }}
              <span v-if="form.jumpServerMode" class="block">{{ t('终端与 SFTP 目录独立。上传前，请在 SFTP 中选择资产和账号。') }}</span>
            </p>
          </section>

          <section class="advanced-group" aria-labelledby="jump-chain-title">
            <div class="advanced-header">
              <h3 id="jump-chain-title" class="advanced-title">
                <Route :size="16" aria-hidden="true" />{{ t('SSH 跳板机连接路径') }}
                <span class="advanced-limit">{{ t('最多 5 级') }}</span>
              </h3>
              <Button size="sm" class="add-hop" :disabled="(form.jumpServerIds?.length ?? 0) >= 5"
                @click="(form.jumpServerIds ??= []).push('')">
                <Icon name="plus" :size="13" />{{ t('添加下一跳') }}
              </Button>
            </div>
            <div v-for="(jump, index) in form.jumpServerIds" :key="index" class="hop-row">
              <span class="hop-index" aria-hidden="true">{{ index + 1 }}</span>
              <SearchSelect
                class="min-w-0 flex-1"
                :model-value="jump"
                :aria-label="t('第 {0} 级跳板机', [index + 1])"
                :options="jumpOptions"
                @update:model-value="value => { if (form.jumpServerIds) form.jumpServerIds[index] = value }"
              />
              <Button variant="ghost" size="sm" :disabled="index === 0" @click="moveHopUp(index)">{{ t('上移') }}</Button>
              <Button variant="ghost" size="sm" @click="form.jumpServerIds?.splice(index, 1)">{{ t('删除') }}</Button>
            </div>
            <p class="advanced-note hop-preview">{{ t('本机 →') }} {{ (form.jumpServerIds ?? []).map(id => servers.servers.find(s => s.id === id)?.name ?? t('请选择')).concat(form.name || t('目标服务器')).join(' → ') }}</p>
          </section>

          <section class="advanced-group host-keys" aria-labelledby="host-keys-title">
            <h3 id="host-keys-title" class="advanced-title">
              <KeyRound :size="16" aria-hidden="true" />{{ t('主机密钥验证') }}
            </h3>
            <Field :label="t('主机密钥别名（可选）')" html-for="server-key-alias">
              <Input id="server-key-alias" v-model="form.hostKeyAlias" />
            </Field>
            <Field v-if="!isWebMode()" :label="t('额外 known_hosts 文件（每行一个，只读）')" html-for="server-known-hosts">
              <Textarea id="server-known-hosts" :model-value="(form.knownHostsSources ?? []).join('\n')"
                @update:model-value="value => form.knownHostsSources = String(value).split('\n')" />
            </Field>
          </section>
        </div>
      </div>

      </template>
    </div>

    <template #footer>
      <p v-if="errorMsg" class="form-message text-[var(--destructive)]" role="alert">{{ errorMsg }}</p>
      <p v-else-if="testMsg" class="form-message" :class="testOk ? 'text-[var(--success)]' : 'text-[var(--destructive)]'" role="status">
        <Icon :name="testOk ? 'check' : 'alert'" :size="13" />
        {{ testMsg }}
      </p>
      <Button variant="ghost" :disabled="saving || testing" @click="close">{{ t('取消') }}</Button>
      <Button variant="ghost" :loading="testing" :disabled="testing || saving" @click="testConnection">
        <Icon v-if="!testing && protocol === 'ssh'" name="activity" :size="14" />
        {{ protocol === 'serial' ? t(serialIntent?.mode === 'modify' ? '应用并重新打开' : '仅连接') : testing ? t('测试中…') : t('测试连接') }}
      </Button>
      <p v-if="temporaryOnly" class="form-message text-mist">{{ t('当前只能临时连接。请先到「设置 → 安全」开启主密码，才能保存密码或私钥。') }}</p>
      <Button v-if="temporaryOnly" variant="primary" :disabled="saving || testing" @click="connectOnce">{{ t('仅连接') }}</Button>
      <Button v-if="!serialIntent && !temporaryOnly" variant="ghost" :loading="saving" :disabled="saving || testing || protocol === 'serial' && !serial.available" @click="submit(false)">
        {{ saving ? t('保存中…') : t('保存') }}
      </Button>
      <Button v-if="!serialIntent && !temporaryOnly" variant="primary" :loading="saving" :disabled="saving || testing || protocol === 'serial' && !serial.available" @click="submit(true)">
        <Icon v-if="!saving" name="check" :size="14" />{{ t('保存并连接') }}</Button>
    </template>
  </Dialog>
</template>

<style scoped>
.form-message { flex-basis: 100%; max-height: 15vh; overflow: auto; overflow-wrap: anywhere; font-size: var(--text-xs); }
.form-message :deep(svg) { display: inline; vertical-align: text-bottom; }
.server-editor { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; }
.editor-section {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 10px;
  padding: 12px 16px;
  border: 1px solid var(--line);
  border-radius: var(--radius-window);
  background: color-mix(in srgb, var(--surface-raised-bg) 50%, transparent);
}
.section-header, .section-heading, .method-row, .protocol-picker, .protocol-picker label, .stored-key {
  display: flex;
  align-items: center;
  gap: 8px;
}
.section-header, .method-row, .method-row .seg { flex-wrap: wrap; }
.section-heading { font-size: var(--text-md); font-weight: 600; color: var(--foreground); }
.section-heading svg, .text-action { color: var(--primary); }
.section-note {
  border-radius: var(--radius-sm);
  padding: 1px 6px;
  background: var(--primary-weak);
  color: var(--foreground);
  font-size: var(--text-2xs);
}
.section-hint { margin-left: auto; font-size: var(--text-xs); color: var(--muted-foreground); }
.protocol-picker { gap: 14px; margin-left: 8px; min-width: 0; }
.protocol-picker label { gap: 5px; cursor: pointer; }
.protocol-picker input { accent-color: var(--primary); }
.paired-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
  gap: 12px;
}
.editor-section :deep(.ui-field) { min-width: 0; grid-template-columns: minmax(0, 1fr); }
.editor-section :deep(.ui-input-wrap:not(:hover, :focus-within) .ui-input-clear) { opacity: 0; pointer-events: none; }
.field-caption, .text-action { font-size: var(--text-xs); font-weight: 500; }
.field-caption { color: var(--foreground-secondary); }
.text-action:hover { text-decoration: underline; }
.method-row { column-gap: 14px; }
.method-row .seg button.active { font-weight: 600; }
.stored-key { border-radius: var(--radius-control); background: var(--hover); padding: 8px 10px; font-size: var(--text-xs); }
.sudo-setting { gap: 8px; }
.sudo-setting label.section-heading { cursor: pointer; }
.sudo-setting p { margin: 3px 0 0 24px; color: var(--muted-foreground); }
.sudo-setting > div + div { padding-left: 24px; }
.server-advanced { padding-block: 0; gap: 0; }
.server-advanced-toggle {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding-block: 12px;
  text-align: left;
}
.server-advanced-toggle:hover .section-heading { color: var(--primary); }
.advanced-chevron { color: var(--muted-foreground); transform: rotate(-90deg); transition: transform 160ms ease; }
.server-advanced-toggle[aria-expanded='true'] .advanced-chevron { transform: rotate(0deg); margin-left: auto; }
.server-advanced-hint { margin-left: auto; font-size: var(--text-xs); color: var(--muted-foreground); }
.server-advanced-body { display: grid; gap: 14px; padding-bottom: 14px; }
.advanced-group {
  display: grid;
  min-width: 0;
  gap: 9px;
  padding-top: 12px;
  border-top: 1px solid var(--line);
}
.advanced-header, .advanced-title, .hop-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.advanced-header { justify-content: space-between; flex-wrap: wrap; }
.advanced-title { color: var(--foreground); font-size: 13px; font-weight: 600; flex-wrap: wrap; }
.advanced-title svg { color: var(--primary); flex: none; }
.advanced-note, .advanced-limit { color: var(--foreground-secondary); font-size: 12px; line-height: 1.6; }
.advanced-limit { font-size: 11px; font-weight: 400; }
.add-hop { border-color: var(--accent-border); background: var(--primary-weak); color: var(--foreground); }
.hop-index {
  display: grid; place-items: center; width: 20px; height: 20px; flex: none;
  background: var(--primary-weak); color: var(--foreground); border-radius: var(--radius-pill);
  font-size: 11px; font-variant-numeric: tabular-nums;
}
.hop-row button { padding-inline: 6px; }
.hop-preview { overflow-wrap: anywhere; }
.hop-row + .hop-preview { border-top: 1px solid var(--line); padding-top: 8px; }
.host-keys { gap: 12px; }
</style>
