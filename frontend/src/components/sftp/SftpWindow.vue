<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, shallowReactive, ref} from 'vue'
import {ChangeLocalEntry, FocusWorkspace, ListLocalDirectory} from '../../../bindings/ding-ssh/internal/apphost/sftpservice'
import {TerminalDirectory} from '../../services/backend'
import {EventsOn} from '../../services/desktop'
import {onSessionStatus, onSftpDirUpdated, sshService, type DirectoryUpdate} from '../../services/ssh'
import {useSessionsStore} from '../../stores/sessions'
import {useToast} from '../../composables/useToast'
import {errorText, t} from '../../i18n'
import {normalizeRemotePath} from '../../utils/sftp-path'
import type {ServerSessionTab, SFTPEntry, TransferRecord} from '../../types'
import {Button, Dialog, Input} from '../ui'
import Icon from '../Icon.vue'
import FilePane from './FilePane.vue'
import TransferPanel from './TransferPanel.vue'
import {childPath, parentPath, type Directory, type Side} from './files'
import {useTransferQueue, type Transfer} from './useTransferQueue'

const {tab} = defineProps<{tab: ServerSessionTab}>()
const session = tab.sessionId
const sessions = useSessionsStore()
const toast = useToast()
const connected = computed(() => tab.status === 'connected')
const sides = ['local', 'remote'] as const
// Directory listings are replaced as a whole. Avoid proxying every file during sorting.
const panes: Record<Side, Directory> = {
  local: shallowReactive<Directory>({side: 'local', path: '', entries: [], loading: true, error: ''}),
  remote: shallowReactive<Directory>({side: 'remote', path: '/', entries: [], loading: true, error: ''}),
}
const sequence = {local: 0, remote: 0}
let remoteLoad: {path: string; update?: DirectoryUpdate} | undefined
const refreshPending = new Set<Side>()
const drag = ref<Side>()
const {jobs, history, showHistory, collapsed, add, control, conflict} = useTransferQueue(tab, refresh)
const dialog = ref<
  | {action: 'mkdir'; side: Side; dir: string}
  | {action: 'remove'; side: Side; dir: string; entry: SFTPEntry}
  | {action: 'overwrite'; side: Side; dir: string; transfer: Transfer}
>()
const folderName = ref('')
const saving = ref(false)
const promptError = ref('')
const canTransfer = computed(() => writable('local') && writable('remote'))
function writable(side: Side) {
  const pane = panes[side]
  if (pane.error || pane.loading || !pane.path) return false
  return side === 'local' || (connected.value && !(tab.node.jumpServerMode && pane.path === '/'))
}

function refresh(side: Side, dir: string) {
  if (panes[side].path !== dir) return
  if (panes[side].loading) refreshPending.add(side)
  else void navigate(side, dir)
}
function setEntries(pane: Directory, entries: SFTPEntry[]) {
  pane.entries = entries
  pane.selected = entries.find(e => e.path === pane.selected?.path)
}

async function navigate(side: Side, dir: string, initial = false) {
  const pane = panes[side]
  const version = ++sequence[side]
  pane.loading = true
  pane.error = ''
  drag.value = undefined
  try {
    let path = dir
    let entries: SFTPEntry[]
    if (side === 'local') {
      const result = await ListLocalDirectory(session, dir)
      path = result.path
      entries = result.entries
    } else {
      if (!dir.startsWith('/')) throw new Error(t('请输入绝对路径'))
      path = normalizeRemotePath(dir)
      const current: NonNullable<typeof remoteLoad> = {path}
      remoteLoad = current
      entries = !initial && pane.path === path
        ? await sshService.sftpList(session, path, true)
        : await sshService.sftpList(session, path)
      if (current.update?.error) throw new Error(current.update.error)
      if (current.update) entries = current.update.entries
    }
    if (version !== sequence[side]) return
    pane.path = path
    setEntries(pane, entries ?? [])
  } catch (e) {
    if (version !== sequence[side]) return
    if (initial && dir !== '/') return navigate('remote', '/')
    pane.error = errorText(e)
  } finally {
    if (version === sequence[side]) {
      pane.loading = false
      if (side === 'remote') remoteLoad = undefined
      if (refreshPending.delete(side)) refresh(side, pane.path)
    }
  }
}

function prepare(transfer: Transfer) {
  const side = transfer.direction === 'upload' ? 'remote' : 'local'
  const pane = panes[side]
  const target = pane.entries.find(item => item.name === transfer.name)
  if (!target) {
    add(transfer)
  } else if (target.isDir || transfer.isDir) {
    toast.error(t('存在同名文件夹或类型冲突，请更换目标目录'), target.path)
  } else {
    promptError.value = ''
    dialog.value = {action: 'overwrite', side, dir: pane.path, transfer: {...transfer, expected: {...target}}}
  }
}

function dragFile(side: Side, entry?: SFTPEntry) {
  drag.value = entry ? side : undefined
  if (entry) panes[side].selected = entry
}

function transfer(side: Side) {
  drag.value = undefined
  const entry = panes[side].selected
  if (!entry || !canTransfer.value) return
  prepare({
    direction: side === 'local' ? 'upload' : 'download', name: entry.name,
    localDir: panes.local.path, remoteDir: panes.remote.path, isDir: entry.isDir, size: entry.isDir ? 0 : entry.size,
  })
}

async function retry(item: TransferRecord) {
  const localDir = parentPath(item.localPath)
  const remoteDir = parentPath(item.remotePath)
  const side = item.direction === 'upload' ? 'remote' : 'local'
  const dir = side === 'local' ? localDir : remoteDir
  await navigate(side, dir)
  if (!connected.value || !writable(side) || panes[side].path !== dir) return
  prepare({name: item.name, localDir, remoteDir, direction: item.direction, size: item.size, isDir: !!item.isDir})
}

function reveal(item: TransferRecord) {
  if (item.direction === 'upload') void navigate('remote', parentPath(item.remotePath))
  else void navigate('local', parentPath(item.localPath))
}
function edit(side: Side, remove: boolean) {
  const {path: dir, selected} = panes[side]
  if (!writable(side)) return
  folderName.value = promptError.value = ''
  if (!remove) dialog.value = {action: 'mkdir', side, dir}
  else if (selected) {
    if (conflict(side, selected.path)) return toast.error(t('该路径正在传输中'))
    dialog.value = {action: 'remove', side, dir, entry: selected}
  }
}
async function submit() {
  const request = dialog.value
  if (!request || saving.value) return
  const {side, dir, action} = request
  if (action === 'overwrite') {
    add(request.transfer, true)
    dialog.value = undefined
    return
  }
  const name = action === 'remove' ? request.entry.name : folderName.value.trim()
  if (!name || name === '.' || name === '..' || /[\/\\\0]/.test(name)) {
    promptError.value = t('请输入有效的名称')
    return
  }
  const path = childPath(dir, name)
  if (conflict(side, path)) {
    promptError.value = t('该路径正在传输中')
    return
  }
  saving.value = true
  try {
    if (side === 'local') await ChangeLocalEntry(session, dir, name, action, request.action === 'remove' ? request.entry : null)
    else if (action === 'mkdir') await sshService.sftpMkdir(session, path)
    else await sshService.sftpRemove(session, request.entry)
    dialog.value = undefined
    refresh(side, dir)
  } catch (e) {
    if (action === 'remove') {
      dialog.value = undefined
      toast.error(t('操作失败'), errorText(e))
      refresh(side, dir)
    } else promptError.value = errorText(e)
  } finally {
    saving.value = false
  }
}
function focusMain(settings: boolean) {
  void FocusWorkspace(session, settings).catch(e => toast.error(t('操作失败'), errorText(e)))
}

const off = [
  onSftpDirUpdated(session, event => {
    const pane = panes.remote
    if (!connected.value) return
    if (remoteLoad?.path === event.path) remoteLoad.update = event
    else if (pane.path === event.path && !pane.loading) {
      pane.error = event.error ? errorText(event.error) : ''
      setEntries(pane, event.error ? [] : event.entries)
    }
  }),
  onSessionStatus(session, event => {
    sessions.setStatus(tab.clientId, event.status, event.message)
    if (event.status === 'connected') void navigate('remote', panes.remote.path)
    else {
      ++sequence.remote
      remoteLoad = undefined
      refreshPending.delete('remote')
      if (dialog.value?.side === 'remote' || dialog.value?.action === 'overwrite') dialog.value = undefined
      panes.remote.loading = false
      panes.remote.error = t('会话已断开，请在终端重新连接')
      setEntries(panes.remote, [])
    }
  }),
  EventsOn('sftp:busy:' + session, () => {
    collapsed.value = showHistory.value = false
    toast.show(t('传输尚未结束，可以最小化窗口或先取消任务'))
  }),
]
onMounted(async () => {
  void navigate('local', '')
  const current = tab.node.jumpServerMode ? '/' : await TerminalDirectory(session).catch(() => '')
  if (!sequence.remote) void navigate('remote', current || '/', true)
})
onBeforeUnmount(() => {
  ++sequence.local
  ++sequence.remote
  off.forEach(dispose => dispose())
})
</script>

<template>
  <main class="file-window" data-ui="sftp-window">
    <header class="heading">
      <Icon name="folder-open" :size="19" class="text-[var(--accent-bg)]" />
      <h1>{{ t('SFTP 文件传输') }}</h1>
      <span class="host" :title="tab.serverName">{{ tab.serverName }}</span>
      <Button variant="ghost" size="sm" @click="focusMain(false)"><Icon name="terminal" :size="14" />{{ t('返回终端') }}</Button>
      <Button variant="ghost" size="sm" @click="focusMain(true)"><Icon name="settings" :size="14" />{{ t('设置') }}</Button>
    </header>
    <div class="panes surface">
      <FilePane v-for="side in sides" :key="side" :pane="panes[side]"
        :address="side === 'remote' ? [tab.user, tab.host].filter(Boolean).join('@') : ''"
        :writable="writable(side)" :can-transfer="canTransfer"
        :can-drop="canTransfer && !!drag && drag !== side"
        @navigate="navigate(side, $event)" @select="panes[side].selected = $event"
        @mkdir="edit(side, false)" @remove="edit(side, true)" @transfer="transfer(side)"
        @drag-file="dragFile(side, $event)"
        @drop-file="drag && transfer(drag)" />
    </div>
    <TransferPanel class="surface" :jobs="jobs" :history="history" :connected="connected"
      v-model:history-visible="showHistory" v-model:collapsed="collapsed"
      @control="control" @retry="retry" @reveal="reveal" />
    <Dialog :model-value="!!dialog" :width="450" :close-disabled="saving" @close="dialog = undefined"
      :title="dialog?.action === 'mkdir' ? t('新建文件夹') : dialog?.action === 'remove' ? t('确认删除') : t('确认覆盖')">
      <template v-if="dialog">
        <p>{{ dialog.side === 'local' ? t('本机') : t('远端') }} · {{ dialog.side === 'local' ? t('本地文件系统') : tab.serverName }}</p>
        <p class="target">{{ dialog.action === 'remove' ? dialog.entry.path : dialog.action === 'overwrite' ? childPath(dialog.dir, dialog.transfer.name) : dialog.dir }}</p>
        <Input v-if="dialog.action === 'mkdir'" v-model="folderName" :placeholder="t('文件夹名称')" @keydown.enter.prevent="submit" />
        <p v-else-if="dialog.action === 'remove'">{{ dialog.entry.isDir ? t('将永久删除文件夹及其全部内容，无法撤销。') : t('将永久删除这个文件，无法撤销。') }}</p>
        <p v-else>{{ t('目标已存在同名文件，是否覆盖？') }}</p>
        <p v-if="promptError" class="text-[var(--status-error)] break-all mt-2" role="alert">{{ promptError }}</p>
      </template>
      <template #footer>
        <Button variant="ghost" :disabled="saving" @click="dialog = undefined">{{ t('取消') }}</Button>
        <Button :variant="dialog?.action === 'mkdir' ? 'primary' : 'danger'" :loading="saving" @click="submit">
          {{ dialog?.action === 'mkdir' ? t('创建') : dialog?.action === 'remove' ? t('删除') : t('覆盖') }}
        </Button>
      </template>
    </Dialog>
  </main>
</template>

<style scoped>
.file-window {container-type:size;flex:1;min-height:0;display:flex;flex-direction:column;gap:9px;padding:0 3px 3px;color:var(--text-primary)}
.heading {display:flex;align-items:center;padding:0 5px;gap:8px;min-height:30px}
h1 {font-size:14px;font-weight:600;white-space:nowrap}
.host {min-width:0;flex:1;border-left:1px solid var(--border-strong);padding-left:12px;margin-left:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--text-secondary)}
.surface {border-radius:var(--radius-lg);border:1px solid var(--border-default);overflow:hidden;background:var(--workspace-bg)}
.panes {flex:1;display:grid;grid-template-columns:repeat(2,minmax(0,1fr));min-height:0}
.panes > :first-child {border-right:1px solid var(--border-default)}
.target {background:var(--field-bg);padding:9px 12px;border-radius:var(--radius-md);margin:10px 0;font-family:var(--font-mono);overflow-wrap:anywhere;white-space:pre-wrap;max-height:120px;overflow:auto}
@container (max-height: 450px) {
  .surface.transfers:not(.collapsed) {flex-basis:112px}
  .panes :deep(footer) {display:none}
}
</style>
