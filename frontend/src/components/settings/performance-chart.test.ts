import {describe, expect, it} from 'vitest'
import {formatTrendValue, trendModel} from './performance-chart'

const end = Date.parse('2026-12-01T10:00:00Z')

describe('performance trend coordinates', () => {
  it('uses actual elapsed time rather than spreading irregular samples evenly', () => {
    const model = trendModel([{at: end - 10000, value: 5}, {at: end - 9000, value: 10}, {at: end, value: 20}], '%', end)
    expect(model.points.map(point => point.x)).toEqual([0, 10, 100])
    expect(model.ticks).toEqual([20, 10, 0])
    expect(model.times).toEqual([end - 10000, end - 5000, end])
  })

  it('keeps missing readings as gaps while preserving a measured zero', () => {
    const model = trendModel([{at: end - 6000, value: 0}, {at: end - 4000, value: null}, {at: end - 2000, value: 0.2}, {at: end, value: 0.4}], '%', end)
    expect(model.segments.map(segment => segment.map(point => point.value))).toEqual([[0], [0.2, 0.4]])
    expect(model.points[0]?.y).toBe(100)
    expect(model.points[1]?.y).toBeNull()
  })

  it('keeps small GPU percentages readable instead of rounding every axis tick to zero', () => {
    const model = trendModel([{at: end - 1000, value: 0.012}, {at: end, value: 0.018}], '%', end)
    expect(model.ticks.map(tick => formatTrendValue(tick, '%', true))).toEqual(['0.020%', '0.010%', '0.0%'])
    expect(formatTrendValue(0.012, '%')).toBe('0.012%')
  })

  it('uses a zero memory baseline with readable units and discards samples outside five minutes', () => {
    const model = trendModel([{at: end - 301000, value: 800 * 1048576}, {at: end - 1000, value: 300 * 1048576}, {at: end, value: 310 * 1048576}], 'bytes', end)
    expect(model.points).toHaveLength(2)
    expect(model.ticks).toEqual([400 * 1048576, 200 * 1048576, 0])
    expect(formatTrendValue(model.maximum, 'bytes', true)).toBe('400 MiB')
    expect(formatTrendValue(310 * 1048576, 'bytes')).toBe('310.0 MiB')
  })
})
