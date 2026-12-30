<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, shallowRef, watch} from 'vue'
import {useToast} from '../../composables/useToast'
import {errorText, t} from '../../i18n'
import {TerminalDirectory} from '../../services/backend'
import {uploadBrowserFile} from '../../services/browser-files'
import {EventsOn} from '../../services/desktop'
import {sshService} from '../../services/ssh'
import {isWebMode} from '../../services/web-runtime'
import {useSettingsStore} from '../../stores/settings'
import type {ServerSessionTab} from '../../types'
import UploadOverwriteDialog from '../sftp/UploadOverwriteDialog.vue'
import {Button, Dialog} from '../ui'

const props = defineProps<{tab: ServerSessionTab}>()
const settings = useSettingsStore()
const toast = useToast()
// Native drops are broadcast across windows. The detached view can share a session ID with the main view.
const targetId = computed(() => (props.tab.attached ? 'detached-terminal-drop-' : 'terminal-drop-') + props.tab.clientId)
type Source = {name: string; file: File} | {name: string; localPath: string}
interface Upload {
  sessionId: string
  directory: string
  sources: Source[]
  generation: number
}
const overwrite = shallowRef<InstanceType<typeof UploadOverwriteDialog>>()
const pending = shallowRef<Upload>()
let generation = 0
let unsubscribe: (() => void) | undefined
function invalidate() {
  generation++
  overwrite.value?.cancel()
  pending.value = undefined
}
watch([() => props.tab.sessionId, () => props.tab.status, () => props.tab.createdAt, () => props.tab.connectionGeneration], () => {
  if (pending.value) toast.error(t('会话已变更，上传已停止'))
  invalidate()
}, {flush: 'sync'})
onBeforeUnmount(() => { invalidate(); unsubscribe?.() })

function fileNames(sources: Source[]) {
  return sources.map(source => source.name).join(t('、'))
}

async function prepare(sources: Source[]) {
  if (!sources.length) return
  const {sessionId, kind, status} = props.tab
  if (!sessionId || kind === 'local' || status !== 'connected') {
    toast.error(t('请将文件拖入已连接的 SSH 终端'))
    return
  }
  // Capture the pane and directory before showing the dialog, even if focus moves.
  const version = generation
  try {
    const directory = await TerminalDirectory(sessionId)
    if (version !== generation) {
      toast.error(t('会话已变更，上传已停止'))
      return
    }
    if (!directory.startsWith('/')) {
      toast.error(t('无法识别终端当前目录，请在 SFTP 面板选择目录上传'))
      return
    }
    const upload = {sessionId, directory, sources, generation: version}
    if (settings.confirmTerminalUpload) {
      if (pending.value) {
        toast.show(t('请先处理当前上传确认'))
        return
      }
      pending.value = upload
    } else {
      await send(upload)
    }
  } catch (error) {
    toast.error(t('上传失败'), errorText(error))
  }
}

async function send(upload: Upload) {
  pending.value = undefined
  const {sources, sessionId, directory} = upload
  toast.show(t('正在上传'), {detail: t('将 {0} 上传到 {1}', [fileNames(sources), directory])})
  for (const source of sources) {
    if (generation !== upload.generation) {
      toast.error(t('会话已变更，上传已停止'))
      break
    }
    const remotePath = directory.replace(/\/$/, '') + '/' + source.name
    try {
      const current = () => generation === upload.generation
      const expected = await overwrite.value!.check(sessionId, remotePath, current)
      if (expected === false || !current()) continue
      if ('file' in source) {
        await uploadBrowserFile(sessionId, remotePath, source.file, expected)
      } else {
        await sshService.sftpUpload(sessionId, source.localPath, remotePath, expected)
      }
      toast.success(t('上传完成'), remotePath, 'uploaded:' + sessionId + ':' + remotePath)
    } catch (error) {
      toast.error(t('上传失败'), remotePath + ' · ' + errorText(error), 'upload-error:' + sessionId + ':' + remotePath)
    }
  }
}

function browserDragOver(event: DragEvent) {
  if (event.dataTransfer?.types.includes('Files')) event.preventDefault()
}
function browserDrop(event: DragEvent) {
  const data = event.dataTransfer
  if (!data || !isWebMode() || !data.files.length) return
  event.preventDefault()
  if (Array.from(data.items ?? []).some(item => item.webkitGetAsEntry?.()?.isDirectory)) {
    toast.error(t('请拖入文件，文件夹可通过 SFTP 面板上传'))
    return
  }
  void prepare(Array.from(data.files, file => ({name: file.name, file})))
}
onMounted(() => {
  if (isWebMode()) return
  unsubscribe = EventsOn('sftp:files-dropped', ({target, paths}: {target: string; paths: string[]}) => {
    if (target !== targetId.value) return
    void prepare(paths.map(localPath => ({
      localPath,
      name: localPath.split(localPath.startsWith('/') ? '/' : /[\\/]/).pop() || localPath,
    })))
  })
})
</script>

<template>
  <div :id="targetId" data-file-drop-target class="absolute inset-0" @dragover="browserDragOver" @drop="browserDrop">
    <slot />
  </div>
  <UploadOverwriteDialog ref="overwrite" :server="tab.serverName || tab.host" />
  <Dialog :model-value="!!pending" :title="t('确认上传')" :width="460" initial-focus="[data-upload-cancel]" footer-navigation @update:model-value="pending = undefined">
    <div v-if="pending" class="space-y-2 text-sm break-words">
      <p>{{ t('将以下文件上传到远端目录 {0}？', [pending.directory]) }}</p>
      <ul class="max-h-48 overflow-auto"><li v-for="(source, index) in pending.sources" :key="index">{{ source.name }}</li></ul>
    </div>
    <template #footer>
      <Button variant="ghost" data-upload-cancel @click="pending = undefined">{{ t('取消') }}</Button>
      <Button @click="pending && send(pending)">{{ t('上传') }}</Button>
    </template>
  </Dialog>
</template>
