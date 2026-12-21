import {createPinia, setActivePinia} from 'pinia'
import {beforeEach, describe, expect, it, vi} from 'vitest'
import {useSettingsStore} from './settings'

vi.mock('../services/settings', () => ({
  settingsService: {
    getSettings: vi.fn(),
    saveSettings: vi.fn(),
  },
}))

const {settingsService} = await import('../services/settings')

beforeEach(() => {
  vi.clearAllMocks()
  setActivePinia(createPinia())
})

describe('settings defaults', () => {
  it('coalesces concurrent startup loads and persists a migration once', async () => {
    let resolveSettings!: (value: never) => void
    vi.mocked(settingsService.getSettings).mockReturnValue(new Promise(resolve => { resolveSettings = resolve }) as never)
    vi.mocked(settingsService.saveSettings).mockResolvedValue(undefined)
    const store = useSettingsStore()
    const firstLoad = store.load()
    const secondLoad = store.load()
    expect(settingsService.getSettings).toHaveBeenCalledTimes(1)

    resolveSettings({uiSchema: 3} as never)
    await Promise.all([firstLoad, secondLoad])
    expect(settingsService.saveSettings).toHaveBeenCalledTimes(1)
  })

  it('keeps semantic terminal colors enabled by default (auto)', async () => {
    vi.mocked(settingsService.getSettings).mockResolvedValue({uiSchema: 2} as never)
    const store = useSettingsStore()
    await store.load()
    expect(store.terminalColorMode).toBe('auto')
  })

  it('preserves an explicit off choice', async () => {
    vi.mocked(settingsService.getSettings).mockResolvedValue({uiSchema: 2, terminalColorMode: 'off'} as never)
    const store = useSettingsStore()
    await store.load()
    expect(store.terminalColorMode).toBe('off')
  })

  it('normalizes dynamic theme fields on load', async () => {
    vi.mocked(settingsService.getSettings).mockResolvedValue({
      uiSchema: 4,
      appearance: {
        mode: 'custom', presetId: 'sky', baseTone: 'dark', primary: '#A78BFA', secondary: '#A78BFA',
        uiText: '#fff', atmosphere: 120, surfaceSeparation: -5, materialMode: 'soft',
        glassEnabled: true, glassOpacity: 50, glassBlur: 90,
      },
    } as never)
    const store = useSettingsStore()
    await store.load()
    expect(store.appearance).toMatchObject({
      atmosphere: 100,
      colorIntensity: 100,
      surfaceSeparation: 0,
      materialMode: 'soft',
      glassEnabled: true,
      glassOpacity: 60,
      glassBlur: 60,
    })
  })

  it('migrates legacy glass into the soft material mode', async () => {
    vi.mocked(settingsService.getSettings).mockResolvedValue({
      uiSchema: 3,
      appearance: {
        mode: 'preset', presetId: 'sky', baseTone: 'dark', primary: '#71B5D2', secondary: '#71B5D2',
        uiText: '#fff', colorIntensity: 60, glassEnabled: true, glassOpacity: 70, glassBlur: 20,
      },
    } as never)
    const store = useSettingsStore()
    await store.load()
    expect(store.appearance.materialMode).toBe('soft')
    expect(store.appearance.atmosphere).toBe(60)
  })
})

it('persists a changed preference and reloads the saved choice', async () => {
 vi.mocked(settingsService.saveSettings).mockResolvedValue(undefined)
 const store=useSettingsStore()
 await store.setCopyOnSelect(true)
 expect(settingsService.saveSettings).toHaveBeenCalledWith(expect.objectContaining({copyOnSelect:true}))
 const saved=vi.mocked(settingsService.saveSettings).mock.calls[0][0]
 vi.mocked(settingsService.getSettings).mockResolvedValue(saved)
 setActivePinia(createPinia())
 const restored=useSettingsStore();await restored.load()
 expect(restored.copyOnSelect).toBe(true)
})
it('propagates save failures so the caller can report them and permits retry', async () => {
 const store=useSettingsStore()
 vi.mocked(settingsService.saveSettings).mockRejectedValueOnce(new Error('disk full'))
 await expect(store.setCopyOnSelect(true)).rejects.toThrow('disk full')
 vi.mocked(settingsService.saveSettings).mockResolvedValue(undefined)
 await expect(store.setCopyOnSelect(true)).resolves.toBeUndefined()
 expect(settingsService.saveSettings).toHaveBeenCalledTimes(2)
})

describe('startup, close confirmation and motion preferences', () => {
  it('migrates missing preferences to safe defaults and persists explicit choices', async () => {
    vi.mocked(settingsService.getSettings).mockResolvedValue({uiSchema: 4} as never)
    vi.mocked(settingsService.saveSettings).mockResolvedValue(undefined)
    const store = useSettingsStore()
    await store.load()
    expect(store.autoStart).toBe(false)
    expect(store.trayIconEnabled).toBe(true)
    expect(store.settingsPlacement).toBe('sidebar')
    expect(store.confirmCloseTab).toBe(true)
    expect(store.confirmCloseApp).toBe(true)
    expect(store.smoothAnimations).toBe(false)
    await store.setBehavior('confirmCloseTab', false)
    expect(settingsService.saveSettings).toHaveBeenLastCalledWith(expect.objectContaining({confirmCloseTab: false, confirmCloseApp: true, autoStart: false, trayIconEnabled: true}))
    await store.setBehavior('trayIconEnabled', false)
    expect(settingsService.saveSettings).toHaveBeenLastCalledWith(expect.objectContaining({trayIconEnabled: false}))
  })
  it('restores the previous value when native registration or saving fails', async () => {
    const store = useSettingsStore()
    vi.mocked(settingsService.saveSettings).mockRejectedValueOnce(new Error('permission denied'))
    await expect(store.setBehavior('autoStart', true)).rejects.toThrow('permission denied')
    expect(store.autoStart).toBe(false)
  })
})


it('does not grant new MCP permissions while loading legacy settings', async () => {
 vi.mocked(settingsService.getSettings).mockResolvedValue({uiSchema:4,debug:{enabled:true,port:8765}} as never)
 const store=useSettingsStore();await store.load()
 expect(store.debug.capTerminalInput).toBe(false)
 expect(store.debug.capTerminalRead).toBe(false)
 expect(store.debug.capLocalExec).toBe(false)
 expect(store.debug.trustedAutomation).toBe(false)
})

it('defaults settingsPlacement to sidebar and persists an explicit bottom placement', async () => {
 vi.mocked(settingsService.getSettings).mockResolvedValue({uiSchema: 4} as never)
 vi.mocked(settingsService.saveSettings).mockResolvedValue(undefined)
 const store = useSettingsStore()
 await store.load()
 expect(store.settingsPlacement).toBe('sidebar')
 await store.setSettingsPlacement('bottom')
 expect(store.settingsPlacement).toBe('bottom')
 expect(settingsService.saveSettings).toHaveBeenLastCalledWith(expect.objectContaining({settingsPlacement: 'bottom'}))
})

it('preserves independently granted credential use and write permissions without exporting secrets', async () => {
 vi.mocked(settingsService.getSettings).mockResolvedValue({uiSchema:4,debug:{capCredentialUse:true,capSecretWrite:true,allowSecrets:false,capTerminalRead:true,auditPersistent:true}} as never)
 const store=useSettingsStore();await store.load();await store.setCopyOnSelect(true)
 expect(settingsService.saveSettings).toHaveBeenLastCalledWith(expect.objectContaining({debug:expect.objectContaining({capCredentialUse:true,capSecretWrite:true,allowSecrets:false,capTerminalRead:true,auditPersistent:true})}))
})

it('defaults terminal grouping off and rolls back a failed save without changing tab placement', async () => {
  vi.mocked(settingsService.getSettings).mockResolvedValue({uiSchema: 4, tabBarPlacement: 'top'} as never)
  vi.mocked(settingsService.saveSettings).mockResolvedValue(undefined)
  const store = useSettingsStore()
  await store.load()
  expect(store.mergeSameTerminals).toBe(false)
  vi.mocked(settingsService.saveSettings).mockRejectedValueOnce(new Error('disk full'))
  await expect(store.setMergeSameTerminals(true)).rejects.toThrow('disk full')
  expect(store.mergeSameTerminals).toBe(false)
  await store.setMergeSameTerminals(true)
  expect(settingsService.saveSettings).toHaveBeenLastCalledWith(expect.objectContaining({mergeSameTerminals: true, tabBarPlacement: 'top'}))
  expect(store.tabBarPlacement).toBe('top')
})

it('waits for the backend collection gate and retains it in a queued settings save', async () => {
  const store = useSettingsStore()
  store.sysInfoCollectEnabled = false
  let commit!: () => void
  vi.mocked(settingsService.saveSettings).mockImplementationOnce(() => new Promise<void>(resolve => { commit = resolve }))
  vi.mocked(settingsService.saveSettings).mockResolvedValue(undefined)
  const enabling = store.setSysInfoCollectEnabled(true)
  const anotherSave = store.setLastOpenServers(['server'])
  await vi.waitFor(() => expect(settingsService.saveSettings).toHaveBeenCalledTimes(1))
  expect(store.sysInfoCollectEnabled).toBe(false)
  commit()
  await Promise.all([enabling, anotherSave])
  expect(store.sysInfoCollectEnabled).toBe(true)
  expect(settingsService.saveSettings).toHaveBeenLastCalledWith(expect.objectContaining({
    sysInfoCollectEnabled: true, lastOpenServers: ['server'],
  }))
  vi.mocked(settingsService.saveSettings).mockRejectedValueOnce(new Error('disk full'))
  await expect(store.setSysInfoCollectEnabled(false)).rejects.toThrow('disk full')
  expect(store.sysInfoCollectEnabled).toBe(true)
})
