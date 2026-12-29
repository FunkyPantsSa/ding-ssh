import {t} from '../i18n'
import {localTerminalLabel} from '../services/web-runtime'
import type {ServerNode, SessionTab, SSHTarget} from '../types'
import {portKey, serialParameters} from './serial'

export interface TerminalGroup {
  key: string
  name: string
  tabs: SessionTab[]
}

function normalizedHost(host: string) {
  const address = host.trim().replace(/^\[|\]$/g, '')
  if (address.includes(':')) {
    try { return new URL(`http://[${address}]`).hostname.slice(1, -1) } catch { return address }
  }
  return address.replace(/\.$/, '').toLowerCase()
}

export function sshTarget(node: ServerNode, clientId: string, servers: ServerNode[], isolated = false): SSHTarget {
  const host = node.host.trim()
  const port = node.port || 22
  const user = node.user
  const jumpIds = [...(node.jumpServerIds ?? [])]
  const saved = node.id && !node.id.startsWith('temp-')
  const route = (server: ServerNode, visited: Set<string>): unknown => [
    normalizedHost(server.host), server.port || 22, server.user,
    Boolean(server.jumpServerMode), server.authType, server.keyPath ?? '',
    server.identityFiles ?? [], server.identityAgent ?? '', Boolean(server.identitiesOnly),
    server.hostKeyAlias ?? '',
    (server.jumpServerIds ?? []).map(id => {
      const hop = servers.find(candidate => candidate.id === id)
      if (!hop || visited.has(id)) return [id, clientId]
      return [id, route(hop, new Set([...visited, id]))]
    }),
  ]
  // Temporary credentials and custom environments cannot be compared safely.
  const needsIsolation = Boolean(node.password || node.keyContent || node.savedLogin || node.importSource ||
    Object.keys(node.envVars ?? {}).length || node.jumpServerMode)
  const identity = isolated ? clientId : saved ? node.id : needsIsolation ? clientId : ''
  return {host, port, user, jumpIds, scopeId: clientId, key: JSON.stringify([saved ? 'saved' : 'temporary', identity, route(node, new Set([node.id]))])}
}

export function terminalGroupKey(tab: SessionTab): string {
  if (tab.kind === 'serial') return 'serial:' + portKey(tab.options.portName)
  if (tab.kind === 'local') return 'local'
  return tab.sshTarget?.key ?? 'ssh:' + tab.clientId
}

export function terminalGroups(tabs: SessionTab[]): TerminalGroup[] {
  const groups = new Map<string, TerminalGroup>()
  for (const tab of tabs) {
    if (tab.kind !== 'serial' && tab.attached) continue
    const key = terminalGroupKey(tab)
    const group = groups.get(key)
    if (group) group.tabs.push(tab)
    else groups.set(key, {key, name: tab.kind === 'local' ? t(localTerminalLabel()) : tab.serverName, tabs: [tab]})
  }
  return [...groups.values()]
}

export function terminalName(tab: SessionTab): string {
  return tab.terminalAlias || t('终端 {0}', [tab.terminalNumber ?? 1])
}

export function terminalAddress(tab: SessionTab): string {
  if (tab.kind === 'serial') return serialParameters(tab.options)
  if (tab.kind === 'local') return tab.serverName || t('本地终端')
  const {host, port, user} = tab.sshTarget ?? tab.node
  const address = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
  return `${user ? user + '@' : ''}${address}:${port || 22}`
}

export function terminalStatus(tab: SessionTab): string {
  if (tab.status === 'connected') return t(tab.kind === 'serial' ? '串口已打开' : '已连接')
  if (tab.status === 'connecting') return t('连接中…')
  if (tab.status === 'error') return t('连接异常')
  return t(tab.status === 'closed' ? '已关闭' : '已断开')
}

export function terminalStatusMark(status: SessionTab['status']): string {
  if (status === 'connecting') return '◌'
  if (status === 'error') return '!'
  return '●'
}
