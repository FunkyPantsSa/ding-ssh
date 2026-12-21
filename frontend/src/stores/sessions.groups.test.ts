import {beforeEach, describe, expect, it, vi} from 'vitest'
import {createPinia, setActivePinia} from 'pinia'
import {flushPromises} from '@vue/test-utils'
import {useSessionsStore} from './sessions'
import {useServersStore} from './servers'
import {confirmTabs} from '../services/closeConfirmation'
import {defaultSerialOptions} from '../utils/serial'
import {terminalAddress, terminalGroupKey, terminalName} from '../utils/terminal-groups'
import type {ServerNode} from '../types'

vi.mock('../services/closeConfirmation', () => ({confirmTabs: vi.fn(), needsTabConfirmation: () => true}))
const node = (patch: Partial<ServerNode> = {}): ServerNode => ({
  id: 'connection', name: 'Server', host: 'EXAMPLE.test', user: 'Root', port: 0, group: '',
  authType: 'password', bgImage: '', blurAmount: 0, envVars: {}, ...patch,
})

beforeEach(() => { setActivePinia(createPinia()); vi.resetAllMocks() })

describe('grouped terminals', () => {
  it('keeps saved identity, effective SSH target, and jump route separate from display names', () => {
    const sessions = useSessionsStore()
    const servers = useServersStore()
    servers.servers = [node({id: 'hop', host: 'gateway.test'})]
    const config = node({jumpServerIds: ['hop']})
    const a = sessions.openTab(config)
    const b = sessions.openTab({...config, name: 'New name', host: 'example.test.', port: 22})
    const otherRecord = sessions.openTab({...config, id: 'another'})
    const otherUser = sessions.openTab({...config, user: 'root'})
    servers.servers[0] = node({id: 'hop', host: 'new-gateway.test'})
    const later = sessions.openTab(config)
    expect(sessions.groups.map(group => group.tabs.map(tab => tab.clientId))).toEqual([
      [a.clientId, b.clientId], [otherRecord.clientId], [otherUser.clientId], [later.clientId],
    ])

    const changed = {...config, host: 'new-target.test'}
    sessions.syncServerNode(changed)
    expect(terminalAddress(a)).toBe('Root@EXAMPLE.test:22')
    sessions.renameTerminal(a.clientId, '  service logs  ')
    sessions.updateTarget(a.clientId, sessions.targetFor(changed, a.clientId))
    expect(terminalAddress(a)).toBe('Root@new-target.test:22')
    expect(terminalName(a)).toBe('service logs')
  })

  it('isolates temporary credentials and keeps the identity of an explicit duplicate', () => {
    const sessions = useSessionsStore()
    const a = sessions.openTab(node({id: 'temp-1'}))
    const b = sessions.openTab(node({id: 'temp-2', host: 'example.test', port: 22}))
    const c = sessions.openTab(node({id: 'temp-3', password: 'temporary-password'}))
    const d = sessions.openTab(c.node, true, c.sshTarget)
    expect(sessions.groups.map(group => group.tabs.map(tab => tab.clientId))).toEqual([
      [a.clientId, b.clientId], [c.clientId, d.clientId],
    ])
    expect(terminalGroupKey(c)).not.toContain('temporary-password')
  })

  it('remembers selection and stable numbering through ordering and group-local close fallback', () => {
    const sessions = useSessionsStore()
    const a = sessions.openTab(node())
    const other = sessions.openTab(node({id: 'other'}))
    const b = sessions.openTab(node())
    const c = sessions.openTab(node())
    sessions.setMergeTerminals(true)
    sessions.activateTab(b.clientId)
    sessions.activateTab(other.clientId)
    sessions.activateGroup(terminalGroupKey(a))
    expect(sessions.activeId).toBe(b.clientId)
    sessions.moveGroupTab(c.clientId, a.clientId, 'before')
    expect(sessions.tabs.map(tab => tab.clientId)).toEqual([c.clientId, other.clientId, a.clientId, b.clientId])
    expect(c.terminalNumber).toBe(3)
    sessions.closeTab(b.clientId, true)
    expect(sessions.activeId).toBe(a.clientId)
    expect(sessions.openTab(node()).terminalNumber).toBe(2)
  })

  it('reuses the first free number without renumbering surviving terminals', () => {
    const sessions = useSessionsStore()
    const [one, two, three, four, five, six, seven, eight] = Array.from({length: 8}, () => sessions.openTab(node()))
    sessions.renameTerminal(five!.clientId, 'Logs')
    sessions.closeTabs([six!.clientId, seven!.clientId, eight!.clientId], true)
    expect(sessions.openTab(node()).terminalNumber).toBe(6)
    sessions.closeTab(three!.clientId, true)
    expect(sessions.openTab(node()).terminalNumber).toBe(3)
    expect([one, two, four, five].map(tab => tab!.terminalNumber)).toEqual([1, 2, 4, 5])
    expect(terminalName(five!)).toBe('Logs')
  })

  it('can drag the active tab to create the first split using a same-group peer', () => {
    const sessions = useSessionsStore()
    const other = sessions.openTab(node({id: 'other'}))
    const first = sessions.openTab(node())
    const active = sessions.openTab(node())
    sessions.setMergeTerminals(true)
    expect(sessions.singlePaneSplitTarget(active.clientId)).toBe(first.clientId)
    expect(sessions.singlePaneSplitTarget(first.clientId)).toBe(active.clientId)
    sessions.setPaneViewport(440, 600, 740)
    expect(sessions.mergeTabsForSplit(active.clientId, first.clientId, 'right')).toBe(true)
    expect(sessions.collectLeaves(sessions.panes!).map(pane => pane.paneActiveId)).toEqual([first.clientId, active.clientId])
    sessions.cancelSplit()
    sessions.closeTab(first.clientId, true)
    sessions.activateTab(active.clientId)
    expect(sessions.singlePaneSplitTarget(active.clientId)).toBe('')
    sessions.setMergeTerminals(false)
    expect(sessions.singlePaneSplitTarget(active.clientId)).toBe(other.clientId)
  })

  it('suspends mixed layouts and prunes closed terminals before restoring them', () => {
    const sessions = useSessionsStore()
    const a = sessions.openTab(node())
    const b = sessions.openTab(node({id:'other'}))
    const c = sessions.openTab(node())
    const d = sessions.openTab(node())
    sessions.mergeTabsForSplit(b.clientId, a.clientId, 'right')
    sessions.mergeTabsForSplit(c.clientId, a.clientId, 'down')
    const original = sessions.panes!.id
    sessions.setMergeTerminals(true)
    expect(sessions.panes).toBeNull()
    expect(sessions.planSplit(b.clientId, a.clientId, 'right')).toBeNull()
    expect(sessions.mergeTabsForSplit(d.clientId, a.clientId, 'right')).toBe(true)
    sessions.closeTab(c.clientId, true)
    sessions.activateTab(d.clientId)
    sessions.setMergeTerminals(false)
    expect(sessions.panes?.id).toBe(original)
    expect(sessions.collectLeaves(sessions.panes!).map(leaf => leaf.paneActiveId)).toEqual([a.clientId, b.clientId])
    expect(sessions.activeId).toBe(d.clientId)
    expect(sessions.splitShown).toBe(false)
    sessions.activateTab(a.clientId)
    expect(sessions.splitShown).toBe(true)
  })

  it('requires explicit replacement outside the current tree and validates pane sizes', () => {
    const sessions = useSessionsStore()
    const a = sessions.openTab(node())
    const b = sessions.openTab(node())
    const c = sessions.openTab(node({id: 'other'}))
    const d = sessions.openTab(node({id: 'other'}))
    sessions.setMergeTerminals(true)
    sessions.setPaneViewport(900, 600)
    sessions.mergeTabsForSplit(b.clientId, a.clientId, 'left')
    const previous = sessions.panes
    expect(sessions.planSplit(d.clientId, c.clientId, 'right')).toBeNull()
    expect(sessions.planSplit(d.clientId, c.clientId, 'right', false, true)).not.toBeNull()
    sessions.setPaneViewport(564, 600)
    expect(sessions.mergeTabsForSplit(d.clientId, c.clientId, 'right', true)).toBe(false)
    expect(sessions.panes).toBe(previous)
    expect(sessions.mergeTabsForSplit(d.clientId, c.clientId, 'down', true)).toBe(true)
    expect(sessions.panes?.direction).toBe('column')
    sessions.detachTabFromSplit(d.clientId)
    expect(sessions.tabs).toHaveLength(4)
    expect(sessions.panes).toBeNull()
    expect(sessions.activeId).toBe(d.clientId)
  })

  it('focuses an occupied serial port and continues counting an offline serial tab', () => {
    const sessions = useSessionsStore()
    const options = {...defaultSerialOptions(), portName: '/dev/cu.fixture'}
    const first = sessions.openSerialTab('Console', options, 'profile')
    sessions.setStatus(first.clientId, 'connected')
    const occupied = sessions.openSerialTab('Other name', {...options, portName: '/dev/tty.fixture'})
    expect(occupied.clientId).toBe(first.clientId)
    sessions.setStatus(first.clientId, 'disconnected')
    const reopened = sessions.openSerialTab('Console', options, 'profile')
    expect(reopened.clientId).toBe(first.clientId)
    sessions.openSerialTab('Separate', {...options, portName: '/dev/cu.separate'})
    expect(sessions.groups.map(group => group.tabs.length)).toEqual([1, 1])
    expect(sessions.groups[0]?.tabs[0]?.status).toBe('disconnected')
  })

  it('freezes and deduplicates the targets of a group close', async () => {
    const sessions = useSessionsStore()
    const a = sessions.openTab(node())
    const b = sessions.openTab(node())
    const other = sessions.openTab(node({id: 'other'}))
    let approve!: (value: boolean) => void
    vi.mocked(confirmTabs).mockImplementationOnce(() => new Promise(resolve => { approve = resolve }))
    sessions.closeTabs([a.clientId, b.clientId, b.clientId], false, ['Server'])
    const newTab = sessions.openTab(node())
    approve(true)
    await flushPromises()
    expect(confirmTabs).toHaveBeenCalledExactlyOnceWith(2, ['Server'])
    expect(sessions.tabs.map(tab => tab.clientId)).toEqual([other.clientId, newTab.clientId])
  })
})
