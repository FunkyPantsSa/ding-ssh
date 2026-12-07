import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import TerminalView from './TerminalView.vue'
import {useSessionsStore} from '../stores/sessions'
import {useSettingsStore} from '../stores/settings'
import {getDebugTerminal} from '../debug/registry'
import {AttachWebSession, DetachWebSession, AttachDesktopSession} from '../services/backend'
import {reconnect, sshService} from '../services/ssh'
import type {ServerNode} from '../types'

const mocks = vi.hoisted(() => ({webMode: true, takenOver: false, stream: {send: vi.fn(), sendInteractive: vi.fn(), sendResize: vi.fn(), close: vi.fn(), isOpen: () => true, wasTakenOver: () => mocks.takenOver}}))
vi.mock('../services/web-runtime', () => ({isWebMode: () => mocks.webMode, serverTerminalEnabled: () => true, localTerminalLabel: () => '服务端终端'}))
vi.mock('../services/backend', () => ({AttachDesktopSession: vi.fn(), ResizeDesktopSession: vi.fn().mockResolvedValue(undefined), AttachWebSession: vi.fn(), DetachWebSession: vi.fn().mockResolvedValue(undefined), LogClient: vi.fn().mockResolvedValue(undefined), SetLogTrace: vi.fn()}))
vi.mock('../services/ssh', () => ({
  onSessionOutput: () => () => {}, onSessionProgress: () => () => {}, onSessionStatus: () => () => {}, onSudoPrompt: () => () => {}, onSftpSyncPath: () => () => {},
  reconnect: vi.fn(),
  sshService: {connect: vi.fn(), connectLocal: vi.fn(), disconnect: vi.fn().mockResolvedValue(undefined)},
}))
vi.mock('../services/terminal-stream', () => ({openTerminalStream: () => mocks.stream}))
vi.mock('../services/zmodem', () => ({attachZmodem: () => ({consume: vi.fn(), dispose: vi.fn(), active: () => false})}))
vi.mock('../services/recent', () => ({recordRecentServer: vi.fn()}))
vi.mock('../services/desktop', () => ({ClipboardGetText: vi.fn()}))
vi.mock('../theme/terminal-fonts', () => ({loadTerminalFonts: () => Promise.resolve(), terminalFontReadyKeys: () => [], terminalFontFamilies: () => ['monospace']}))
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
  write() {}
  focus() {}
  dispose() {}
  clearTextureAtlas() {}
  attachCustomKeyEventHandler() {}
  onData() {return {dispose() {}}}
  onWriteParsed() {return {dispose() {}}}
  onRender() {return {dispose() {}}}
  onScroll() {return {dispose() {}}}
  onSelectionChange() {return {dispose() {}}}
}}))
vi.mock('@xterm/addon-fit', () => ({FitAddon: class {fit() {}}}))
vi.mock('@xterm/addon-search', () => ({SearchAddon: class {onDidChangeResults() {return {dispose() {}}}}}))
vi.mock('@xterm/addon-webgl', () => ({WebglAddon: class {}}))

const node: ServerNode = {id: 'node', name: 'remote', host: 'example.com', port: 22, user: 'user', group: '', authType: 'password', bgImage: '', blurAmount: 0, envVars: {}}
let wrapper: ReturnType<typeof mount> | undefined
beforeEach(() => {
  vi.clearAllMocks()
  mocks.takenOver = false
  mocks.webMode = true
  vi.stubGlobal('ResizeObserver', class {observe() {} disconnect() {}})
  setActivePinia(createPinia())
  const settings = useSettingsStore()
  settings.webGLEnabled = false
  settings.sysInfoCollectEnabled = false
  vi.mocked(AttachWebSession).mockResolvedValue({sessionId: 'saved', server: 'remote'})
  vi.mocked(reconnect).mockResolvedValue({sessionId: 'saved', server: 'remote'})
  vi.mocked(sshService.connect).mockResolvedValue({sessionId: 'saved', server: 'remote'})
  vi.mocked(sshService.connectLocal).mockResolvedValue({sessionId: 'saved', server: '服务端终端'})
})
afterEach(() => {wrapper?.unmount(); wrapper = undefined; vi.unstubAllGlobals()})

async function setup(local = false) {
  const sessions = useSessionsStore()
  const opened = local ? sessions.openLocalTab() : sessions.openTab(node)
  opened.sessionId = 'saved'
  opened.status = 'connected'
  const tab = sessions.tabs[0]!
  wrapper = mount(TerminalView, {props: {tab}, global: {stubs: {TerminalConnectionOverlay: true, TerminalSudoPopover: true, TerminalCompletionPanel: true, TerminalContextMenu: true, TerminalTransferOverlay: true}}})
  await flushPromises()
  expect(AttachWebSession).toHaveBeenCalledOnce()
  vi.mocked(AttachWebSession).mockClear()
  return {tab, retry: async () => {getDebugTerminal(tab.clientId)!.reconnect(); await flushPromises()}}
}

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
  expect(sshService.connect).not.toHaveBeenCalled()
  expect(sshService.connectLocal).not.toHaveBeenCalled()
  wrapper.unmount(); wrapper = undefined
  await flushPromises()
  expect(sshService.disconnect).not.toHaveBeenCalled()
  expect(DetachWebSession).not.toHaveBeenCalled()
})
