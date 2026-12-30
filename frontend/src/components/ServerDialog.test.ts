import {useSessionsStore} from '../stores/sessions'
import {securityStatus} from '../composables/securityState'
import {enableAutoUnmount, flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import ServerDialog from './ServerDialog.vue'
import {useServersStore} from '../stores/servers'
import {useCredentialsStore} from '../stores/credentials'
import {securityService} from '../services/security'
import {copyText} from '../utils/clipboard'
import type {Credential, ServerNode} from '../types'

vi.mock('../services/security', () => ({securityService: {revealSecret: vi.fn()}}))
vi.mock('../utils/clipboard', () => ({copyText: vi.fn()}))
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
  securityStatus.value = undefined
  document.body.innerHTML = ''
})

const passwordCred: Credential = {id: 'c1', name: '开发账号', user: 'dev', authType: 'password', password: ' test password '}
const keyCred: Credential = {id: 'c2', name: '部署密钥', user: 'deploy', authType: 'privateKey', keyContent: 'fixture-key', password: 'test phrase'}
const input = (id: string) => document.querySelector<HTMLInputElement>('#server-' + id)!
async function clickButton(text: string) {
  const button = Array.from(document.querySelectorAll('button')).find(el => el.textContent?.trim() === text || el.getAttribute('aria-label') === text)
  expect(button, text).toBeDefined()
  button!.click()
  await flushPromises()
}

async function selectCredential(name: string) {
  input('credential').click()
  await flushPromises()
  const option = Array.from(document.querySelectorAll<HTMLElement>('[role=option]')).find(el => el.textContent?.startsWith(name))
  expect(option, name).toBeDefined()
  option!.click()
  await flushPromises()
}

describe('server login credentials', () => {
  beforeEach(() => {
    vi.mocked(credentialService.list).mockResolvedValue([passwordCred, keyCred])
    vi.mocked(copyText).mockResolvedValue()
  })

  it('verifies each view and copy, keeping stored passwords out of the form and save payload', async () => {
    const savedLogin = {source: 'server', id: node.id, hasKey: false, hasPassword: true} as const
    const secret = 'saved password'
    vi.mocked(securityService.revealSecret).mockRejectedValueOnce(new Error('incorrect')).mockResolvedValue(secret)
    await mountDialog({...node, savedLogin})
    const check = () => document.querySelector<HTMLInputElement>('[data-master-check]')!
    async function submitMaster(password: string) {
      check().value = password
      check().dispatchEvent(new Event('input', {bubbles: true}))
      await flushPromises()
      await clickButton('验证')
    }
    expect(input('password').value).toBe('')
    await clickButton('查看密码')
    expect(securityService.revealSecret).not.toHaveBeenCalled()
    await submitMaster('wrong')
    expect(check().value).toBe('')
    expect(input('password').value).toBe('')
    await submitMaster('master')
    expect(securityService.revealSecret).toHaveBeenLastCalledWith(savedLogin, 'password', 'master')
    expect(input('password').value).toBe(secret)
    await clickButton('隐藏密码')
    expect(input('password').value).toBe('')
    await clickButton('复制密码')
    expect(copyText).not.toHaveBeenCalled()
    await submitMaster('master')
    expect(securityService.revealSecret).toHaveBeenCalledTimes(3)
    expect(copyText).toHaveBeenCalledExactlyOnceWith(secret)
    expect(input('password').value).toBe('')
    await clickButton('保存')
    const [payload] = vi.mocked(sshService.saveServer).mock.calls[0]!
    expect(payload.savedLogin).toEqual(savedLogin)
    expect(payload.password).toBeFalsy()
  })

  it('restores the exact credential after save, including when two credentials share the same login', async () => {
    vi.mocked(credentialService.list).mockResolvedValue([passwordCred, {...passwordCred, id: 'other', name: '同名用户'}])
    const wrapper = await mountDialog(node)
    await selectCredential('同名用户')
    await clickButton('保存')
    const [saved] = vi.mocked(sshService.saveServer).mock.calls[0]!
    expect(saved).toMatchObject({user: 'dev', credentialId: 'other', password: passwordCred.password})
    await wrapper.setProps({modelValue: false})
    await wrapper.setProps({modelValue: true, editing: saved})
    expect(input('credential').value).toContain('同名用户')
    expect(input('password').type).toBe('password')
    await clickButton('复制密码')
    expect(copyText).toHaveBeenCalledExactlyOnceWith(passwordCred.password)
    expect(input('password').type).toBe('password')
    await clickButton('查看密码')
    expect(input('password').type).toBe('text')
    expect(input('password').value).toBe(passwordCred.password)
    await clickButton('隐藏密码')
    expect(input('password').type).toBe('password')
    await clickButton('查看密码')
    await wrapper.setProps({modelValue: false})
    await wrapper.setProps({modelValue: true, editing: {...node, password: 'manual'}})
    expect(input('credential').value).toBe('手动输入')
    expect(input('password').type).toBe('password')
    await clickButton('复制密码')
    expect(copyText).toHaveBeenLastCalledWith('manual')
  })

  it('keeps saved key contents out of the editor and copies only the passphrase', async () => {
    const wrapper = await mountDialog(node)
    await selectCredential(keyCred.name)
    expect(input('key-content')).toBeNull()
    await clickButton('保存')
    const [saved] = vi.mocked(sshService.saveServer).mock.calls[0]!
    expect(saved).toMatchObject({credentialId: keyCred.id, keyContent: keyCred.keyContent, password: keyCred.password})
    await wrapper.setProps({modelValue: false})
    await wrapper.setProps({modelValue: true, editing: saved})
    expect(input('credential').value).toContain(keyCred.name)
    expect(input('key-content')).toBeNull()
    expect(document.body.innerHTML).not.toContain(keyCred.keyContent)
    await clickButton('查看私钥口令')
    expect(input('key-passphrase').type).toBe('text')
    await clickButton('复制私钥口令')
    expect(copyText).toHaveBeenCalledExactlyOnceWith(keyCred.password)
    await clickButton('更换私钥')
    expect(input('credential').value).toBe('手动输入')
    expect(input('key-content').value).toBe('')
    await clickButton('保存')
    expect(sshService.saveServer).toHaveBeenCalledTimes(1)
  })

  it('keeps the selected key file for tests and detaches it when another file is chosen', async () => {
    const file = {...keyCred, keyContent: '', keyPath: '/fixture/key'}
    vi.mocked(credentialService.list).mockResolvedValue([file])
    vi.mocked(sshService.testServerLogin).mockResolvedValue({nodeId: node.id, reachable: true, latencyMs: 1})
    vi.mocked(sshService.selectKeyFile).mockResolvedValue('/fixture/replacement')
    await mountDialog(node)
    await selectCredential(file.name)
    await clickButton('测试连接')
    expect(sshService.testServerLogin).toHaveBeenCalledWith(expect.objectContaining({
      credentialId: file.id, keyPath: file.keyPath, password: file.password,
    }))
    await clickButton('选择…')
    expect(input('credential').value).toBe('手动输入')
    await clickButton('保存')
    const [saved] = vi.mocked(sshService.saveServer).mock.calls[0]!
    expect(saved.credentialId).toBeUndefined()
    expect(saved).toMatchObject({keyPath: '/fixture/replacement', keyContent: '', password: ''})
  })

  it('preserves the connection snapshot when the source has changed or disappeared', async () => {
    await mountDialog({...node, user: keyCred.user, authType: 'privateKey', credentialId: keyCred.id, keyContent: 'saved-key', password: 'saved-phrase'})
    expect(document.querySelector('#credential-hint')?.textContent).toContain('重新选择')
    expect(input('key-passphrase').value).toBe('saved-phrase')
    useCredentialsStore().list = []
    await flushPromises()
    expect(input('credential').value).toContain('不可用')
    expect(input('key-content')).toBeNull()
    await clickButton('保存')
    expect(sshService.saveServer).toHaveBeenCalledWith(expect.objectContaining({
      keyContent: 'saved-key', password: 'saved-phrase', credentialId: keyCred.id,
    }))
  })

  it('hints at a unique legacy match without silently claiming or saving a credential', async () => {
    await mountDialog({...node, user: passwordCred.user, password: passwordCred.password})
    expect(document.getElementById('credential-hint')?.textContent).toContain(passwordCred.name)
    expect(input('credential').value).toBe('手动输入')
    useCredentialsStore().list.push({...passwordCred, id: 'duplicate'})
    await flushPromises()
    expect(document.getElementById('credential-hint')).toBeNull()
    await clickButton('保存')
    expect(vi.mocked(sshService.saveServer).mock.calls[0]![0].credentialId).toBeUndefined()
  })

  it.each(['user', 'password'] as const)('detaches an edited %s without changing the credential in the library', async field => {
    await mountDialog(node)
    await selectCredential(passwordCred.name)
    input(field).value = 'custom'
    input(field).dispatchEvent(new Event('input', {bubbles: true}))
    await flushPromises()
    expect(input('credential').value).toBe('手动输入')
    await clickButton('保存')
    const [saved] = vi.mocked(sshService.saveServer).mock.calls[0]!
    expect(saved.credentialId).toBeUndefined()
    expect(saved[field]).toBe('custom')
    expect(credentialService.save).not.toHaveBeenCalled()
  })

  it('resets the reveal state and clears secrets when switching source or authentication method', async () => {
    await mountDialog({...node, password: 'manual'})
    await clickButton('查看密码')
    await selectCredential(passwordCred.name)
    expect(input('password').type).toBe('password')
    await selectCredential('手动输入')
    expect(input('password').value).toBe('')
    expect(document.querySelector<HTMLButtonElement>('[aria-label="复制密码"]')?.disabled).toBe(true)
    await selectCredential(keyCred.name)
    await clickButton('密码')
    expect(input('password').value).toBe('')
    expect(input('credential').value).toBe('手动输入')
  })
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
    const groupInput = document.querySelector<HTMLInputElement>('input[aria-label="连接分组"]')!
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

  it('keeps JumpServer mode, jump host order and host verification independent', async () => {
    await mountDialog({...node, password: 'secret', jumpServerIds: ['s2', 's3']})
    const groups = document.querySelectorAll('.server-advanced-body section')
    expect(groups).toHaveLength(3)
    const mode = groups[0]!.querySelector<HTMLButtonElement>('[role=switch]')!
    mode.click()
    const rows = groups[1]!.querySelectorAll('.hop-row')
    expect(rows).toHaveLength(2)
    rows[1]!.querySelector<HTMLButtonElement>('button.ui-button')!.click()
    const paths = groups[2]!.querySelector('textarea')!
    paths.value = '/first\n'
    paths.dispatchEvent(new Event('input'))
    await flushPromises()
    expect(paths.value).toBe('/first\n')
    expect(mode.getAttribute('aria-checked')).toBe('true')
    expect(groups[0]!.textContent).toContain('SFTP')
    paths.value += '\n/second'
    paths.dispatchEvent(new Event('input'))
    Array.from(document.querySelectorAll('button')).find(button => button.textContent?.trim() === '保存')!.click()
    await flushPromises()
    expect(sshService.saveServer).toHaveBeenCalledWith(expect.objectContaining({
      jumpServerMode: true, jumpServerIds: ['s3', 's2'], knownHostsSources: ['/first', '/second'],
    }))
  })

  it('limits the numbered jump chain to five and permits deleting a hop', async () => {
    await mountDialog({...node, jumpServerIds: ['a', 'b', 'c', 'd']})
    const add = document.querySelector<HTMLButtonElement>('.add-hop')!
    add.click()
    await flushPromises()
    expect(add.disabled).toBe(true)
    expect(document.querySelectorAll('.hop-index')).toHaveLength(5)
    Array.from(document.querySelectorAll<HTMLButtonElement>('.hop-row button')).find(button => button.textContent?.trim() === '删除')!.click()
    await flushPromises()
    expect(add.disabled).toBe(false)
    expect(document.querySelectorAll('.hop-index')).toHaveLength(4)
  })

  it('auto-expands advanced settings when the server already uses them', async () => {
    await mountDialog({...node, jumpServerIds: ['s2'], hostKeyAlias: 'jump-alias'})

    const toggle = document.querySelector<HTMLElement>('.server-advanced-toggle')!
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    expect(document.body.textContent).toContain('主机密钥别名')
  })
})

it('allows temporary connections without persisting a login if system storage is missing', async () => {
  securityStatus.value = {masterPasswordEnabled: false, keyringAvailable: false, canStoreSecrets: false, unlocked: true, needsUnlock: false}
  await mountDialog({...node, password: 'temporary'})
  expect(document.body.textContent).toContain('当前只能临时连接')
  expect(document.body.textContent).not.toContain('保存并连接')
  await clickButton('仅连接')
  expect(sshService.saveServer).not.toHaveBeenCalled()
  expect(useSessionsStore().activeTab?.node?.id).toMatch(/^temp-/)
})

it('requires fresh native verification for every reveal without a master and refuses an unavailable device', async () => {
  const status = {masterPasswordEnabled: false, keyringAvailable: true, canStoreSecrets: true, unlocked: true, needsUnlock: false}
  securityStatus.value = status
  const savedLogin = {source: 'server', id: node.id, hasKey: false, hasPassword: true}
  await mountDialog({...node, savedLogin})
  await clickButton('查看密码')
  expect(securityService.revealSecret).not.toHaveBeenCalled()
  expect(input('password').value).toBe('')
  securityStatus.value = {...status, deviceAuthAvailable: true}
  vi.mocked(securityService.revealSecret).mockResolvedValue('secret')
  await clickButton('查看密码')
  expect(securityService.revealSecret).toHaveBeenCalledExactlyOnceWith(savedLogin, 'password', '')
  expect(input('password').value).toBe('secret')
  await clickButton('复制密码')
  expect(securityService.revealSecret).toHaveBeenCalledTimes(2)
  expect(document.querySelector('[data-master-check]')).toBeNull()
})
