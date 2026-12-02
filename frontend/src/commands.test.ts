import {createPinia, setActivePinia} from 'pinia'
import {beforeEach, describe, expect, it} from 'vitest'
import {buildCommands} from './commands'
import {useServersStore} from './stores/servers'
import {useSessionsStore} from './stores/sessions'
import {useUIStore} from './stores/ui'
import type {ServerNode} from './types'

beforeEach(() => setActivePinia(createPinia()))

describe('command navigation IA', () => {
  it('provides the host and displayed name for server copy actions', () => {
    const servers = useServersStore()
    servers.servers = [
      {id: 'named', name: '生产服务器', host: '192.168.1.199', user: 'root', port: 2222},
      {id: 'unnamed', name: '', host: '2001:db8::1', user: 'admin', port: 22},
    ] as ServerNode[]
    const commands = buildCommands({sessions: useSessionsStore(), servers, ui: useUIStore()})

    expect(commands.find(command => command.id === 'connect-named')).toMatchObject({
      serverHost: '192.168.1.199', serverName: '生产服务器', subtitle: 'root@192.168.1.199:2222',
    })
    expect(commands.find(command => command.id === 'connect-unnamed')).toMatchObject({
      serverHost: '2001:db8::1', serverName: 'admin@2001:db8::1',
    })
  })

  it('keeps the original top-level views and does not add overview/transfers routes', () => {
    const commands = buildCommands({sessions: useSessionsStore(), servers: useServersStore(), ui: useUIStore()})
    const ids = commands.map((command) => command.id)

    expect(ids).toContain('workspace')
    expect(ids).toContain('servers')
    expect(ids).toContain('tunnel')
    expect(ids).toContain('settings')
    expect(ids).not.toContain('overview')
    expect(ids).not.toContain('transfers')
  })
})
