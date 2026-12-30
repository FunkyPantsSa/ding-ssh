import {createPinia} from 'pinia'
import {flushPromises} from '@vue/test-utils'
import {beforeEach, expect, it, vi} from 'vitest'
import {useTransfersStore} from './transfers'
import {TRANSFER_HISTORY_KEY} from '../services/transfers'

const api = vi.hoisted(() => ({
  listeners: new Set<(revision: number) => void>(),
  read: vi.fn(), update: vi.fn(),
}))
vi.mock('../../bindings/ding-ssh/internal/apphost/sftpservice', () => ({
  TransferHistory: api.read, UpdateTransferHistory: api.update,
}))
vi.mock('../services/desktop-environment', () => ({isDesktop: () => true}))
vi.mock('../services/desktop', () => ({
  EventsOn: (_: string, cb: (revision: number) => void) => {
    api.listeners.add(cb)
    return () => api.listeners.delete(cb)
  },
}))

beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  api.listeners.clear()
})

it('imports only after unlock, retries after failure and removes only the successfully migrated key', async () => {
  localStorage.setItem(TRANSFER_HISTORY_KEY, JSON.stringify([{id:'x', name:'x'}]))
  const store = useTransfersStore(createPinia())
  expect(store.records).toEqual([])
  api.update.mockRejectedValueOnce(new Error('busy')).mockResolvedValue(undefined)
  api.read.mockResolvedValue({revision: 1, records: [{id:'x', name:'x'}]})
  const stop = store.observe()
  await flushPromises()
  expect(localStorage.getItem(TRANSFER_HISTORY_KEY)).toBeTruthy()
  window.dispatchEvent(new Event('focus'))
  await flushPromises()
  expect(api.update).toHaveBeenCalledWith('import','',[expect.objectContaining({id:'x'})])
  expect(localStorage.getItem(TRANSFER_HISTORY_KEY)).toBeNull()
  expect(store.records[0]?.name).toBe('x')
  stop()
  expect(store.records).toEqual([])
})

it('coalesces notifications without losing a change that arrived during a read or after lock', async () => {
  const store = useTransfersStore(createPinia())
  let release!: () => void
  api.read.mockReturnValueOnce(new Promise(resolve => {
    release = () => resolve({revision: 1, records: [{id:'x',name:'x'}]})
  })).mockResolvedValue({revision: 3, records: []})
  const stop = store.observe()
  for (const fn of api.listeners) {fn(2); fn(3)}
  release()
  await flushPromises()
  expect(api.read).toHaveBeenCalledTimes(2)
  expect(api.read).toHaveBeenLastCalledWith(1)
  expect(store.records).toEqual([])
  api.read.mockResolvedValue({revision:4, records:[{id:'y', name:'y'}]})
  window.dispatchEvent(new Event('focus'))
  stop()
  await flushPromises()
  expect(store.records).toEqual([])
  expect(api.listeners.size).toBe(0)
})
