import {beforeEach, expect, it, vi} from 'vitest'
import {computed} from 'vue'
import type {ServerNode, ServerSessionTab, SysInfoSnapshot} from '../types'
import {sshTarget} from '../utils/terminal-groups'
import {createWorkspaceCollectors, setSysInfoRealtime} from './sysinfo'

const mock = vi.hoisted(() => ({
  start: vi.fn(async () => {}),
  stop: vi.fn(async () => {}),
  realtime: vi.fn(async () => {}),
  idle: vi.fn(async () => {}),
  cache: vi.fn(),
  listeners: new Map<string, (snapshot: SysInfoSnapshot) => void>(),
}))
vi.mock('./backend', () => ({
  StartSysInfoCollector: mock.start,
  StopSysInfoCollector: mock.stop,
  SetSysInfoRealtime: mock.realtime,
  SetSysInfoIdle: mock.idle,
}))
vi.mock('./desktop', () => ({
  EventsOn: (event: string, callback: (snapshot: SysInfoSnapshot) => void) => {
    mock.listeners.set(event, callback)
    return () => { if (mock.listeners.get(event) === callback) mock.listeners.delete(event) }
  },
}))
vi.mock('./serverSnapshot', () => ({cacheServerSnapshot: mock.cache}))

const node: ServerNode = {
  id: 'server', name: 'Server', host: 'localhost', port: 22, user: 'root',
  group: '', authType: 'password', bgImage: '', blurAmount: 0, envVars: {},
}
function tab(id: string): ServerSessionTab {
  return {
    clientId: id, sessionId: id, serverName: node.name, status: 'connected', createdAt: 0,
    node, host: node.host, user: node.user, sftpPath: '/', sshTarget: sshTarget(node, id, []),
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  mock.listeners.clear()
})

it('shares a pending start and snapshot, hands off only when the source closes, and drops stale events', async () => {
  const [a, b, c] = ['a', 'b', 'c'].map(tab) as [ServerSessionTab, ServerSessionTab, ServerSessionTab]
  const service = createWorkspaceCollectors()
  const sync = (tabs: ServerSessionTab[], enabled = true) => service.setSessions(tabs, true, enabled, false, () => true)
  let start!: () => void
  mock.start.mockImplementationOnce(() => new Promise<void>(resolve => { start = resolve }))
  const jobs = [sync([a]), sync([a, b]), sync([a, b, c])]
  await vi.waitFor(() => expect(mock.start).toHaveBeenCalledExactlyOnceWith('a'))
  start()
  await Promise.all(jobs)
  const aEvent = mock.listeners.get('sysinfo:snapshot:a')!
  const snapshot = {sessionId: 'a', memTotalMb: 4096} as SysInfoSnapshot
  aEvent(snapshot)
  expect(service.metricsFor(c, true)?.snapshot).toEqual(snapshot)
  expect(mock.cache).toHaveBeenCalledWith(node, snapshot)
  expect(mock.start).toHaveBeenCalledTimes(1)
  await sync([a, c])
  expect(mock.stop).not.toHaveBeenCalled()
  await sync([c])
  expect(mock.stop).toHaveBeenCalledExactlyOnceWith('a')
  expect(mock.start.mock.calls).toEqual([['a'], ['c']])
  expect(mock.stop.mock.invocationCallOrder[0]).toBeLessThan(mock.start.mock.invocationCallOrder[1]!)
  aEvent(snapshot)
  expect(service.metricsFor(c, true)?.snapshot).toBeNull()
  expect(mock.cache).toHaveBeenCalledTimes(1)
  await sync([c], false)
  expect(mock.listeners.size).toBe(0)
  expect(service.metricsFor(c, true)).toBeNull()
})

it('coalesces manual refreshes and restores individual realtime preferences on exit', async () => {
  const [a, b] = ['realtime-a', 'realtime-b'].map(tab) as [ServerSessionTab, ServerSessionTab]
  const service = createWorkspaceCollectors()
  await setSysInfoRealtime(a.sessionId, true)
  await service.setSessions([a, b], true, true, false, () => true)
  const shared = service.metricsFor(b, true)!
  expect(shared.realtime).toBe(true)
  await shared.setRealtime(false)
  await Promise.all([shared.refresh(), shared.refresh()])
  expect(mock.start.mock.calls).toEqual([[a.sessionId], [a.sessionId]])
  await service.setSessions([b], true, true, false, () => true)
  expect(service.metricsFor(b, true)?.realtime).toBe(false)
  await service.setSessions([a, b], false, true, false, () => true)
  expect(service.metricsFor(a, false)?.realtime).toBe(true)
  expect(service.metricsFor(b, false)?.realtime).toBe(false)
})


it('reacts to the default realtime preference for an independent collector', async () => {
  const service = createWorkspaceCollectors()
  const session = tab('default-realtime')
  await service.setSessions([session], false, true, false, () => true)
  const realtime = computed(() => service.metricsFor(session, false)?.realtime)
  expect(realtime.value).toBe(false)
  await service.setSessions([session], false, true, true, () => true)
  expect(realtime.value).toBe(true)
  expect(mock.start).toHaveBeenCalledExactlyOnceWith(session.sessionId)
})

it('keeps only the active status bar and monitor source at full polling frequency', async () => {
  const service = createWorkspaceCollectors()
  const [a, b] = [tab('active'), tab('other')]
  await service.visibilityChanged(a.sessionId)
  await service.setSessions([a, b], false, true, true, () => true)
  expect(mock.idle.mock.calls).toEqual([['other', true]])
  await service.visibilityChanged(b.sessionId)
  await service.visibilityChanged(b.sessionId)
  expect(mock.idle.mock.calls).toEqual([['other', true], ['active', true], ['other', false]])
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
  try {
    await service.visibilityChanged(b.sessionId)
    expect(mock.idle).toHaveBeenLastCalledWith('other', true)
  } finally {
    hidden.mockRestore()
  }
  await service.visibilityChanged(b.sessionId)
  expect(mock.idle).toHaveBeenLastCalledWith('other', false)
  expect(mock.start).toHaveBeenCalledTimes(2)
  expect(mock.stop).not.toHaveBeenCalled()
})
