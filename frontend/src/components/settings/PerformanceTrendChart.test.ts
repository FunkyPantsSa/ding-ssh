import {mount} from '@vue/test-utils'
import {describe, expect, it} from 'vitest'
import PerformanceTrendChart from './PerformanceTrendChart.vue'

const end = Date.parse('2026-12-01T10:00:00Z')

describe('performance chart readings', () => {
  it('shows axes and lets keyboard users inspect precise historical values', async () => {
    const wrapper = mount(PerformanceTrendChart, {props: {label: 'CPU 趋势', unit: '%', sampledAt: end, samples: [{at: end - 2000, value: 2.5}, {at: end, value: 4.5}]}})
    expect(wrapper.findAll('.trend-y-axis span').map(tick => tick.text())).toEqual(['5.0%', '2.5%', '0.0%'])
    expect(wrapper.findAll('.trend-x-axis span')).toHaveLength(3)
    expect(wrapper.find('.trend-reading').text()).toContain('4.5%')
    await wrapper.find('svg').trigger('keydown', {key: 'ArrowLeft'})
    expect(wrapper.find('.trend-reading').text()).toContain('2.5%')
    expect(wrapper.find('.trend-reading time').attributes('datetime')).toBe(new Date(end - 2000).toISOString())
    expect(wrapper.find('.trend-crosshair').exists()).toBe(true)
  })

  it('shows the unsupported state without plotting a zero GPU measurement', () => {
    const wrapper = mount(PerformanceTrendChart, {props: {label: 'GPU 趋势', unit: '%', tone: 'gpu', sampledAt: end, emptyText: '不支持', samples: [{at: end, value: null}]}})
    expect(wrapper.find('.trend-empty').text()).toBe('不支持')
    expect(wrapper.find('.trend-line').exists()).toBe(false)
    expect(wrapper.find('.trend-dot').exists()).toBe(false)
  })
})
