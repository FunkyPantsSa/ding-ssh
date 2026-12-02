import {DOMWrapper, flushPromises, mount} from '@vue/test-utils'
import {afterEach, expect, it, vi} from 'vitest'
import CommandPalette from './CommandPalette.vue'
import type {AppCommand} from '../../commands'
import {copyText} from '../../utils/clipboard'

vi.mock('../../utils/clipboard', () => ({copyText: vi.fn().mockResolvedValue(undefined)}))

const commands: AppCommand[] = [
  {id: 'alpha', title: 'Alpha', section: '操作', cap: '', confirm: false, note: '', run: () => {}},
  {id: 'beta', title: 'Beta', section: '操作', cap: '', confirm: false, note: '', run: () => {}},
]
afterEach(() => { document.body.innerHTML = ''; vi.clearAllMocks() })

async function press(element: HTMLElement, key: string, extras: KeyboardEventInit = {}) {
  const event = new KeyboardEvent('keydown', {key, bubbles: true, cancelable: true, ...extras})
  element.dispatchEvent(event)
  await flushPromises()
  return event
}

it('copies the chosen server without connecting or closing the palette, and dismisses only its copy menu on Escape', async () => {
  const servers: AppCommand[] = ['first', 'second'].map((id, i) => ({
    id: `connect-${id}`, title: `连接 服务器${i}`, section: '工作区',
    serverId: id, serverHost: `192.168.1.${i + 1}`, serverName: `服务器${i}`,
    subtitle: `root@192.168.1.${i + 1}:2222`, cap: '', confirm: false, note: '', run: vi.fn(),
  }))
  const wrapper = mount(CommandPalette, {attachTo: document.body, props: {modelValue: true, commands: servers, recentIds: []}})
  try {
    await flushPromises()
    const row = wrapper.findAll('.command-row')[1]!
    expect(row.text()).not.toContain('工作区')
    await row.get('[data-testid="command-copy-ip"]').trigger('click')
    await flushPromises()
    expect(copyText).toHaveBeenLastCalledWith('192.168.1.2')

    const toggle = row.get<HTMLButtonElement>('[data-testid="command-copy-toggle"]')
    await toggle.trigger('click')
    await flushPromises()
    const menu = document.querySelector<HTMLElement>('[role="menu"]')!
    await press(menu.querySelector<HTMLElement>('[role="menuitem"]')!, 'Escape')
    expect(document.querySelector('[role="menu"]')).toBeNull()
    expect(document.activeElement).toBe(toggle.element)

    await toggle.trigger('click')
    await flushPromises()
    await new DOMWrapper(document.querySelector('[role="menuitem"]')!).trigger('click')
    await flushPromises()
    expect(copyText).toHaveBeenLastCalledWith('服务器1')
    expect(wrapper.emitted('run')).toBeUndefined()
    expect(wrapper.emitted('editServer')).toBeUndefined()
    expect(wrapper.emitted('duplicateServer')).toBeUndefined()
    expect(wrapper.emitted('close')).toBeUndefined()
    expect(wrapper.find('[role="dialog"]').exists()).toBe(true)

    await toggle.trigger('click')
    await flushPromises()
    expect((await press(document.querySelector<HTMLElement>('[role="menuitem"]')!, 'Tab')).defaultPrevented).toBe(true)
    expect(document.querySelector('[role="menu"]')).toBeNull()
    expect(document.activeElement).toBe(wrapper.get('input').element)

    await toggle.trigger('click')
    await flushPromises()
    await press(document.querySelector<HTMLElement>('[role="menuitem"]')!, 'Tab', {shiftKey: true})
    expect(document.activeElement).toBe(row.get('[data-testid="command-copy-ip"]').element)
  } finally { wrapper.unmount() }
})

it('requests a new copy of the selected server and closes the palette without connecting or copying text', async () => {
  const servers: AppCommand[] = ['first', 'second'].map((id, i) => ({
    id: `connect-${id}`, title: `连接 服务器${i}`, section: '工作区',
    serverId: id, serverHost: `192.168.1.${i + 1}`, serverName: `服务器${i}`,
    subtitle: `root@192.168.1.${i + 1}:2222`, cap: '', confirm: false, note: '', run: vi.fn(),
  }))
  const wrapper = mount(CommandPalette, {attachTo: document.body, props: {modelValue: true, commands: servers, recentIds: []}})
  try {
    await flushPromises()
    const row = wrapper.findAll('.command-row')[1]!
    await row.get('[data-testid="command-copy-toggle"]').trigger('click')
    await flushPromises()
    const duplicateAction = document.querySelector('[data-testid="command-duplicate-server"]')!
    await new DOMWrapper(duplicateAction).trigger('click')
    await flushPromises()

    expect(wrapper.emitted('duplicateServer')).toEqual([['second']])
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(wrapper.emitted('update:modelValue')).toEqual([[false]])
    expect(wrapper.emitted('run')).toBeUndefined()
    expect(wrapper.emitted('editServer')).toBeUndefined()
    expect(copyText).not.toHaveBeenCalled()
    expect(servers[0]!.run).not.toHaveBeenCalled()
    expect(servers[1]!.run).not.toHaveBeenCalled()
    expect(document.querySelector('[role="menu"]')).toBeNull()
  } finally { wrapper.unmount() }
})

it('focuses an initially open palette and navigates commands without trapping Tab on its search input', async () => {
  const trigger = document.createElement('button'); document.body.append(trigger); trigger.focus()
  const wrapper = mount(CommandPalette, {attachTo: document.body, props: {modelValue: true, commands, recentIds: ['alpha']}})
  try {
    await flushPromises()
    const input = wrapper.get<HTMLInputElement>('input')
    const clear = wrapper.get<HTMLButtonElement>('header button')
    expect(document.activeElement).toBe(input.element)
    expect((await press(input.element, 'Tab')).defaultPrevented).toBe(false)
    clear.element.focus()
    expect((await press(clear.element, 'Tab')).defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(input.element)
    await press(input.element, 'Tab', {shiftKey: true})
    expect(document.activeElement).toBe(clear.element)
    await press(clear.element, 'Enter')
    expect(wrapper.emitted('run')).toBeUndefined()
    input.element.focus()
    await press(input.element, 'End')
    expect(input.attributes('aria-activedescendant')).toBe('command-beta')
    expect((await press(input.element, 'Enter', {isComposing: true})).defaultPrevented).toBe(false)
    expect(wrapper.emitted('run')).toBeUndefined()
    await press(input.element, 'Enter')
    expect(wrapper.emitted('run')).toEqual([[commands[1]]])
    await wrapper.setProps({modelValue: false})
    expect(document.activeElement).toBe(trigger)
  } finally { wrapper.unmount() }
})

it('commits the latest search immediately when Enter precedes the search debounce', async () => {
  const many = [...commands, ...Array.from({length: 205}, (_, i) => ({...commands[0]!, id: `filler-${i}`, title: `Filler ${i}`}))]
  const wrapper = mount(CommandPalette, {attachTo: document.body, props: {modelValue: true, commands: many, recentIds: []}})
  try {
    await flushPromises()
    const input = wrapper.get<HTMLInputElement>('input')
    await input.setValue('Beta')
    await press(input.element, 'Enter')
    expect(wrapper.emitted('run')).toEqual([[commands[1]]])
  } finally { wrapper.unmount() }
})
