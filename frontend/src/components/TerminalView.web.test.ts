import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import TerminalView from './TerminalView.vue'
import {useSessionsStore} from '../stores/sessions'
import {useSettingsStore} from '../stores/settings'
import {useUIStore} from '../stores/ui'
import {getDebugTerminal} from '../debug/registry'
import {AttachWebSession, DetachWebSession, AttachDesktopSession, DesktopRecoveryStatus, ResizeDesktopSession} from '../services/backend'
import {recordRecentServer} from '../services/recent'
import {reconnect, sshService} from '../services/ssh'
import type {ServerNode, SessionStatus} from '../types'

const mocks = vi.hoisted(() => ({
  fit: vi.fn(), webMode: true, takenOver: false, write: vi.fn(), copy: vi.fn().mockResolvedValue(undefined),
  keyHandler: undefined as undefined | ((event: KeyboardEvent) => boolean),
  status: undefined as undefined | ((event: {status: SessionStatus; message?: string}) => void),
  progress: undefined as undefined | ((event: {step: string; status: string}) => void),
  sftpSync: undefined as undefined | ((path: string) => void),
  output: undefined as undefined | ((bytes: Uint8Array) => void),
  gap: undefined as undefined | ((missing: number) => void),
  snapshot: undefined as undefined | ((bytes: Uint8Array) => void),
  stream: {send: vi.fn(), sendInteractive: vi.fn(), sendResize: vi.fn(), close: vi.fn(), isOpen: () => true, wasTakenOver: () => mocks.takenOver},
}))
vi.mock('../services/web-runtime', () => ({isWebMode: () => mocks.webMode, serverTerminalEnabled: () => true, localTerminalLabel: () => '服务端终端'}))
vi.mock('../services/backend', () => ({AttachDesktopSession: vi.fn(), DesktopRecoveryStatus: vi.fn(), ResizeDesktopSession: vi.fn().mockResolvedValue(undefined), AttachWebSession: vi.fn(), DetachWebSession: vi.fn().mockResolvedValue(undefined), LogClient: vi.fn().mockResolvedValue(undefined), SetLogTrace: vi.fn()}))
vi.mock('../services/ssh', () => ({
  onSudoPrompt: () => () => {},
  onSftpSyncPath: (_: string, handler: typeof mocks.sftpSync) => {
    mocks.sftpSync = handler
    return () => { mocks.sftpSync = undefined }
  },
  onSessionProgress: (_: string, handler: typeof mocks.progress) => {
    mocks.progress = handler
    return () => { mocks.progress = undefined }
  },
  onSessionStatus: (_: string, handler: typeof mocks.status) => {
    mocks.status = handler
    return () => { mocks.status = undefined }
  },
  reconnect: vi.fn(),
  sshService: {connect: vi.fn(), connectLocal: vi.fn(), disconnect: vi.fn().mockResolvedValue(undefined)},
}))
vi.mock('../services/terminal-stream', () => ({openTerminalStream: (_: string, output: typeof mocks.output, _status: unknown, options: {onSnapshot?: typeof mocks.snapshot; onGap?: typeof mocks.gap}) => {
  mocks.gap = options.onGap
  mocks.snapshot = options.onSnapshot
  mocks.output = output
  return mocks.stream
}}))
vi.mock('../services/zmodem', () => ({attachZmodem: () => ({consume: vi.fn(), dispose: vi.fn(), active: () => false})}))
vi.mock('../services/recent', () => ({recordRecentServer: vi.fn()}))
vi.mock('../services/desktop', () => ({ClipboardGetText: vi.fn(), EventsOn: () => () => {}}))
vi.mock('../utils/clipboard', () => ({copyText: mocks.copy}))
vi.mock('../theme/terminal-fonts', async importOriginal => ({
  ...await importOriginal<typeof import('../theme/terminal-fonts')>(),
  loadTerminalFonts: () => Promise.resolve(),
  terminalFontReadyKeys: () => [],
  terminalFontFamilies: () => ['monospace'],
}))
vi.mock('@xterm/xterm', () => ({Terminal: class {
  options: object
  cols = 80
  rows = 24
  buffer = {active: {type: 'normal', baseY: 0, viewportY: 0, length: 0}}
  constructor(options: object) {this.options = options}
  loadAddon() {}
  open() {}
  refresh() {}
  reset() {}
  write(data: string | Uint8Array, parsed?: () => void) { mocks.write(data); parsed?.() }
  focus() {}
  blur() {}
  scrollToBottom() {this.buffer.active.viewportY = this.buffer.active.baseY}
  dispose() {}
  clearTextureAtlas() {}
  attachCustomKeyEventHandler(handler: typeof mocks.keyHandler) {mocks.keyHandler = handler}
  private dataHandler?: (data: string) => void
  input(data: string) { this.dataHandler?.(data) }
  onData(handler: (data: string) => void) {this.dataHandler = handler; return {dispose() {}}}
  onWriteParsed() {return {dispose() {}}}
  onRender() {return {dispose() {}}}
  onScroll() {return {dispose() {}}}
  onSelectionChange() {return {dispose() {}}}
}}))
vi.mock('@xterm/addon-fit', () => ({FitAddon: class {fit() { mocks.fit() }}}))
vi.mock('@xterm/addon-search', () => ({SearchAddon: class {onDidChangeResults() {return {dispose() {}}}}}))
vi.mock('@xterm/addon-webgl', () => ({WebglAddon: class {}}))

const node: ServerNode = {id: 'node', name: 'remote', host: 'example.com', port: 22, user: 'user', group: '', authType: 'password', bgImage: '', blurAmount: 0, envVars: {}}
let wrapper: ReturnType<typeof mount> | undefined
beforeEach(() => {
  vi.clearAllMocks()
  mocks.keyHandler = undefined
  mocks.status = undefined
  mocks.progress = undefined
  mocks.sftpSync = undefined
  mocks.output = undefined
  mocks.takenOver = false
  mocks.webMode = true
  vi.stubGlobal('ResizeObserver', class {observe() {} disconnect() {}})
  setActivePinia(createPinia())
  const settings = useSettingsStore()
  settings.webGLEnabled = false
  settings.sysInfoCollectEnabled = false
  settings.terminalColorMode = 'auto'
  vi.mocked(AttachWebSession).mockResolvedValue({sessionId: 'saved', server: 'remote'})
  vi.mocked(reconnect).mockResolvedValue({sessionId: 'saved', server: 'remote'})
  vi.mocked(sshService.connect).mockResolvedValue({sessionId: 'saved', server: 'remote'})
  vi.mocked(sshService.connectLocal).mockResolvedValue({sessionId: 'saved', server: '服务端终端'})
})
afterEach(() => {wrapper?.unmount(); wrapper = undefined; vi.useRealTimers(); vi.unstubAllGlobals()})

async function setup(local = false) {
  const sessions = useSessionsStore()
  const opened = local ? sessions.openLocalTab() : sessions.openTab(node)
  opened.sessionId = 'saved'
  opened.status = 'connected'
  const tab = sessions.tabs[0]!
  if (tab.kind === 'serial') throw new Error('Expected an SSH or local tab')
  wrapper = mount(TerminalView, {attachTo: document.body, props: {tab}, global: {stubs: {TerminalSudoPopover: true, TerminalCompletionPanel: true, TerminalContextMenu: true, TerminalTransferOverlay: true}}})
  await flushPromises()
  expect(AttachWebSession).toHaveBeenCalledOnce()
  vi.mocked(AttachWebSession).mockClear()
  return {tab, retry: async () => {getDebugTerminal(tab.clientId)!.reconnect(); await flushPromises()}}
}

it.each([false, true])('counts only the first manual login per tab, restored=%s', async restored => {
  const sessions = useSessionsStore()
  const tab = sessions.openTab(node)
  tab.restored = restored
  wrapper = mount(TerminalView, {props: {tab: sessions.tabs[0]! as typeof tab}})
  await flushPromises()
  expect(recordRecentServer).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({id: node.id}), !restored)
  mocks.status!({status: 'disconnected'})
  getDebugTerminal(tab.clientId)!.reconnect()
  await flushPromises()
  expect(recordRecentServer).toHaveBeenNthCalledWith(2, expect.anything(), false)
  window.dispatchEvent(new CustomEvent('terminal:reconnect-active', {detail: tab.clientId}))
  await flushPromises()
  expect(recordRecentServer).toHaveBeenNthCalledWith(3, expect.anything(), false)
})

it('passes the shell directory to SFTP without changing the currently listed path', async () => {
  const {tab} = await setup()
  tab.sftpPath = '/home/user'

  mocks.sftpSync!('/root')
  expect(tab.sftpSyncPath).toBe('/root')
  expect(tab.sftpPath).toBe('/home/user')
})

it('jumps to the command line on Enter after the terminal loses keyboard focus', async () => {
  useUIStore().showWorkspace()
  const {tab} = await setup()
  const terminal = getDebugTerminal(tab.clientId)!.term
  Object.assign(terminal.buffer.active, {baseY: 100, viewportY: 0})
  const focus = vi.spyOn(terminal, 'focus')
  const surface = wrapper!.get('[data-keyboard-native]').element as HTMLElement
  surface.blur()
  expect(document.activeElement).toBe(document.body)

  const enter = new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true})
  expect(document.body.dispatchEvent(enter)).toBe(false)
  expect(terminal.buffer.active.viewportY).toBe(100)
  expect(focus).toHaveBeenCalledOnce()

  surface.focus()
  const repeat = new KeyboardEvent('keydown', {key: 'Enter', repeat: true, bubbles: true, cancelable: true})
  expect(surface.dispatchEvent(repeat)).toBe(false)
  const terminalKeydown = vi.fn()
  surface.addEventListener('keydown', terminalKeydown)
  const nextEnter = new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true})
  expect(surface.dispatchEvent(nextEnter)).toBe(true)
  expect(terminalKeydown).toHaveBeenCalledExactlyOnceWith(nextEnter)
})

it.each([false, true])('returns to the cursor without dropping or duplicating the first character, local=%s', async local => {
  useUIStore().showWorkspace()
  const {tab} = await setup(local)
  const {term} = getDebugTerminal(tab.clientId)!
  expect(term.options.scrollOnUserInput).toBe(true)
  Object.assign(term.buffer.active, {baseY: 100, viewportY: 0})
  ;(document.activeElement as HTMLElement)?.blur()
  const focus = vi.spyOn(term, 'focus')
  const key = new KeyboardEvent('keydown', {key: 'A', shiftKey: true, bubbles: true, cancelable: true})
  expect(document.body.dispatchEvent(key)).toBe(false)
  expect(term.buffer.active.viewportY).toBe(100)
  expect(focus).toHaveBeenCalledOnce()
  expect(mocks.stream.send).toHaveBeenCalledExactlyOnceWith('A')
})

it.each([false, true])('keeps Command, copy and search out of xterm input while reading history, web=%s', async web => {
  useUIStore().showWorkspace()
  const {tab} = await setup()
  mocks.webMode = web
  const {term} = getDebugTerminal(tab.clientId)!
  Object.assign(term.buffer.active, {baseY: 100, viewportY: 20})
  const xterm = document.createElement('div')
  xterm.className = 'xterm'
  const textarea = xterm.appendChild(document.createElement('textarea'))
  wrapper!.get('[data-keyboard-native]').element.appendChild(xterm)
  Object.assign(term, {textarea, hasSelection: () => true, getSelection: () => 'history'})
  textarea.focus()
  // Simulate xterm's eager scroll on keyCode 229, even when the IME emits no text.
  textarea.addEventListener('keydown', event => {
    if (mocks.keyHandler!(event) && event.keyCode === 229) term.scrollToBottom()
  })
  const press = (key: string, code: string, keyCode: number) =>
    textarea.dispatchEvent(new KeyboardEvent('keydown', {key, code, keyCode, metaKey: true, bubbles: true, cancelable: true}))
  expect(press('Meta', 'MetaLeft', 229)).toBe(true)
  expect(press('Process', 'MetaRight', 229)).toBe(true)
  expect(mocks.keyHandler!(new KeyboardEvent('keyup', {key: 'Meta', code: 'MetaLeft'}))).toBe(false)
  expect(press('c', 'KeyC', 229)).toBe(web)
  if (web) expect(mocks.copy).not.toHaveBeenCalled()
  else expect(mocks.copy).toHaveBeenCalledExactlyOnceWith('history')
  expect(press('f', 'KeyF', 70)).toBe(false)
  await flushPromises()
  expect(document.activeElement).toBe(wrapper!.get('[role=search] input').element)
  expect(term.buffer.active.viewportY).toBe(20)
  expect(mocks.stream.send).not.toHaveBeenCalled()
  expect(mocks.keyHandler!(new KeyboardEvent('keydown', {key: 'c', ctrlKey: true}))).toBe(true)
  expect(mocks.keyHandler!(new KeyboardEvent('keydown', {key: 'Process', keyCode: 229, isComposing: true}))).toBe(true)
})

it('leaves focused xterm input, shortcuts, IME and other fields to their native handlers', async () => {
  useUIStore().showWorkspace()
  const {tab} = await setup()
  const {term} = getDebugTerminal(tab.clientId)!
  Object.assign(term.buffer.active, {baseY: 100, viewportY: 20})
  const terminalInput = document.createElement('textarea')
  terminalInput.className = 'xterm-helper-textarea'
  const xterm = document.createElement('div')
  xterm.className = 'xterm'
  xterm.appendChild(terminalInput)
  wrapper!.get('[data-keyboard-native]').element.appendChild(xterm)
  Object.assign(term, {textarea: terminalInput})
  const press = (target: HTMLElement, options: KeyboardEventInit = {}) => {
    target.focus()
    expect(target.dispatchEvent(new KeyboardEvent('keydown', {key: 'i', bubbles: true, cancelable: true, ...options}))).toBe(true)
  }
  press(terminalInput)
  terminalInput.blur()
  press(document.body, {metaKey: true})
  press(document.body, {ctrlKey: true})
  press(document.body, {isComposing: true})
  press(document.body, {key: 'PageUp'})
  const field = document.createElement('input')
  wrapper!.element.appendChild(field)
  press(field)
  expect(term.buffer.active.viewportY).toBe(20)
  expect(mocks.stream.send).not.toHaveBeenCalled()
})

it('leaves Enter to a focused input outside the terminal and to the IME', async () => {
  useUIStore().showWorkspace()
  const {tab} = await setup()
  const {term} = getDebugTerminal(tab.clientId)!
  Object.assign(term.buffer.active, {baseY: 100, viewportY: 0})
  const input = document.createElement('input')
  wrapper!.element.appendChild(input)
  input.focus()
  const enter = new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true})
  expect(input.dispatchEvent(enter)).toBe(true)
  expect(term.buffer.active.viewportY).toBe(0)

  const surface = wrapper!.get('[data-keyboard-native]').element as HTMLElement
  surface.focus()
  const composition = new KeyboardEvent('keydown', {key: 'Enter', isComposing: true, bubbles: true, cancelable: true})
  expect(surface.dispatchEvent(composition)).toBe(true)
  expect(term.buffer.active.viewportY).toBe(0)
})

it('reconnects SSH after a real disconnect instead of attaching to its dead PTY', async () => {
  const {tab, retry} = await setup()
  tab.status = 'disconnected'
  await retry()
  expect(reconnect).toHaveBeenCalledExactlyOnceWith('saved', 80, 24)
  expect(AttachWebSession).not.toHaveBeenCalled()
  expect(tab.status).toBe('connected')
})

it('keeps failed SSH reconnects disconnected so automatic retry remains available', async () => {
  const {tab, retry} = await setup()
  vi.mocked(reconnect).mockRejectedValueOnce(new Error('connection refused'))
  tab.status = 'disconnected'
  await retry()
  expect(tab.status).toBe('disconnected')
  expect(tab.message).toContain('connection refused')
})

it('shows automatic retry progress, errors and recovery in the same banner without writing retry lines', async () => {
  const {tab} = await setup()
  vi.useFakeTimers()
  let failFirstAttempt!: (error: Error) => void
  vi.mocked(reconnect).mockImplementationOnce(() => new Promise((_resolve, reject) => { failFirstAttempt = reject }))
  vi.mocked(reconnect).mockRejectedValueOnce(new Error('still offline'))
  vi.mocked(reconnect).mockImplementationOnce(async () => {
    mocks.output!(new TextEncoder().encode('logged-in> '))
    return {sessionId: 'saved', server: 'remote'}
  })
  mocks.status!({status: 'disconnected'})
  mocks.status!({status: 'disconnected'})

  await vi.advanceTimersByTimeAsync(1999)
  expect(reconnect).not.toHaveBeenCalled()
  const banner = wrapper!.get<HTMLElement>('.disconnect-banner')
  expect(banner.text()).toContain('1 秒后开始第 1 次自动重连')
  await vi.advanceTimersByTimeAsync(1)
  expect(reconnect).toHaveBeenCalledTimes(1)
  mocks.progress!({step: 'tcp', status: 'running'})
  await flushPromises()
  expect(banner.text()).toContain('正在自动重连（第 1 次）')
  expect(banner.text()).toContain('TCP 握手')
  failFirstAttempt(new Error('connection refused'))
  await flushPromises()
  expect(banner.text()).toContain('connection refused')
  expect(banner.text()).toContain('5 秒后开始第 2 次自动重连')
  await vi.advanceTimersByTimeAsync(4999)
  expect(reconnect).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(reconnect).toHaveBeenCalledTimes(2)
  expect(banner.text()).toContain('still offline')
  await vi.advanceTimersByTimeAsync(9999)
  expect(reconnect).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(61)
  expect(reconnect).toHaveBeenCalledTimes(3)
  expect(recordRecentServer).toHaveBeenCalledExactlyOnceWith(expect.anything(), false)
  expect(tab.status).toBe('connected')
  expect(banner.text()).toContain('已恢复连接')
  expect(wrapper!.get('.disconnect-banner').element).toBe(banner.element)
  expect(mocks.write.mock.calls.filter(([data]) => typeof data === 'string').flat().join('')).not.toContain('自动重连')
  expect(mocks.write.mock.calls.some(([data]) => data instanceof Uint8Array && new TextDecoder().decode(data) === 'logged-in> ')).toBe(true)
  expect(mocks.stream.send).not.toHaveBeenCalled()
  expect(mocks.stream.sendInteractive).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(4000)
  expect(wrapper!.find('.disconnect-banner').exists()).toBe(false)
})

it('continues automatic backoff after a brief recovery and resets after a stable connection', async () => {
  await setup()
  vi.useFakeTimers()
  mocks.status!({status: 'disconnected'})
  await vi.advanceTimersByTimeAsync(2000)
  expect(reconnect).toHaveBeenCalledTimes(1)

  mocks.status!({status: 'disconnected'})
  await vi.advanceTimersByTimeAsync(2000)
  expect(reconnect).toHaveBeenCalledTimes(1)
  expect(wrapper!.get('.disconnect-banner').text()).toContain('3 秒后开始第 2 次自动重连')
  await vi.advanceTimersByTimeAsync(3000)
  expect(reconnect).toHaveBeenCalledTimes(2)

  await vi.advanceTimersByTimeAsync(30_000)
  mocks.status!({status: 'disconnected'})
  await vi.advanceTimersByTimeAsync(2000)
  expect(reconnect).toHaveBeenCalledTimes(3)
})

it('shows the Enter shortcut and reconnects immediately during the countdown', async () => {
  useUIStore().showWorkspace()
  await setup()
  vi.useFakeTimers()
  mocks.status!({status: 'disconnected'})
  await flushPromises()
  const banner = wrapper!.get<HTMLElement>('.disconnect-banner')
  expect(banner.text()).toContain('按 Enter 立即重连')
  expect(banner.text()).toContain('2 秒后开始第 1 次自动重连')

  banner.element.focus()
  await banner.trigger('keydown', {key: 'Enter'})
  await flushPromises()
  expect(reconnect).toHaveBeenCalledOnce()
  expect(banner.text()).toContain('已恢复连接')
  await vi.advanceTimersByTimeAsync(2000)
  expect(reconnect).toHaveBeenCalledOnce()
  expect(document.activeElement).toBe(wrapper!.get('[data-keyboard-native]').element)
  expect(mocks.stream.send).not.toHaveBeenCalled()
})

it('restarts a connected tab with updated settings and keeps its tab identity', async () => {
  const {tab} = await setup()
  const sessions = useSessionsStore()
  sessions.syncServerNode({...node, host: 'updated.example.com'})
  window.dispatchEvent(new CustomEvent('terminal:reconnect-active', {detail: tab.clientId}))
  await flushPromises()

  expect(sshService.disconnect).toHaveBeenCalledExactlyOnceWith('saved')
  expect(sshService.connect).toHaveBeenCalledWith(expect.any(String), expect.objectContaining({host: 'updated.example.com'}), 80, 24, true)
  expect(tab.status).toBe('connected')
  expect(sessions.tabs.map(item => item.clientId)).toEqual([tab.clientId])
})

it('takes an existing stream back without restarting SSH', async () => {
  const {tab, retry} = await setup()
  mocks.takenOver = true
  tab.status = 'disconnected'
  await retry()
  expect(AttachWebSession).toHaveBeenCalledExactlyOnceWith('saved', 80, 24)
  expect(reconnect).not.toHaveBeenCalled()
})

it('preserves a retained session when its old view unmounts during attachment', async () => {
  const {tab} = await setup()
  let attached!: (result: {sessionId: string; server: string}) => void
  vi.mocked(AttachWebSession).mockImplementationOnce(() => new Promise(resolve => {attached = resolve}))
  mocks.takenOver = true
  tab.status = 'disconnected'
  getDebugTerminal(tab.clientId)!.reconnect()
  await flushPromises()
  wrapper!.unmount()
  wrapper = undefined
  attached({sessionId: 'saved', server: 'remote'})
  await flushPromises()
  expect(sshService.disconnect).not.toHaveBeenCalled()
  expect(DetachWebSession).toHaveBeenCalledWith('saved')
})

it.each(['local', 'ssh'] as const)('removes a closed %s session before creating its replacement', async kind => {
  const {tab, retry} = await setup(kind === 'local')
  tab.status = 'closed'
  await retry()
  const connect = kind === 'local' ? sshService.connectLocal : sshService.connect
  expect(sshService.disconnect).toHaveBeenCalledWith('saved')
  expect(connect).toHaveBeenCalledOnce()
  expect(vi.mocked(sshService.disconnect).mock.invocationCallOrder[0]).toBeLessThan(vi.mocked(connect).mock.invocationCallOrder[0]!)
  expect(AttachWebSession).not.toHaveBeenCalled()
})


it.each(['ssh', 'local'] as const)('attaches a detached %s view and never disconnects the original session', async kind => {
  mocks.webMode = false
  const sessions = useSessionsStore()
  const tab = kind === 'local' ? sessions.openLocalTab() : sessions.openTab(node)
  tab.sessionId = 'existing'
  tab.attached = true
  tab.status = 'connected'
  vi.mocked(AttachDesktopSession).mockResolvedValue({sessionId:'existing',server:'original'})
  wrapper = mount(TerminalView, {props:{tab}, global:{stubs:{TerminalConnectionOverlay:true, TerminalSudoPopover:true, TerminalCompletionPanel:true, TerminalContextMenu:true, TerminalTransferOverlay:true}}})
  await flushPromises()
  expect(AttachDesktopSession).toHaveBeenCalledExactlyOnceWith('existing')
  // Simulate xterm answering DSR during asynchronous parsing. Historic bytes
  // cannot initiate a write, a clipboard operation or a fresh transfer.
  useUIStore().showWorkspace()
  const terminal = getDebugTerminal(tab.clientId)!.term
  mocks.write.mockImplementationOnce(() => terminal.input('\x1b[1;1R'))
  mocks.snapshot!(new TextEncoder().encode('history\x1b]52;c;YQ==\x07\x1b[6n'))
  expect(mocks.write).toHaveBeenLastCalledWith('history\x1b[6n\x18')
  expect(mocks.stream.send).not.toHaveBeenCalled()
  expect(mocks.stream.sendInteractive).not.toHaveBeenCalled()
  expect(sshService.connect).not.toHaveBeenCalled()
  expect(sshService.connectLocal).not.toHaveBeenCalled()
  wrapper.unmount(); wrapper = undefined
  await flushPromises()
  expect(sshService.disconnect).not.toHaveBeenCalled()
  expect(DetachWebSession).not.toHaveBeenCalled()
})

it.each([
  [1, 1], [10, 1], [30, 1], [30, 4],
])('fits only visible panes on a focus burst (%i terminals, %i visible)', async (count, visible) => {
  mocks.webMode = false
  const sessions = useSessionsStore()
  const views: ReturnType<typeof mount>[] = []
  const observers: Array<() => void> = []
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { observers.push(callback) }
    observe() {}
    disconnect() {}
  })
  const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(960)
  const height = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(600)
  const frame = new Map<number, FrameRequestCallback>()
  let id = 0
  vi.stubGlobal('requestAnimationFrame', (fn: FrameRequestCallback) => { frame.set(++id, fn); return id })
  vi.stubGlobal('cancelAnimationFrame', (id: number) => frame.delete(id))
  const flushFrame = () => {
    const now = [...frame.values()]
    frame.clear()
    now.forEach(fn => fn(performance.now()))
  }
  vi.mocked(sshService.connectLocal).mockImplementation(async sessionId => ({sessionId, server: 'local'}))
  try {
    for (let i = 0; i < count; i++) {
      const tab = sessions.openLocalTab()
      const view = mount(TerminalView, {attachTo: document.body, props: {tab, paneId: 'pane-' + i},
        global: {stubs: {TerminalConnectionOverlay: true, TerminalSudoPopover: true, TerminalCompletionPanel: true,
          TerminalContextMenu: true, TerminalTransferOverlay: true}}})
      if (i >= visible) Object.defineProperty(view.get('[data-keyboard-native]').element, 'clientWidth', {value: 0, configurable: true})
      views.push(view)
    }
    await flushPromises()
    observers.forEach(measure => measure())
    flushFrame()
    mocks.fit.mockClear()
    vi.mocked(ResizeDesktopSession).mockClear()
    for (let i = 0; i < 3; i++) window.dispatchEvent(new Event('focus'))
    flushFrame()
    expect(mocks.fit).toHaveBeenCalledTimes(visible)
    expect(ResizeDesktopSession).toHaveBeenCalledTimes(visible)
    observers.forEach(measure => measure())
    observers.forEach(measure => measure())
    flushFrame()
    expect(mocks.fit).toHaveBeenCalledTimes(2 * visible)
    expect(ResizeDesktopSession).toHaveBeenCalledTimes(visible)
    const first = getDebugTerminal(sessions.tabs[0].clientId)!.term
    Object.assign(first, {cols: 121})
    observers.forEach(measure => measure())
    flushFrame()
    expect(ResizeDesktopSession).toHaveBeenCalledTimes(visible + 1)
    expect(ResizeDesktopSession).toHaveBeenLastCalledWith(sessions.tabs[0].sessionId, 121, 24)
    if (count > visible) {
      const last = getDebugTerminal(sessions.tabs.at(-1)!.clientId)!.term
      Object.assign(last.buffer.active, {baseY: 900, viewportY: 117})
      const refresh = vi.spyOn(last, 'refresh')
      const settings = useSettingsStore()
      const size = last.options.fontSize!
      settings.fonts.terminalFontSize = size + 1
      settings.uiScale = 125
      await flushPromises()
      flushFrame()
      expect(last.options.fontSize).toBe(size)
      expect(refresh).not.toHaveBeenCalled()
      Object.defineProperty(views.at(-1)!.get('[data-keyboard-native]').element, 'clientWidth', {value: 960})
      observers.forEach(measure => measure())
      flushFrame()
      expect(last.options.fontSize).toBe(size + 1)
      expect(last.buffer.active.viewportY).toBe(117)
      expect(last.options.scrollback).toBe(5000)
      expect(refresh).toHaveBeenCalledOnce()
      expect(ResizeDesktopSession).toHaveBeenLastCalledWith(sessions.tabs.at(-1)!.sessionId, 80, 24)
    }
    window.dispatchEvent(new Event('focus'))
  } finally {
    views.forEach(view => view.unmount())
    width.mockRestore()
    height.mockRestore()
  }
  expect(frame.size).toBe(0)
}, 30000)

it.each(['ssh', 'local'] as const)('reopens the existing %s PTY after reload and ends it only on an explicit close', async kind => {
  mocks.webMode = false
  const sessions = useSessionsStore()
  const tab = kind === 'local' ? sessions.openLocalTab() : sessions.openTab(node)
  tab.sessionId = 'live'
  tab.recovered = true
  tab.status = 'connected'
  vi.mocked(AttachDesktopSession).mockResolvedValue({sessionId:'live',server:'original'})
  const attach = () => mount(TerminalView, {props:{tab}, global:{stubs:{TerminalConnectionOverlay:true, TerminalSudoPopover:true, TerminalCompletionPanel:true, TerminalContextMenu:true, TerminalTransferOverlay:true}}})
  wrapper = attach()
  await flushPromises()
  expect(AttachDesktopSession).toHaveBeenCalledExactlyOnceWith('live')
  expect(tab.recovered).toBe(false)
  expect(mocks.snapshot).toBeTypeOf('function')
  wrapper.unmount()
  expect(sshService.disconnect).not.toHaveBeenCalled()
  tab.recovered = true
  wrapper = attach()
  await flushPromises()
  expect(AttachDesktopSession).toHaveBeenCalledTimes(2)
  expect(sshService.connect).not.toHaveBeenCalled()
  expect(sshService.connectLocal).not.toHaveBeenCalled()
  sessions.closeTab(tab.clientId, true)
  wrapper.unmount()
  wrapper = undefined
  expect(sshService.disconnect).toHaveBeenCalledExactlyOnceWith('live')
})

async function failedRecovery(kind: 'ssh' | 'local') {
  mocks.webMode = false
  const sessions = useSessionsStore()
  if (kind === 'local') sessions.openLocalTab()
  else sessions.openTab(node)
  const tab = sessions.tabs[0]!
  if (tab.kind === 'serial') throw new Error('expected terminal')
  tab.sessionId = tab.clientId
  tab.status = 'connected'
  tab.recovered = true
  vi.mocked(AttachDesktopSession).mockRejectedValueOnce(new Error('attach failed'))
  wrapper = mount(TerminalView, {props: {tab}, global: {stubs: {TerminalConnectionOverlay: true, TerminalSudoPopover: true, TerminalCompletionPanel: true, TerminalContextMenu: true, TerminalTransferOverlay: true}}})
  await flushPromises()
  expect(tab.status).toBe('error')
  expect(sshService.connect).not.toHaveBeenCalled()
  expect(sshService.connectLocal).not.toHaveBeenCalled()
  return {tab, retry: async () => {getDebugTerminal(tab.clientId)!.reconnect(); await flushPromises()}}
}

it.each(['ssh', 'local'] as const)('opens a fresh %s connection on explicit retry after the recovered PTY expired', async kind => {
  const {tab, retry} = await failedRecovery(kind)
  vi.mocked(DesktopRecoveryStatus).mockResolvedValueOnce('closed')
  await retry()
  expect(DesktopRecoveryStatus).toHaveBeenCalledWith(tab.clientId, kind, tab.createdAt)
  expect(tab.status).toBe('connected')
  expect(tab.recovered).toBe(false)
  expect(AttachDesktopSession).toHaveBeenCalledOnce()
  expect(kind === 'local' ? sshService.connectLocal : sshService.connect).toHaveBeenCalledOnce()
  expect(sshService.disconnect).not.toHaveBeenCalled()
  expect(mocks.snapshot).toBeUndefined()
})

it('reconnects a retained SSH session and opens the missing stream after a failed attachment', async () => {
  const {tab, retry} = await failedRecovery('ssh')
  vi.mocked(DesktopRecoveryStatus).mockResolvedValueOnce('disconnected')
  await retry()
  expect(reconnect).toHaveBeenCalledExactlyOnceWith(tab.clientId, 80, 24)
  expect(tab.status).toBe('connected')
  expect(tab.bindingPending).toBe(false)
  expect(mocks.snapshot).toBeTypeOf('function')
  expect(sshService.connect).not.toHaveBeenCalled()
})

it('keeps the original connection across a locked retry and resets a split character on a gap', async () => {
  const {tab, retry} = await failedRecovery('local')
  vi.mocked(DesktopRecoveryStatus).mockRejectedValueOnce(new Error('locked')).mockResolvedValueOnce('connected')
  await retry()
  expect(tab.recovered).toBe(true)
  expect(tab.status).toBe('error')
  vi.mocked(AttachDesktopSession).mockResolvedValueOnce({sessionId: tab.clientId, server: 'local'})
  await retry()
  expect(tab.status).toBe('connected')
  expect(sshService.connectLocal).not.toHaveBeenCalled()
  expect(sshService.disconnect).not.toHaveBeenCalled()
  const bytes = new TextEncoder().encode('中')
  mocks.snapshot!(bytes.slice(0, 2))
  mocks.output!(bytes.slice(2))
  expect(mocks.write).toHaveBeenLastCalledWith('中')
  mocks.snapshot!(bytes.slice(0, 2))
  mocks.gap!(5)
  mocks.write.mockClear()
  mocks.output!(bytes.slice(2))
  expect(mocks.write).not.toHaveBeenCalledWith('中')
  expect(mocks.stream.send).not.toHaveBeenCalled()
})
