import {mount, flushPromises} from '@vue/test-utils'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {createPinia, setActivePinia} from 'pinia'
import type {ServerSessionTab, SFTPTransferEvent, TransferRecord} from '../../types'
import type {FileTransferRequest} from '../../../bindings/ding-ssh/internal/sshx/models'
import {useSessionsStore} from '../../stores/sessions'
import {useTransfersStore} from '../../stores/transfers'
import {breadcrumbs, parentPath} from './files'
import SftpWindow from './SftpWindow.vue'

const mocks = vi.hoisted(() => ({
  list: vi.fn(), change: vi.fn(), remote: vi.fn(), remove: vi.fn(), mkdir: vi.fn(),
  control: vi.fn(), transfer: vi.fn(), focus: vi.fn(), snapshot: vi.fn(), history: vi.fn(),
  events: new Map<string, (data?: unknown) => void>(),
  progress: undefined as undefined | ((event: SFTPTransferEvent) => void),
}))
vi.mock('../../../bindings/ding-ssh/internal/apphost/sftpservice', () => ({
  ListLocalDirectory: mocks.list, ChangeLocalEntry: mocks.change, FocusWorkspace: mocks.focus,
  QueueFileTransfer: mocks.transfer, ControlFileTransfer: mocks.control, FileTransferQueue: mocks.snapshot,
  TransferHistory: mocks.history, UpdateTransferHistory: vi.fn(),
}))
vi.mock('../../services/backend', () => ({TerminalDirectory: async () => '/srv/test'}))
vi.mock('../../services/desktop-environment', () => ({isDesktop: () => true}))
vi.mock('../../services/desktop', () => ({
  EventsOn: (name: string, handler: (data?: unknown) => void) => {
    mocks.events.set(name, handler)
    return () => mocks.events.delete(name)
  },
}))
vi.mock('../../services/ssh', () => ({
  onSessionStatus: () => () => {},
  onSftpDirUpdated: () => () => {},
  onSftpTransfer: (_: string, fn: typeof mocks.progress) => {
    mocks.progress = fn
    return () => { mocks.progress = undefined }
  },
  sshService: {sftpList: mocks.remote, sftpRemove: mocks.remove, sftpMkdir: mocks.mkdir},
}))

type Request = FileTransferRequest & {direction: TransferRecord['direction']}
function task(request: Request, size: number) {
  return {request, size, state: 'running', transferred: 0, scanning: false, scanned: 0, error: ''}
}
// These snapshots outlive each mounted window, like the host queue and history.
let tasks: ReturnType<typeof task>[]
let records: TransferRecord[]
let stopHistory: (() => void) | undefined
function finish(job: ReturnType<typeof task>, status: 'done' | 'cancelled' = 'done', skipped = 0) {
  const {id, direction, name, isDir, localDir, remoteDir} = job.request
  const record: TransferRecord = {
    id, direction, name, isDir, skipped, skippedExample: skipped ? 'link.txt' : undefined, size: job.size, transferred: status === 'done' ? job.size : job.transferred,
    localPath: localDir + '/' + name, remotePath: remoteDir + '/' + name, status, error: '',
    endpoint: JSON.stringify([tab.node.id, tab.user, tab.host, tab.node.port]),
    host: tab.host, serverName: tab.serverName, startedAt: 1, finishedAt: 2, durationMs: 1, avgBytesPerSec: 0,
  }
  tasks = tasks.filter(item => item !== job)
  records.unshift(record)
  mocks.events.get('sftp:history')?.(records.length)
  mocks.events.get('sftp:queue-done:one')?.(record)
}

function entry(dir: string, name: string, isDir = false) {
  return {name, path: dir + '/' + name, size: 100, modTime: 0, isDir}
}
const local = '[data-side=local]'
const remote = '[data-side=remote]'
const tab = {clientId: 'one', sessionId: 'one', kind: 'ssh', serverName: 'server', status: 'connected',
  host: 'test.local', user: 'test', node: {id: 'host', port: 22}, attached: true} as ServerSessionTab
async function open() {
  const pinia = createPinia()
  setActivePinia(pinia)
  stopHistory?.()
  stopHistory = useTransfersStore(pinia).observe()
  const sessions = useSessionsStore()
  sessions.tabs = [{...tab}]
  sessions.activeId = tab.clientId
  const wrapper = mount(SftpWindow, {props: {tab: sessions.tabs[0] as ServerSessionTab},
    global: {plugins: [pinia], stubs: {teleport: true, transition: false}}})
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  mocks.list.mockResolvedValue({path: '/home', entries: [entry('/home', 'one.txt'), entry('/home', 'shared')]})
  mocks.remote.mockResolvedValue([entry('/srv/test', 'folder', true), entry('/srv/test', 'shared'), entry('/srv/test', 'two.txt')])
  tasks = []
  records = []
  mocks.events.clear()
  mocks.history.mockImplementation(async () => ({revision: records.length, records: [...records]}))
  mocks.snapshot.mockImplementation(async () => tasks.map(job => ({...job})))
  mocks.transfer.mockImplementation(async (_: string, request: Request, size: number) => {
    tasks.push(task(request, size))
  })
  mocks.control.mockImplementation(async (_: string, id: string, action: string) => {
    const job = tasks.find(item => item.request.id === id)!
    if (action === 'forget') tasks = tasks.filter(item => item !== job)
    else if (action === 'cancel' || action === 'discard') finish(job, 'cancelled')
    else job.state = action === 'pause' ? 'paused' : 'running'
  })
})
afterEach(() => {
  stopHistory?.()
  stopHistory = undefined
  localStorage.clear()
})

it('uploads and downloads to the opposite directory and keeps history after reopening', async () => {
  const wrapper = await open()
  expect(mocks.remote).toHaveBeenCalledWith('one', '/srv/test')
  await wrapper.get(local + ' [title="one.txt"]').trigger('click')
  await wrapper.get(local + ' .ui-button-primary').trigger('click')
  await flushPromises()
  expect(mocks.transfer).toHaveBeenCalledWith('one', expect.objectContaining({
    direction: 'upload', name: 'one.txt', localDir: '/home', remoteDir: '/srv/test', overwrite: false,
  }), 100)
  finish(tasks[0])
  await flushPromises()
  expect(mocks.remote).toHaveBeenLastCalledWith('one', '/srv/test', true)
  await wrapper.get(remote + ' [title="folder"]').trigger('click')
  await wrapper.get(remote + ' .ui-button-primary').trigger('click')
  await flushPromises()
  expect(mocks.transfer).toHaveBeenLastCalledWith('one', expect.objectContaining({direction: 'download', name: 'folder', isDir: true}), 0)
  finish(tasks[0])
  await flushPromises()
  wrapper.unmount()
  const second = await open()
  await second.get('.transfers header button:nth-child(2)').trigger('click')
  expect(second.findAll('.row.history:not(.labels)')).toHaveLength(2)
  expect(second.get('.transfers').text()).toContain('/home')
  expect(second.get('.transfers').text()).toContain('/srv/test')
  second.unmount()
})

it('requires confirmation on overwrite and on each side of a permanent deletion', async () => {
  const wrapper = await open()
  await wrapper.get(local + ' [title=shared]').trigger('click')
  await wrapper.get(local + ' .ui-button-primary').trigger('click')
  expect(wrapper.get('[role=dialog]').text()).toContain('/srv/test/shared')
  expect(mocks.transfer).not.toHaveBeenCalled()
  await wrapper.get('[role=dialog] footer .ui-button-danger').trigger('click')
  await flushPromises()
  expect(mocks.transfer).toHaveBeenCalledWith('one', expect.objectContaining({overwrite: true, expected: entry('/srv/test', 'shared')}), 100)
  finish(tasks[0])
  await flushPromises()
  await wrapper.get(local + ' [aria-label=删除]').trigger('click')
  expect(wrapper.get('[role=dialog]').text()).toContain('/home/shared')
  await wrapper.get('[role=dialog] footer button').trigger('click')
  expect(mocks.change).not.toHaveBeenCalled()
  await wrapper.get(remote + ' [title=folder]').trigger('click')
  await wrapper.get(remote + ' [aria-label=删除]').trigger('click')
  expect(mocks.remove).not.toHaveBeenCalled()
  await wrapper.get('[role=dialog] footer .ui-button-danger').trigger('click')
  await flushPromises()
  expect(mocks.remove).toHaveBeenCalledWith('one', entry('/srv/test', 'folder', true))
  expect(mocks.remote).toHaveBeenLastCalledWith('one', '/srv/test', true)
  wrapper.unmount()
})

it('uses the task ID for progress, pause, resume and cancellation and guards active paths', async () => {
  const wrapper = await open()
  await wrapper.get(local + ' [title="one.txt"]').trigger('click')
  await wrapper.get(local + ' .ui-button-primary').trigger('click')
  await flushPromises()
  const {id} = mocks.transfer.mock.calls[0][1]
  tasks[0].transferred = 28
  const progress = {name: 'one.txt', direction: 'upload' as const, sessionId: 'one', total: 100, done: false}
  mocks.progress!({...progress, transferId: id, transferred: 28})
  mocks.progress!({...progress, transferId: 'unrelated', transferred: 80})
  await flushPromises()
  expect(wrapper.get('progress').attributes('value')).toBe('28')
  await wrapper.get(local + ' [aria-label=删除]').trigger('click')
  expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  await wrapper.get('[aria-label=暂停]').trigger('click')
  await flushPromises()
  expect(mocks.control).toHaveBeenCalledWith('one', id, 'pause')
  await wrapper.get('[aria-label=继续]').trigger('click')
  await flushPromises()
  expect(mocks.control).toHaveBeenCalledWith('one', id, 'resume')
  await wrapper.get('[aria-label=取消传输]').trigger('click')
  expect(mocks.control).toHaveBeenCalledWith('one', id, 'cancel')
  await flushPromises()
  expect(useTransfersStore().records[0]).toMatchObject({status: 'cancelled', transferred: 28})
  wrapper.unmount()
})

it('keeps drive and share roots intact when navigating or retrying on Windows', () => {
  expect(parentPath('D:/report.txt')).toBe('D:/')
  expect(parentPath('//host/share/users')).toBe('//host/share/')
  expect(breadcrumbs('/home/test').map(item => item.path)).toEqual(['/', '/home', '/home/test'])
})

it('bounds both lists by screen height, navigates by sorted index and drags an off-screen selection', async () => {
  const height = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(340)
  const counts: number[] = []
  try {
    for (const total of [1_000, 10_000]) {
      const files = Array.from({length: total}, (_, i) => entry('/home', '文件' + (total - i)))
      mocks.list.mockResolvedValue({path: '/home', entries: files})
      mocks.remote.mockResolvedValue(files.map((_, i) => entry('/srv/test', 'data' + i)))
      const wrapper = await open()
      try {
        counts.push(wrapper.findAll('.entries *').length)
        expect(wrapper.findAll('.entry').length).toBeLessThan(50)
        const list = wrapper.get<HTMLElement>(local + ' .entries')
        expect(list.get('.entry').attributes('title')).toBe('文件1')
        await list.get('.entry').trigger('keydown', {key: 'End'})
        const last = list.get('[aria-pressed=true]')
        expect(last.attributes('title')).toBe('文件' + total)
        expect(list.element.scrollTop).toBe(total * 34 - 340)
        await last.trigger('keydown', {key: 'Home'})
        expect(list.element.scrollTop).toBe(0)

        const dataTransfer = {setData: vi.fn()}
        await list.get('.entry').trigger('dragstart', {dataTransfer})
        list.element.scrollTop = 34 * 500
        await list.trigger('scroll')
        expect(list.get('[aria-pressed=true]').attributes('title')).toBe('文件1')
        expect(list.find('[title="文件501"]').exists()).toBe(true)
        await wrapper.get(remote).trigger('drop', {dataTransfer})
        await flushPromises()
        expect(mocks.transfer).toHaveBeenLastCalledWith('one',
          expect.objectContaining({name: '文件1', direction: 'upload', remoteDir: '/srv/test'}), 100)
        finish(tasks[0])
        await flushPromises()
      } finally {
        wrapper.unmount()
      }
    }
    expect(counts[1]).toBe(counts[0])
  } finally {
    height.mockRestore()
  }
})

it('gets live scanning and transfer progress after reopening without re-enqueuing the job', async () => {
  const view = await open()
  await view.get(remote + ' [title=folder]').trigger('click')
  await view.get(remote + ' .ui-button-primary').trigger('click')
  await flushPromises()
  const job = tasks[0]
  const event = {sessionId: 'one', direction: 'download' as const, name: 'folder', transferId: job.request.id, done: false}
  mocks.progress!({...event, transferred: 0, total: 900, scanning: true, scanned: 17})
  await flushPromises()
  expect(view.get('.transfers').text()).toContain('已扫描 17 项')
  expect(view.find('progress').exists()).toBe(false)
  view.unmount()
  expect(mocks.events.has('sftp:queue:one')).toBe(false)
  expect(mocks.progress).toBeUndefined()
  Object.assign(job, {size: 900, transferred: 450})
  const reopened = await open()
  expect(mocks.snapshot).toHaveBeenLastCalledWith('one')
  expect(reopened.get('progress').attributes('value')).toBe('50')
  expect(mocks.transfer).toHaveBeenCalledTimes(1)
  expect(mocks.control).not.toHaveBeenCalled()
  job.transferred = 630
  window.dispatchEvent(new Event('focus'))
  await flushPromises()
  expect(reopened.get('progress').attributes('value')).toBe('70')
  finish(job)
  await flushPromises()
  expect(reopened.find('progress').exists()).toBe(false)
  expect(mocks.list).toHaveBeenLastCalledWith('one', '/home')
  expect(useTransfersStore().records[0]).toMatchObject({name: 'folder', status: 'done', transferred: 900})
  reopened.unmount()
})

it.each([
  {label: '恢复传输', action: 'retry'},
  {label: '清理断点', action: 'discard'},
  {label: '仅移除任务记录', action: 'forget'},
])('requires confirmation for $action and addresses the interrupted job by ID', async ({label, action}) => {
  const view = await open()
  const job = task({
    id: 'interrupted', direction: 'upload', name: 'one.txt', localDir: '/home', remoteDir: '/srv/test',
    isDir: false, overwrite: false,
  }, 100)
  Object.assign(job, {state: 'interrupted', transferred: 28, error: 'connection lost'})
  tasks.push(job)
  mocks.events.get('sftp:queue-recovery')!()
  await flushPromises()
  expect(view.get('.transfers').text()).toContain('已中断')
  mocks.progress!({sessionId: 'one', transferId: 'interrupted', name: 'one.txt', direction: 'upload',
    transferred: 100, total: 100, done: true})
  await flushPromises()
  expect(view.get('progress').attributes('value')).toBe('28')
  const button = '[aria-label="' + label + '"]'
  await view.get(button).trigger('click')
  const prompt = view.get('[role=dialog]')
  expect(prompt.text()).toContain('/home/one.txt')
  expect(prompt.text()).toContain('/srv/test/one.txt')
  expect(prompt.text()).toContain('connection lost')
  if (action === 'forget') expect(prompt.text()).toContain('保留所有文件和临时文件')
  await prompt.get('footer button').trigger('click')
  expect(mocks.control).not.toHaveBeenCalled()
  await view.get(button).trigger('click')
  await view.get('[role=dialog] footer button:last-child').trigger('click')
  await flushPromises()
  expect(mocks.control).toHaveBeenCalledExactlyOnceWith('one', 'interrupted', action)
  expect(mocks.transfer).not.toHaveBeenCalled()
  if (action === 'retry') expect(view.get('[aria-label=暂停]').attributes('disabled')).toBeUndefined()
  else expect(view.find('progress').exists()).toBe(false)
  view.unmount()
})

it('ignores a stale recovery confirmation after another window has resumed the job', async () => {
  const job = task({
    id: 'restored', direction: 'download', name: 'two.txt', localDir: '/home', remoteDir: '/srv/test',
    isDir: false, overwrite: false,
  }, 100)
  job.state = 'interrupted'
  tasks.push(job)
  const view = await open()
  await view.get('[aria-label=清理断点]').trigger('click')
  job.state = 'running'
  mocks.events.get('sftp:queue:one')!()
  await flushPromises()
  await view.get('[role=dialog] footer button:last-child').trigger('click')
  expect(mocks.control).not.toHaveBeenCalled()
  expect(view.get('[aria-label=暂停]').attributes('disabled')).toBeUndefined()
  view.unmount()
})

it('keeps the count and example of skipped files after reopening history', async () => {
  const view = await open()
  await view.get(remote + ' [title=folder]').trigger('click')
  await view.get(remote + ' .ui-button-primary').trigger('click')
  await flushPromises()
  finish(tasks[0], 'done', 2)
  await flushPromises()
  view.unmount()
  const reopened = await open()
  await reopened.get('.transfers header button:nth-child(2)').trigger('click')
  const status = reopened.get('.skipped')
  expect(status.text()).toContain('已跳过 2 项')
  expect(status.attributes('title')).toContain('符号链接或特殊文件')
  expect(status.attributes('title')).toContain('link.txt')
  reopened.unmount()
})
