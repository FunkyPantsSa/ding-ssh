import {computed, onBeforeUnmount, reactive, ref} from 'vue'
import {TransferFiles, PauseFileTransfer} from '../../../bindings/ding-ssh/internal/apphost/sftpservice'
import type {FileTransferRequest} from '../../../bindings/ding-ssh/internal/sshx/models'
import {t, errorText} from '../../i18n'
import {useToast} from '../../composables/useToast'
import {onSftpTransfer, sshService} from '../../services/ssh'
import {useTransfersStore} from '../../stores/transfers'
import type {ServerSessionTab, TransferRecord} from '../../types'
import {childPath, type Side} from './files'

export type Transfer = Omit<FileTransferRequest, 'id' | 'overwrite' | 'direction'> & {size: number; direction: TransferRecord['direction']}
export interface Job extends Transfer {
  id: string
  overwrite: boolean
  startedAt: number
  state: 'waiting' | 'running' | 'paused' | 'cancelling'
  transferred: number
  speed: number
  sampleTime: number
  sampleBytes: number
  busy: boolean
}

function pathOf(job: Transfer, side: Side) {
  return childPath(side === 'local' ? job.localDir : job.remoteDir, job.name)
}

export function useTransferQueue(tab: ServerSessionTab, refresh: (side: Side, dir: string) => void) {
  const toast = useToast()
  const store = useTransfersStore()
  const jobs = ref<Job[]>([])
  const endpoint = JSON.stringify([tab.node.id, tab.user, tab.host, tab.node.port])
  const history = computed(() => store.records.filter(record => record.endpoint === endpoint))
  const showHistory = ref(false)
  const collapsed = ref(false)
  const off = onSftpTransfer(tab.sessionId, event => {
    const job = jobs.value.find(item => item.id === event.transferId)
    if (!job || event.sessionId !== tab.sessionId) return
    job.transferred = event.transferred
    job.size = event.total
    const elapsed = Date.now() - job.sampleTime
    if (elapsed >= 500 && job.state === 'running') {
      job.speed = Math.max(0, (job.transferred - job.sampleBytes) * 1000 / elapsed)
      job.sampleBytes = job.transferred
      job.sampleTime = Date.now()
    }
    // The final rename may still fail after the last progress event.
    // Only the RPC result commits a record to history.
  })
  onBeforeUnmount(off)

  function conflict(side: Side, path: string) {
    return jobs.value.some(job => {
      const active = pathOf(job, side)
      return active === path || active.startsWith(path + '/') || (job.isDir && path.startsWith(active + '/'))
    })
  }

  function finish(job: Job, status: TransferRecord['status'], error = '') {
    const finishedAt = Date.now()
    const startedAt = job.startedAt || finishedAt
    const durationMs = Math.max(1, finishedAt - startedAt)
    store.add({
      id: job.id, endpoint, direction: job.direction, name: job.name, isDir: job.isDir,
      size: job.size, transferred: job.transferred, startedAt, finishedAt, durationMs,
      avgBytesPerSec: job.transferred * 1000 / durationMs, serverName: tab.serverName, host: tab.host,
      remotePath: pathOf(job, 'remote'), localPath: pathOf(job, 'local'), status, error,
    })
    jobs.value = jobs.value.filter(item => item.id !== job.id)
    if (job.startedAt) {
      if (job.direction === 'upload') refresh('remote', job.remoteDir)
      else refresh('local', job.localDir)
    }
    if (status === 'error') toast.error(t('传输失败'), job.name + ' · ' + error, job.id)
    if (status === 'done' && !jobs.value.length && !showHistory.value) toast.success(t('传输完成'), job.name)
    pump()
  }

  async function run(job: Job) {
    job.sampleTime = job.startedAt = Date.now()
    try {
      const {id, direction, name, localDir, remoteDir, isDir, overwrite, expected} = job
      job.size = await TransferFiles(tab.sessionId, {id, direction, name, localDir, remoteDir, isDir, overwrite, expected})
      job.transferred = job.size
      finish(job, 'done')
    } catch (e) {
      const cancelled = job.state === 'cancelling'
      finish(job, cancelled ? 'cancelled' : 'error', cancelled ? '' : errorText(e))
    }
  }

  function pump() {
    const slots = 2 - jobs.value.filter(job => job.state !== 'waiting').length
    for (const job of jobs.value.filter(job => job.state === 'waiting').slice(0, slots)) {
      job.state = 'running'
      void run(job)
    }
  }

  function add(transfer: Transfer, overwrite = false) {
    if (conflict('local', pathOf(transfer, 'local')) || conflict('remote', pathOf(transfer, 'remote'))) {
      toast.error(t('该路径正在传输中'))
      return
    }
    const job = reactive<Job>({
      ...transfer, id: crypto.randomUUID(), overwrite, state: 'waiting', startedAt: 0,
      transferred: 0, speed: 0, sampleTime: 0, sampleBytes: 0, busy: false,
    })
    jobs.value.push(job)
    showHistory.value = collapsed.value = false
    pump()
  }

  async function control(job: Job, cancel: boolean) {
    if (job.busy || job.state === 'cancelling') return
    if (job.state === 'waiting') {
      if (cancel) finish(job, 'cancelled')
      return
    }
    const previous = job.state
    job.busy = true
    try {
      if (cancel) {
        job.state = 'cancelling'
        await sshService.sftpCancelTransfer(tab.sessionId, job.direction, '@id:' + job.id)
      } else {
        const pause = previous !== 'paused'
        await PauseFileTransfer(tab.sessionId, job.id, pause)
        job.state = pause ? 'paused' : 'running'
        job.sampleTime = Date.now()
        job.sampleBytes = job.transferred
        job.speed = 0
      }
    } catch (e) {
      job.state = previous
      if (jobs.value.includes(job)) toast.error(t('操作失败'), errorText(e))
    } finally {
      job.busy = false
    }
  }

  return {jobs, history, showHistory, collapsed, add, control, conflict}
}
