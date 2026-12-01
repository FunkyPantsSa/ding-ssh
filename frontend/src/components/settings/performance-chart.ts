export interface TrendSample {
  at?: number | string
  value?: number | null
}

export interface TrendPoint {
  at: number
  value: number | null
  x: number
  y: number | null
}

export function sampleTime(value: number | string | undefined): number | null {
  if (value === undefined || value === '') return null
  const time = typeof value === 'number' ? value : Date.parse(value)
  return Number.isFinite(time) ? time : null
}

function niceMaximum(value: number) {
  if (value <= 0) return 1
  const magnitude = 10 ** Math.floor(Math.log10(value))
  return [1, 2, 4, 5, 10].map(step => step * magnitude).find(step => step >= value) ?? magnitude * 10
}

/** Keep real sample times and gaps: missing readings must never become measured zeroes. */
export function trendModel(samples: TrendSample[], unit: '%' | 'bytes', sampledAt?: number | string, intervalMs = 2000) {
  const end = sampleTime(sampledAt) ?? sampleTime(samples.at(-1)?.at) ?? Date.now()
  const normalized = samples.map((sample, index) => ({
    at: sampleTime(sample.at) ?? end - (samples.length - 1 - index) * intervalMs,
    value: typeof sample.value === 'number' && Number.isFinite(sample.value) && sample.value >= 0 ? sample.value : null,
  })).filter(sample => sample.at >= end - 300000 && sample.at <= end).sort((a, b) => a.at - b.at)
  const firstTime = normalized[0]?.at ?? end - 300000
  const start = Math.min(firstTime, end - intervalMs)
  const divisor = unit === 'bytes' ? 1048576 : 1
  const maximum = niceMaximum(Math.max(0, ...normalized.map(sample => (sample.value ?? 0) / divisor))) * divisor
  const points: TrendPoint[] = normalized.map(sample => ({
    ...sample,
    x: (sample.at - start) / (end - start) * 100,
    y: sample.value === null ? null : 100 - sample.value / maximum * 100,
  }))
  const segments: TrendPoint[][] = []
  for (const point of points) {
    if (point.value === null) {
      if (segments.at(-1)?.length) segments.push([])
    } else {
      if (!segments.length) segments.push([])
      segments[segments.length - 1]!.push(point)
    }
  }
  return {
    points,
    segments: segments.filter(segment => segment.length),
    maximum,
    ticks: [maximum, maximum / 2, 0],
    times: [start, start + (end - start) / 2, end],
  }
}

export function formatTrendValue(value: number, unit: '%' | 'bytes', axis = false) {
  if (unit === '%') {
    // Small GPU readings need enough precision to keep distinct axis ticks distinct.
    const digits = value > 0 && value < 0.1 ? Math.min(4, Math.max(1, Math.ceil(-Math.log10(value)) + 1)) : axis && value >= 10 ? 0 : 1
    return `${value.toFixed(digits)}%`
  }
  const divisor = value >= 1073741824 ? 1073741824 : 1048576
  const size = value / divisor
  return `${size.toFixed(axis && (size === 0 || size >= 10) ? 0 : 1)} ${divisor === 1073741824 ? 'GiB' : 'MiB'}`
}
