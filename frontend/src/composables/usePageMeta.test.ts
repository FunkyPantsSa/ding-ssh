import {mount} from '@vue/test-utils'
import {defineComponent, h, nextTick} from 'vue'
import {afterEach, expect, it, vi} from 'vitest'
import AppTopBar from '../layouts/AppTopBar.vue'
import {language, setLanguage} from '../i18n'
import {usePageMeta} from './usePageMeta'

vi.mock('../services/desktop-environment', () => ({isDesktop: () => false}))

const cases = [
  ['home', '首页', '连接 · 会话 · 概览', 'Home', 'Connections · Sessions · Overview'],
  ['workspace', '终端', '终端 · 会话 · 文件', 'Terminal', 'Terminal · Sessions · Files'],
  ['servers', '会话管理', '配置 · 分组 · 在线状态', 'Session management', 'Profiles · Groups · Online status'],
  ['tunnel', 'SSH 隧道', '本地 / 远程 / 动态转发', 'SSH tunnels', 'Local / Remote / Dynamic forwarding'],
  ['settings', '设置', '通用 · 连接说明 · 外观 · 安全 · 迁移', 'Settings', 'General · Connections · Appearance · Security · Migration'],
] as const

const Header = defineComponent({
  props: {view: {type: String, required: true}},
  setup(props) {
    const {pageTitle, pageSub} = usePageMeta(() => props.view)
    return () => h(AppTopBar, {
      title: pageTitle.value, subtitle: pageSub.value, workspace: props.view === 'workspace',
      navCollapsed: false, onlineCount: 0, contextVisible: false, sessionTabs: [], showSessionContext: true,
    })
  },
})

afterEach(() => {
  language.value = 'zh-CN'
  document.documentElement.lang = 'zh-CN'
  localStorage.removeItem('ding-ssh.language')
  vi.unstubAllGlobals()
})

it('updates all five mounted page headers in both directions without reloading or remounting', async () => {
  language.value = 'zh-CN'
  const realWindow = window
  const reload = vi.fn()
  vi.stubGlobal('window', new Proxy(realWindow, {get(target, key) {
    return key === 'location' ? {reload} : Reflect.get(target, key)
  }}))
  const headers = cases.map(([view]) => mount(Header, {props: {view}}))
  const elements = headers.map(header => header.get('header').element)
  function assertLabels(english: boolean) {
    for (const [index, row] of cases.entries()) {
      const header = headers[index]!
      expect(header.get('h1').text()).toBe(row[english ? 3 : 1])
      expect(header.get('.topbar-sub').text()).toBe(row[english ? 4 : 2])
      expect(header.get('header').element).toBe(elements[index])
    }
  }
  try {
    assertLabels(false)
    await setLanguage('en')
    await nextTick()
    assertLabels(true)
    await setLanguage('zh-CN')
    await nextTick()
    assertLabels(false)
    expect(reload).not.toHaveBeenCalled()
  } finally {
    headers.forEach(header => header.unmount())
  }
})

it('updates the same header when navigating to another view after changing language', async () => {
  const header = mount(Header, {props: {view: 'home'}})
  await setLanguage('en')
  for (const [view, , , title, subtitle] of cases) {
    await header.setProps({view})
    expect(header.get('h1').text()).toBe(title)
    expect(header.get('.topbar-sub').text()).toBe(subtitle)
  }
  header.unmount()
})
