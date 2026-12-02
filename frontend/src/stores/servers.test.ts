import {createPinia, setActivePinia} from 'pinia'
import {beforeEach, describe, expect, it, vi} from 'vitest'
import {useServersStore} from './servers'
import type {ServerNode} from '../types'

vi.mock('../services/ssh', () => ({
  sshService: {saveServer: vi.fn()},
}))

const {sshService} = await import('../services/ssh')

function server(overrides: Partial<ServerNode> = {}): ServerNode {
  return {
    id: 'original', name: '生产服务器', group: '生产/华东', host: '10.0.0.1', port: 2222,
    user: 'deploy', authType: 'privateKey', password: 'saved-password', keyPath: '/keys/deploy',
    keyContent: 'saved-private-key', bgImage: 'background.png', blurAmount: 8,
    identityFiles: ['/keys/first', '/keys/second'], jumpServerIds: ['jump-one'],
    knownHostsSources: ['/ssh/known_hosts'], sudoAutoFill: true,
    envVars: {LANG: 'en_US.UTF-8'}, ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  setActivePinia(createPinia())
  vi.mocked(sshService.saveServer).mockImplementation(async node => ({...node, id: 'copy'}))
})

describe('server configuration duplication', () => {
  it('saves a new server with its original connection settings and a new ID', async () => {
    const store = useServersStore()
    const original = server()
    store.servers = [original]

    const copy = await store.duplicate(store.servers[0]!)

    expect(sshService.saveServer).toHaveBeenCalledOnce()
    expect(sshService.saveServer).toHaveBeenCalledWith({...original, id: '', name: '生产服务器.new'})
    expect(copy).toEqual({...original, id: 'copy', name: '生产服务器.new'})
    expect(copy.id).not.toBe(original.id)
    expect(store.servers).toEqual([original, copy])
    expect(store.servers[0]).toEqual(original)
  })

  it('increments the suffix when .new and .new2 are already used', async () => {
    const store = useServersStore()
    store.servers = [
      server(),
      server({id: 'previous-copy', name: '生产服务器.new'}),
      server({id: 'another-copy', name: '生产服务器.new2'}),
    ]

    const copy = await store.duplicate(store.servers[0]!)

    expect(copy.name).toBe('生产服务器.new3')
    expect(sshService.saveServer).toHaveBeenCalledWith(expect.objectContaining({id: '', name: '生产服务器.new3'}))
    expect(store.servers).toHaveLength(4)
  })

  it('uses the host for the copy name when the server name is empty', async () => {
    const store = useServersStore()
    store.servers = [server({name: ''})]

    const copy = await store.duplicate(store.servers[0]!)

    expect(copy.name).toBe('10.0.0.1.new')
  })

  it('keeps edited copy fields and environment variables independent from the original', async () => {
    const store = useServersStore()
    store.servers = [server()]
    const original = store.servers[0]!

    const copy = await store.duplicate(original)
    copy.host = '10.0.0.2'
    copy.envVars.LANG = 'zh_CN.UTF-8'
    copy.envVars.NEW_VARIABLE = 'copy-only'

    expect(original.host).toBe('10.0.0.1')
    expect(original.name).toBe('生产服务器')
    expect(original.envVars).toEqual({LANG: 'en_US.UTF-8'})
  })

  it('propagates save failure without adding a copy or changing the original', async () => {
    const store = useServersStore()
    const original = server()
    store.servers = [original]
    vi.mocked(sshService.saveServer).mockRejectedValueOnce(new Error('保存失败'))

    await expect(store.duplicate(store.servers[0]!)).rejects.toThrow('保存失败')

    expect(store.servers).toEqual([original])
  })
})
