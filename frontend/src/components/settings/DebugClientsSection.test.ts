import {DOMWrapper, flushPromises, mount} from '@vue/test-utils'
import {expect, it, vi} from 'vitest'
import DebugClientsSection from './DebugClientsSection.vue'
import {ListDebugClients, ListDebugPermissionRequests, ResolveDebugPermissionRequest} from '../../services/backend'

vi.mock('../../services/backend', () => ({
  CreateDebugClient: vi.fn(),
  GetServers: vi.fn().mockResolvedValue([]),
  ListDebugClients: vi.fn().mockResolvedValue([]),
  ListSessions: vi.fn().mockResolvedValue([]),
  ListDebugPermissionRequests: vi.fn(),
  ResolveDebugPermissionRequest: vi.fn().mockResolvedValue(undefined),
  RevokeDebugClient: vi.fn(),
}))
vi.mock('../../services/desktop', () => ({EventsOn: () => () => {}}))
vi.mock('../../utils/clipboard', () => ({copyText: vi.fn()}))

it('fills the approval editor from the request and submits the reviewed rule', async () => {
  vi.mocked(ListDebugPermissionRequests).mockResolvedValueOnce([{
    requestId: 'request-1', requesterId: 'client-1', reason: 'Read release reports', sourceTool: 'sftp.patch', expiresAt: Date.now() + 60_000,
    draft: {
      name: 'Publisher', capabilities: ['fs.remote.read', 'fs.remote.write'], sessionIds: ['s1'], serverIds: [],
      readPaths: ['/srv'], writePaths: ['/tmp/artifact'], durationMinutes: 60,
    },
  }]).mockResolvedValue([])
  const view = mount(DebugClientsSection, {attachTo: document.body})
  await flushPromises()
  expect(view.text()).toContain('来自操作审批')
  await view.findAll('button').find(button => button.text() === '查看并编辑')!.trigger('click')

  const editor = new DOMWrapper(document.querySelector<HTMLElement>('[role="dialog"]')!)
  const readPath = () => editor.get<HTMLTextAreaElement>('#debug-read-paths')
  const writePath = () => editor.get<HTMLTextAreaElement>('#debug-write-paths')
  const approve = () => editor.findAll('button').find(button => button.text() === '批准规则（需系统确认）')!.trigger('click')
  expect(readPath().element.value).toBe('/srv')
  expect(writePath().element.value).toBe('/tmp/artifact')
  const originalReadInput = readPath().element
  originalReadInput.focus()
  await readPath().setValue('/srv/reports,archive\nrelative\n/')
  expect(document.activeElement).toBe(originalReadInput)
  await approve()
  expect(editor.get('#debug-read-paths-error').text()).toContain('第 2, 3 行路径无效')
  expect(readPath().attributes('aria-invalid')).toBe('true')
  expect(ResolveDebugPermissionRequest).not.toHaveBeenCalled()

  const readPaths = ['/srv/reports,archive', '/var/app logs']
  const writePaths = ['/tmp/releases', '/tmp/logs']
  await readPath().setValue('/srv//reports,archive/./\n/var/app logs\n/srv/reports,archive')
  await writePath().setValue('/tmp//releases/./\n/tmp/logs/')
  await editor.get('input[type="number"]').setValue('15')
  vi.mocked(ListDebugClients).mockResolvedValueOnce([{
    id: 'client-2', name: 'Publisher', capabilities: ['fs.remote.read', 'fs.remote.write'], sessionIds: ['s1'],
    serverIds: [], readPaths, writePaths, allTargets: false, expiresAt: Date.now() + 15 * 60_000,
  }])
  await approve()
  await flushPromises()

  const [id, approved, rule] = vi.mocked(ResolveDebugPermissionRequest).mock.calls[0]
  expect([id, approved]).toEqual(['request-1', true])
  expect(JSON.parse(rule)).toMatchObject({name: 'Publisher', sessionIds: ['s1'], readPaths, writePaths, durationMinutes: 15})
  expect(view.findAll('[aria-label="客户端可读路径"] code').map(path => path.text())).toEqual(readPaths)
  expect(view.findAll('[aria-label="客户端可写路径"] code').map(path => path.text())).toEqual(writePaths)
  view.unmount()
})
