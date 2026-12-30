<script setup lang="ts">
import {computed, ref} from 'vue'
import {Download, Upload} from 'lucide-vue-next'
import {errorText, t} from '../../i18n'
import {skippedDetail} from '../../services/transfers'
import type {TransferRecord} from '../../types'
import Icon from '../Icon.vue'
import {Button, Dialog} from '../ui'
import {bytes, childPath, dateTime, parentPath} from './files'
import type {Job, QueueAction} from './useTransferQueue'

const props = defineProps<{jobs: Job[]; history: TransferRecord[]; connected: boolean}>()
const historyVisible = defineModel<boolean>('historyVisible')
const collapsed = defineModel<boolean>('collapsed')
const emit = defineEmits<{control: [job: Job, action: QueueAction]; retry: [record: TransferRecord]; reveal: [record: TransferRecord]}>()
type RecoveryAction = 'retry' | 'discard' | 'forget'
const recovery = ref<{job: Job; action: RecoveryAction}>()
const recoveryTitle = computed(() => recovery.value?.action === 'forget' ? t('仅移除任务记录')
  : recovery.value?.action === 'discard' ? t('清理断点') : t('恢复传输'))
function confirmRecovery() {
  if (!recovery.value) return
  const {job, action} = recovery.value
  const current = props.jobs.find(item => item.id === job.id && item.state === 'interrupted')
  recovery.value = undefined
  if (current && (props.connected || action === 'forget')) emit('control', current, action)
}
const rates = computed(() => {
  const result = {upload: 0, download: 0}
  for (const job of props.jobs) if (job.state === 'running') result[job.direction] += job.speed
  return result
})
function percent(job: Job) {
  return job.size ? Math.min(100, Math.floor(job.transferred * 100 / job.size)) : 0
}
function remaining(job: Job) {
  if (job.state === 'interrupted') return t('已中断')
  if (job.state === 'waiting') return t('等待中')
  if (job.state === 'paused') return t('已暂停')
  if (job.state === 'cancelling') return t('取消中…')
  if (job.scanning) return t('扫描中')
  if (!job.speed) return '—'
  const seconds = Math.ceil((job.size - job.transferred) / job.speed)
  return seconds > 60 ? Math.ceil(seconds / 60) + ' min' : Math.max(seconds, 0) + ' s'
}
function destination(record: TransferRecord) {
  return parentPath(record.direction === 'upload' ? record.remotePath : record.localPath)
}
</script>

<template>
  <section class="transfers" :class="{collapsed}" :aria-label="t('文件传输')">
    <header>
      <button :aria-pressed="!historyVisible" @click="historyVisible = false; collapsed = false">
        {{ t('传输队列') }} <span>{{ jobs.length }}</span>
      </button>
      <button :aria-pressed="historyVisible" @click="historyVisible = true; collapsed = false">
        {{ t('传输历史') }} <span>{{ history.length }}</span>
      </button>
      <div class="rates">
        <Upload :size="13" /> {{ bytes(rates.upload) }}/s
        <Download :size="13" /> {{ bytes(rates.download) }}/s
      </div>
      <Button variant="ghost" size="icon" :aria-label="collapsed ? t('展开') : t('收起')" @click="collapsed = !collapsed">
        <Icon name="chevron-down" :class="{flip: collapsed}" />
      </Button>
    </header>
    <div v-if="!collapsed && !historyVisible" class="body">
      <div v-if="!jobs.length" class="empty"><Icon name="columns" :size="19" />{{ t('选择文件上传或下载，也可以在两栏之间拖放') }}</div>
      <template v-else>
        <div class="row queue labels">
          <span>{{ t('文件名') }}</span><span>{{ t('方向') }}</span><span>{{ t('进度') }}</span>
          <span class="amount">{{ t('已传输 / 总大小') }}</span><span>{{ t('速度') }}</span>
          <span>{{ t('剩余时间') }}</span><span>{{ t('操作') }}</span>
        </div>
        <div v-for="job in jobs" :key="job.id" class="row queue">
          <span class="name" :title="job.error ? errorText(job.error) : skippedDetail(job) || job.name"><Icon :name="job.isDir ? 'folder' : 'file'" :size="14" /><span>{{ job.name }}</span></span>
          <span class="direction">{{ job.direction === 'upload' ? '↑ ' + t('上传') : '↓ ' + t('下载') }}</span>
          <span class="percent">
            <span v-if="job.scanning">{{ t('已扫描 {0} 项', [job.scanned]) }}</span>
            <template v-else>
            <progress :value="job.size ? percent(job) : undefined" max="100" :aria-label="job.name" />
            {{ job.size ? percent(job) + '%' : '—' }}
            </template>
          </span>
          <span class="amount">{{ bytes(job.transferred) }} / {{ bytes(job.size) }}</span>
          <span>{{ job.speed ? bytes(job.speed) + '/s' : '—' }}</span><span>{{ remaining(job) }}</span>
          <div v-if="job.state === 'interrupted'" class="actions">
            <Button variant="ghost" size="icon" :title="t('恢复传输')" :aria-label="t('恢复传输')" :disabled="job.busy || !connected"
              @click="recovery = {job, action: 'retry'}"><Icon name="play" :size="14" /></Button>
            <Button variant="ghost" size="icon" :title="t('清理断点')" :aria-label="t('清理断点')" :disabled="job.busy || !connected"
              @click="recovery = {job, action: 'discard'}"><Icon name="close" :size="15" /></Button>
            <Button variant="ghost" size="icon" :title="t('仅移除任务记录')" :aria-label="t('仅移除任务记录')" :disabled="job.busy"
              @click="recovery = {job, action: 'forget'}"><Icon name="minus" :size="15" /></Button>
          </div>
          <div v-else class="actions">
            <Button variant="ghost" size="icon" :aria-label="job.state === 'paused' ? t('继续') : t('暂停')"
              :disabled="job.busy || job.state === 'waiting' || job.state === 'cancelling'" @click="$emit('control', job, job.state === 'paused' ? 'resume' : 'pause')">
              <Icon :name="job.state === 'paused' ? 'play' : 'pause'" :size="14" />
            </Button>
            <Button variant="ghost" size="icon" :aria-label="t('取消传输')" :disabled="job.busy || job.state === 'cancelling'"
              @click="$emit('control', job, 'cancel')"><Icon name="close" :size="15" /></Button>
          </div>
        </div>
      </template>
    </div>
    <div v-else-if="!collapsed" class="body">
      <div v-if="!history.length" class="empty"><Icon name="history" />{{ t('暂无传输记录') }}</div>
      <template v-else>
        <div class="row history labels">
          <span>{{ t('文件名') }}</span><span>{{ t('方向') }}</span><span>{{ t('目标目录') }}</span><span>{{ t('大小') }}</span>
          <span class="date">{{ t('结束时间') }}</span><span>{{ t('状态') }}</span><span>{{ t('操作') }}</span>
        </div>
        <div v-for="item in history" :key="item.id" class="row history" :title="item.error || skippedDetail(item) || item.name">
          <span class="name"><Icon :name="item.isDir ? 'folder' : 'file'" :size="14" /><span>{{ item.name }}</span></span>
          <span class="direction">{{ item.direction === 'upload' ? '↑ ' + t('上传') : '↓ ' + t('下载') }}</span>
          <span :title="destination(item)">{{ destination(item) }}</span><span>{{ bytes(item.size) }}</span>
          <span class="date">{{ dateTime(item.finishedAt) }}</span>
          <span v-if="item.status === 'done' && item.skipped" class="skipped" :title="skippedDetail(item)">{{ t('已跳过 {0} 项', [item.skipped]) }}</span>
          <span v-else :class="item.status">{{ item.status === 'done' ? t('完成') : item.status === 'error' ? t('失败') : t('已取消') }}</span>
          <div class="actions">
            <Button v-if="item.status === 'done'" variant="ghost" size="icon" :title="t('打开目标目录')" :aria-label="t('打开目标目录')"
              :disabled="item.direction === 'upload' && !connected" @click="$emit('reveal', item)"><Icon name="folder-open" /></Button>
            <Button v-else variant="ghost" size="icon" :disabled="!connected" :title="t('重试')" :aria-label="t('重试')"
              @click="$emit('retry', item)"><Icon name="refresh" :size="14" /></Button>
          </div>
        </div>
      </template>
    </div>
    <Dialog :model-value="!!recovery" :width="450" @close="recovery = undefined"
      initial-focus="[data-recovery-cancel]" :title="recoveryTitle">
      <template v-if="recovery">
        <p class="break-all">{{ t('本机') }} · {{ childPath(recovery.job.localDir, recovery.job.name) }}</p>
        <p class="break-all">{{ t('远端') }} · {{ childPath(recovery.job.remoteDir, recovery.job.name) }}</p>
        <p v-if="recovery.job.error" class="text-[var(--status-error)] break-all my-2">{{ errorText(recovery.job.error) }}</p>
        <p v-if="recovery.action === 'forget'">{{ t('仅移除任务记录并释放路径，保留所有文件和临时文件。移除后无法继续此任务。') }}</p>
        <p v-else>{{ recovery.action === 'discard' ? t('将删除此任务的临时文件并移除断点，原目标保持不变。') : t('将校验服务器、源文件和临时文件。校验通过后继续传输，未开始的任务会从头传输。') }}</p>
      </template>
      <template #footer>
        <Button variant="ghost" data-recovery-cancel @click="recovery = undefined">{{ t('取消') }}</Button>
        <Button :variant="recovery?.action === 'retry' ? 'primary' : 'danger'" :disabled="!connected && recovery?.action !== 'forget'" @click="confirmRecovery">
          {{ recoveryTitle }}
        </Button>
      </template>
    </Dialog>
  </section>
</template>

<style scoped>
.transfers {display:flex;flex-direction:column;container-type:inline-size;min-height:0;flex:0 0 clamp(130px,30%,270px)}
.transfers.collapsed {flex-basis:43px}
header,header>button,.rates,.name,.percent,.actions,.empty {display:flex;align-items:center;gap:6px}
header {flex-shrink:0;height:41px;gap:18px;padding:0 13px;border-bottom:1px solid var(--border-default)}
header>button {height:100%;font-weight:550;font-size:12px;color:var(--text-muted);white-space:nowrap}
header>button[aria-pressed=true] {color:var(--accent-bg);box-shadow:inset 0 -2px var(--accent-bg)}
header span {border-radius:var(--radius-pill);font-size:11px;padding:0 6px;background:var(--interactive-hover-bg)}
header>button[aria-pressed=true] span {background:var(--accent-weak-bg)}
.rates {margin-left:auto;font-size:11px;color:var(--text-secondary);font-variant-numeric:tabular-nums}
.rates svg {margin-left:10px;color:var(--accent-bg)}
.flip {transform:rotate(180deg)}
.body {overflow:auto;min-height:0;flex:1}
.empty {height:100%;justify-content:center;gap:10px;color:var(--text-muted);font-size:12px}
.row {display:grid;align-items:center;gap:12px;padding-inline:14px;font-size:12px;min-height:37px;border-bottom:1px solid var(--border-subtle);font-variant-numeric:tabular-nums;color:var(--text-secondary)}
.queue {grid-template-columns:minmax(0,1.3fr) 66px minmax(100px,1fr) 148px 90px 74px 90px}
.history {grid-template-columns:minmax(0,1.25fr) 66px minmax(0,1fr) 85px 122px 94px 56px}
.labels {position:sticky;top:0;background:var(--toolbar-bg);min-height:30px;font-size:11px;color:var(--text-muted);z-index:1}
.labels span:last-child {text-align:center}
.row span {overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.name {color:var(--text-primary)}
.skipped {color:var(--warning)}
.done {color:var(--status-success)}
.error {color:var(--status-error)}
.direction {color:var(--accent-bg)}
.actions {justify-content:center;gap:2px}
.actions .ui-button {width:27px;height:26px}
.percent {justify-content:space-between;gap:8px;font-size:11px}
progress {width:calc(100% - 40px);height:6px;appearance:none;border:none;border-radius:var(--radius-pill);overflow:hidden;background:var(--border-default);accent-color:var(--accent-bg)}
progress::-webkit-progress-bar {background:var(--border-default)}
progress::-webkit-progress-value {background:var(--accent-bg);border-radius:var(--radius-pill)}
@container (max-width: 820px) {
  .row {gap:6px;padding-inline:10px;font-size:11px}
  .queue {grid-template-columns:minmax(0,1fr) 55px minmax(80px,1fr) 74px 55px 90px}
  .history {grid-template-columns:minmax(0,1fr) 55px minmax(0,1fr) 68px 82px 50px}
  .amount,.date {display:none}
}
</style>
