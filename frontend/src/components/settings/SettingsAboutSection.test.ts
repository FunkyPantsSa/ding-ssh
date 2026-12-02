import {flushPromises, mount} from '@vue/test-utils'
import {afterEach, expect, it, vi} from 'vitest'
import {APP_TAG, APP_VERSION} from '../../version'
import SettingsAboutSection from './SettingsAboutSection.vue'

vi.mock('../../services/ssh', () => ({
  sshService: {getPlatform: vi.fn().mockResolvedValue('darwin')},
}))

afterEach(() => {
  vi.useRealTimers()
  vi.clearAllMocks()
})

it('keeps runtime metrics on the performance page instead of duplicating them here', async () => {
  const wrapper = mount(SettingsAboutSection)
  try {
    await flushPromises()
    expect(wrapper.text()).not.toContain('当前运行状态')
    expect(wrapper.text()).toContain('版本信息')
    expect(wrapper.text()).toContain(APP_VERSION)
    expect(wrapper.text()).toContain('Git 标签')
    expect(wrapper.text()).toContain(APP_TAG || '未知')
    expect(wrapper.text()).toContain('性能')
  } finally {
    wrapper.unmount()
  }
})
