<script setup lang="ts">
import {onBeforeUnmount, shallowRef} from 'vue'
import {t} from '../../i18n'
import {sshService} from '../../services/ssh'
import {Button, Dialog} from '../ui'

defineProps<{server: string}>()
const pending = shallowRef<{path: string; resolve: (confirmed: boolean) => void}>()
function finish(confirmed = false) {
  pending.value?.resolve(confirmed)
  pending.value = undefined
}
onBeforeUnmount(() => finish())

// null means create exclusively. false means the batch must skip this item.
async function check(session: string, path: string, current: () => boolean, folder = false) {
  const entry = await sshService.sftpUploadTarget(session, path)
  if (!current()) return false
  if (!entry) return null
  if (entry.isDir || folder) throw new Error(t('存在同名文件夹或类型冲突，请更换目标目录'))
  if (pending.value) throw new Error(t('请先处理当前上传确认'))
  const confirmed = await new Promise<boolean>(resolve => { pending.value = {path, resolve} })
  return confirmed && current() ? entry : false
}
defineExpose({check, cancel: () => finish()})
</script>

<template>
  <Dialog :model-value="!!pending" :title="t('确认覆盖')" :width="460"
    initial-focus="[data-upload-skip]" footer-navigation @close="finish()">
    <p>{{ t('目标已存在同名文件，是否覆盖？') }}</p>
    <p class="mt-2 break-all text-xs text-mist">{{ server }} · {{ pending?.path }}</p>
    <template #footer>
      <Button variant="ghost" data-upload-skip @click="finish()">{{ t('取消') }}</Button>
      <Button variant="danger" data-upload-replace @click="finish(true)">{{ t('覆盖') }}</Button>
    </template>
  </Dialog>
</template>
