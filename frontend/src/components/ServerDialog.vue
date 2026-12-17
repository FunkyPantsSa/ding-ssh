<script lang="ts" setup>
import {GetAgentIdentities} from '../services/backend'
import {isWebMode} from '../services/web-runtime'
import {chooseBrowserFiles} from '../services/browser-files'
import {errorText} from '../i18n'

import {t as $t} from '../i18n'

import {t} from '../i18n'

import {computed, onMounted, reactive, ref, watch} from 'vue'
import Icon from './Icon.vue'
import {KeyRound, Route, Server} from 'lucide-vue-next'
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
import {Button, Dialog, Field, Input, Switch, Textarea} from './ui'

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
const keySource = ref<'file' | 'content'>('file')
const selectedCred = ref('')
/** 当前选中的凭证 id：用于「私钥内容不展示、保存时按 id 取回」的间接引用。 */
const credentialsUsed = ref('')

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
      form.password = ''
      form.keyContent = ''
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
    keySource.value = editing?.keyContent ? 'content' : 'file'
    selectedCred.value = ''
    credentialsUsed.value = ''
    const preset = (props.defaultGroup ?? '').trim()
    const presetGroup = preset === 'all' ? '' : preset
    Object.assign(form, {
      id: editing?.id ?? '',
      name: item?.name ?? intent?.tab.serverName ?? '',
      group: item?.group ?? intent?.tab.group ?? presetGroup,
      host: editing?.host ?? '',
      port: editing?.port ?? 22,
      user: editing?.user ?? 'root',
      authType: editing?.authType ?? 'password',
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
      keyContent: editing?.keyContent ?? '',
      bgImage: editing?.bgImage ?? '',
      blurAmount: editing?.blurAmount ?? 12,
      envVars: {},
    })
    syncGroupFromForm(form.group)
    advancedOpen.value = configuredAdvanced.value
  },
)

async function pickKeyFile() {
  try {
    if (isWebMode()) {
      const [file] = await chooseBrowserFiles()
      if (file) { form.keyContent = await file.text(); form.keyPath = ''; keySource.value = 'content'; clearCredentialRef() }
      return
    }
    const path = await sshService.selectKeyFile()
    if (path) form.keyPath = path
  } catch (e) {
    errorMsg.value = errorText(e)
  }
}

/**
 * 解析私钥内容：优先用表单里用户自己粘贴的内容（编辑既有服务器时会回填），
 * 否则回退到「所选用保存凭证」里的私钥明文。
 *
 * 这样表单 / DOM 上永远不会出现凭证的私钥，而保存结果与直接粘贴凭证私钥完全一致。
 */
function resolveKeyContent(): string {
  const typed = (form.keyContent ?? '').trim()
  if (typed) return typed
  if (!credentialsUsed.value) return ''
  const c = credentials.list.find((x) => x.id === credentialsUsed.value)
  return (c?.keyContent ?? '').trim()
}

/**
 * 校验并构造待保存 / 待测试的服务器节点。
 *
 * - requireName：保存时需要名称，测试连接只关心登录凭据（主机 / 用户名 / 密码 / 私钥）。
 * - 私钥内容在此解析：既支持表单里粘贴的内容，也支持「所选凭证」里的私钥明文
 *   （resolveKeyContent 负责按 id 取回），同时不把明文写回 form，避免出现在 DOM 上。
 * - 校验失败时写入 errorMsg 并返回 null。
 */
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
  if (form.authType === 'password' && !form.password) {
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
      const content = resolveKeyContent()
      if (!content) {
        errorMsg.value = usingStoredKeyContent.value
          ? t("所选凭证的私钥内容为空，请重新选择或粘贴私钥")
          : t("请粘贴私钥内容")
        return null
      }
      node.keyContent = content
      node.keyPath = ''
    }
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

/**
 * 从已保存凭证填充表单。
 *
 * 关键约束（需求：选择凭证时不展示私钥）：凭证里可能保存着私钥内容，这里只复制
 * 「用户名 / 认证方式 / 私钥文件路径 / 口令」，**绝不把凭证的私钥明文写进 form.keyContent**，
 * 因此界面上不会出现任何私钥文本。
 *   - 凭证带私钥文件路径 → 表单沿用该路径（keyContent 保持为空）；
 *   - 凭证只有私钥内容 → 表单只看得到「已使用保存的私钥」提示，明文留在凭证明文库里，
 *     由 credentialsUsed 标记在保存时从所选凭证取回。
 */
function applyCredential(id: string) {
  const c = credentials.list.find((x) => x.id === id)
  if (!c) return
  credentialsUsed.value = id
  form.user = c.user
  form.keyPath = ''
  form.keyContent = '' // 私钥明文永不落到表单 / DOM 上
  if (c.authType === 'privateKey') {
    form.authType = 'privateKey'
    form.password = c.password || ''
    form.keyPath = c.keyPath || ''
    // 凭证只存了私钥内容（没有文件路径）时切到「粘贴内容」分支：
    // 界面显示的是「已使用保存的私钥」提示，明文不展示，保存时按凭证 id 取回。
    keySource.value = c.keyPath ? 'file' : 'content'
  } else {
    form.authType = 'password'
    form.password = c.password || ''
    keySource.value = 'file'
  }
}

/** 清除凭证引用（用户改用手填内容时调用）。 */
function clearCredentialRef() {
  credentialsUsed.value = ''
}

/** 凭证下拉里的说明文案：明确标注认证方式（私钥类凭证不会展示私钥内容）。 */
function credentialLabel(c: Credential): string {
  const kind = c.authType === 'privateKey' ? t("私钥") : t("密码")
  return `${c.name}（${c.user} · ${kind}）`
}

/** 当前是否正在使用「只有私钥内容」的保存凭证（此时表单不展示私钥明文）。 */
const usingStoredKeyContent = computed(() => {
  if (!credentialsUsed.value || form.authType !== 'privateKey') return false
  const c = credentials.list.find((x) => x.id === credentialsUsed.value)
  return !!c && !c.keyPath && !form.keyPath
})

/** 私钥来源切换：手动选择来源即视为脱离凭证（避免两个来源互相覆盖）。 */
function setKeySource(src: 'file' | 'content') {
  keySource.value = src
  if (src === 'content' && usingStoredKeyContent.value) {
    // 从「用保存的私钥」切到「手动粘贴」：清掉引用，要求用户填入内容
    credentialsUsed.value = ''
  }
}

function close() {
  if (!saving.value) show.value = false
}

onMounted(() => {
  if (!credentials.loaded) void credentials.load()
})
</script>

<template>
  <Dialog v-model="show" :title="serialIntent ? t(serialIntent.mode === 'modify' ? '修改参数' : '复制连接参数') : editing ? t('编辑连接') : t('新建会话')" :width="560" :close-disabled="saving || testing">
    <div class="flex flex-col gap-4">
      <fieldset v-if="serial.enabled && !serialIntent">
        <legend class="field-label">{{ t('连接类型') }}</legend>
        <div class="flex flex-wrap gap-4 mt-1.5">
          <label class="inline-flex items-center gap-2 text-sm">
            <input name="connection-protocol" type="radio" value="ssh" :checked="protocol === 'ssh'" :disabled="!!editing || saving" @change="switchProtocol('ssh')" />
            SSH
          </label>
          <label class="inline-flex items-center gap-2 text-sm">
            <input name="connection-protocol" type="radio" value="serial" :checked="protocol === 'serial'" :disabled="!!editing || saving" @change="switchProtocol('serial')" />
            {{ t('串口') }}
          </label>
        </div>
      </fieldset>
      <section class="space-y-3" aria-labelledby="server-connection-title">
        <div class="flex items-baseline justify-between gap-2">
          <h3 id="server-connection-title" class="section-heading">{{ t('连接信息') }}</h3>
          <span class="text-xs text-mist">{{ t('带 * 的项目为保存时必填') }}</span>
        </div>
        <Field :label="t('名称')" html-for="server-name" required>
          <Input id="server-name" v-model="form.name" required :placeholder="t(protocol === 'serial' ? '例如：设备控制台' : '例如：生产服务器')" autocomplete="off" />
        </Field>
          <div>
            <div class="flex items-center justify-between gap-2">
              <span class="field-label">{{ $t('分组（可选）') }}</span>
              <div class="flex gap-1">
                <Button
                  type="button"
                  size="sm"
                  :variant="groupMode === 'select' ? 'secondary' : 'ghost'"
                  :aria-pressed="groupMode === 'select'"
                  @click="groupMode = 'select'"
                >{{ $t('选择已有') }}</Button>
                <Button
                  type="button"
                  size="sm"
                  :variant="groupMode === 'create' ? 'secondary' : 'ghost'"
                  :aria-pressed="groupMode === 'create'"
                  @click="groupMode = 'create'"
                >{{ $t('新建分组') }}</Button>
              </div>
            </div>
            <SearchSelect
              v-if="groupMode === 'select'"
              v-model="selectedGroup"
              class="mt-1"
              :aria-label="$t('连接分组')"
              :options="[{value: '', label: t('未分组')}, ...groupOptions.map(g => ({value: g, label: g}))]"
            />
            <Input
              v-else
              v-model="newGroupName"
              type="text"
              autocomplete="off"
              autocorrect="off"
              autocapitalize="off"
              spellcheck="false"
              name="ding-ssh-new-group"
              class="mt-1"
              :aria-label="$t('新分组名称')"
              :placeholder="$t('输入新分组名称')"
            />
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
      <section class="space-y-3 border-t border-[var(--line)] pt-3" aria-labelledby="server-login-title">
        <h3 id="server-login-title" class="section-heading">{{ t('登录认证') }}</h3>
        <div class="login-fields grid gap-3">
          <Field :label="t('用户名')" html-for="server-user" required>
            <Input id="server-user" v-model="form.user" required placeholder="root" autocomplete="off" />
          </Field>
          <Field v-if="credentials.list.length" :label="$t('使用已保存凭证（可选）')" html-for="server-credential">
            <SearchSelect
              id="server-credential"
              v-model="selectedCred"
              :options="[{value: '', label: t('— 不使用 —')}, ...credentials.list.map(c => ({value: c.id, label: credentialLabel(c)}))]"
              @update:model-value="applyCredential"
            />
          </Field>
        </div>

        <div>
          <span class="field-label">{{ $t('认证方式') }}</span>
          <div class="seg mt-1">
            <button type="button" :class="form.authType === 'password' ? 'active' : ''" :aria-pressed="form.authType === 'password'" @click="form.authType = 'password'">{{ $t('密码') }}</button>
            <button type="button" :class="form.authType === 'privateKey' ? 'active' : ''" :aria-pressed="form.authType === 'privateKey'" @click="form.authType = 'privateKey'">{{ $t('私钥') }}</button>
            <button v-if="!isWebMode()" type="button" :class="form.authType === 'agent' ? 'active' : ''" @click="form.authType = 'agent'">SSH Agent</button>
            <button v-if="!isWebMode()" type="button" :class="form.authType === 'auto' ? 'active' : ''" @click="form.authType = 'auto'">{{ $t('自动选择') }}</button>
          </div>
        </div>

        <div v-if="!isWebMode() && (form.authType === 'agent' || form.authType === 'auto')" class="space-y-3">
          <Field :label="$t('Agent 地址（留空使用系统默认）')"><Input v-model="form.identityAgent" placeholder="SSH_AUTH_SOCK / Windows OpenSSH Agent" /></Field>
          <Field :label="$t('身份文件（每行一个路径）')"><Textarea :model-value="(form.identityFiles ?? []).join('\n')" @update:model-value="value => form.identityFiles = String(value).split('\n').filter(Boolean)" /></Field>
          <Button size="sm" @click="inspectAgent">{{ $t('查看 Agent 公钥') }}</Button>
          <p v-for="identity in agentIdentities" :key="identity.fingerprint" class="text-xs break-all select-text">{{ identity.keyType }} · {{ identity.fingerprint }}</p>
          <label class="flex items-center gap-2 text-sm"><input v-model="form.identitiesOnly" type="checkbox" />{{ $t('仅使用指定身份（IdentitiesOnly）') }}</label>
        </div>

        <Field v-if="form.authType === 'password'" :label="$t('密码')" html-for="server-password" required>
          <Input id="server-password" required v-model="form.password" type="password" :placeholder="$t('登录密码')" autocomplete="current-password" />
        </Field>

        <div v-else-if="form.authType === 'privateKey'" class="space-y-3">
          <div>
            <span class="field-label">{{ $t('私钥来源') }}</span>
            <div class="mt-1 flex gap-2">
              <Button
                class="flex-1"
                :variant="keySource === 'file' ? 'secondary' : 'ghost'"
                :aria-pressed="keySource === 'file'"
                @click="setKeySource('file')"
              >{{ $t('密钥文件') }}</Button>
              <Button
                class="flex-1"
                :variant="keySource === 'content' ? 'secondary' : 'ghost'"
                :aria-pressed="keySource === 'content'"
                @click="setKeySource('content')"
              >{{ $t('粘贴内容') }}</Button>
            </div>
          </div>

          <Field v-if="keySource === 'file'" :label="$t('私钥文件')" html-for="server-key-path" required>
            <div class="flex gap-2">
              <Input id="server-key-path" aria-required="true" v-model="form.keyPath" readonly class="flex-1" placeholder="~/.ssh/id_rsa" />
              <Button variant="secondary" size="sm" @click="pickKeyFile">{{ $t('选择…') }}</Button>
            </div>
          </Field>

          <Field v-else :label="t('私钥内容')" :html-for="usingStoredKeyContent ? undefined : 'server-key-content'" required>
            <div
              v-if="usingStoredKeyContent"
              class="mt-1 rounded-md border border-[var(--field-border)] bg-[var(--hover)] px-3 py-3 text-[12px] leading-relaxed text-slate-400"
            >
              <div class="flex items-center gap-2 text-[var(--foreground)]">
                <Icon name="lock" :size="13" />{{ $t('已使用保存的私钥') }}</div>
              <p class="mt-1">{{ $t('私钥内容保存在凭据库中，出于安全考虑不在界面上回显；保存后会自动写入该服务器。\n              需要换成别的私钥时，切换上方「密钥文件」，或重新选择 / 粘贴内容。') }}</p>
            </div>
            <Textarea
              v-else
              id="server-key-content"
              required
              v-model="form.keyContent"
              rows="7"
              spellcheck="false"
              autocomplete="off"
              class="mt-1 font-mono"
              :aria-label="$t('私钥内容')"
              placeholder="-----BEGIN OPENSSH PRIVATE KEY-----&#10;...&#10;-----END OPENSSH PRIVATE KEY-----"
              @input="clearCredentialRef"
            />
          </Field>

          <Field :label="$t('私钥口令（可选）')" html-for="server-key-passphrase">
            <Input id="server-key-passphrase" v-model="form.password" type="password" :placeholder="$t('加密私钥的 passphrase')" autocomplete="current-password" />
          </Field>
        </div>
      </section>

      <div class="sudo-setting space-y-2" :class="{'sudo-suggestion': suggestSudo}">
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <label for="server-sudo-autofill" class="section-heading">{{ t('sudo 自动填写密码') }}</label>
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
      </div>

      <div class="server-advanced">
        <button type="button" class="server-advanced-toggle" aria-controls="ssh-advanced" :aria-expanded="advancedOpen" @click="advancedOpen = !advancedOpen">
          <Icon name="chevron-down" :size="14" extra-class="advanced-chevron" />
          <span>{{ $t('高级设置') }}</span>
          <span v-if="!advancedOpen" class="server-advanced-hint">{{ $t('跳板机 · 主机密钥') }}</span>
          <span v-if="!advancedOpen && configuredAdvanced" class="server-advanced-badge">{{ $t('已配置') }}</span>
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

      <p v-if="errorMsg" class="text-xs text-rose-400 break-all" role="alert">{{ errorMsg }}</p>
      <p v-else-if="testMsg" class="text-xs break-all" :class="testOk ? 'text-[var(--success)]' : 'text-rose-400'" role="status">
        <Icon :name="testOk ? 'check' : 'alert'" :size="13" />
        {{ testMsg }}
      </p>
    </div>

    <template #footer>
      <Button variant="ghost" :disabled="saving || testing" @click="close">{{ $t('取消') }}</Button>
      <Button variant="ghost" :loading="testing" :disabled="testing || saving" @click="testConnection">
        <Icon v-if="!testing && protocol === 'ssh'" name="activity" :size="14" />
        {{ protocol === 'serial' ? t(serialIntent?.mode === 'modify' ? '应用并重新打开' : '仅连接') : testing ? t('测试中…') : t('测试连接') }}
      </Button>
      <Button v-if="!serialIntent" variant="ghost" :loading="saving" :disabled="saving || testing || protocol === 'serial' && !serial.available" @click="submit(false)">
        {{ saving ? t('保存中…') : t('保存') }}
      </Button>
      <Button v-if="!serialIntent" variant="primary" :loading="saving" :disabled="saving || testing || protocol === 'serial' && !serial.available" @click="submit(true)">
        <Icon v-if="!saving" name="check" :size="14" />{{ $t('保存并连接') }}</Button>
    </template>
  </Dialog>
</template>

<style scoped>
.section-heading { font-size: var(--text-sm); font-weight: 600; color: var(--foreground); }
.login-fields { grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); }
.sudo-setting { padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--radius-control); }
.sudo-suggestion { border-color: var(--accent-border); background: var(--primary-weak); }
.sudo-suggestion p { margin-top: 3px; color: var(--foreground-secondary); }
.server-advanced { border-top: 1px solid var(--line); }
.server-advanced-toggle {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 9px 2px;
  font-size: 12.5px;
  color: var(--foreground-secondary);
  text-align: left;
}
.server-advanced-toggle:hover { color: var(--foreground); }
.advanced-chevron { color: var(--muted-foreground); transform: rotate(-90deg); transition: transform 160ms ease; }
.server-advanced-toggle[aria-expanded='true'] .advanced-chevron { transform: rotate(0deg); }
.server-advanced-hint { margin-left: auto; font-size: 11.5px; color: var(--muted-foreground); }
.server-advanced-badge {
  flex-shrink: 0;
  padding: 1px 7px;
  border-radius: var(--radius-pill);
  font-size: 10.5px;
  color: var(--accent-bg);
  background: var(--primary-weak);
}
.server-advanced-body { display: grid; gap: 12px; padding: 2px 0 4px; }
.advanced-group {
  display: grid;
  min-width: 0;
  gap: 9px;
  padding: 14px 16px;
  border-radius: var(--radius-window);
  border: 1px solid color-mix(in srgb, var(--foreground) 17%, transparent);
  background: color-mix(in srgb, var(--surface-raised-bg) 60%, transparent);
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
