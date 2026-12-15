import {createPinia, setActivePinia} from 'pinia'
import {flushPromises} from '@vue/test-utils'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {serialService} from '../services/serial'
import {useSessionsStore} from '../stores/sessions'
import {defaultSerialOptions, serialBase64, serialText} from '../utils/serial'
import {useSerialSession} from './useSerialSession'

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return {promise, resolve}
}

function setup() {
  const sessions = useSessionsStore()
  const options = {...defaultSerialOptions(), portName: 'COM10'}
  const {clientId} = sessions.openSerialTab('Console', options)
  const tab = sessions.tabs.find(tab => tab.clientId === clientId)!
  if (tab.kind !== 'serial') throw new Error('Expected serial tab')
  return tab
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.spyOn(serialService, 'connect').mockImplementation(async request => ({sessionId: request.sessionId, options: request.options}))
  vi.spyOn(serialService, 'disconnect').mockResolvedValue(true)
  vi.spyOn(serialService, 'write').mockImplementation(async (_, base64) => atob(base64).length)
})
afterEach(() => { vi.restoreAllMocks() })

it('waits for the screen to parse each raw batch, writes input during an idle read and retains the final tail', async () => {
  const tab = setup()
  const parsed = deferred<void>()
  const tail = deferred<void>()
  const received = vi.fn().mockReturnValueOnce(parsed.promise).mockReturnValueOnce(tail.promise)
  const read = vi.spyOn(serialService, 'read')
  const prefix = Uint8Array.from([0x1b, 0x5b, 0x6d, 0xe4])
  const final = Uint8Array.from([0xb8, 0xad])
  read.mockImplementation(async (id, offset) => ({
    sessionId: id, offset, nextOffset: offset + (offset ? final.length : prefix.length),
    dataBase64: serialBase64(offset ? final : prefix),
    status: offset ? 'disconnected' : 'connected', errorCode: offset ? 'device_lost' : undefined,
  }))
  const session = useSerialSession(tab, received)
  const running = session.connect()
  await flushPromises()
  expect(read).toHaveBeenCalledTimes(1)
  expect(received).toHaveBeenCalledWith(prefix)
  expect(serialService.write).not.toHaveBeenCalled()
  const text = '{"action":"resize"}\x03'
  session.send(serialText(text, 'cr'))
  await flushPromises()
  expect(serialService.write).toHaveBeenCalledExactlyOnceWith(tab.sessionId, btoa(text))
  parsed.resolve()
  await flushPromises()
  expect(read).toHaveBeenLastCalledWith(tab.sessionId, prefix.length)
  expect(received).toHaveBeenLastCalledWith(final)
  expect(tab.status).toBe('connected')
  tail.resolve()
  await running
  expect(tab.status).toBe('disconnected')
  expect(tab.message).toContain('设备已移除')
})

it('ignores data from the previous session after manual reconnect', async () => {
  const tab = setup()
  const oldRead = deferred<Awaited<ReturnType<typeof serialService.read>>>()
  const newRead = deferred<Awaited<ReturnType<typeof serialService.read>>>()
  const read = vi.spyOn(serialService, 'read').mockReturnValueOnce(oldRead.promise).mockReturnValueOnce(newRead.promise)
  const screen = vi.fn(async () => {})
  const session = useSerialSession(tab, screen)
  const first = session.connect()
  await flushPromises()
  const old = tab.sessionId
  const second = session.connect()
  await flushPromises()
  expect(serialService.disconnect).toHaveBeenCalledWith(old)
  expect(tab.sessionId).not.toBe(old)
  oldRead.resolve({sessionId: old, offset: 0, nextOffset: 2, dataBase64: btoa('st'), status:'disconnected'})
  await first
  expect(screen).not.toHaveBeenCalled()
  expect(tab.status).toBe('connected')
  newRead.resolve({sessionId: tab.sessionId, offset: 0, nextOffset: 0, dataBase64: '', status:'closed'})
  await second
  expect(read).toHaveBeenCalledTimes(2)
  expect(tab.status).toBe('closed')
})

it('maps only explicit Enter and text paste line endings', () => {
  const text = 'A\r\nB\rC\nD'
  expect([...serialText(text, 'cr', true)]).toEqual([65, 13, 66, 13, 67, 13, 68])
  expect([...serialText(text, 'lf', true)]).toEqual([65, 10, 66, 10, 67, 10, 68])
  expect([...serialText(text, 'crlf', true)]).toEqual([65, 13, 10, 66, 13, 10, 67, 13, 10, 68])
  expect([...serialText('\r\x03\x1b[A', 'lf')]).toEqual([13, 3, 27, 91, 65])
})
