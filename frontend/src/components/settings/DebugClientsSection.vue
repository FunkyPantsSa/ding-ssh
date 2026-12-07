<script setup lang="ts">
import {computed, onMounted, onUnmounted, ref} from 'vue'
import {
  CreateDebugClient, GetServers, ListDebugClients, ListDebugPermissionRequests, ListSessions,
  ResolveDebugPermissionRequest, RevokeDebugClient,
} from '../../services/backend'
import type {DebugPermissionDraft, DebugPermissionRequest} from '../../services/backend'
import type {CapabilitiesView} from '../../types'
import {EventsOn} from '../../services/desktop'
import {Button, Dialog, Input, Textarea} from '../ui'
import SearchSelect from '../ui/select/SearchSelect.vue'
import Icon from '../Icon.vue'
import {copyText} from '../../utils/clipboard'
import {normalizeRemotePath, parseRemotePathScopes} from '../../utils/sftp-path'
import {errorText, t} from '../../i18n'

const props = defineProps<{capabilities?: CapabilitiesView | null}>()
type Client = Awaited<ReturnType<typeof ListDebugClients>>[number] & {serverSessions?: boolean}
type TargetOption = {value: string; label: string; keywords?: string}
type TargetKind = 'server' | 'session'

const groups = [
  {label: '连接管理', icon: 'server', entries: [
    {id: 'read', label: '应用状态'},
    {id: 'session.connect', label: '建立连接'},
    {id: 'credentials.use', label: '使用已保存凭据'},
    {id: 'session.disconnect', label: '断开和重连'},
  ]},
  {label: '部署与排障', icon: 'activity', entries: [
    {id: 'host.diagnostics', label: '主机与服务诊断'},
    {id: 'exec.remote', label: '远端独立执行'},
    {id: 'service.restart', label: '服务重启'},
    {id: 'terminal.read', label: '读取终端'},
    {id: 'terminal.input', label: '向终端输入'},
  ]},
  {label: '文件与高级权限', icon: 'folder', entries: [
    {id: 'fs.remote.read', label: '浏览与下载远端文件'},
    {id: 'fs.remote.write', label: '上传与修改远端文件'},
    {id: 'transfer.cancel', label: '取消文件传输'},
    {id: 'config.write', label: '修改服务器配置'},
    {id: 'ui.write', label: '调整会话界面'},
    {id: 'sudo.credential', label: '使用 sudo 凭据'},
  ]},
]
const labels = Object.fromEntries(groups.flatMap(group => group.entries.map(item => [item.id, item.label])))
const presets = [
  {name: '发布部署', icon: 'package', caps: ['read', 'session.connect', 'credentials.use', 'fs.remote.read', 'fs.remote.write', 'transfer.cancel', 'exec.remote', 'service.restart', 'host.diagnostics']},
  {name: '故障排查', icon: 'activity', caps: ['read', 'session.connect', 'credentials.use', 'host.diagnostics', 'terminal.read', 'fs.remote.read']},
  {name: '仅应用状态', icon: 'info', caps: ['read']},
]
const defaults = ['read', 'terminal.read', 'fs.remote.read']
const confirmationCaps = new Set(['service.restart', 'fs.remote.write', 'config.write', 'sudo.credential'])
const sessionCaps = new Set(['session.disconnect', 'host.diagnostics', 'exec.remote', 'service.restart', 'terminal.read', 'terminal.input', 'fs.remote.read', 'fs.remote.write', 'transfer.cancel', 'ui.write', 'sudo.credential'])

const clients = ref<Client[]>([])
const requests = ref<DebugPermissionRequest[]>([])
const tab = ref<'requests' | 'active'>('requests')
const reviewing = ref<DebugPermissionRequest | null>(null)
const editor = ref(false)
const name = ref('')
const servers = ref('')
const targets = ref('')
const serverSessions = ref(false)
const readPaths = ref('')
const writePaths = ref('')
const selected = ref([...defaults])
const durationMinutes = ref<string | number>('60')
const serverOptions = ref<TargetOption[]>([])
const sessionOptions = ref<TargetOption[]>([])
const busy = ref(false)
const refreshing = ref(false)
const error = ref('')
const editorError = ref('')
const issuedToken = ref('')
const lines = (value: string) => [...new Set(value.split(/[\n,]/).map(part => part.trim()).filter(Boolean))]
const serverIds = computed(() => lines(servers.value))
const sessionIds = computed(() => lines(targets.value))
const extraCaps = computed(() => (reviewing.value?.draft.capabilities ?? []).filter(cap => !labels[cap]))
const readScope = computed(() => parseRemotePathScopes(readPaths.value))
const writeScope = computed(() => parseRemotePathScopes(writePaths.value))
const invalidPathMessage = (invalidLines: number[]) => t('第 {0} 行路径无效。请输入以 / 开头的文件或目录，不能使用 / 或 ..。', [invalidLines.join(', ')])
const warnings = computed(() => {
  const messages: string[] = []
  const caps = selected.value
  if (caps.some(cap => sessionCaps.has(cap)) && !sessionIds.value.length && !(serverSessions.value && serverIds.value.length)) {
    messages.push(t('会话类权限需要指定 SSH 会话，或允许所选服务器的 SSH 会话。'))
  }
  if (caps.includes('session.connect') && !serverIds.value.length) messages.push(t('建立连接需要选择已保存的服务器。'))
  if (caps.includes('config.write') && !serverIds.value.length) messages.push(t('修改服务器配置需要选择已保存的服务器。'))
  if (caps.includes('session.connect') && !caps.includes('credentials.use')) messages.push(t('使用已保存的服务器建立连接还需要凭据使用权限。'))
  if (caps.includes('fs.remote.read') && !readScope.value.paths.length && !readScope.value.invalidLines.length) {
    messages.push(t('文件读取需要至少一个有效的绝对路径，例如 /var/log。'))
  }
  if (caps.includes('fs.remote.write')) {
    const {paths, invalidLines} = writeScope.value
    if (!paths.length && !invalidLines.length) messages.push(t('文件写入需要至少一个有效的绝对路径。'))
    if (paths.length && props.capabilities) {
      const excluded = paths.filter(path => !props.capabilities?.sftpWriteAllowlist?.some(root => pathIntersects(path, root)))
      if (excluded.length === paths.length) messages.push(t('当前写入路径与全局 SFTP 写入白名单没有交集。'))
      else if (excluded.length) messages.push(t('以下写入路径不在全局 SFTP 写入白名单范围内：{0}', [excluded.join(' · ')]))
    }
  }
  return messages
})

function pathIntersects(path: string, root: string) {
  // Existing global entries are matched as stored after stripping trailing slashes.
  const prefix = root.trim().replace(/\/+$/, '')
  if (!prefix || normalizeRemotePath(prefix) !== prefix) return false
  return path === prefix || path.startsWith(prefix + '/') || prefix.startsWith(path + '/')
}

function labelFor(id: string) {
  return t(labels[id] || props.capabilities?.labels?.[id] || id)
}

function availableOptions(kind: TargetKind) {
  const ids = kind === 'server' ? serverIds.value : sessionIds.value
  const options = kind === 'server' ? serverOptions.value : sessionOptions.value
  return options.filter(option => !ids.includes(option.value))
}

function targetLabel(kind: TargetKind, id: string) {
  const options = kind === 'server' ? serverOptions.value : sessionOptions.value
  return options.find(option => option.value === id)?.label || id
}

function updateTarget(kind: TargetKind, id: string, remove = false) {
  const input = kind === 'server' ? servers : targets
  const ids = lines(input.value)
  input.value = (remove ? ids.filter(value => value !== id) : [...new Set([...ids, id])]).join(', ')
}

async function loadTargets() {
  const [saved, active] = await Promise.allSettled([GetServers(), ListSessions()])
  if (saved.status === 'fulfilled') serverOptions.value = (saved.value ?? []).map(node => ({
    value: node.id, label: node.name && node.name !== node.host ? `${node.name} · ${node.host}` : node.host,
    keywords: `${node.user} ${node.id} ${node.group}`,
  }))
  if (active.status === 'fulfilled') sessionOptions.value = (active.value ?? []).map(session => ({
    value: session.sessionId, label: `${session.serverName || session.host} · ${session.user}@${session.host}`,
    keywords: session.sessionId,
  }))
}

let refreshSequence = 0
async function refresh() {
  const sequence = ++refreshSequence
  refreshing.value = true
  try {
    const [active, pending] = await Promise.all([ListDebugClients(), ListDebugPermissionRequests()])
    if (sequence !== refreshSequence) return
    clients.value = active
    requests.value = pending
    error.value = ''
  } catch (e) {
    if (sequence === refreshSequence) error.value = errorText(e)
  } finally {
    if (sequence === refreshSequence) refreshing.value = false
  }
}

function edit(request: DebugPermissionRequest | null) {
  reviewing.value = request
  const draft = request?.draft
  name.value = draft?.name ?? ''
  servers.value = (draft?.serverIds ?? []).join(', ')
  targets.value = (draft?.sessionIds ?? []).join(', ')
  serverSessions.value = !!draft?.serverSessions
  readPaths.value = (draft?.readPaths ?? []).join('\n')
  writePaths.value = (draft?.writePaths ?? []).join('\n')
  durationMinutes.value = String(draft?.durationMinutes ?? 60)
  selected.value = [...(draft?.capabilities ?? defaults)]
  editorError.value = ''
  editor.value = true
  void loadTargets()
}

function editedDraft(): DebugPermissionDraft {
  if (readScope.value.invalidLines.length || writeScope.value.invalidLines.length) {
    throw new Error(t('请先修正标出的远端路径。'))
  }
  const draft = {
    name: name.value.trim(), capabilities: selected.value,
    serverIds: serverIds.value, sessionIds: sessionIds.value, serverSessions: serverSessions.value && !!serverIds.value.length,
    readPaths: readScope.value.paths, writePaths: writeScope.value.paths,
    durationMinutes: Number(durationMinutes.value),
  }
  if (!draft.name) throw new Error(t('请填写客户端名称'))
  if (!draft.capabilities.length) throw new Error(t('请选择至少一项权限'))
  if (!Number.isInteger(draft.durationMinutes) || draft.durationMinutes < 1 || draft.durationMinutes > 1440) {
    throw new Error(t('授权时长必须为 1 到 1440 分钟'))
  }
  return draft
}

async function save() {
  busy.value = true
  editorError.value = ''
  try {
    const draft = editedDraft()
    readPaths.value = draft.readPaths.join('\n')
    writePaths.value = draft.writePaths.join('\n')
    if (reviewing.value) {
      await ResolveDebugPermissionRequest(reviewing.value.requestId, true, JSON.stringify(draft))
    } else {
      const {durationMinutes, ...policy} = draft
      const result = await CreateDebugClient(JSON.stringify({
        ...policy, allTargets: false, expiresAt: Date.now() + durationMinutes * 60_000,
      }))
      issuedToken.value = result.token
    }
    editor.value = false
    tab.value = 'active'
    await refresh()
  } catch (e) { editorError.value = errorText(e) } finally { busy.value = false }
}

async function deny() {
  if (!reviewing.value) return
  busy.value = true
  editorError.value = ''
  try {
    await ResolveDebugPermissionRequest(reviewing.value.requestId, false, '')
    editor.value = false
    await refresh()
  } catch (e) { editorError.value = errorText(e) } finally { busy.value = false }
}

async function revoke(id: string) {
  busy.value = true
  try { await RevokeDebugClient(id); issuedToken.value = ''; await refresh() }
  catch (e) { error.value = errorText(e) } finally { busy.value = false }
}

let stopListening: (() => void) | undefined
onMounted(() => {
  stopListening = EventsOn('mcp:permission-requested', () => {
    tab.value = 'requests'
    void refresh()
  })
  void refresh()
  void loadTargets()
})
onUnmounted(() => stopListening?.())
</script>

<template>
  <section class="neo permission-panel" data-ui="debug-permission-requests" :aria-label="t('客户端授权')">
    <header class="permission-heading">
      <span class="heading-icon"><Icon name="key" :size="20" /></span>
      <div class="permission-title">
        <h4>{{ t('客户端授权') }}</h4>
        <p>{{ t('管理应用可访问的服务器、会话和操作。') }}</p>
      </div>
      <Button :aria-label="t('刷新')" :title="t('刷新')" variant="ghost" size="icon" :disabled="refreshing || busy" @click="refresh">
        <Icon name="refresh" :size="16" />
      </Button>
      <Button size="sm" :disabled="busy" @click="edit(null)"><Icon name="plus" :size="15" />{{ t('新建授权') }}</Button>
    </header>

    <nav class="permission-tabs" :aria-label="t('授权列表')">
      <button type="button" :aria-pressed="tab === 'requests'" @click="tab = 'requests'">{{ t('待审批') }} <span>{{ requests.length }}</span></button>
      <button type="button" :aria-pressed="tab === 'active'" @click="tab = 'active'">{{ t('已授权') }} <span>{{ clients.length }}</span></button>
    </nav>

    <div class="permission-list">
      <template v-if="tab === 'requests'">
        <div v-if="!requests.length" class="permission-empty">
          <Icon name="check" :size="21" />
          <p>{{ t('暂无待审批的权限申请') }}</p>
        </div>
        <article v-for="request in requests" :key="request.requestId" class="permission-row">
          <span class="row-icon"><Icon name="clock" :size="17" /></span>
          <div class="row-main">
            <h5>{{ request.draft.name }}</h5>
            <small v-if="request.sourceTool">{{ t('来自操作审批') }}</small>
            <p class="reason request-preview">{{ request.reason }}</p>
            <small>{{ t('{0} 项能力', [request.draft.capabilities.length]) }} · {{ t('到期：') }}{{ new Date(request.expiresAt).toLocaleString() }}</small>
          </div>
          <Button size="sm" :disabled="busy" @click="edit(request)">{{ t('查看并编辑') }}<Icon name="chevron-right" :size="14" /></Button>
        </article>
      </template>
      <template v-else>
        <div v-if="issuedToken" class="token-box">
          <p>{{ t('token 仅显示本次，请妥善保存。') }}</p>
          <code>{{ issuedToken }}</code>
          <Button size="sm" @click="copyText(issuedToken)">{{ t('复制 token') }}</Button>
          <Button size="sm" variant="ghost" @click="issuedToken = ''">{{ t('隐藏') }}</Button>
        </div>
        <div v-if="!clients.length" class="permission-empty">
          <Icon name="key" :size="21" />
          <p>{{ t('暂无生效的客户端授权') }}</p>
        </div>
        <article v-for="client in clients" :key="client.id" class="permission-row">
          <span class="row-icon issued-icon"><Icon name="key" :size="17" /></span>
          <div class="row-main">
            <h5>{{ client.name || client.id }}</h5>
            <small>{{ t('到期：') }}{{ new Date(client.expiresAt).toLocaleString() }}</small>
            <details class="permission-detail">
              <summary>{{ t('{0} 项能力', [client.capabilities?.length ?? 0]) }} · {{ t('查看范围') }}</summary>
              <p class="font-mono">{{ client.id }}</p>
              <p>{{ (client.capabilities ?? []).map(labelFor).join(' · ') }}</p>
              <p v-if="client.serverIds?.length">{{ t('服务器') }} {{ client.serverIds.map(id => targetLabel('server', id)).join(' · ') }}</p>
              <p v-if="client.sessionIds?.length">{{ t('会话') }} {{ client.sessionIds.map(id => targetLabel('session', id)).join(' · ') }}</p>
              <p v-if="client.serverSessions && client.serverIds?.length">{{ t('包含所选服务器的当前和后续 SSH 会话') }}</p>
              <template v-for="scope in [{label: '客户端可读路径', paths: client.readPaths}, {label: '客户端可写路径', paths: client.writePaths}]" :key="scope.label">
                <template v-if="scope.paths?.length">
                  <p>{{ t(scope.label) }}</p>
                  <ul class="scope-paths" :aria-label="t(scope.label)">
                    <li v-for="path in scope.paths" :key="path"><code>{{ path }}</code></li>
                  </ul>
                </template>
              </template>
            </details>
          </div>
          <Button size="sm" variant="ghost" class="revoke-action" :disabled="busy" @click="revoke(client.id)">{{ t('撤销') }}</Button>
        </article>
      </template>
      <p v-if="error" class="permission-error" role="alert">{{ error }}</p>
    </div>

    <Dialog v-model="editor" :title="reviewing ? t('审批客户端权限') : t('新建授权')" :width="900" :close-disabled="busy" :close-on-overlay="false">
      <div v-if="reviewing" class="request-banner">
        <span class="row-icon"><Icon name="key" :size="18" /></span>
        <div class="row-main">
          <h5>{{ reviewing.draft.name }}</h5>
          <p class="reason">{{ reviewing.reason }}</p>
          <small>{{ reviewing.requesterId }}</small>
        </div>
      </div>

      <div class="review-layout">
        <div class="review-column">
          <section class="review-block">
            <h3><Icon name="server" :size="17" />{{ t('授权范围') }}</h3>
            <label class="field-caption" for="debug-client-name">{{ t('客户端名称') }}</label>
            <Input id="debug-client-name" v-model="name" :disabled="busy" />

            <template v-for="kind in (['server', 'session'] as const)" :key="kind">
              <p class="field-caption">{{ kind === 'server' ? t('已保存服务器') : t('SSH 会话') }}</p>
              <SearchSelect
                :model-value="undefined"
                :options="availableOptions(kind)"
                :disabled="busy"
                :placeholder="kind === 'server' ? t('搜索并添加服务器') : t('搜索并添加 SSH 会话')"
                :aria-label="kind === 'server' ? t('搜索并添加服务器') : t('搜索并添加 SSH 会话')"
                @update:model-value="id => updateTarget(kind, id)"
              />
              <div v-if="(kind === 'server' ? serverIds : sessionIds).length" class="target-chips">
                <button
                  v-for="id in (kind === 'server' ? serverIds : sessionIds)" :key="id" type="button" :title="id"
                  :aria-label="t('移除 {0}', [targetLabel(kind, id)])" :disabled="busy" @click="updateTarget(kind, id, true)"
                ><span>{{ targetLabel(kind, id) }}</span><Icon name="x" :size="13" /></button>
              </div>
            </template>

            <label class="inherit-toggle">
              <input v-model="serverSessions" type="checkbox" :disabled="busy || !serverIds.length" />
              <span>{{ t('包含所选服务器的当前和后续 SSH 会话') }}</span>
            </label>
            <details class="permission-detail id-fields">
              <summary>{{ t('按 ID 编辑目标') }}</summary>
              <Input v-model="servers" :aria-label="t('服务器 ID')" :placeholder="t('服务器 ID，逗号分隔')" :disabled="busy" />
              <Input v-model="targets" :aria-label="t('会话 ID')" :placeholder="t('会话 ID，逗号分隔')" :disabled="busy" />
            </details>
          </section>

          <section class="review-block">
            <h3><Icon name="folder" :size="17" />{{ t('远端文件路径') }}</h3>
            <small id="debug-paths-help">{{ t('每行一个绝对路径。写入范围同时受全局白名单约束。') }}</small>
            <label class="field-caption" for="debug-read-paths">{{ t('客户端可读路径') }}</label>
            <Textarea
              id="debug-read-paths" v-model="readPaths" class="font-mono" spellcheck="false" autocapitalize="off"
              :rows="2" placeholder="/var/log" :disabled="busy" :invalid="!!readScope.invalidLines.length"
              :aria-describedby="readScope.invalidLines.length ? 'debug-paths-help debug-read-paths-error' : 'debug-paths-help'"
            />
            <p v-if="readScope.invalidLines.length" id="debug-read-paths-error" class="permission-error">{{ invalidPathMessage(readScope.invalidLines) }}</p>
            <label class="field-caption" for="debug-write-paths">{{ t('客户端可写路径') }}</label>
            <Textarea
              id="debug-write-paths" v-model="writePaths" class="font-mono" spellcheck="false" autocapitalize="off"
              :rows="2" placeholder="/srv/releases" :disabled="busy" :invalid="!!writeScope.invalidLines.length"
              :aria-describedby="writeScope.invalidLines.length ? 'debug-paths-help debug-write-paths-error' : 'debug-paths-help'"
            />
            <p v-if="writeScope.invalidLines.length" id="debug-write-paths-error" class="permission-error">{{ invalidPathMessage(writeScope.invalidLines) }}</p>
          </section>
        </div>

        <div class="review-column">
          <section class="review-block">
            <h3><Icon name="activity" :size="17" />{{ t('能力') }}</h3>
            <div class="permission-presets" :aria-label="t('权限预设')">
              <Button v-for="preset in presets" :key="preset.name" size="sm" :disabled="busy" @click="selected = [...preset.caps]">
                <Icon :name="preset.icon" :size="14" />{{ t(preset.name) }}
              </Button>
            </div>
            <fieldset v-for="group in groups" :key="group.label" class="cap-set">
              <legend>{{ t(group.label) }}</legend>
              <div class="cap-options">
                <label v-for="cap in group.entries" :key="cap.id" class="cap-option">
                  <input v-model="selected" type="checkbox" :value="cap.id" :disabled="busy" />
                  <span>{{ labelFor(cap.id) }}</span>
                  <small v-if="props.capabilities?.caps[cap.id] === false" :title="t('全局关闭时该能力暂不生效')">{{ t('全局关闭') }}</small>
                  <Icon v-else-if="confirmationCaps.has(cap.id)" name="lock" :size="13" :title="t('需操作审批')" />
                </label>
              </div>
            </fieldset>
            <fieldset v-if="extraCaps.length" class="cap-set">
              <legend>{{ t('申请中的其他能力') }}</legend>
              <label v-for="cap in extraCaps" :key="cap" class="cap-option">
                <input v-model="selected" type="checkbox" :value="cap" :disabled="busy" />
                <span>{{ labelFor(cap) }}</span>
              </label>
            </fieldset>
          </section>

        </div>
      </div>

      <div class="duration-block">
        <label class="field-caption" for="debug-permission-minutes"><Icon name="clock" :size="16" />{{ t('授权时长（分钟）') }}</label>
        <Input id="debug-permission-minutes" v-model="durationMinutes" type="number" min="1" max="1440" :disabled="busy" />
        <div class="duration-presets">
          <Button v-for="minutes in [15, 60, 480]" :key="minutes" size="sm" variant="ghost" :aria-pressed="Number(durationMinutes) === minutes" :disabled="busy" @click="durationMinutes = minutes">
            {{ t('{0} 分钟', [minutes]) }}
          </Button>
        </div>
      </div>

      <ul v-if="warnings.length" class="review-warnings" aria-live="polite">
        <li v-for="warning in warnings" :key="warning"><Icon name="info" :size="14" />{{ warning }}</li>
      </ul>
      <p v-if="editorError" class="permission-error" role="alert">{{ editorError }}</p>

      <template #footer>
        <div class="review-footer">
          <small>{{ t('{0} 台服务器 · {1} 个会话 · {2} 项能力', [serverIds.length, sessionIds.length, selected.length]) }}</small>
          <Button v-if="reviewing" size="sm" variant="ghost" class="revoke-action" :disabled="busy" @click="deny">{{ t('拒绝申请') }}</Button>
          <Button size="sm" variant="ghost" :disabled="busy" @click="editor = false">{{ t('取消') }}</Button>
        <Button size="sm" variant="primary" :loading="busy" @click="save">{{ reviewing ? t('批准规则（需系统确认）') : t('创建授权（需系统确认）') }}</Button>
        </div>
      </template>
    </Dialog>
  </section>
</template>

<style scoped>
.permission-panel { color: var(--foreground); overflow: hidden; }
.permission-heading { display: flex; gap: 10px; align-items: center; padding: 16px 16px 13px; }
.heading-icon, .row-icon { flex: none; display: grid; place-items: center; width: 35px; height: 35px; border-radius: var(--radius-md); background: var(--accent-weak-bg); color: var(--foreground); }
.heading-icon { width: 39px; height: 39px; }
.permission-title { flex: 1; min-width: 0; }
.permission-title h4 { margin: 0; font-size: 15px; font-weight: 650; }
.permission-title p, .permission-empty p { margin: 3px 0 0; font-size: 12px; color: var(--muted-foreground); }
.permission-tabs { display: flex; gap: 18px; padding: 0 16px; border-bottom: 1px solid var(--border-default); }
.permission-tabs button { padding: 9px 2px; color: var(--muted-foreground); font-size: 12px; font-weight: 600; border-bottom: 2px solid transparent; }
.permission-tabs button[aria-pressed="true"] { color: var(--foreground); border-color: var(--accent-bg); }
.permission-tabs span { margin-left: 3px; padding: 1px 6px; border-radius: var(--radius-sm); color: var(--foreground-secondary); background: var(--surface-2); font-variant-numeric: tabular-nums; }
.permission-list { padding: 7px 16px; }
.permission-empty { min-height: 90px; display: grid; place-content: center; justify-items: center; gap: 3px; color: var(--muted-foreground); }
.permission-row, .request-banner { display: flex; align-items: flex-start; gap: 11px; padding: 12px 0; }
.permission-row + .permission-row { border-top: 1px solid var(--border-default); }
.permission-row > button { align-self: center; }
.issued-icon { color: var(--foreground-secondary); background: var(--surface-2); }
.row-main { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.row-main h5 { font-size: 13px; line-height: 1.4; font-weight: 650; color: var(--foreground); margin: 0; }
.row-main small, .review-block small, .review-footer small { display: block; color: var(--muted-foreground); font-size: 11px; margin-top: 4px; }
.reason { margin: 3px 0 0; color: var(--foreground-secondary); font-size: 12px; white-space: pre-wrap; }
.request-preview { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.permission-detail { color: var(--muted-foreground); font-size: 11px; margin-top: 4px; }
.permission-detail summary { cursor: pointer; width: fit-content; }
.permission-detail p { margin: 3px 0 0; }
.scope-paths { list-style: none; margin: 2px 0 5px; padding: 0; }
.scope-paths code { color: var(--foreground-secondary); white-space: pre-wrap; user-select: text; }
.permission-error, .revoke-action { color: var(--destructive); }
.permission-error { font-size: 12px; overflow-wrap: anywhere; margin-top: 8px; }
.token-box { border: 1px solid var(--border-default); border-radius: var(--radius-md); padding: 12px; margin: 6px 0; font-size: 12px; }
.token-box code { display: block; overflow-wrap: anywhere; user-select: all; margin: 5px 0 10px; }
.request-banner { margin: 0 0 12px; border: 1px solid var(--border-default); background: var(--surface-2); padding: 11px 12px; border-radius: var(--radius-md); }
.request-banner .reason { max-height: 64px; overflow: auto; }
.review-layout { display: grid; grid-template-columns: minmax(0, .9fr) minmax(0, 1.1fr); gap: 12px; max-height: min(54vh, max(225px, calc(100vh - 295px))); overflow: auto; scrollbar-gutter: stable; }
.review-column { min-width: 0; display: flex; flex-direction: column; gap: 10px; }
.review-block { border: 1px solid var(--border-default); padding: 11px; border-radius: var(--radius-md); min-width: 0; }
.review-block h3 { display: flex; gap: 7px; align-items: center; color: var(--foreground); font-size: 13px; font-weight: 650; margin: 0 0 8px; }
.field-caption { display: block; margin: 8px 0 4px; font-size: 12px; color: var(--foreground-secondary); }
.target-chips { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 5px; }
.target-chips button { max-width: 100%; display: inline-flex; align-items: center; gap: 4px; background: var(--surface-2); border: 1px solid var(--border-default); border-radius: var(--radius-sm); padding: 3px 5px; color: var(--foreground-secondary); font-size: 11px; }
.target-chips button span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.target-chips button:hover { color: var(--foreground); border-color: var(--accent-border); }
.inherit-toggle, .cap-option { min-width: 0; display: flex; align-items: center; gap: 6px; font-size: 12px; color: var(--foreground-secondary); }
.inherit-toggle { margin-top: 9px; }
.id-fields :deep(.ui-input-wrap) { margin-top: 5px; }
.permission-presets, .duration-presets { display: flex; flex-wrap: wrap; gap: 4px; }
.cap-set { border: none; padding: 0; min-width: 0; margin: 8px 0 0; }
.cap-set legend { color: var(--muted-foreground); font-size: 11px; padding: 0; }
.cap-options { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 3px; }
.cap-option { border-radius: var(--radius-sm); padding: 4px 2px; cursor: pointer; }
.cap-option:has(input:checked) { color: var(--foreground); background: var(--accent-weak-bg); }
.cap-option:hover { background: var(--surface-2); color: var(--foreground); }
.cap-option input, .inherit-toggle input { margin: 0 1px 0 0; flex: none; width: 14px; height: 14px; accent-color: var(--accent-bg); }
.cap-option small { font-size: 10px; white-space: nowrap; margin: 0; }
.cap-option :deep(svg) { flex: none; color: var(--muted-foreground); }
.duration-block { display: flex; align-items: center; flex-wrap: wrap; gap: 5px 9px; padding-top: 9px; }
.duration-block .field-caption { display: flex; align-items: center; gap: 6px; margin: 0; color: var(--foreground); }
.duration-block :deep(.ui-input-wrap) { width: 65px; }
.duration-presets button[aria-pressed="true"] { background: var(--surface-2); color: var(--foreground); }
.review-warnings { background: var(--surface-2); border-radius: var(--radius-md); margin: 9px 0 0; padding: 6px 9px; list-style: none; color: var(--foreground-secondary); font-size: 11px; max-height: 90px; overflow: auto; }
.review-warnings li { display: flex; align-items: start; gap: 6px; padding: 2px 0; }
.review-warnings :deep(svg) { flex: none; color: var(--warning, var(--accent-bg)); }
.review-footer { display: flex; align-items: center; justify-content: flex-end; flex-wrap: wrap; gap: 6px; width: 100%; }
.review-footer small { margin: 0 auto 0 0; }
@media (max-width: 690px) {
  .review-layout { grid-template-columns: minmax(0, 1fr); }
  .permission-heading { flex-wrap: wrap; }
  .permission-title { min-width: 105px; }
}
</style>
