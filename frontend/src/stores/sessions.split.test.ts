import {beforeEach, describe, expect, it, vi} from 'vitest'
import {createPinia, setActivePinia} from 'pinia'
import {useSessionsStore} from './sessions'
import {defaultSerialOptions} from '../utils/serial'
import {layoutPanes} from '../panes/layout'
import type {SessionTab} from '../types'

vi.mock('../services/closeConfirmation', () => ({confirmTabs: vi.fn(), needsTabConfirmation: () => false}))
beforeEach(() => { setActivePinia(createPinia()) })
function setup() {
  const store = useSessionsStore()
  store.tabs = ['a', 'b', 'c', 'd'].map(clientId => ({clientId})) as SessionTab[]
  store.activeId = 'a'
  return store
}
function ids(store: ReturnType<typeof useSessionsStore>) {
  return store.panes ? store.collectLeaves(store.panes).map(leaf => leaf.paneActiveId) : []
}

describe('split session invariants', () => {
  it('does not duplicate a single terminal or accept an unknown target', () => {
    const store = setup()
    store.tabs = store.tabs.slice(0, 1)
    store.splitPane('', 'right')
    expect(store.panes).toBeNull()
    store.splitPane('', 'right', 'missing')
    expect(store.panes).toBeNull()
  })

  it('keeps serial, SSH and local session IDs stable while moving and closing panes', () => {
    const store = useSessionsStore()
    const ssh = store.openTab({id: 'remote', name:'Remote', group:'Rack', host:'localhost', port:22, user:'ops', authType:'agent', bgImage:'', blurAmount:0, envVars:{}})
    const serial = store.openSerialTab('Console', {...defaultSerialOptions(), portName: 'COM10'})
    const local = store.openLocalTab()
    store.bindSession(ssh.clientId, 'ssh-session')
    store.bindSession(serial.clientId, 'serial-session')
    store.bindSession(local.clientId, 'local-session')
    store.setStatus(ssh.clientId, 'connected')
    store.setStatus(serial.clientId, 'connected')
    store.setStatus(local.clientId, 'connected')
    expect(store.mergeTabsForSplit(serial.clientId, ssh.clientId, 'right')).toBe(true)
    expect(store.mergeTabsForSplit(local.clientId, serial.clientId, 'down')).toBe(true)
    store.activateTab(ssh.clientId)
    store.activateTab(serial.clientId)
    expect(store.splitShown).toBe(true)
    expect(ids(store)).toEqual([ssh.clientId, serial.clientId, local.clientId])
    expect(store.tabs.map(tab => tab.sessionId)).toEqual(['ssh-session', 'serial-session', 'local-session'])
    store.closeTab(serial.clientId)
    expect(store.tabs.map(tab => tab.sessionId)).toEqual(['ssh-session', 'local-session'])
  })
  it('uses the same panel visibility lifecycle for both split entry points', () => {
    const store = setup()
    store.splitPane('', 'right', 'b')
    expect(store.sftpVisible).toBe(false)
    store.cancelSplit()
    expect(store.sftpVisible).toBe(true)
  })

  it('moves a split member without blank panes or pulling in unrelated tabs', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.mergeTabsForSplit('b', 'a', 'down')
    expect(ids(store).sort()).toEqual(['a', 'b'])
    expect(store.panes!.direction).toBe('column')
    expect(store.tabs).toHaveLength(4)
  })

  it('closing a split tab collapses the split instead of replacing it with an unrelated tab', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.closeTab('b')
    expect(store.panes).toBeNull()
    expect(store.activeId).toBe('a')
    expect(store.sftpVisible).toBe(true)
    expect(store.tabs.map(tab => tab.clientId)).toEqual(['a', 'c', 'd'])
  })

  it('keeps the independent active tab when a hidden split collapses', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.activateTab('c')
    expect(store.activePaneTabId).toBe('c')
    store.closeTab('b')
    expect(store.activeId).toBe('c')
    expect(store.panes).toBeNull()
  })

  it('closing one pane repairs the focused pane and root tree', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.mergeTabsForSplit('c', 'b', 'down')
    const c = store.leafByTabId('c')!
    store.closePane(c.id)
    expect(ids(store).sort()).toEqual(['a', 'b'])
    expect(store.findPane(store.focusedPaneId)?.paneActiveId).toBe(store.activeId)
    expect(store.collectLeaves(store.panes!).every(leaf => !!leaf.paneActiveId)).toBe(true)
  })

  it('preserves sibling widths and divides the target evenly when adding a pane', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.resizePane(store.panes!.id, 1, -0.2)
    store.mergeTabsForSplit('c', 'b', 'right')
    const layout = layoutPanes(store.panes!, 1000, 600)
    const a = layout.leafRects.get(store.leafByTabId('a')!.id)!
    const b = layout.leafRects.get(store.leafByTabId('b')!.id)!
    const c = layout.leafRects.get(store.leafByTabId('c')!.id)!
    expect(a.width).toBeCloseTo(298.5)
    expect(b.width).toBeCloseTo(c.width)
  })

  it('swaps existing pane contents without involving an independent tab', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    const a = store.leafByTabId('a')!
    const b = store.leafByTabId('b')!
    store.setPaneActive(a.id, 'b')
    expect(a.paneActiveId).toBe('b')
    expect(b.paneActiveId).toBe('a')
    expect(store.activeId).toBe('b')
  })

  it('resizes any adjacent pair after flattening a three-pane layout', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.mergeTabsForSplit('c', 'b', 'right')
    store.reorientSplit('row')
    store.resizePane(store.panes!.id, 2, 0.1)
    const sizes = store.panes!.children.map(child => child.size!)
    expect(sizes[0]).toBeCloseTo(1 / 3)
    expect(sizes[1]).toBeCloseTo(0.4)
    expect(sizes[2]).toBeCloseTo(0.8 / 3)
    expect(sizes.reduce((a, b) => a + b, 0)).toBeCloseTo(1)
  })

  it('restores the tool panel when closing all tabs or the whole split group', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.closeSplitGroup(true)
    expect(store.tabs.map(tab => tab.clientId)).toEqual(['c', 'd'])
    expect(store.panes).toBeNull()
    expect(store.sftpVisible).toBe(true)
    store.mergeTabsForSplit('d', 'c', 'right')
    store.closeAll()
    expect(store.sftpVisible).toBe(true)
    expect(store.panes).toBeNull()
  })
})


describe('local pane movement and minimum dimensions', () => {
  it('leaves the tree and saved proportions unchanged when swapping or focusing', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.mergeTabsForSplit('c', 'b', 'down')
    const topology = () => JSON.stringify(store.panes, (key, value) => key === 'paneActiveId' ? undefined : value)
    const before = topology()
    const a = store.leafByTabId('a')!
    store.dropTabOnPane('c', a.id, null)
    expect(topology()).toBe(before)
    expect(store.leafByTabId('c')!.id).toBe(a.id)
    const tree = JSON.stringify(store.panes)
    store.togglePaneFocus('c')
    expect(store.paneZoomed).toBe(true)
    store.togglePaneFocus('c')
    expect(store.paneZoomed).toBe(false)
    expect(JSON.stringify(store.panes)).toBe(tree)
  })

  it('detaches one terminal from three panes, preserving both other sessions', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.mergeTabsForSplit('c', 'b', 'down')
    const remainingId = store.leafByTabId('a')!.id
    store.detachTabFromSplit('c')
    expect(ids(store).sort()).toEqual(['a', 'b'])
    expect(store.leafByTabId('a')!.id).toBe(remainingId)
    expect(store.activeId).toBe('c')
    expect(store.splitShown).toBe(false)
    expect(store.tabs).toHaveLength(4)
    store.showSplit()
    expect(store.splitShown).toBe(true)
  })

  it('detaches one terminal from two panes and restores independent tabs', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.detachTabFromSplit('b')
    expect(store.panes).toBeNull()
    expect(store.activeId).toBe('b')
    expect(store.sftpVisible).toBe(true)
    expect(store.tabs).toHaveLength(4)
  })

  it('rejects an undersized split before mutating the current layout', () => {
    const store = setup()
    store.setPaneViewport(564, 600)
    expect(store.planSplit('b', 'a', 'right')).toBeNull()
    expect(store.mergeTabsForSplit('b', 'a', 'right')).toBe(false)
    expect(store.panes).toBeNull()
    expect(store.sftpVisible).toBe(true)
    expect(store.splitNotice).toBe(1)
    store.setPaneViewport(565, 600)
    expect(store.mergeTabsForSplit('b', 'a', 'right')).toBe(true)
    const before = JSON.stringify(store.panes)
    expect(store.mergeTabsForSplit('c', 'a', 'right')).toBe(false)
    expect(JSON.stringify(store.panes)).toBe(before)
  })

  it('allows a vertical split when a horizontal split does not fit', () => {
    const store = setup()
    store.setPaneViewport(400, 365)
    expect(store.planSplit('b', 'a', 'right')).toBeNull()
    expect(store.mergeTabsForSplit('b', 'a', 'down')).toBe(true)
  })

  it('does not squeeze a neighboring branch to make a small target splittable', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.resizePane(store.panes!.id, 1, -0.2)
    store.setPaneViewport(1200, 600)
    expect(store.planSplit('c', 'a', 'right')).toBeNull()
    expect(store.planSplit('c', 'b', 'right')).not.toBeNull()
  })

  it('clamps divider movement against the recursive minimum of the whole branch', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.mergeTabsForSplit('c', 'a', 'right')
    store.setPaneViewport(1200, 600)
    store.resizePane(store.panes!.id, 1, -10)
    const layout = layoutPanes(store.panes!, 1200, 600)
    for (const rect of layout.leafRects.values()) expect(rect.width).toBeGreaterThanOrEqual(280 - 1e-6)
    expect(layout.nodeRects!.get(store.panes!.children[0]!.id)!.width).toBeCloseTo(565)
  })

  it('blocks group rearrangement when it would exceed available width', () => {
    const store = setup()
    store.mergeTabsForSplit('b', 'a', 'right')
    store.mergeTabsForSplit('c', 'b', 'down')
    store.setPaneViewport(600, 600)
    const before = JSON.stringify(store.panes)
    expect(store.reorientSplit('row')).toBe(false)
    expect(JSON.stringify(store.panes)).toBe(before)
    store.reorientSplit('column')
    expect(store.panes!.direction).toBe('column')
  })
})
