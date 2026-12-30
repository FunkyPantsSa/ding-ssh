import {watch} from 'vue'
import {Call} from '@wailsio/runtime'
import {useSessionsStore, collectLeaves} from '../stores/sessions'
import {terminalGroupKey} from '../utils/terminal-groups'
import type {PaneNode, ServerNode, ServerSessionTab} from '../types'
import type {DesktopSession} from './backend'

type Sessions = ReturnType<typeof useSessionsStore>
interface Snapshot {epoch: number; layout: string; sessions: DesktopSession[]}

// Do not serialize the store: nodes may include passwords, private keys and
// environment variables. The live managers remain authoritative for identity.
function layout(s: Sessions) {
  return {
    tabs: s.tabs.filter((tab): tab is ServerSessionTab => tab.kind !== 'serial' && !tab.attached)
      .map(tab => ({
        id: tab.sessionId || tab.clientId, clientId: tab.clientId,
        terminalAlias: tab.terminalAlias, terminalNumber: tab.terminalNumber,
        sftpPath: tab.sftpPath, target: tab.sshTarget,
      })),
    activeId: s.activeId, groupFocus: s.groupFocus,
    panes: s.panes, focusedPaneId: s.focusedPaneId, splitVisible: s.splitVisible, paneZoomed: s.paneZoomed,
    sftpVisible: s.sftpVisible, sftpVisibleBeforeSplit: s.sftpVisibleBeforeSplit, rightPanel: s.rightPanel,
    suspendedSplit: s.suspendedSplit,
  }
}

// Prune ended sessions while retaining the proportions of surviving branches.
function prune(node: PaneNode | null, live: Set<string>): PaneNode | null {
  if (!node) return null
  if (!node.children.length) return node.paneActiveId && live.has(node.paneActiveId) ? node : null
  const children = node.children.map(child => prune(child, live)).filter((child): child is PaneNode => !!child)
  if (!children.length) return null
  if (children.length === 1) return {...children[0]!, size: node.size}
  return {...node, children}
}

export function restoreWorkspace(s: Sessions, snapshot: Snapshot, servers: ServerNode[]) {
  const previous: ReturnType<typeof layout> | undefined = snapshot.layout ? JSON.parse(snapshot.layout) : undefined
  const saved = new Map(previous?.tabs.map((tab, index) => [tab.id, {...tab, index}]))
  const order = (session: DesktopSession) => saved.get(session.sessionId)?.index ?? Number.MAX_SAFE_INTEGER
  for (const info of [...(snapshot.sessions ?? [])].sort((a, b) => order(a) - order(b))) {
    if (info.status !== 'connected' || s.tabs.some(tab => tab.sessionId === info.sessionId || tab.clientId === info.sessionId)) continue
    const meta = saved.get(info.sessionId)
    const clientId = meta?.clientId ?? info.sessionId
    const node = servers.find(server => server.id === info.node.id && server.host === info.host &&
      server.user === info.user && server.port === info.node.port) ?? info.node
    const target = meta?.target
    const tab = info.kind === 'local' ? s.openLocalTab(info.serverName, clientId)
      : s.openTab(node, true, target && target.host === info.host && target.user === info.user && target.port === info.node.port
        ? target : s.targetFor(node, clientId, true), clientId)
    tab.sessionId = info.sessionId
    tab.serverName = info.serverName
    tab.createdAt = info.createdAt
    tab.recovered = tab.bindingPending = true
    tab.status = 'connected'
    if (meta) {
      tab.terminalAlias = meta.terminalAlias
      tab.terminalNumber = meta.terminalNumber ?? tab.terminalNumber
      tab.sftpPath = meta.sftpPath
    }
  }
  if (!previous || !s.tabs.length) return
  const live = new Set(s.tabs.map(tab => tab.clientId))
  const panes = prune(previous.panes, live)
  const suspended = previous.suspendedSplit
  const hidden = prune(suspended?.panes ?? null, live)
  if (suspended && hidden?.children.length) s.suspendedSplit = {...suspended, panes: hidden}
  s.sftpVisibleBeforeSplit = previous.sftpVisibleBeforeSplit
  s.sftpVisible = previous.panes && !panes?.children.length ? previous.sftpVisibleBeforeSplit : previous.sftpVisible
  s.rightPanel = previous.rightPanel
  for (const tab of s.tabs) {
    const key = terminalGroupKey(tab)
    if (previous.groupFocus[key] === tab.clientId) s.groupFocus[key] = tab.clientId
  }
  if (panes?.children.length) {
    s.panes = panes
    const leaves = collectLeaves(panes)
    s.focusedPaneId = leaves.find(leaf => leaf.id === previous.focusedPaneId)?.id ?? leaves[0]!.id
  }
  if (s.panes && previous.splitVisible) {
    s.showSplit()
    s.paneZoomed = previous.paneZoomed && previous.focusedPaneId === s.focusedPaneId
  } else {
    s.activateTab(live.has(previous.activeId) ? previous.activeId : s.tabs[0]!.clientId)
  }
}

export async function openWorkspace(s: Sessions, servers: ServerNode[], ready: () => boolean) {
  const snapshot: Snapshot = await Call.ByName('ding-ssh/internal/apphost.App.OpenDesktopWorkspace')
  if (!ready()) return
  if (snapshot.sessions?.length) restoreWorkspace(s, snapshot, servers)
  let sequence = 0
  return watch(() => ready() ? JSON.stringify(layout(s)) : '', data => {
    if (data) void Call.ByName('ding-ssh/internal/apphost.App.SaveDesktopWorkspace', snapshot.epoch, ++sequence, data)
      .catch(e => console.warn('SaveDesktopWorkspace', e))
  }, {immediate: true})
}
