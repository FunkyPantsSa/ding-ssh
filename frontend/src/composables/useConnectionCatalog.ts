import {computed} from 'vue'
import {t} from '../i18n'
import {useServersStore} from '../stores/servers'
import {useSerialProfilesStore} from '../stores/serialProfiles'
import {useSessionsStore} from '../stores/sessions'
import type {ServerNode, SessionTab} from '../types'
import {serialLine} from '../utils/serial'
import type {SerialProfile} from '../services/serial'

export type SerialItem = SerialProfile & {kind: 'serial'}
export type ConnectionItem = ServerNode | SerialItem

export function connectionKey(item: ConnectionItem) {
  return item.kind === 'serial' ? `serial:${item.id}` : `ssh:${item.id}`
}

export function connectionAddress(item: ConnectionItem) {
  if (item.kind === 'serial') return `${item.options.portName} · ${serialLine(item.options)}`
  return `${item.user}@${item.host}:${item.port}`
}

export function matchesConnection(item: ConnectionItem, query: string) {
  const protocol = item.kind === 'serial' ? `serial ${t('串口')} 串口` : 'ssh'
  return [item.name, item.group, connectionAddress(item), protocol].some(value => value.toLowerCase().includes(query))
}

export function tabMatchesItem(tab: SessionTab | undefined, item: ConnectionItem) {
  if (!tab) return false
  if (item.kind === 'serial') return tab.kind === 'serial' && tab.profileId === item.id
  return tab.kind !== 'serial' && tab.kind !== 'local' && tab.node.id === item.id
}

export function useConnectionCatalog() {
  const servers = useServersStore()
  const serialProfiles = useSerialProfilesStore()
  const sessions = useSessionsStore()
  const items = computed<ConnectionItem[]>(() => [
    ...servers.servers,
    ...serialProfiles.profiles.map(profile => ({...profile, kind: 'serial' as const})),
  ])
  function open(item: ConnectionItem) {
    if (item.kind === 'serial') return sessions.openSerialTab(item.name, item.options, item.id, item.group)
    return sessions.openTab(item)
  }
  function status(item: ConnectionItem): 'on' | 'err' | 'connecting' | '' {
    const tabs = sessions.tabs.filter(tab => tabMatchesItem(tab, item))
    if (tabs.some(tab => tab.status === 'connected')) return 'on'
    if (tabs.some(tab => tab.status === 'connecting')) return 'connecting'
    if (tabs.some(tab => tab.status === 'error')) return 'err'
    return ''
  }
  return {items, open, status, serialProfiles}
}
