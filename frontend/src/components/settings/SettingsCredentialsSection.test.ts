import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, expect, it, vi} from 'vitest'
import {securityStatus} from '../../composables/securityState'
import {idleState} from '../../composables/idleState'
import {useCredentialsStore} from '../../stores/credentials'
import {requestSecret} from '../../services/masterPrompt'
import {copyText} from '../../utils/clipboard'
import SettingsCredentialsSection from './SettingsCredentialsSection.vue'

vi.mock('../../services/masterPrompt', () => ({requestSecret: vi.fn()}))
vi.mock('../../utils/clipboard', () => ({copyText: vi.fn()}))

afterEach(() => {
  idleState.value = undefined
  securityStatus.value = undefined
  vi.useRealTimers()
  vi.clearAllMocks()
})

it('clears revealed values on timeout or idle lock and verifies again before copying', async () => {
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout']})
  setActivePinia(createPinia())
  const store = useCredentialsStore()
  store.loaded = true
  const key = {source: 'credential', id: 'k', hasKey: true, hasPassword: true}
  const password = {source: 'credential', id: 'p', hasKey: false, hasPassword: true}
  store.list = [
    {id: 'k', name: 'key', user: 'u', authType: 'privateKey', savedLogin: key},
    {id: 'p', name: 'password', user: 'u', authType: 'password', savedLogin: password},
  ]
  const view = mount(SettingsCredentialsSection, {attachTo: document.body})
  const request = vi.mocked(requestSecret)
  try {
    request.mockResolvedValueOnce('shown password')
    await view.get('[aria-label="查看密码"]').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenCalledWith(password, 'password', '查看密码')
    expect(view.text()).toContain('shown password')
    await vi.advanceTimersByTimeAsync(30000)
    expect(view.text()).not.toContain('shown password')
    request.mockResolvedValueOnce('shown key')
    await view.get('[aria-label="查看私钥"]').trigger('click')
    await flushPromises()
    expect(document.querySelector<HTMLTextAreaElement>('textarea[data-sensitive]')?.value).toBe('shown key')
    expect(JSON.stringify(store.list)).not.toContain('shown')
    idleState.value = {minutes: 1, deadline: 0, locked: true, revision: 1}
    await flushPromises()
    expect(document.querySelector('textarea[data-sensitive]')).toBeNull()
    idleState.value = undefined
    request.mockResolvedValueOnce(null).mockResolvedValueOnce('copied key')
    await view.get('[aria-label="复制私钥"]').trigger('click')
    await flushPromises()
    expect(copyText).not.toHaveBeenCalled()
    await view.get('[aria-label="复制私钥"]').trigger('click')
    await flushPromises()
    expect(request).toHaveBeenCalledTimes(4)
    expect(request).toHaveBeenLastCalledWith(key, 'keyContent', '复制私钥')
    expect(copyText).toHaveBeenCalledExactlyOnceWith('copied key')
  } finally { view.unmount() }
})

it('clears a revealed password when another window resets the master password', async () => {
  setActivePinia(createPinia())
  const store = useCredentialsStore()
  store.loaded = true
  store.list = [{id: 'p', name: 'password', user: 'u', authType: 'password',
    savedLogin: {source: 'credential', id: 'p', hasKey: false, hasPassword: true}}]
  const status = {masterPasswordEnabled: true, keyringAvailable: false, unlocked: true, needsUnlock: false}
  securityStatus.value = {...status, recoveryGuideId: 'before'}
  const view = mount(SettingsCredentialsSection)
  try {
    vi.mocked(requestSecret).mockResolvedValueOnce('revealed value')
    await view.get('[aria-label="查看密码"]').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('revealed value')
    securityStatus.value = {...status, recoveryGuideId: 'after'}
    await flushPromises()
    expect(view.text()).not.toContain('revealed value')
  } finally { view.unmount() }
})
