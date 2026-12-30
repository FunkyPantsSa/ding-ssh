import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {beforeEach, describe, expect, it, vi} from 'vitest'
import {useSessionsStore} from '../stores/sessions'
import TransferHistoryPanel from './TransferHistoryPanel.vue'
import SftpPanel from './SftpPanel.vue'
import ToastProvider from './ui/toast/ToastProvider.vue'
import {useToast} from '../composables/useToast'
import {useSettingsStore} from '../stores/settings'
import {EventsOn} from '../services/desktop'
import {useTransfersStore} from '../stores/transfers'
import {webBootstrap} from '../services/web-runtime'
import type {ServerNode, SessionTab} from '../types'

vi.mock('../services/ssh', () => ({
  onSftpTransfer: vi.fn(() => () => {}),
  onSftpDirUpdated: vi.fn(() => () => {}),
  sshService: {
    sftpList: vi.fn(),
    sftpCancelTransfer: vi.fn().mockResolvedValue(undefined),
    selectLocalFiles: vi.fn(),
    sftpUpload: vi.fn(),
    sftpUploadTarget: vi.fn().mockResolvedValue(null),
    sftpDownload: vi.fn(),
    sftpDownloadFolder: vi.fn(),
    sftpFolderDownloadDestination: vi.fn(),
    selectSavePath: vi.fn(),
    selectSaveFolder: vi.fn(),
    revealLocalPath: vi.fn(),
    localPathIsDir: vi.fn(),
    syncSftpToTerminal: vi.fn(),
  },
}))
vi.mock('../services/desktop', () => ({
  EventsOn: vi.fn(() => () => {}),
  ClipboardSetText: vi.fn(),
}))

const {sshService,onSftpTransfer} = await import('../services/ssh')

const node: ServerNode = {
  id: 's1', name: '测试服务器', group: '', host: '10.0.0.1', port: 22, user: 'root',
  authType: 'password', bgImage: '', blurAmount: 0, envVars: {},
}
const tab: SessionTab = {
  clientId: 'tab-1', sessionId: 'sess-1', serverName: '测试服务器', host: '10.0.0.1', user: 'root',
  node, status: 'connected', createdAt: 0, sftpPath: '/home', kind: 'ssh',
}

beforeEach(() => {
  document.body.innerHTML = ''
  vi.clearAllMocks()
  vi.mocked(sshService.syncSftpToTerminal).mockResolvedValue(undefined)
  vi.mocked(sshService.sftpList).mockImplementation(async (_sid, dir) => {
    if (dir === '/home') return [{name: 'logs', path: '/home/logs', isDir: true, size: 0, modTime: 0}]
    return []
  })
})

describe('SFTP flow', () => {
  it('navigates a large virtual directory by keyboard without losing the selected path or inline editor', async () => {
    const files = Array.from({length: 10_000}, (_, i) => ({
      name: '文件' + i, path: '/home/文件' + i, isDir: false, size: i, modTime: 0,
    }))
    vi.mocked(sshService.sftpList).mockResolvedValue(files)
    const height = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(360)
    const wrapper = mount(SftpPanel, {
      attachTo: document.body, props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [createPinia()]},
    })
    try {
      await flushPromises()
      const list = wrapper.get<HTMLElement>('[data-testid="sftp-file-list"]')
      expect(list.findAll('[data-path]').length).toBeLessThan(30)
      await list.trigger('keydown', {key: 'End'})
      expect(document.activeElement).toBe(list.get('[data-path="/home/文件9999"]').element)
      await list.get('[aria-pressed=true]').trigger('keydown', {key: 'PageUp'})
      expect(document.activeElement).toBe(list.get('[data-path="/home/文件9989"]').element)
      await list.get('[aria-pressed=true]').trigger('keydown', {key: 'ArrowDown'})
      expect(document.activeElement).toBe(list.get('[data-path="/home/文件9990"]').element)
      await wrapper.get('[aria-label="刷新目录"]').trigger('click')
      await flushPromises()
      expect(list.get('[aria-pressed=true]').attributes('data-path')).toBe('/home/文件9990')
      await list.get('[aria-pressed=true]').trigger('keydown', {key: 'F2'})
      const editor = list.get<HTMLInputElement>('input')
      expect(editor.element.value).toBe('文件9990')
      list.element.scrollTop = 0
      await list.trigger('scroll')
      expect(list.get('input').element).toBe(editor.element)
      expect(list.find('[data-path="/home/文件2"]').exists()).toBe(true)
      expect(list.findAll('[data-path]').length).toBeLessThan(30)
    } finally {
      wrapper.unmount()
      height.mockRestore()
    }
  })

  it('returns to the open SFTP panel when closing history', async () => {
    const pinia = createPinia()
    const sessions = useSessionsStore(pinia)
    sessions.showRightPanel('transfers')
    const wrapper = mount(TransferHistoryPanel, {global: {plugins: [pinia]}})
    await wrapper.get('[aria-label="关闭传输历史"]').trigger('click')
    expect(sessions.sftpVisible).toBe(true)
    expect(sessions.rightPanel).toBe('sftp')
    wrapper.unmount()
  })

  it('selects files with arrows, opens folders with Enter, and returns from the keyboard menu', async () => {
    vi.mocked(sshService.sftpList).mockImplementation(async (_sid,dir) => dir === '/home'
      ? [{name:'logs',path:'/home/logs',isDir:true,size:0,modTime:0},{name:'notes.txt',path:'/home/notes.txt',isDir:false,size:1,modTime:0}]
      : [{name:'app.log',path:'/home/logs/app.log',isDir:false,size:2,modTime:0}])
    const pinia=createPinia();setActivePinia(pinia)
    const wrapper=mount(SftpPanel,{attachTo:document.body,props:{tab:{...tab,sftpPath:'/home'}},global:{plugins:[pinia]}})
    await flushPromises()
    const rows=wrapper.findAll<HTMLElement>('[data-testid="sftp-entry"]')
    rows[0]!.element.focus()
    await rows[0]!.trigger('keydown',{key:'ArrowDown'})
    expect(document.activeElement).toBe(rows[1]!.element)
    expect(rows[1]!.attributes('aria-pressed')).toBe('true')
    await rows[1]!.trigger('keydown',{key:'ContextMenu'})
    await flushPromises()
    const menu=document.querySelector<HTMLElement>('[role="menu"][data-ui="context-menu"]')!
    expect(menu.contains(document.activeElement)).toBe(true)
    document.activeElement!.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
    await flushPromises()
    expect(document.querySelector('[role="menu"][data-ui="context-menu"]')).toBeNull()
    expect(document.activeElement).toBe(rows[1]!.element)
    rows[0]!.element.focus()
    await rows[0]!.trigger('keydown',{key:'Enter'})
    await flushPromises()
    expect(sshService.sftpList).toHaveBeenCalledWith('sess-1','/home/logs')
    expect((document.activeElement as HTMLElement)?.dataset.path).toBe('/home/logs/app.log')
    wrapper.unmount()
  })

  it('lists the remote directory and navigates into a folder with terminal sync', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const settings = useSettingsStore()
    settings.loaded = true
    settings.sftpToTerminalSync = true

    const wrapper = mount(SftpPanel, {attachTo: document.body, props: {tab}, global: {plugins: [pinia]}})
    await flushPromises()

    expect(sshService.sftpList).toHaveBeenCalledWith('sess-1', '/home')
    const folder = wrapper.get('[data-testid="sftp-entry"][data-path="/home/logs"]')
    expect(folder.attributes('data-dir')).toBe('true')

    await folder.trigger('dblclick')
    await flushPromises()

    expect(sshService.sftpList).toHaveBeenCalledWith('sess-1', '/home/logs')
    expect(sshService.syncSftpToTerminal).toHaveBeenCalledWith('sess-1', '/home/logs')
    expect(tab.sftpPath).toBe('/home/logs')
    wrapper.unmount()
  })
})

it.each([
  {name: 'report.txt', isDir: false, destination: '/Downloads/renamed.txt', target: '/Downloads/renamed.txt'},
  {name: 'logs', isDir: true, destination: 'C:\\Downloads\\', target: 'C:\\Downloads\\logs'},
])('shows a download action for $name after the download finishes', async ({name, isDir, destination, target}) => {
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout']})
  localStorage.removeItem('ding-ssh:sftp-transfer-history')
  const pinia = createPinia()
  const remotePath = `/home/${name}`
  vi.mocked(sshService.sftpList).mockResolvedValue([{name, path: remotePath, isDir, size: 12, modTime: 0}])
  vi.mocked(isDir ? sshService.selectSaveFolder : sshService.selectSavePath).mockResolvedValueOnce(destination)
  if (isDir) vi.mocked(sshService.sftpFolderDownloadDestination).mockResolvedValueOnce({localPath: target, exists: false})
  vi.mocked(sshService.revealLocalPath).mockResolvedValueOnce(undefined)
  const transfer = vi.mocked(isDir ? sshService.sftpDownloadFolder : sshService.sftpDownload)
  let finishDownload!: () => void
  if (isDir) vi.mocked(sshService.sftpDownloadFolder).mockImplementationOnce(() => new Promise(resolve => { finishDownload = () => resolve({}) }))
  else vi.mocked(sshService.sftpDownload).mockImplementationOnce(() => new Promise(resolve => { finishDownload = resolve }))
  const panel = mount(SftpPanel, {attachTo: document.body, props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [pinia]}})
  const provider = mount(ToastProvider)
  try {
    await flushPromises()
    await panel.get('[data-testid="sftp-entry"]').trigger('contextmenu')
    const option = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'))
      .find(button => button.textContent === (isDir ? '下载文件夹到本地' : '下载到本地'))!
    option.click()
    await flushPromises()
    expect(transfer).toHaveBeenCalledExactlyOnceWith('sess-1', remotePath, target, ...(isDir ? [false] : []))
    const notice = () => document.querySelector('[data-ui="toast"] article')
    expect(notice()).toBeNull()

    // A progress event can arrive before the staged file has been saved.
    vi.mocked(onSftpTransfer).mock.calls.at(-1)![1]({
      sessionId: 'sess-1', direction: 'download', name, transferred: 12, total: 12, done: true,
    })
    await flushPromises()
    expect(notice()).toBeNull()
    finishDownload()
    await flushPromises()
    expect(notice()?.textContent).toContain('下载完成')
    expect(notice()?.textContent).toContain(name)
    expect(useTransfersStore(pinia).records[0]).toMatchObject({status: 'done', localPath: target})
    expect(sshService.revealLocalPath).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(9_500)
    const action = notice()?.querySelector<HTMLButtonElement>('.toast-action')
    expect(action?.textContent).toBe('打开所在文件夹')
    if (isDir) {
      await vi.advanceTimersByTimeAsync(500)
      expect(notice()).toBeNull()
      const history = mount(TransferHistoryPanel, {global: {plugins: [pinia]}})
      const historyAction = history.findAll('button').find(button => button.text() === '打开所在文件夹')!
      await historyAction.trigger('click')
      history.unmount()
    } else {
      action!.click()
    }
    expect(sshService.revealLocalPath).toHaveBeenCalledExactlyOnceWith(target)
  } finally {
    const toast = useToast()
    for (const item of [...toast.items]) toast.dismiss(item.id)
    provider.unmount()
    panel.unmount()
    vi.useRealTimers()
  }
})

it.each([false, true])('waits for confirmation before downloading to an existing folder (confirm: %s)', async overwrite => {
  localStorage.removeItem('ding-ssh:sftp-transfer-history')
  const pinia = createPinia()
  const destination = '/Downloads/logs'
  vi.mocked(sshService.selectSaveFolder).mockResolvedValueOnce(destination)
  vi.mocked(sshService.sftpFolderDownloadDestination).mockResolvedValueOnce({localPath: destination, exists: true})
  if (overwrite) vi.mocked(sshService.sftpDownloadFolder).mockResolvedValueOnce({})
  const panel = mount(SftpPanel, {attachTo: document.body, props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [pinia]}})
  try {
    await flushPromises()
    await panel.get('[data-path="/home/logs"]').trigger('contextmenu')
    const menuItems = Array.from(document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]'))
    menuItems.find(button => button.textContent === '下载文件夹到本地')!.click()
    await flushPromises()
    expect(sshService.sftpFolderDownloadDestination).toHaveBeenCalledExactlyOnceWith('/home/logs', destination)
    const dialog = document.querySelector('[role="dialog"]')!
    expect(dialog.textContent).toContain('目标文件夹已存在')
    expect(dialog.textContent).toContain(destination)
    expect(sshService.sftpDownloadFolder).not.toHaveBeenCalled()
    expect(useTransfersStore(pinia).records).toHaveLength(0)
    const label = overwrite ? '覆盖下载' : '取消'
    Array.from(dialog.querySelectorAll('button')).find(button => button.textContent === label)!.click()
    await flushPromises()
    if (overwrite) {
      expect(sshService.sftpDownloadFolder).toHaveBeenCalledExactlyOnceWith('sess-1', '/home/logs', destination, true)
      expect(useTransfersStore(pinia).records[0]).toMatchObject({status: 'done', localPath: destination})
    } else {
      expect(sshService.sftpDownloadFolder).not.toHaveBeenCalled()
      expect(useTransfersStore(pinia).records).toHaveLength(0)
    }
  } finally {
    for (const item of [...useToast().items]) useToast().dismiss(item.id)
    panel.unmount()
  }
})

it('offers directory actions on blank space and refresh on entries', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const wrapper = mount(SftpPanel, {attachTo: document.body, props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [pinia]}})
  await flushPromises()
  await wrapper.get('[data-testid="sftp-file-list"]').trigger('contextmenu', {clientX: 50, clientY: 50})
  let menu = document.querySelector('[data-ui="context-menu"]')!
  expect(menu.textContent).toContain('复制当前目录路径')
  expect(menu.textContent).toContain('新建文件夹')
  expect(menu.textContent).not.toContain('重命名')
  const refresh = Array.from(menu.querySelectorAll('button')).find(b => b.textContent === '刷新')!
  const previous = vi.mocked(sshService.sftpList).mock.calls.length
  refresh.click()
  await flushPromises()
  expect(vi.mocked(sshService.sftpList).mock.calls.length).toBeGreaterThan(previous)
  expect(sshService.sftpList).toHaveBeenLastCalledWith('sess-1', '/home', true)
  await wrapper.get('[data-testid="sftp-entry"]').trigger('contextmenu')
  menu = document.querySelector('[data-ui="context-menu"]')!
  expect(menu.textContent).toContain('刷新')
  expect(menu.textContent).toContain('复制完整路径')
  expect(menu.textContent).toContain('重命名')
  wrapper.unmount()
})

it('recovers from a failed listing through the visible retry action', async () => {
 const pinia=createPinia();setActivePinia(pinia)
 vi.mocked(sshService.sftpList).mockRejectedValueOnce(new Error('permission denied'))
 const wrapper=mount(SftpPanel,{props:{tab:{...tab,sftpPath:'/home'}},global:{plugins:[pinia]}})
 await flushPromises()
 expect(wrapper.text()).toContain('permission denied')
 expect(wrapper.text()).not.toContain('空目录')
 const retry=wrapper.findAll('button').find(button => button.text()==='重试')!
 await retry.trigger('click');await flushPromises()
 expect(wrapper.text()).not.toContain('permission denied')
 expect(wrapper.find('[data-path="/home/logs"]').exists()).toBe(true)
 wrapper.unmount()
})

it('keeps the last readable directory when a sudo shell moves to a private directory', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const session = {...tab, sftpPath: '/home'}
  vi.mocked(sshService.sftpList).mockImplementation(async (_sid, dir) => {
    if (dir === '/root') throw new Error('permission denied')
    if (dir === '/home/logs') return [{name: 'app.log', path: '/home/logs/app.log', isDir: false, size: 1, modTime: 0}]
    return [{name: 'logs', path: '/home/logs', isDir: true, size: 0, modTime: 0}]
  })
  const wrapper = mount(SftpPanel, {props: {tab: session}, global: {plugins: [pinia]}})
  await flushPromises()

  await wrapper.setProps({tab: {...session, sftpSyncPath: '/root'}})
  await flushPromises()
  expect(wrapper.text()).not.toContain('permission denied')
  expect(wrapper.find('[data-path="/home/logs"]').exists()).toBe(true)
  expect(wrapper.props('tab').sftpPath).toBe('/home')

  await wrapper.setProps({tab: {...session, sftpSyncPath: '/home'}})
  await wrapper.setProps({tab: {...session, sftpSyncPath: '/root'}})
  await flushPromises()
  expect(vi.mocked(sshService.sftpList).mock.calls.filter(([, dir]) => dir === '/root')).toHaveLength(1)

  await wrapper.setProps({tab: {...session, sftpSyncPath: '/home/logs'}})
  await flushPromises()
  expect(wrapper.props('tab').sftpPath).toBe('/home/logs')
  expect(wrapper.find('[data-path="/home/logs/app.log"]').exists()).toBe(true)
  expect(vi.mocked(sshService.sftpList).mock.calls.filter(([, dir]) => dir === '/home/logs')).toHaveLength(1)
  expect(sshService.syncSftpToTerminal).not.toHaveBeenCalled()
  wrapper.unmount()
})

it('keeps manual SFTP navigation when an older automatic listing finishes later', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const initialTab = {...tab, sftpPath: '/home'}
  const wrapper = mount(SftpPanel, {props: {tab: initialTab}, global: {plugins: [pinia]}})
  await flushPromises()

  let completeAutomaticListing!: () => void
  vi.mocked(sshService.sftpList).mockImplementationOnce(() => new Promise(resolve => {
    completeAutomaticListing = () => resolve([{name: 'old.txt', path: '/tmp/old.txt', isDir: false, size: 1, modTime: 0}])
  }))
  await wrapper.setProps({tab: {...initialTab, sftpSyncPath: '/tmp'}})
  await wrapper.get('[data-path="/home/logs"]').trigger('dblclick')
  await flushPromises()
  completeAutomaticListing()
  await flushPromises()

  expect(wrapper.props('tab').sftpPath).toBe('/home/logs')
  expect(wrapper.find('[data-path="/tmp/old.txt"]').exists()).toBe(false)
  wrapper.unmount()
})

it('does not sync directory navigation to the terminal when synchronization is disabled', async () => {
 const pinia=createPinia();setActivePinia(pinia)
 const settings=useSettingsStore();settings.loaded=true;settings.sftpToTerminalSync=false
 const wrapper=mount(SftpPanel,{props:{tab:{...tab,sftpPath:'/home'}},global:{plugins:[pinia]}})
 await flushPromises()
 await wrapper.get('[data-path="/home/logs"]').trigger('dblclick');await flushPromises()
 expect(sshService.sftpList).toHaveBeenLastCalledWith('sess-1','/home/logs')
 expect(sshService.syncSftpToTerminal).not.toHaveBeenCalled()
 wrapper.unmount()
})


it('separates same-name tasks and preserves partial bytes on cancellation', async () => {
 const pinia=createPinia();setActivePinia(pinia)
 const wrapper=mount(SftpPanel,{props:{tab:{...tab,sftpPath:'/home'}},global:{plugins:[pinia]}})
 await flushPromises()
 const receive=vi.mocked(onSftpTransfer).mock.calls.at(-1)![1]
 receive({sessionId:'sess-1',transferId:'first',direction:'upload',name:'same.txt',transferred:100,total:1000,done:false})
 receive({sessionId:'sess-1',transferId:'second',direction:'upload',name:'same.txt',transferred:200,total:1000,done:false})
 await flushPromises()
 expect(wrapper.findAll('.prog')).toHaveLength(2)
 const cancel=wrapper.findAll('button').filter(b=>b.text()==='取消')
 await cancel[0].trigger('click')
 expect(sshService.sftpCancelTransfer).toHaveBeenCalledWith('sess-1','upload','@id:first')
 receive({sessionId:'sess-1',transferId:'first',direction:'upload',name:'same.txt',transferred:100,total:1000,done:true,error:'已取消'})
 await flushPromises()
 expect(wrapper.text()).toContain('100 B / 1000 B')
 expect(wrapper.text()).toContain('已取消')
 expect(wrapper.findAll('button').filter(b=>b.text()==='取消')).toHaveLength(1)
 wrapper.unmount()
})


it('records cancellation even when the final progress event has not arrived',async()=>{
 const pinia=createPinia();setActivePinia(pinia)
 const history=useTransfersStore();history.records=[]
 vi.mocked(sshService.selectLocalFiles).mockResolvedValue(['/test/data.txt'])
 vi.mocked(sshService.sftpUpload).mockRejectedValue(new Error('传输已取消'))
 const wrapper=mount(SftpPanel,{props:{tab:{...tab,sftpPath:'/home'}},global:{plugins:[pinia]}})
 await flushPromises()
 await wrapper.get('[data-testid="sftp-upload-menu"]').trigger('click');await flushPromises()
 await wrapper.get('[data-testid="sftp-upload"]').trigger('click');await flushPromises()
 expect(history.records).toHaveLength(1)
 expect(history.records[0].status).toBe('cancelled')
 expect(history.records[0].transferred).toBe(0)
 wrapper.unmount()
})

it('renders a single root slash and clearly styled file actions', async () => {
  const pinia = createPinia(); setActivePinia(pinia)
  const wrapper = mount(SftpPanel, {props: {tab: {...tab, sftpPath:'/home/logs'}}, global: {plugins:[pinia]}})
  await flushPromises()
  const crumbs=wrapper.get('[data-testid="sftp-breadcrumbs"]')
  expect(crumbs.findAll('button').map(button=>button.text())).toEqual(['/','home','logs'])
  expect(crumbs.findAll('span').map(span=>span.text())).toEqual(['/'])
  expect(wrapper.get('[data-testid="sftp-create-folder"]').classes()).toContain('ui-button-ghost')
  expect(wrapper.get('[data-testid="sftp-upload-menu"]').text()).toBe('上传')
  expect(wrapper.find('[role="menu"]').exists()).toBe(false)
  await wrapper.get('[data-testid="sftp-upload-menu"]').trigger('click')
  expect(wrapper.get('[role="menu"]').text()).toContain('上传文件夹')
  await wrapper.get('[role="menu"]').trigger('keydown', {key:'Escape'})
  expect(wrapper.find('[role="menu"]').exists()).toBe(false)
  wrapper.unmount()
})

it('separates directory navigation from actions and shows the complete path on hover', async () => {
  const pinia=createPinia();setActivePinia(pinia)
  const fullPath='/home/root/very-long-directory/logs'
  const wrapper=mount(SftpPanel,{props:{tab:{...tab,sftpPath:fullPath}},global:{plugins:[pinia]}})
  await flushPromises()
  const navigation=wrapper.get('[data-testid="sftp-navigation"]')
  expect(navigation.get('[data-testid="sftp-breadcrumbs"]').attributes('title')).toBe(fullPath)
  expect(navigation.get('[data-testid="sftp-breadcrumbs"]').findAll('button').map(button => button.text())).toEqual(['/','…','very-long-directory','logs'])
  expect(navigation.find('[data-testid="sftp-create-folder"]').exists()).toBe(false)
  const actions=wrapper.get('[data-testid="sftp-actions"]')
  expect(actions.findAll('button')).toHaveLength(2)
  expect(actions.find('[data-testid="sftp-breadcrumbs"]').exists()).toBe(false)
  wrapper.unmount()
})

it('uploads a native file drop only in its target SFTP pane', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  vi.mocked(sshService.localPathIsDir).mockResolvedValue(false)
  vi.mocked(sshService.sftpUpload).mockReset().mockResolvedValue(undefined)
  const first = mount(SftpPanel, {
    props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [pinia]},
  })
  const second = mount(SftpPanel, {
    props: {tab: {...tab, clientId: 'tab-2', sessionId: 'sess-2', sftpPath: '/other'}},
    global: {plugins: [pinia]},
  })
  await flushPromises()

  const target = second.get('[data-file-drop-target]').attributes('id')
  for (const [event, receive] of vi.mocked(EventsOn).mock.calls) {
    if (event === 'sftp:files-dropped') receive({target, paths: ['/test/upload.txt']})
  }
  await flushPromises()

  expect(sshService.sftpUpload).toHaveBeenCalledExactlyOnceWith('sess-2', '/test/upload.txt', '/other/upload.txt', null)
  first.unmount()
  second.unmount()
})

it('uploads browser file drops on HTTP origins without crypto.randomUUID', async () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  const history = useTransfersStore()
  history.records = []
  const request = vi.fn(async () => new Response('', {status: 200}))
  vi.stubGlobal('fetch', request)
  vi.stubGlobal('crypto', {})
  webBootstrap.value = {mode: 'web', serverPlatform: 'linux', capabilities: {browserFiles: true}}
  const wrapper = mount(SftpPanel, {props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [pinia]}})
  try {
    await flushPromises()
    const file = new File(['hello'], 'upload.txt')
    await wrapper.get('[data-file-drop-target]').trigger('drop', {dataTransfer: {files: [file]}})
    await flushPromises()
    expect(request).toHaveBeenCalledWith('/api/files/upload?sessionId=sess-1&path=%2Fhome%2Fupload.txt', expect.objectContaining({method: 'POST', body: file}))
    expect(history.records).toHaveLength(1)
    expect(history.records[0]).toMatchObject({name: 'upload.txt', status: 'done'})
  } finally {
    wrapper.unmount()
    webBootstrap.value = null
    vi.unstubAllGlobals()
  }
})


it('loads /tmp immediately, confines navigation and never sends cd from a detached SFTP view', async () => {
  const pinia=createPinia(); setActivePinia(pinia)
  useSettingsStore().sftpToTerminalSync = true
  vi.mocked(sshService.sftpList).mockResolvedValue([{name:'logs',path:'/tmp/logs',isDir:true,size:0,modTime:0}])
  const wrapper=mount(SftpPanel,{props:{tab:{...tab,sftpPath:'',sftpRoot:'/tmp'}},global:{plugins:[pinia]}})
  await flushPromises()
  expect(sshService.sftpList).toHaveBeenCalledWith('sess-1','/tmp')
  expect(wrapper.get('[aria-label="返回上级目录"]').attributes('disabled')).toBeDefined()
  expect(wrapper.get('[data-testid="sftp-breadcrumbs"]').text()).toBe('/tmp')
  await wrapper.get('[data-path="/tmp/logs"]').trigger('dblclick'); await flushPromises()
  expect(sshService.syncSftpToTerminal).not.toHaveBeenCalled()
  await wrapper.get('[data-testid="sftp-breadcrumbs"]').trigger('click')
  await wrapper.get('input[aria-label="远程路径"]').setValue('/tmp/../../etc')
  await wrapper.get('input[aria-label="远程路径"]').trigger('keyup', {key:'Enter'})
  await flushPromises()
  expect(wrapper.text()).toContain('仅允许操作 /tmp')
  expect(sshService.sftpList).not.toHaveBeenCalledWith('sess-1','/etc')
  wrapper.unmount()
})

it('shows loading rather than an empty directory until the first response arrives', async () => {
  const pinia=createPinia(); setActivePinia(pinia)
  let resolve!: (entries: []) => void
  vi.mocked(sshService.sftpList).mockImplementationOnce(() => new Promise(done => {resolve=done}))
  const wrapper=mount(SftpPanel,{props:{tab:{...tab,sftpPath:'/tmp',sftpRoot:'/tmp'}},global:{plugins:[pinia]}})
  await flushPromises()
  expect(wrapper.text()).toContain('加载中')
  expect(wrapper.text()).not.toContain('空目录')
  resolve([]); await flushPromises()
  expect(wrapper.text()).toContain('空目录')
  wrapper.unmount()
})

it.each(['navigate', 'disconnect', 'close'])('binds the whole upload batch to its initial pane and directory on %s', async action => {
  const wrapper = mount(SftpPanel, {attachTo: document.body, props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [createPinia()]}})
  await flushPromises()
  vi.mocked(sshService.localPathIsDir).mockResolvedValue(false)
  let finish!: () => void
  vi.mocked(sshService.sftpUpload).mockImplementationOnce(() => new Promise<void>(resolve => {finish = resolve})).mockResolvedValue(undefined)
  const work = (window as any).__dingSftpPanel.uploadPaths(['/tmp/a.txt', '/tmp/b.txt'])
  await flushPromises()
  expect(sshService.sftpUpload).toHaveBeenCalledExactlyOnceWith('sess-1', '/tmp/a.txt', '/home/a.txt', null)
  if (action === 'navigate') await wrapper.get('[data-path="/home/logs"]').trigger('dblclick')
  else if (action === 'disconnect') await wrapper.setProps({tab: {...tab, sessionId: 'sess-2', sftpPath: '/other'}})
  else wrapper.unmount()
  await flushPromises()
  finish()
  await work
  if (action === 'navigate') expect(sshService.sftpUpload).toHaveBeenLastCalledWith('sess-1', '/tmp/b.txt', '/home/b.txt', null)
  else expect(sshService.sftpUpload).toHaveBeenCalledTimes(1)
  if (action !== 'close') wrapper.unmount()
})

it('requires confirmation against the exact fresh target and cancels the prompt on session change', async () => {
  const entry = {name: 'a.txt', path: '/home/a.txt', size: 42, isDir: false, revision: 'version', modTime: 1}
  const wrapper = mount(SftpPanel, {props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [createPinia()], stubs: {teleport: true}}})
  vi.mocked(sshService.localPathIsDir).mockResolvedValue(false)
  vi.mocked(sshService.sftpUploadTarget).mockResolvedValueOnce(entry).mockResolvedValueOnce(entry)
  const upload = () => (window as any).__dingSftpPanel.uploadPaths(['/tmp/a.txt'])
  const first = upload()
  await flushPromises()
  expect(wrapper.get('[role=dialog]').text()).toContain('/home/a.txt')
  expect(sshService.sftpUpload).not.toHaveBeenCalled()
  await wrapper.get('[data-upload-replace]').trigger('click')
  await first
  expect(sshService.sftpUpload).toHaveBeenCalledExactlyOnceWith('sess-1', '/tmp/a.txt', '/home/a.txt', entry)
  const second = upload()
  await flushPromises()
  await wrapper.setProps({tab: {...tab, sessionId: 'changed'}})
  await second
  expect(sshService.sftpUpload).toHaveBeenCalledTimes(1)
  wrapper.unmount()
})

it('persists skipped folder items even when the final progress event is late', async () => {
  const pinia = createPinia()
  const history = useTransfersStore(pinia)
  history.records = []
  const wrapper = mount(SftpPanel, {props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [pinia]}})
  await flushPromises()
  vi.mocked(sshService.selectSaveFolder).mockResolvedValueOnce('/tmp')
  vi.mocked(sshService.sftpFolderDownloadDestination).mockResolvedValueOnce({localPath: '/tmp/logs', exists: false})
  vi.mocked(sshService.sftpDownloadFolder).mockResolvedValueOnce({skipped: 3, skippedExample: 'log-link'})
  await (window as any).__dingSftpPanel.downloadFolder({name: 'logs', path: '/home/logs', isDir: true})
  await flushPromises()
  expect(history.records[0]).toMatchObject({status: 'done', skipped: 3, skippedExample: 'log-link'})
  expect(useToast().items.at(-1)?.detail).toContain('已跳过 3 个符号链接或特殊文件')
  const panel = mount(TransferHistoryPanel, {global: {plugins: [pinia]}})
  expect(panel.text()).toContain('log-link')
  panel.unmount()
  wrapper.unmount()
})

it('sends the confirmed Unicode target in the browser upload and retains the original directory', async () => {
  const request = vi.fn<typeof fetch>().mockResolvedValue(new Response('', {status: 200}))
  vi.stubGlobal('fetch', request)
  webBootstrap.value = {mode: 'web', serverPlatform: 'linux', capabilities: {browserFiles: true}}
  const entry = {name: '文件 +.txt', path: '/home/文件 +.txt', size: 5, isDir: false, revision: 'checked', modTime: 0}
  vi.mocked(sshService.sftpUploadTarget).mockResolvedValueOnce(entry)
  const wrapper = mount(SftpPanel, {props: {tab: {...tab, sftpPath: '/home'}}, global: {plugins: [createPinia()], stubs: {teleport: true}}})
  try {
    await flushPromises()
    const files = [new File(['one'], entry.name), new File(['two'], 'two.txt')]
    await wrapper.get('[data-file-drop-target]').trigger('drop', {dataTransfer: {files}})
    await flushPromises()
    expect(request).not.toHaveBeenCalled()
    await wrapper.get('[data-path="/home/logs"]').trigger('dblclick')
    await wrapper.get('[data-upload-replace]').trigger('click')
    await flushPromises()
    const [[first, init], [second]] = request.mock.calls
    const header = new Headers(init?.headers).get('X-Ding-Upload-Expected')
    expect(JSON.parse(decodeURIComponent(header!))).toEqual(entry)
    expect(new URL(String(first), 'https://localhost').searchParams.get('path')).toBe(entry.path)
    expect(new URL(String(second), 'https://localhost').searchParams.get('path')).toBe('/home/two.txt')
  } finally {
    wrapper.unmount()
    webBootstrap.value = null
    vi.unstubAllGlobals()
  }
})
