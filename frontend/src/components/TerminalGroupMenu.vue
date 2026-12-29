<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch} from 'vue'
import {t, errorText} from '../i18n'
import {useMenuKeyboard} from '../composables/useMenuKeyboard'
import {useMenuPlacement} from '../composables/useMenuPlacement'
import {useToast} from '../composables/useToast'
import {OpenSFTPWindow, OpenTerminalWindow} from '../services/backend'
import {isWebMode} from '../services/web-runtime'
import {useServersStore} from '../stores/servers'
import {useSessionsStore} from '../stores/sessions'
import {useUIStore} from '../stores/ui'
import {copyText} from '../utils/clipboard'
import {TAB_CONTEXT_MENU_REQUEST, TERMINAL_GROUP_MENU_REQUEST, type TabContextMenuRequest, type TerminalGroupMenuRequest} from '../utils/tab-context-menu'
import {terminalAddress, terminalGroupKey, terminalName, terminalStatus} from '../utils/terminal-groups'
import type {SessionTab, SplitDirection} from '../types'
import RecordingActions from './recording/RecordingActions.vue'
import {Button, Dialog} from './ui'

const emit = defineEmits<{rename: [id: string]}>()
const sessions = useSessionsStore()
const servers = useServersStore()
const ui = useUIStore()
const toast = useToast()
const {menuEl, menuStyle, place} = useMenuPlacement()
const context = shallowRef<TabContextMenuRequest | TerminalGroupMenuRequest>()
const memberId = ref('')
const stage = ref<'options' | 'split' | 'member' | 'issues'>('options')
const anchorId = ref('')
const trigger = computed(() => context.value?.trigger)
const member = computed(() => sessions.tabs.find(tab => tab.clientId === memberId.value))
const group = computed(() => {
  const request = context.value
  if (!request) return
  const key = 'key' in request ? request.key : member.value && terminalGroupKey(member.value)
  return sessions.groups.find(group => group.key === key)
})
const groupScope = ref(false)
const members = computed(() => {
  const tabs = group.value?.tabs ?? []
  return context.value && 'split' in context.value && context.value.split
    ? tabs.filter(tab => sessions.leafByTabId(tab.clientId)) : tabs
})
const issues = computed(() => members.value.filter(tab => ['closed', 'disconnected', 'error'].includes(tab.status)))
const anchorCandidates = computed(() => group.value?.tabs.filter(tab => sessions.canGroupSplit(memberId.value, tab.clientId)) ?? [])
const directionOptions = [
  {direction:'left', text:'放到左侧'}, {direction:'right', text:'放到右侧'},
  {direction:'up', text:'放到上方'}, {direction:'down', text:'放到下方'},
] as const
const pending = ref<{kind: 'split'; memberId: string; anchor: string; direction: SplitDirection} |
  {kind: 'connect'; memberId: string; key: string; address: string} | null>(null)
const confirming = computed({get: () => !!pending.value, set: (open: boolean) => { if (!open) pending.value = null }})
const {onKeydown, focusAt} = useMenuKeyboard(menuEl, close, {initialFocus: false, trigger: () => trigger.value})

function close() {
  context.value = undefined
  memberId.value = ''
}

async function open(request: TabContextMenuRequest | TerminalGroupMenuRequest) {
  context.value = request
  stage.value = 'issues' in request && request.issues ? 'issues' : 'options'
  anchorId.value = ''
  groupScope.value = 'key' in request
  memberId.value = 'clientId' in request ? request.clientId :
    (members.value.find(tab => tab.clientId === sessions.groupFocus[request.key]) ?? members.value[0])?.clientId ?? ''
  if (!group.value || !memberId.value) { close(); return }
  await place(request.x, request.y)
  await nextTick()
  focusAt(0)
}
const onTabRequest = (event: Event) => void open((event as CustomEvent<TabContextMenuRequest>).detail)
const onGroupRequest = (event: Event) => void open((event as CustomEvent<TerminalGroupMenuRequest>).detail)
function outside(event: PointerEvent) {
  if (context.value && event.target instanceof Node && !menuEl.value?.contains(event.target)) close()
}
onMounted(() => {
  window.addEventListener(TAB_CONTEXT_MENU_REQUEST, onTabRequest)
  window.addEventListener(TERMINAL_GROUP_MENU_REQUEST, onGroupRequest)
  document.addEventListener('pointerdown', outside)
})
onBeforeUnmount(() => {
  window.removeEventListener(TAB_CONTEXT_MENU_REQUEST, onTabRequest)
  window.removeEventListener(TERMINAL_GROUP_MENU_REQUEST, onGroupRequest)
  document.removeEventListener('pointerdown', outside)
})
watch([members, member], ([tabs, currentMember]) => {
  if (context.value && (!currentMember || !tabs.includes(currentMember))) close()
})

async function showStage(value: typeof stage.value) {
  stage.value = value
  await nextTick()
  if (context.value) await place(context.value.x, context.value.y)
  focusAt(0)
}
function chooseMember(tab: SessionTab) {
  groupScope.value = false
  memberId.value = tab.clientId
  void showStage('options')
}
function selectMember() {
  if (!member.value) return
  ui.showWorkspace()
  sessions.activateTab(member.value.clientId)
  close()
}
function addTerminal(id: string, confirmedKey?: string) {
  const source = sessions.tabs.find(tab => tab.clientId === id)
  if (!source) return
  close()
  if (source.kind === 'serial') {
    ui.requestSerialParameters(source, 'duplicate')
    return
  }
  if (source.kind === 'local') {
    sessions.openLocalTab()
    return
  }
  const node = servers.servers.find(server => server.id === source.node.id) ?? source.node
  const target = sessions.targetFor(node, source.sshTarget?.scopeId ?? source.clientId)
  if (source.sshTarget && source.sshTarget.key !== target.key && confirmedKey !== target.key) {
    pending.value = {kind:'connect', memberId: id, key: target.key, address: terminalAddress({...source, sshTarget: target})}
    return
  }
  sessions.openTab(node, true, target)
}
function openSplitOptions() {
  const candidates = anchorCandidates.value
  anchorId.value = candidates.find(tab => tab.clientId === sessions.activeId)?.clientId ?? ''
  if (!anchorId.value && candidates.length === 1) anchorId.value = candidates[0]!.clientId
  void showStage('split')
}
function placeSplit(direction: SplitDirection) {
  const source = memberId.value
  const anchor = anchorId.value
  if (!sessions.canGroupSplit(source, anchor)) return
  const replace = !!sessions.panes && !sessions.leafByTabId(anchor)
  if (!sessions.planSplit(source, anchor, direction, false, replace)) {
    sessions.splitNotice++
    close()
    return
  }
  close()
  if (replace) pending.value = {kind:'split', memberId: source, anchor, direction}
  else if (sessions.mergeTabsForSplit(source, anchor, direction)) ui.showWorkspace()
}
function confirm() {
  const request = pending.value
  pending.value = null
  if (request?.kind === 'connect') addTerminal(request.memberId, request.key)
  if (request?.kind === 'split' && sessions.canGroupSplit(request.memberId, request.anchor) &&
    sessions.mergeTabsForSplit(request.memberId, request.anchor, request.direction, !!sessions.panes && !sessions.leafByTabId(request.anchor))) ui.showWorkspace()
}
const groupIsSplit = computed(() => group.value?.tabs.some(tab => sessions.leafByTabId(tab.clientId)))
const canEdit = computed(() => {
  const tab = member.value
  return tab && (tab.kind === 'serial' || (tab.kind !== 'local' && servers.servers.some(node => node.id === tab.node.id)))
})
function edit() {
  const tab = member.value
  if (!tab || !canEdit.value) return
  close()
  if (tab.kind === 'serial') ui.requestSerialParameters(tab, 'modify')
  else { ui.showServers(); ui.requestEditServer(tab.node.id) }
}
function rename() {
  const tab = member.value
  if (!tab) return
  if (tab.clientId !== sessions.activeId && group.value?.key !== sessions.activeGroup?.key) sessions.activateTab(tab.clientId)
  ui.showWorkspace()
  emit('rename', tab.clientId)
  close()
}
function reconnect() {
  const id = member.value?.clientId
  if (!id) return
  close()
  window.dispatchEvent(new CustomEvent('terminal:reconnect-active', {detail: id}))
}
function openWindow(sftp = false) {
  const tab = member.value
  if (!tab || tab.kind === 'serial' || tab.status !== 'connected' || !tab.sessionId) return
  close()
  void (sftp ? OpenSFTPWindow(tab.sessionId, tab.serverName + ' · SFTP') : OpenTerminalWindow(tab.sessionId, tab.serverName))
    .catch(error => toast.error(errorText(error)))
}
function copyAddress() {
  const tab = member.value
  if (!tab) return
  close()
  void copyText(terminalAddress(tab)).catch(error => toast.error(errorText(error)))
}
function closeScope(scope: 'member' | 'others' | 'group' | 'all') {
  const target = group.value
  if (!target || ((scope === 'member' || scope === 'others') && !member.value)) return
  const id = memberId.value
  close()
  if (scope === 'member') { sessions.closeTab(id); return }
  const ids = scope === 'all' ? sessions.tabs.map(tab => tab.clientId)
    : target.tabs.filter(tab => scope !== 'others' || tab.clientId !== id).map(tab => tab.clientId)
  const name = scope === 'all' || (scope === 'group' && sessions.groups.length === 1) ? t('所有连接') : target.name
  if (scope === 'group' || scope === 'all') void sessions.closeTerminalGroup(ids, name)
  else sessions.closeTabs(ids, false, [name])
}

defineExpose({addTerminal, requestSplit: (memberId: string, anchor: string, direction: SplitDirection) => {
  pending.value = {kind:'split', memberId, anchor, direction}
}})
</script>

<template>
  <Teleport to="body">
    <div v-if="context && group" ref="menuEl" class="menu-pop neo fixed group-menu" role="menu"
      data-ui="group-terminal-menu" :aria-label="group.name" :style="menuStyle" @keydown="onKeydown">
      <div class="group-menu-heading" role="presentation">{{ group.name }} · {{ group.tabs.length }}<span v-if="member"> · {{ terminalName(member) }}</span></div>
      <template v-if="stage === 'split'">
        <button type="button" role="menuitem" @click="showStage('options')">{{ t('返回') }}</button>
        <button v-for="tab in anchorCandidates" :key="tab.clientId" type="button" role="menuitemradio"
          :aria-checked="anchorId === tab.clientId" @click="anchorId = tab.clientId">
          {{ terminalName(tab) }} · {{ t('终端 {0}', [tab.terminalNumber ?? 1]) }} {{ anchorId === tab.clientId ? '✓' : '' }}
        </button>
        <div role="separator" class="group-menu-separator" />
        <button v-for="option in directionOptions" :key="option.direction" type="button" role="menuitem"
          :disabled="!anchorId" @click="placeSplit(option.direction)">{{ t(option.text) }}</button>
      </template>
      <template v-else-if="stage === 'member' || stage === 'issues'">
        <button type="button" role="menuitem" @click="showStage('options')">{{ t('返回') }}</button>
        <button v-for="tab in stage === 'issues' ? issues : members" :key="tab.clientId" type="button" role="menuitem" @click="chooseMember(tab)">
          {{ terminalName(tab) }} · {{ t('终端 {0}', [tab.terminalNumber ?? 1]) }} · {{ terminalStatus(tab) }}
        </button>
      </template>
      <template v-else>
        <RecordingActions workspace :tabs="groupScope || !member ? members : [member]" menu-role @done="close" />
        <button type="button" role="menuitem" @click="addTerminal((member ?? group.tabs[0]!).clientId)">{{ t('新建终端') }}</button>
        <button v-if="members.length > 1" type="button" role="menuitem" @click="showStage('member')">{{ t('选择组内终端') }}</button>
        <button v-if="issues.length && groupScope" type="button" role="menuitem" @click="showStage('issues')">{{ t('查看异常终端（{0}）', [issues.length]) }}</button>
        <template v-if="member">
          <button type="button" role="menuitem" @click="selectMember">{{ t('切换会话') }}</button>
          <button type="button" role="menuitem" @click="rename">{{ t('重命名') }}</button>
          <button type="button" role="menuitem" :disabled="!anchorCandidates.length" @click="openSplitOptions">{{ t('移动到分屏位置') }}</button>
          <button type="button" role="menuitem" :disabled="!sessions.leafByTabId(member.clientId)" @click="sessions.detachTabFromSplit(member.clientId); close()">{{ t('移出分屏 · 保留终端') }}</button>
          <button type="button" role="menuitem" @click="copyAddress">{{ t('复制地址') }}</button>
          <button type="button" role="menuitem" :disabled="!canEdit" @click="edit">{{ t('编辑连接配置') }}</button>
          <button type="button" role="menuitem" :disabled="member.status === 'connecting'" @click="reconnect">{{ t('重新连接') }}</button>
          <button v-if="!isWebMode() && member.kind !== 'serial'" type="button" role="menuitem" :disabled="member.status !== 'connected'" @click="openWindow()">{{ t('独立窗口终端') }}</button>
          <button v-if="!isWebMode() && member.kind !== 'serial' && member.kind !== 'local'" type="button" role="menuitem" :disabled="member.status !== 'connected'" @click="openWindow(true)">{{ t('独立窗口 SFTP') }}</button>
        </template>
        <button type="button" role="menuitem" :disabled="!groupIsSplit" @click="sessions.cancelSplit(); close()">{{ t('取消整个分屏（保留终端）') }}</button>
        <div role="separator" class="group-menu-separator" />
        <button v-if="'split' in context && context.split" type="button" role="menuitem" class="group-menu-danger" @click="sessions.closeSplitGroup(); close()">{{ t('关闭分屏组') }}</button>
        <button v-if="member && sessions.tabs.length > 1" type="button" role="menuitem" class="group-menu-danger" @click="closeScope('member')">{{ t('关闭当前终端') }}</button>
        <button v-if="member" type="button" role="menuitem" class="group-menu-danger" :disabled="group.tabs.length < 2" @click="closeScope('others')">{{ t('关闭本组其他终端（{0}）', [group.tabs.length - 1]) }}</button>
        <button v-if="sessions.groups.length > 1 && (group.tabs.length > 1 || !member)" type="button" role="menuitem" class="group-menu-danger" @click="closeScope('group')">{{ t('关闭本组全部终端（{0}）', [group.tabs.length]) }}</button>
        <div role="separator" class="group-menu-separator" />
        <button type="button" role="menuitem" class="group-menu-danger" @click="closeScope('all')">{{ t('关闭所有终端（{0}）', [sessions.tabs.length]) }}</button>
      </template>
    </div>
  </Teleport>

  <Dialog v-model="confirming" :title="pending?.kind === 'connect' ? t('连接目标已更改') : t('已有分屏布局')"
    :width="440" initial-focus="[data-keep-layout]" footer-navigation>
    <p>{{ pending?.kind === 'connect' ? t('此配置现在连接到 {0}，是否继续新建终端？', [pending.address]) : t('当前工作区已有分屏。重新排列会解除现有布局，所有终端仍保持打开。') }}</p>
    <template #footer>
      <Button data-keep-layout variant="ghost" @click="confirming = false">{{ pending?.kind === 'connect' ? t('取消') : t('保留原布局') }}</Button>
      <Button variant="primary" @click="confirm">{{ pending?.kind === 'connect' ? t('新建终端') : t('解除原分屏并重新排列') }}</Button>
    </template>
  </Dialog>
</template>

<style scoped>
.group-menu { z-index:85; min-width:230px; max-width:min(370px, calc(100vw - 16px)); max-height:calc(100vh - 16px); overflow:auto; }
.group-menu-heading { padding:6px 8px; color:var(--text-muted); overflow-wrap:anywhere; }
.group-menu > button { display:block; width:100%; text-align:left; padding:4px 8px; white-space:normal; }
.group-menu > button:not(:disabled):is(:hover, :focus-visible) { background:var(--hover-strong); }
.group-menu > button:disabled { opacity:.5; }
.group-menu-danger { color:var(--destructive); }
.group-menu-separator { border-top:1px solid var(--line); margin:3px 0; }
</style>
