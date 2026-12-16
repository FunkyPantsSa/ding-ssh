import {defineComponent, nextTick} from 'vue'
import {flushPromises, mount} from '@vue/test-utils'
import {expect, it, vi} from 'vitest'
import {useIdleLock, workspaceShielded, idleLocked} from './useIdleLock'
import IdleLock from '../layouts/IdleLock.vue'

const api = vi.hoisted(() => ({
  read: vi.fn(), activity: vi.fn(), unlock: vi.fn(), events: new Map(),
}))
vi.mock('../../bindings/ding-ssh/internal/apphost/app', () => ({
  GetIdleLockState: api.read, ReportWorkspaceActivity: api.activity,
}))
vi.mock('../services/desktop', () => ({
  EventsOn(name: string, cb: unknown) {
    api.events.set(name, cb)
    return () => api.events.delete(name)
  },
}))
vi.mock('../services/security', () => ({securityService: {unlock: api.unlock}}))

it('shields the workspace until verified, blocks shortcuts and accepts only current window updates', async () => {
  vi.useFakeTimers({toFake:['Date','setTimeout','clearTimeout']})
  const active = {minutes:1, deadline:Date.now()+60000, locked:false, revision:1}
  const locked = {...active, deadline:0, locked:true, revision:2}
  api.read.mockResolvedValueOnce(active).mockResolvedValueOnce(locked)
  const view = mount(defineComponent({
    components:{IdleLock},
    setup() { useIdleLock(); return {idleLocked} },
    template:'<IdleLock v-if="idleLocked" />',
  }))
  const shortcut = vi.fn()
  window.addEventListener('keydown', shortcut)
  try {
    expect(workspaceShielded.value).toBe(true)
    await flushPromises()
    expect(workspaceShielded.value).toBe(false)
    window.dispatchEvent(new Event('pointermove'))
    expect(api.activity).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(60000)
    await nextTick()
    const notify = api.events.get('security:idle-lock')
    notify(active)
    expect(idleLocked.value).toBe(true)
    const input = document.querySelector<HTMLInputElement>('.idle-lock input')!
    expect(document.querySelector('.idle-lock h1')?.textContent).toBe('解锁工作台')
    expect(document.querySelector('.idle-lock')?.textContent).toContain('解锁方式')
    expect(document.querySelector('.idle-lock')?.textContent).not.toContain('系统钥匙串')
    expect(document.querySelector('.idle-lock .brand-logo')).not.toBeNull()
    expect(document.querySelector('.idle-lock details')?.textContent).toContain('.dingpack')
    input.dispatchEvent(new KeyboardEvent('keydown',{key:'k', bubbles:true}))
    expect(shortcut).not.toHaveBeenCalled()
    input.value = 'incorrect'
    input.dispatchEvent(new Event('input'))
    api.unlock.mockRejectedValueOnce(new Error('wrong password'))
    input.form!.dispatchEvent(new Event('submit'))
    await flushPromises()
    expect(input.value).toBe('')
    expect(document.querySelector('.idle-lock [role=alert]')?.textContent).toContain('wrong password')
    notify({...active, deadline: Date.now()+60000, revision:3})
    await nextTick()
    expect(document.querySelector('.idle-lock')).toBeNull()
    expect(workspaceShielded.value).toBe(false)
  } finally {
    window.removeEventListener('keydown', shortcut)
    view.unmount()
    vi.useRealTimers()
  }
})
