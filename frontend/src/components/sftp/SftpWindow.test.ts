import {mount, flushPromises} from '@vue/test-utils'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {createPinia, setActivePinia} from 'pinia'
import type {ServerSessionTab, SFTPTransferEvent} from '../../types'
import {useSessionsStore} from '../../stores/sessions'
import {useTransfersStore} from '../../stores/transfers'
import {breadcrumbs, parentPath} from './files'
import SftpWindow from './SftpWindow.vue'

const mocks = vi.hoisted(() => ({
  list: vi.fn(), change: vi.fn(), remote: vi.fn(), remove: vi.fn(), mkdir: vi.fn(),
  pause: vi.fn(), cancel: vi.fn(), transfer: vi.fn(), focus: vi.fn(),
  progress: undefined as undefined | ((event: SFTPTransferEvent) => void),
}))
vi.mock('../../../bindings/ding-ssh/internal/apphost/sftpservice', () => ({
  ListLocalDirectory: mocks.list, ChangeLocalEntry: mocks.change, TransferFiles: mocks.transfer,
  PauseFileTransfer: mocks.pause, FocusWorkspace: mocks.focus,
}))
vi.mock('../../services/backend', () => ({TerminalDirectory: async () => '/srv/test'}))
vi.mock('../../services/desktop', () => ({EventsOn: () => () => {}}))
vi.mock('../../services/ssh', () => ({
  onSessionStatus: () => () => {},
  onSftpDirUpdated: () => () => {},
  onSftpTransfer: (_: string, fn: typeof mocks.progress) => {
    mocks.progress = fn
    return () => { mocks.progress = undefined }
  },
  sshService: {sftpList: mocks.remote, sftpRemove: mocks.remove, sftpMkdir: mocks.mkdir, sftpCancelTransfer: mocks.cancel},
}))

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
  mocks.transfer.mockResolvedValue(100)
})
afterEach(() => localStorage.clear())

it('uploads and downloads to the opposite directory and keeps history after reopening', async () => {
  const wrapper = await open()
  expect(mocks.remote).toHaveBeenCalledWith('one', '/srv/test')
  await wrapper.get(local + ' [title="one.txt"]').trigger('click')
  await wrapper.get(local + ' .ui-button-primary').trigger('click')
  await flushPromises()
  expect(mocks.transfer).toHaveBeenCalledWith('one', expect.objectContaining({
    direction: 'upload', name: 'one.txt', localDir: '/home', remoteDir: '/srv/test', overwrite: false,
  }))
  await wrapper.get(remote + ' [title="folder"]').trigger('click')
  await wrapper.get(remote + ' .ui-button-primary').trigger('click')
  await flushPromises()
  expect(mocks.transfer).toHaveBeenLastCalledWith('one', expect.objectContaining({direction: 'download', name: 'folder', isDir: true}))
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
  expect(mocks.transfer).toHaveBeenCalledWith('one', expect.objectContaining({overwrite: true, expected: entry('/srv/test', 'shared')}))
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
  let cancel!: () => void
  mocks.transfer.mockReturnValueOnce(new Promise((_, reject) => { cancel = () => reject(new Error('cancelled')) }))
  const wrapper = await open()
  await wrapper.get(local + ' [title="one.txt"]').trigger('click')
  await wrapper.get(local + ' .ui-button-primary').trigger('click')
  const {id} = mocks.transfer.mock.calls[0][1]
  const progress = {name: 'one.txt', direction: 'upload' as const, sessionId: 'one', total: 100, done: false}
  mocks.progress!({...progress, transferId: id, transferred: 28})
  mocks.progress!({...progress, transferId: 'unrelated', transferred: 80})
  await flushPromises()
  expect(wrapper.get('progress').attributes('value')).toBe('28')
  await wrapper.get(local + ' [aria-label=删除]').trigger('click')
  expect(wrapper.find('[role=dialog]').exists()).toBe(false)
  await wrapper.get('[aria-label=暂停]').trigger('click')
  await flushPromises()
  expect(mocks.pause).toHaveBeenCalledWith('one', id, true)
  await wrapper.get('[aria-label=继续]').trigger('click')
  await flushPromises()
  expect(mocks.pause).toHaveBeenCalledWith('one', id, false)
  await wrapper.get('[aria-label=取消传输]').trigger('click')
  expect(mocks.cancel).toHaveBeenCalledWith('one', 'upload', '@id:' + id)
  cancel()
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
          expect.objectContaining({name: '文件1', direction: 'upload', remoteDir: '/srv/test'}))
      } finally {
        wrapper.unmount()
      }
    }
    expect(counts[1]).toBe(counts[0])
  } finally {
    height.mockRestore()
  }
})
