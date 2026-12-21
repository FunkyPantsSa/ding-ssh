<script setup lang="ts">
import {t} from '../i18n'
import {computed, ref} from 'vue'
import Icon from './Icon.vue'
import {isWebMode, logoutWeb} from '../services/web-runtime'
import {terminalAddress, terminalStatus, terminalStatusMark} from '../utils/terminal-groups'
import {getDisplayRect} from '../utils/dom'
import {useMenuPlacement} from '../composables/useMenuPlacement'
import type {SessionTab} from '../types'

const props = defineProps<{tab: SessionTab; level: number; measuring?: boolean; panelVisible?: boolean; panel?: string}>()
const emit = defineEmits<{command: []; togglePanel: [panel: 'sftp' | 'sysinfo']}>()
const tools = computed(() => [
  {id: 'command', label: t('查找'), icon: 'search'},
  ...(props.tab.kind === 'local' || props.tab.kind === 'serial' ? [] : [
    {id: 'sftp', label: 'SFTP', icon: 'folder'},
    {id: 'sysinfo', label: t('监控'), icon: 'activity'},
  ] as const),
] as const)
const address = computed(() => terminalAddress(props.tab))
const status = computed(() => terminalStatus(props.tab))
const host = computed(() => props.tab.kind === 'serial' ? props.tab.options.portName
  : props.tab.kind === 'local' ? address.value : props.tab.sshTarget?.host || props.tab.host)
const open = ref(false)
const infoTrigger = ref<HTMLElement>()
const {menuEl, menuStyle, place} = useMenuPlacement()

function dismissInfo(event: FocusEvent) {
  if (event.relatedTarget !== infoTrigger.value) open.value = false
}
function closeInfo() {
  open.value = false
  infoTrigger.value?.focus()
}
async function toggleInfo(event: MouseEvent) {
  open.value = !open.value
  if (!open.value) return
  const anchor = getDisplayRect(event.currentTarget as HTMLElement)
  await place(anchor.left, anchor.bottom + 4, {anchor})
  menuEl.value?.focus()
}

function onTool(id: string) {
  open.value = false
  if (id === 'command') emit('command')
  if (id === 'sftp' || id === 'sysinfo') emit('togglePanel', id)
}
</script>

<template>
  <div class="group-tools">
    <button ref="infoTrigger" type="button" class="group-tool group-target" :data-ui="measuring ? undefined : 'group-server-info'"
      :title="address + ' · ' + status" :aria-label="t('服务器信息') + ' · ' + address + ' · ' + status"
      :aria-expanded="!measuring ? open : undefined" @click="toggleInfo">
      <Icon name="server" :size="14" />
      <span v-if="level < 3" class="group-address">{{ level < 2 ? address : host }}</span>
      <span class="group-status" :data-status="tab.status" aria-hidden="true">{{ terminalStatusMark(tab.status) }}</span>
      <span v-if="level < 2">{{ status }}</span>
    </button>
    <button v-for="tool in tools" :key="tool.id" type="button" class="group-tool"
      :class="{active: panelVisible && panel === tool.id}" :data-ui="measuring ? undefined : tool.id === 'command' ? 'command-trigger' : 'group-tool-' + tool.id"
      :aria-label="tool.label" :title="tool.label" @click="onTool(tool.id)">
      <Icon :name="tool.icon" :size="15" />
      <span v-if="level === 0">{{ tool.label }}</span>
    </button>
    <button v-if="isWebMode()" type="button" class="group-tool" :data-ui="measuring ? undefined : 'web-logout'"
      :aria-label="t('退出登录')" :title="t('退出登录')" @click="logoutWeb">
      <Icon name="log-out" :size="15" />
      <span v-if="level === 0">{{ t('退出登录') }}</span>
    </button>
    <Teleport v-if="!measuring" to="body">
      <div v-if="open" ref="menuEl" class="menu-pop neo fixed group-info" :style="menuStyle" tabindex="-1"
        role="group" :aria-label="t('服务器信息')" @focusout="dismissInfo" @keydown.esc.stop="closeInfo">
        <strong>{{ tab.serverName }}</strong>
        <span>{{ address }}</span>
        <span>{{ status }}</span>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.group-tools { display:flex; align-items:center; white-space:nowrap; gap:2px; }
.group-tool { display:flex; align-items:center; gap:4px; min-width:26px; min-height:28px; padding:0 5px; border-radius:var(--radius-sm); color:var(--text-secondary); font-size:11px; white-space:nowrap; --wails-draggable:no-drag; }
.group-tool:hover, .group-tool.active { background:var(--hover-strong); color:var(--foreground); }
.group-target { gap:3px; }
.group-address { font-family:var(--font-mono); }
.group-status { font-size:10px; }
.group-status[data-status=connected] { color:var(--status-success); }
.group-status[data-status=connecting] { color:var(--warning); }
.group-status[data-status=error] { color:var(--destructive); }
.group-info { display:grid; gap:5px; padding:10px 12px; max-width:calc(100vw - 16px); overflow-wrap:anywhere; z-index:90; }
</style>
