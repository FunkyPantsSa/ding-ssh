import {computed, onBeforeUnmount, ref, watch} from 'vue'
import {QueueFileTransfer, ControlFileTransfer, FileTransferQueue} from '../../../bindings/ding-ssh/internal/apphost/sftpservice'
import type {FileTransferRequest} from '../../../bindings/ding-ssh/internal/sshx/models'
import {t, errorText} from '../../i18n'
import {useToast} from '../../composables/useToast'
import {EventsOn} from '../../services/desktop'
import {skippedDetail} from '../../services/transfers'
import {onSftpTransfer} from '../../services/ssh'
import {useTransfersStore} from '../../stores/transfers'
import type {SFTPSkips, ServerSessionTab, TransferRecord} from '../../types'
import {childPath, parentPath, type Side} from './files'

export type Transfer = Omit<FileTransferRequest, 'id' | 'overwrite' | 'direction'> & {size: number; direction: TransferRecord['direction']}
export type QueueAction = 'retry' | 'discard' | 'forget' | 'pause' | 'resume' | 'cancel'
export interface Job extends Transfer, SFTPSkips {
  id: string
  overwrite: boolean
  state: string
  transferred: number
  scanning: boolean
  scanned: number
  error: string
  speed: number
  sampleTime: number
  sampleBytes: number
  busy: boolean
}

function pathOf(job: Transfer, side: Side) {
  return childPath(side === 'local' ? job.localDir : job.remoteDir, job.name)
}

// Go owns task ordering, lifecycle, interruption checkpoints and history.
// A view can be destroyed mid-transfer and reconnect using a single snapshot.
export function useTransferQueue(tab: ServerSessionTab, refresh: (side: Side, dir: string) => void) {
  const toast = useToast()
  const store = useTransfersStore()
  const jobs = ref<Job[]>([])
  const session = tab.sessionId
  const endpoint = JSON.stringify([tab.node.id, tab.user, tab.host, tab.node.port])
  const history = computed(() => store.records.filter(record => record.endpoint === endpoint))
  const showHistory = ref(false)
  const collapsed = ref(false)
  let disposed = false
  let reading = false
  let dirty = false
  async function sync() {
    if (disposed) return
    if (reading) { dirty = true; return }
    reading = true
    try {
      const list = await FileTransferQueue(session)
      if (disposed || dirty) return
      const before = new Map(jobs.value.map(job => [job.id, job]))
      jobs.value = list.map(task => {
        const prev = before.get(task.request.id)
        const direction = task.request.direction as Transfer['direction']
        const running = task.state === 'running' && prev?.state === 'running'
        return {
          ...task.request, direction, size: task.size, state: task.state, transferred: task.transferred,
          skipped: task.skipped, skippedExample: task.skippedExample,
          scanning: task.scanning, scanned: task.scanned, error: task.error, busy: false,
          sampleTime: running ? prev.sampleTime : Date.now(), sampleBytes: running ? prev.sampleBytes : task.transferred,
          speed: running ? prev.speed : 0,
        }
      })
    } catch (e) {
      if (!disposed && tab.status === 'connected') toast.error(t('无法读取传输队列'), errorText(e))
    } finally {
      reading = false
      if (dirty) {dirty = false; void sync()}
    }
  }
  const off = [
    EventsOn('sftp:queue:' + session, sync),
    EventsOn('sftp:queue-recovery', sync),
    EventsOn<string>('sftp:history-error:' + session, message => toast.error(t('无法更新传输历史'), message)),
    EventsOn<TransferRecord>('sftp:queue-done:' + session, record => {
      if (record.endpoint !== endpoint) return
      if (record.direction === 'upload') refresh('remote', parentPath(record.remotePath))
      else refresh('local', parentPath(record.localPath))
      if (record.status === 'error') toast.error(t('传输失败'), record.name + ' · ' + errorText(record.error), record.id)
      if (record.status === 'done' && record.skipped) {
        toast.show(t('已跳过 {0} 项', [record.skipped]), {detail: record.name + ' · ' + skippedDetail(record), duration: 10000, key: record.id})
      } else if (record.status === 'done' && jobs.value.length <= 1 && !showHistory.value) toast.success(t('传输完成'), record.name)
      void sync()
    }),
    onSftpTransfer(session, event => {
      const job = jobs.value.find(item => item.id === event.transferId)
      if (!job || event.sessionId !== session || job.state === 'interrupted') return
      job.transferred = event.transferred
      job.size = event.total
      job.skipped = event.skipped
      job.skippedExample = event.skippedExample
      job.scanning = !!event.scanning
      job.scanned = event.scanned ?? 0
      const elapsed = Date.now() - job.sampleTime
      if (elapsed >= 500 && job.state === 'running') {
        job.speed = Math.max(0, (job.transferred - job.sampleBytes) * 1000 / elapsed)
        job.sampleBytes = job.transferred
        job.sampleTime = Date.now()
      }
    }),
    watch(() => tab.status, status => {if (status === 'connected') void sync()}, {immediate: true}),
  ]
  window.addEventListener('focus', sync)
  onBeforeUnmount(() => {
    disposed = true
    off.forEach(dispose => dispose())
    window.removeEventListener('focus', sync)
  })

  function conflict(side: Side, path: string) {
    return jobs.value.some(job => {
      const active = pathOf(job, side)
      return active === path || active.startsWith(path + '/') || (job.isDir && path.startsWith(active + '/'))
    })
  }

  async function add(transfer: Transfer, overwrite = false) {
    if (conflict('local', pathOf(transfer, 'local')) || conflict('remote', pathOf(transfer, 'remote'))) {
      toast.error(t('该路径正在传输中'))
      return
    }
    const {size, ...request} = transfer
    try {
      await QueueFileTransfer(session, {...request, id: crypto.randomUUID(), overwrite}, size)
      showHistory.value = collapsed.value = false
      await sync()
    } catch (e) {
      toast.error(t('操作失败'), errorText(e))
    }
  }

  async function control(job: Job, action: QueueAction) {
    if (job.busy || job.state === 'cancelling') return
    job.busy = true
    try {
      await ControlFileTransfer(session, job.id, action)
      await sync()
    } catch (e) {
      toast.error(t('操作失败'), errorText(e))
    } finally {
      job.busy = false
    }
  }
  return {jobs, history, showHistory, collapsed, add, control, conflict}
}
