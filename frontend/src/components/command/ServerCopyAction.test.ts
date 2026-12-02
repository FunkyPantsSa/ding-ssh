import {flushPromises, mount} from '@vue/test-utils'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {copyText} from '../../utils/clipboard'
import ServerCopyAction from './ServerCopyAction.vue'

vi.mock('../../utils/clipboard', () => ({copyText: vi.fn()}))

const mounted: ReturnType<typeof mount>[] = []
beforeEach(() => { vi.mocked(copyText).mockReset().mockResolvedValue(undefined) })
afterEach(() => {
  for (const wrapper of mounted.splice(0)) wrapper.unmount()
  document.body.innerHTML = ''
})

function setup() {
  const wrapper = mount(ServerCopyAction, {
    attachTo: document.body,
    props: {host: '192.168.1.199', name: '生产数据库'},
    global: {stubs: {Icon: true}, mocks: {$t: (value: string) => value}},
  })
  mounted.push(wrapper)
  return wrapper
}

async function openMenu(wrapper: ReturnType<typeof setup>) {
  const trigger = wrapper.get<HTMLButtonElement>('[data-testid="command-copy-toggle"]')
  trigger.element.focus()
  await trigger.trigger('click')
  await flushPromises()
  return trigger
}

describe('server search copy action', () => {
  it('copies the host directly with the default copy button', async () => {
    const wrapper = setup()
    expect(wrapper.get('[data-testid="command-copy-ip"]').text()).toBe('复制')

    await wrapper.get('[data-testid="command-copy-ip"]').trigger('click')
    await flushPromises()

    expect(copyText).toHaveBeenCalledExactlyOnceWith('192.168.1.199')
    expect(document.querySelector('[role="menu"]')).toBeNull()
  })

  it('offers the server name in the dropdown and closes after copying it', async () => {
    const wrapper = setup()
    const trigger = await openMenu(wrapper)
    expect(trigger.attributes('aria-haspopup')).toBe('menu')
    expect(trigger.attributes('aria-expanded')).toBe('true')
    expect(copyText).not.toHaveBeenCalled()

    const menu = document.querySelector<HTMLElement>('[role="menu"]')!
    expect(menu).not.toBeNull()
    expect(wrapper.element.contains(menu)).toBe(false)
    const nameAction = menu.querySelector<HTMLButtonElement>('[role="menuitem"]')!
    expect(nameAction.textContent).toContain('复制名称')
    nameAction.click()
    await flushPromises()

    expect(copyText).toHaveBeenCalledExactlyOnceWith('生产数据库')
    expect(wrapper.emitted('duplicate')).toBeUndefined()
    expect(document.querySelector('[role="menu"]')).toBeNull()
    expect(trigger.attributes('aria-expanded')).toBe('false')
  })

  it('requests a new server copy without copying text and dismisses its menu', async () => {
    const wrapper = setup()
    const trigger = await openMenu(wrapper)
    const duplicateAction = document.querySelector<HTMLButtonElement>('[data-testid="command-duplicate-server"]')!
    expect(duplicateAction.textContent).toContain('复制成.new')

    duplicateAction.click()
    await flushPromises()

    expect(wrapper.emitted('duplicate')).toEqual([[]])
    expect(copyText).not.toHaveBeenCalled()
    expect(document.querySelector('[role="menu"]')).toBeNull()
    expect(trigger.attributes('aria-expanded')).toBe('false')
  })

  it('closes only the dropdown on Escape and restores focus to its trigger', async () => {
    const wrapper = setup()
    const trigger = await openMenu(wrapper)
    const menu = document.querySelector<HTMLElement>('[role="menu"]')!
    const nameAction = menu.querySelector<HTMLButtonElement>('[role="menuitem"]')!
    nameAction.focus()
    const outsideKeydown = vi.fn()
    document.addEventListener('keydown', outsideKeydown)
    try {
      const event = new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true})
      nameAction.dispatchEvent(event)
      await flushPromises()

      expect(event.defaultPrevented).toBe(true)
      expect(outsideKeydown).not.toHaveBeenCalled()
      expect(document.querySelector('[role="menu"]')).toBeNull()
      expect(document.activeElement).toBe(trigger.element)
      expect(copyText).not.toHaveBeenCalled()
    } finally {
      document.removeEventListener('keydown', outsideKeydown)
    }
  })

  it('dismisses on outside clicks and removes an open teleported menu on unmount', async () => {
    const wrapper = setup()
    const trigger = await openMenu(wrapper)

    document.body.dispatchEvent(new Event('pointerdown', {bubbles: true}))
    await flushPromises()
    expect(document.querySelector('[role="menu"]')).toBeNull()
    expect(trigger.attributes('aria-expanded')).toBe('false')

    await openMenu(wrapper)
    expect(document.querySelector('[role="menu"]')).not.toBeNull()
    wrapper.unmount()
    mounted.splice(mounted.indexOf(wrapper), 1)
    expect(document.querySelector('[role="menu"]')).toBeNull()
  })

  it('handles clipboard failures for both actions without leaving the dropdown open', async () => {
    const wrapper = setup()
    vi.mocked(copyText).mockRejectedValue(new Error('clipboard unavailable'))

    await wrapper.get('[data-testid="command-copy-ip"]').trigger('click')
    await flushPromises()
    await openMenu(wrapper)
    document.querySelector<HTMLButtonElement>('[role="menuitem"]')!.click()
    await flushPromises()

    expect(vi.mocked(copyText).mock.calls).toEqual([['192.168.1.199'], ['生产数据库']])
    expect(document.querySelector('[role="menu"]')).toBeNull()
  })
})
