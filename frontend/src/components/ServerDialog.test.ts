import {enableAutoUnmount, flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import ServerDialog from './ServerDialog.vue'
import {useServersStore} from '../stores/servers'
import type {ServerNode} from '../types'

vi.mock('../services/ssh', () => ({
  sshService: {
    selectKeyFile: vi.fn(),
    testServerLogin: vi.fn(),
    saveServer: vi.fn(),
  },
}))
vi.mock('../services/credentials', () => ({
  credentialService: {list: vi.fn(), save: vi.fn(), remove: vi.fn()},
}))

const {credentialService} = await import('../services/credentials')
const {sshService} = await import('../services/ssh')

const node: ServerNode = {
  id: 's1',
  name: '测试机',
  group: '测试环境',
  host: '10.0.0.1',
  port: 22,
  user: 'root',
  authType: 'password',
  bgImage: '',
  blurAmount: 0,
  envVars: {},
}

async function mountDialog(editing: ServerNode | null = null, defaultGroup = '') {
  const pinia = createPinia()
  setActivePinia(pinia)
  const servers = useServersStore()
  servers.servers = [{...node}]
  const wrapper = mount(ServerDialog, {
    props: {modelValue: false, editing, defaultGroup},
    global: {plugins: [pinia]},
  })
  await wrapper.setProps({modelValue: true})
  await flushPromises()
  return wrapper
}

enableAutoUnmount(afterEach)

beforeEach(() => {
  document.body.innerHTML = ''
  vi.clearAllMocks()
  vi.mocked(credentialService.list).mockResolvedValue([])
  vi.mocked(sshService.saveServer).mockImplementation(async server => server)
})

afterEach(() => {
  document.body.innerHTML = ''
})

describe('server dialog', () => {
  it('suggests sudo autofill for a non-root login and allows saving with it off', async () => {
    await mountDialog({...node, password: 'secret'})
    const user = document.querySelector<HTMLInputElement>('#server-user')!
    const suggestion = () => document.getElementById('server-sudo-suggestion')
    expect(suggestion()).toBeNull()
    user.focus()
    user.value = 'operator'
    user.dispatchEvent(new Event('input', {bubbles: true}))
    await flushPromises()
    expect(suggestion()?.textContent).toContain('operator')
    expect(document.activeElement).toBe(user)
    const toggle = document.getElementById('server-sudo-autofill')!
    toggle.click()
    await flushPromises()
    expect(suggestion()).toBeNull()
    expect(toggle.getAttribute('aria-checked')).toBe('true')
    toggle.click()
    await flushPromises()
    Array.from(document.querySelectorAll('button')).find(button => button.textContent?.trim() === '保存')!.click()
    await flushPromises()
    expect(sshService.saveServer).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({user: 'operator', sudoAutoFill: false}))
  })

  it('shows required fields for the selected authentication method', async () => {
    await mountDialog()
    const requiredIds = () => Array.from(document.querySelectorAll('input[required], textarea[required], [aria-required=true]'), el => el.id)
    expect(requiredIds()).toEqual(['server-name', 'server-host', 'server-user', 'server-password'])
    Array.from(document.querySelectorAll('button')).find(button => button.textContent?.trim() === '私钥')!.click()
    await flushPromises()
    expect(requiredIds()).toEqual(['server-name', 'server-host', 'server-user', 'server-key-path'])
  })

  it('keeps sudo autofill opt-in per server and restores the saved setting', async () => {
    await mountDialog()
    expect(document.querySelector('[aria-label="sudo 自动填写密码"]')?.getAttribute('aria-checked')).toBe('false')
    document.body.innerHTML = ''
    await mountDialog({...node, sudoAutoFill: true})
    expect(document.querySelector('[aria-label="sudo 自动填写密码"]')?.getAttribute('aria-checked')).toBe('true')
  })

  it('shows the default five-second delay only after sudo autofill is enabled', async () => {
    await mountDialog()
    expect(document.querySelector('#server-sudo-delay')).toBeNull()
    document.querySelector<HTMLElement>('#server-sudo-autofill')!.click()
    await flushPromises()
    const input = document.querySelector<HTMLInputElement>('#server-sudo-delay')!
    expect(input.value).toBe('5')
    expect(input.min).toBe('1')
    expect(input.max).toBe('20')
    expect(input.step).toBe('1')
  })

  it('restores and saves a custom sudo delay, retaining it across disabling and enabling autofill', async () => {
    await mountDialog({...node, password: 'secret', sudoAutoFill: true, sudoAutoSubmitDelaySeconds: 8})
    const delay = () => document.querySelector<HTMLInputElement>('#server-sudo-delay')!
    expect(delay().value).toBe('8')
    delay().value = '12'
    delay().dispatchEvent(new Event('input', {bubbles: true}))
    document.querySelector<HTMLElement>('#server-sudo-autofill')!.click()
    await flushPromises()
    expect(document.querySelector('#server-sudo-delay')).toBeNull()
    document.querySelector<HTMLElement>('#server-sudo-autofill')!.click()
    await flushPromises()
    expect(delay().value).toBe('12')
    Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find(button => button.textContent?.trim() === '保存')!.click()
    await flushPromises()
    expect(sshService.saveServer).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({sudoAutoFill: true, sudoAutoSubmitDelaySeconds: 12}))
  })

  it.each(['', '0', '21', '2.5'])('rejects the invalid sudo delay %j without saving', async value => {
    await mountDialog({...node, password: 'secret', sudoAutoFill: true})
    const input = document.querySelector<HTMLInputElement>('#server-sudo-delay')!
    input.value = value
    input.dispatchEvent(new Event('input', {bubbles: true}))
    Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find(button => button.textContent?.trim() === '保存')!.click()
    await flushPromises()
    expect(sshService.saveServer).not.toHaveBeenCalled()
    expect(document.querySelector('[role="alert"]')?.textContent).toContain('自动提交等待时间须为 1–20 秒的整数')
    expect(input.value).toBe(value)
  })

  it('keeps a saved delay when autofill is disabled and resets the form for another server', async () => {
    const wrapper = await mountDialog({...node, password: 'secret', sudoAutoFill: true, sudoAutoSubmitDelaySeconds: 12})
    document.querySelector<HTMLElement>('#server-sudo-autofill')!.click()
    await flushPromises()
    Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find(button => button.textContent?.trim() === '保存')!.click()
    await flushPromises()
    expect(sshService.saveServer).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({sudoAutoFill: false, sudoAutoSubmitDelaySeconds: 12}))
    await wrapper.setProps({modelValue: false})
    await wrapper.setProps({modelValue: true, editing: {...node, id: 'other', sudoAutoFill: true}})
    await flushPromises()
    expect(document.querySelector<HTMLInputElement>('#server-sudo-delay')!.value).toBe('5')
  })

  it('disables the sudo delay for JumpServer connections', async () => {
    await mountDialog({...node, jumpServerMode: true, sudoAutoFill: true, sudoAutoSubmitDelaySeconds: 10})
    expect(document.querySelector<HTMLInputElement>('#server-sudo-delay')!.disabled).toBe(true)
  })
  it('never offers the "all" sentinel as a group option', async () => {
    await mountDialog(null, 'all')

    document.querySelector<HTMLButtonElement>('.server-advanced-toggle')!.click()
    await flushPromises()
    const groupInput = document.querySelector<HTMLInputElement>('input[aria-label="服务器分组"]')!
    groupInput.click()
    await flushPromises()

    const options = Array.from(document.querySelectorAll<HTMLElement>('[role=option]')).map((option) => option.textContent?.trim())
    expect(options).toContain('测试环境')
    expect(options).not.toContain('all')
  })

  it('collapses jump host, host key alias and known_hosts into advanced settings', async () => {
    await mountDialog()

    const toggle = document.querySelector<HTMLElement>('.server-advanced-toggle')!
    expect(toggle.textContent).toContain('高级设置')
    expect(toggle.getAttribute('aria-expanded')).toBe('false')

    toggle.click()
    await flushPromises()
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    expect(document.body.textContent).toContain('跳板机连接路径')
  })

  it('auto-expands advanced settings when the server already uses them', async () => {
    await mountDialog({...node, jumpServerIds: ['s2'], hostKeyAlias: 'jump-alias'})

    const toggle = document.querySelector<HTMLElement>('.server-advanced-toggle')!
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    expect(document.body.textContent).toContain('主机密钥别名')
  })
})
