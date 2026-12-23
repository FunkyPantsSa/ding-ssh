<script setup lang="ts">
import {computed, onMounted, onBeforeUnmount, ref} from 'vue'
import {Button, Checkbox, Dialog, Input, Select, Switch} from '../ui'
import {errorText, t} from '../../i18n'
import * as native from '../../../bindings/ding-ssh/internal/apphost/recordingservice'
import {Change, Config, Filter, type Library, type Settings} from '../../../bindings/ding-ssh/internal/recording/models'
import {useRecordingsStore} from '../../stores/recordings'
import {workspaceShielded} from '../../composables/useIdleLock'
import {useUIStore} from '../../stores/ui'
import {useServersStore} from '../../stores/servers'
import {useSessionsStore} from '../../stores/sessions'
import {useToast} from '../../composables/useToast'
import {bytesText} from '../recording/recording-labels'
import RecordingActions from '../recording/RecordingActions.vue'
import RecordingCleanup from '../recording/RecordingCleanup.vue'

const ui = useUIStore()
const servers = useServersStore()
const sessions = useSessionsStore()
const recordings = useRecordingsStore()
const state = ref<Settings>()
const draft = ref(new Config())
const totals = ref<Library>()
const error = ref('')
const dialogError = ref('')
const busy = ref(false)
const statsBusy = ref(false)
const cleanup = ref(false)
const autoPreview = ref<{days: number; limit: number}>()
const exclusions = ref(false)
const dialog = ref<'confirm' | 'plain' | 'unlock' | null>(null)
const dialogOpen = computed({get: () => dialog.value !== null, set: open => { if (!open) closeDialog() }})
const ack = ref(false)
const password = ref('')
const confirmation = ref('')
const currentPassword = ref('')
const master = ref('')
const plainToken = ref('')
const rotate = ref(false)
let disposed = false

const directory = computed(() => draft.value.directory || state.value?.defaultDirectory || t('请选择录制目录'))
const needsPassword = computed(() => draft.value.format === 'encrypted' &&
  (rotate.value || (draft.value.enabled && !state.value?.hasPassword)))
const enabling = computed(() => draft.value.enabled && !state.value?.enabled)
const switchingToEncrypted = computed(() => draft.value.enabled && draft.value.format === 'encrypted' &&
  state.value?.enabled && state.value?.format === 'plain')
const needsExistingPassword = computed(() => !needsPassword.value && !!state.value?.hasPassword &&
  draft.value.format === 'encrypted' && (switchingToEncrypted.value || enabling.value))
const captureTabs = computed(() => sessions.tabs.filter(tab => recordings.get(tab)))
const canConfirm = computed(() => {
  if (busy.value) return false
  if (dialog.value === 'unlock' || needsExistingPassword.value) return !!password.value
  if (needsPassword.value) return !!password.value && password.value === confirmation.value &&
    (!rotate.value || !!currentPassword.value)
  return true
})
const plainGrant = computed(() => {
  const previous = state.value
  const next = draft.value
  return next.enabled && next.format === 'plain' && (!previous?.enabled || previous.format !== 'plain' ||
    previous.directory !== next.directory || (!previous.ssh && next.ssh) || (!previous.serial && next.serial) ||
    (!previous.local && next.local) || (previous.outputOnly && !next.outputOnly) ||
    (next.ssh && previous.excluded.some(id => !next.excluded.includes(id))))
})
const scope = computed(() => [
  draft.value.ssh && 'SSH', draft.value.local && t('本地终端'), draft.value.serial && t('串口'),
].filter(Boolean).join(' / '))
const plainCount = computed(() => totals.value?.entries.filter(entry => !entry.imported && entry.format !== 'dingrec').length ?? 0)

async function stats() {
  statsBusy.value = true
  try {
    const result = await native.Library()
    if (!disposed) totals.value = result
  } catch (e) {
    if (!disposed) error.value = errorText(e)
  } finally {
    if (!disposed) statsBusy.value = false
  }
}
async function load() {
  try {
    const settings = await native.Settings()
    if (disposed) return
    state.value = settings
    draft.value = new Config(settings)
    void stats()
  } catch (e) {
    if (!disposed) error.value = errorText(e)
  }
}
onMounted(load)
onBeforeUnmount(() => { disposed = true; closeDialog() })

function closeDialog() {
  dialog.value = null
  dialogError.value = ''
  ack.value = false
  password.value = ''
  confirmation.value = ''
  master.value = ''
  plainToken.value = ''
  currentPassword.value = ''
  rotate.value = false
}

async function chooseDirectory() {
  try {
    const chosen = await native.ChooseDirectory()
    if (chosen && !disposed) draft.value.directory = chosen
  } catch (e) {
    error.value = errorText(e)
  }
}
async function relocate(path: string) {
  try { await native.Relocate(path); await stats() }
  catch (e) { error.value = errorText(e) }
}
function revealDirectory() {
  void native.RevealDirectory().catch(e => { error.value = errorText(e) })
}
function exclude(id: string, value: boolean) {
  const current = draft.value.excluded.filter(server => server !== id)
  draft.value.excluded = value ? [...current, id] : current
}

function requestSave(changePassword = false, previewed = false) {
  if (!previewed && draft.value.auto && (!state.value?.auto || draft.value.days !== state.value.days ||
    draft.value.limitGiB !== state.value.limitGiB)) {
    autoPreview.value = {days: draft.value.days, limit: draft.value.limitGiB}
    cleanup.value = true
    return
  }
  rotate.value = changePassword
  error.value = ''
  if (plainGrant.value || enabling.value || switchingToEncrypted.value || needsPassword.value) dialog.value = 'confirm'
  else void save()
}

async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  dialogError.value = ''
  const action = dialog.value
  const switching = switchingToEncrypted.value
  try {
    if (action === 'unlock') await native.Unlock(password.value)
    else await native.Configure(new Change({
      config: new Config(draft.value),
      password: needsPassword.value ? password.value : '',
      confirmation: confirmation.value,
      currentPassword: currentPassword.value,
      unlockPassword: needsExistingPassword.value ? password.value : '',
      plainToken: plainToken.value,
    }))
    if (disposed) return
    closeDialog()
    await load()
    void recordings.refresh()
    if (switching && action !== 'unlock') useToast().success(t('已切换为加密录制'))
  } catch (e) {
    if (!disposed) {
      if (action) {
        if (action === 'plain') plainToken.value = ''
        dialogError.value = errorText(e instanceof Error ? e.message : e)
      }
      else error.value = errorText(e)
    }
  } finally {
    if (!disposed) busy.value = false
  }
}

async function verifyPlain() {
  if (busy.value || (!master.value && !state.value?.systemAuth) || workspaceShielded.value) return
  busy.value = true
  dialogError.value = ''
  const secret = master.value
  master.value = ''
  try {
    const token = await native.AuthorizePlain(new Config(draft.value), ack.value, secret)
    if (!disposed) plainToken.value = token
  } catch (e) {
    if (!disposed) dialogError.value = errorText(e)
  } finally {
    if (!disposed) busy.value = false
  }
}

function submitDialog() {
  if (busy.value) return
  if (dialog.value === 'confirm' && plainGrant.value) {
    if (ack.value) dialog.value = 'plain'
  } else if (dialog.value === 'plain' && !plainToken.value) void verifyPlain()
  else if (canConfirm.value) void save()
}
</script>

<template>
  <section class="max-w-3xl fade-rise space-y-4" data-section-content data-ui="recording-settings">
    <p v-if="error" role="alert" class="text-sm text-[var(--status-error)]">{{ error }}</p>
    <div v-if="state" class="neo p-4 space-y-4">
      <label class="setting-line">
        <span>{{ t('启用终端录制') }}</span>
        <Switch v-model="draft.enabled" :aria-label="t('启用终端录制')" />
      </label>
      <fieldset class="setting-line">
        <legend>{{ t('录制范围') }}</legend>
        <Checkbox v-model="draft.ssh">SSH</Checkbox>
        <Checkbox v-model="draft.local">{{ t('本地终端') }}</Checkbox>
        <Checkbox v-model="draft.serial">{{ t('串口') }}</Checkbox>
        <Button size="sm" variant="secondary" @click="exclusions = true">{{ t('排除服务器（{0}）', [draft.excluded.length]) }}</Button>
      </fieldset>
      <fieldset class="setting-line">
        <legend>{{ t('记录内容') }}</legend>
        <Select :model-value="draft.outputOnly ? 'output' : 'both'" class="recording-choice" :aria-label="t('记录内容')"
          @update:model-value="draft.outputOnly = $event === 'output'">
          <option value="both">{{ t('输入及输出') }}</option><option value="output">{{ t('仅输出') }}</option>
        </Select>
      </fieldset>
      <fieldset class="setting-line">
        <legend>{{ t('保存格式') }}</legend>
        <Select v-model="draft.format" class="recording-choice" :aria-label="t('保存格式')">
          <option value="encrypted">{{ t('加密保存') }}</option><option value="plain">{{ t('明文 TXT') }}</option>
        </Select>
        <Button v-if="draft.format === 'encrypted' && state.hasPassword" size="sm" variant="secondary"
          :disabled="busy" @click="requestSave(true)">{{ t('更改录制密码') }}</Button>
        <Button v-if="state.enabled && state.format === 'encrypted' && !state.unlocked" size="sm" variant="secondary"
          @click="dialog = 'unlock'">{{ t('解锁录制') }}</Button>
      </fieldset>
      <p v-if="switchingToEncrypted" class="text-sm text-[var(--text-muted)]">
        {{ t('保存时验证录制密码，正在录制的终端会自动接续为加密录制。') }}
      </p>
      <p v-if="state.format === 'encrypted' && plainCount" class="text-sm">
        {{ t('仍有 {0} 条本地明文录制。', [plainCount]) }}
        <Button size="sm" variant="ghost" @click="ui.showRecordings('', 'plain')">{{ t('查看明文录制') }}</Button>
      </p>
      <div class="setting-line">
        <span>{{ t('保存目录') }}</span>
        <code class="min-w-0 break-all rounded bg-[var(--sidebar-secondary-bg)] p-1.5 text-xs">{{ directory }}</code>
        <Button size="sm" variant="secondary" @click="chooseDirectory">{{ t('选择') }}</Button>
        <Button size="sm" variant="secondary" :disabled="!state.enabled && !totals?.entries.length" @click="revealDirectory">{{ t('打开') }}</Button>
        <Button size="sm" variant="ghost" :disabled="!draft.directory" @click="draft.directory = ''">{{ t('恢复默认') }}</Button>
      </div>
      <fieldset class="setting-line">
        <legend>{{ t('自动清理') }}</legend>
        <Switch v-model="draft.auto" :aria-label="t('自动清理')" />
        <label>{{ t('保留天数') }} <Input v-model="draft.days" class="recording-limit" type="number" min="1" max="36500" :disabled="!draft.auto" /></label>
        <label>{{ t('容量上限（GB）') }} <Input v-model="draft.limitGiB" class="recording-limit" type="number" min="1" max="100000" :disabled="!draft.auto" /></label>
      </fieldset>
      <div class="recording-display">
        <div>
          <label for="recording-compact">{{ t('精简录制状态栏') }}</label>
          <p class="text-xs text-[var(--text-muted)]">{{ t('底栏只显示圆点和「录制」，悬停查看状态。暂停、继续和回放在这里操作。') }}</p>
        </div>
        <Switch id="recording-compact" v-model="draft.compactStatus" :label="t('精简录制状态栏')" />
      </div>
      <Button variant="primary" :disabled="busy" @click="requestSave()">{{ t(switchingToEncrypted ? '切换为加密录制' : '保存录制设置') }}</Button>
    </div>
    <div v-if="captureTabs.length" class="neo p-4 space-y-2">
      <h3 class="font-medium">{{ t('当前终端') }}</h3>
      <div v-for="tab in captureTabs" :key="tab.clientId" class="recording-session">
        <div class="min-w-0">
          <p class="truncate">{{ tab.terminalAlias || tab.serverName }}</p>
          <p class="text-xs text-[var(--text-muted)]">{{ recordings.label(tab) }}</p>
        </div>
        <div class="recording-session-actions">
          <RecordingActions :tabs="[tab]" />
        </div>
      </div>
    </div>
    <div v-if="totals" class="neo p-4 space-y-2">
      <p>{{ t('本地占用 {0} · {1} 条 · {2} 条录制中', [
        bytesText(totals.bytes), totals.entries.filter(e => !e.imported).length, totals.active,
      ]) }}</p>
      <p class="text-sm text-[var(--text-muted)]">{{ t('可清理 {0} · 磁盘可用 {1}', [bytesText(totals.reclaimable), bytesText(totals.free)]) }}</p>
      <p v-for="path in totals.offline" :key="path" class="break-all text-sm text-[var(--status-warning)]">{{ t('目录离线 · {0}', [path]) }} <Button size="sm" variant="ghost" @click="relocate(path)">{{ t('重新定位录制目录') }}</Button></p>
      <div class="flex gap-2">
        <Button size="sm" variant="secondary" :disabled="statsBusy" @click="stats">{{ t('重新统计') }}</Button>
        <Button size="sm" variant="secondary" @click="autoPreview = undefined; cleanup = true">{{ t('清理录制') }}</Button>
      </div>
    </div>
    <Dialog v-model="exclusions" :title="t('排除服务器')" :width="500">
      <div class="max-h-72 space-y-2 overflow-auto">
        <p v-if="!servers.servers.length">{{ t('没有已保存的服务器') }}</p>
        <div v-for="server in servers.servers" :key="server.id">
          <Checkbox :model-value="draft.excluded.includes(server.id)" @update:model-value="exclude(server.id, $event)">
            {{ server.name || server.host }}
          </Checkbox>
        </div>
      </div>
      <template #footer><Button variant="primary" @click="exclusions = false">{{ t('完成') }}</Button></template>
    </Dialog>
    <Dialog v-model="dialogOpen" :title="t(dialog === 'plain' ? '验证明文录制授权' : dialog === 'unlock' ? '解锁录制' : switchingToEncrypted ? '切换为加密录制' : '确认录制设置')"
      :close-disabled="busy" :initial-focus="dialog === 'unlock' || switchingToEncrypted ? '[data-recording-password]' : '[data-recording-cancel]'" :width="560">
      <form id="recording-change-form" class="space-y-3" @submit.prevent="submitDialog">
        <template v-if="dialog === 'confirm'">
          <p class="break-all">{{ directory }} · {{ scope }} · {{ t(draft.format === 'plain' ? '明文 TXT' : '加密保存') }}</p>
          <p v-if="enabling">{{ t('当前有 {0} 个在线终端。符合范围的终端从此刻开始录制。', [state?.online ?? 0]) }}</p>
          <template v-if="switchingToEncrypted">
            <p>{{ t('确认后，在线且正在录制的终端会自动开始新的加密录制。已暂停的会话保持暂停。') }}</p>
            <p>{{ t('已保存的明文录制仍可在回放中查看。') }}</p>
          </template>
          <p v-if="state?.traced">{{ t('录制范围内的会话会停用旧日志跟踪，已有日志仍保留。') }}</p>
          <p>{{ t('文稿目录可能随系统云盘同步。加密文件的日期、大小和数量仍可见。') }}</p>
          <p>{{ t('录制会自动过滤可识别的密码提示。自定义提示、令牌、命令参数及程序输出仍可能包含敏感信息，请按需暂停。') }}</p>
          <template v-if="plainGrant">
            <p class="text-[var(--status-warning)]">{{ t('能读取此目录的人可以直接查看输入、输出和回放数据。同步盘和备份也可能保留副本。') }}</p>
            <Checkbox v-model="ack">{{ t('我了解明文保存的风险') }}</Checkbox>
          </template>
        </template>
        <template v-if="dialog === 'unlock' || (dialog === 'confirm' && (needsPassword || needsExistingPassword))">
          <p v-if="dialog !== 'unlock' && needsPassword">{{ t('请使用独立录制密码。忘记密码后，旧加密录制无法恢复。') }}</p>
          <label v-if="rotate" class="block">{{ t('当前录制密码') }}
            <Input v-model="currentPassword" type="password" autocomplete="off" />
          </label>
          <label class="block">{{ t(dialog === 'unlock' || needsExistingPassword ? '录制密码' : '新录制密码') }}
            <Input v-model="password" type="password" autocomplete="off" data-recording-password />
          </label>
          <label v-if="dialog !== 'unlock' && needsPassword" class="block">{{ t('再次输入录制密码') }}
            <Input v-model="confirmation" type="password" autocomplete="off" />
          </label>
        </template>
        <template v-if="dialog === 'plain'">
          <p>{{ t(state?.systemAuth ? '系统将要求验证本机身份。' : '请重新验证应用主密码。尚未设置时，请先打开安全设置。') }}</p>
          <label v-if="!plainToken && state?.masterPassword" class="block">{{ t('应用主密码') }}<Input v-model="master" type="password" autocomplete="off" /></label>
          <p v-if="plainToken" role="status">{{ t('身份验证成功') }}</p>
        </template>
        <p v-if="dialogError" role="alert" class="text-[var(--status-error)]">{{ dialogError }}</p>
      </form>
      <template #footer>
        <Button data-recording-cancel variant="ghost" :disabled="busy" @click="closeDialog">{{ t('取消') }}</Button>
        <Button v-if="dialog === 'plain'" variant="ghost" :disabled="busy" @click="closeDialog(); ui.showSettings('security')">{{ t('安全设置') }}</Button>
        <Button v-if="dialog === 'confirm' && plainGrant" type="submit" form="recording-change-form" variant="primary" :disabled="!ack">{{ t('继续验证') }}</Button>
        <Button v-else-if="dialog === 'plain' && !plainToken" type="submit" form="recording-change-form" variant="primary" :disabled="busy || (!master && !state?.systemAuth)">{{ t('验证身份') }}</Button>
        <Button v-else type="submit" form="recording-change-form" variant="primary" :disabled="!canConfirm">
          {{ t(dialog === 'plain' ? '启用明文保存' : dialog === 'unlock' ? '解锁' : switchingToEncrypted ? '切换并继续录制' : '确认保存') }}
        </Button>
      </template>
    </Dialog>
    <RecordingCleanup v-model="cleanup" :filter="new Filter()" :automatic="autoPreview" @changed="stats" @confirm-automatic="requestSave(false, true)" />
  </section>
</template>

<style scoped>
.setting-line { display:flex; flex-wrap:wrap; align-items:center; gap:10px; border:0; padding:0; }
fieldset.setting-line legend { margin-bottom:4px; }
.recording-choice { width:10rem; }
.recording-limit { width:6rem; }
.recording-display,.recording-session { display:flex; align-items:center; justify-content:space-between; gap:12px; }
.recording-display,.recording-session { border-top:1px solid var(--border-subtle); padding-top:10px; }
.recording-session-actions { display:flex; justify-content:end; flex-wrap:wrap; gap:4px 12px; font-size:12px; color:var(--accent); }
</style>
