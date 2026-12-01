<script lang="ts" setup>
import {computed, ref} from 'vue'
import {t as $t} from '../../i18n'
import {formatTrendValue, trendModel, type TrendSample} from './performance-chart'

const props = withDefaults(defineProps<{
  samples: TrendSample[]
  unit: '%' | 'bytes'
  label: string
  sampledAt?: number | string
  intervalMs?: number
  tone?: 'cpu' | 'memory' | 'gpu'
  emptyText?: string
}>(), {intervalMs: 2000, tone: 'cpu'})
const model = computed(() => trendModel(props.samples, props.unit, props.sampledAt, props.intervalMs))
const selectedIndex = ref<number | null>(null)
const available = computed(() => model.value.points.filter(point => point.value !== null))
const selected = computed(() => available.value.length ? available.value[Math.min(selectedIndex.value ?? available.value.length - 1, available.value.length - 1)] : undefined)
const timeLabel = (time: number) => new Date(time).toLocaleTimeString([], {hour12: false, hour: '2-digit', minute: '2-digit', second: '2-digit'})
const coordinates = (segment: typeof model.value.points) => segment.map(point => `${point.x.toFixed(3)},${point.y!.toFixed(3)}`).join(' ')
function selectAt(event: PointerEvent) {
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  const x = Math.max(0, Math.min(100, (event.clientX - rect.left) / rect.width * 100))
  selectedIndex.value = available.value.reduce((closest, point, index) => Math.abs(point.x - x) < Math.abs(available.value[closest]!.x - x) ? index : closest, 0)
}
function moveSelection(event: KeyboardEvent) {
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight' && event.key !== 'Home' && event.key !== 'End') return
  event.preventDefault()
  const last = available.value.length - 1
  selectedIndex.value = event.key === 'Home' ? 0 : event.key === 'End' ? last : Math.max(0, Math.min(last, (selectedIndex.value ?? last) + (event.key === 'ArrowLeft' ? -1 : 1)))
}
</script>

<template>
  <div class="trend-chart" :class="`trend-${tone}`">
    <div class="trend-frame">
      <div class="trend-y-axis" aria-hidden="true"><span v-for="tick in model.ticks" :key="tick">{{ formatTrendValue(tick, unit, true) }}</span></div>
      <div class="trend-plot" @pointermove="selectAt" @pointerleave="selectedIndex = null">
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" role="img" :aria-label="label" tabindex="0" @keydown="moveSelection" @blur="selectedIndex = null">
          <title>{{ label }}</title>
          <line v-for="y in [0, 50, 100]" :key="y" x1="0" x2="100" :y1="y" :y2="y" class="trend-grid" />
          <line x1="0" x2="0" y1="0" y2="100" class="trend-axis" />
          <polyline v-for="(segment, index) in model.segments" :key="index" :points="coordinates(segment)" class="trend-line" />
          <line v-if="selected && selectedIndex !== null" :x1="selected.x" :x2="selected.x" y1="0" y2="100" class="trend-crosshair" />
        </svg>
        <span v-if="selected" class="trend-dot" :style="{left: `${selected.x}%`, top: `${selected.y}%`}" aria-hidden="true" />
        <span v-if="!available.length" class="trend-empty">{{ emptyText || $t('等待采样…') }}</span>
      </div>
      <div class="trend-x-axis" aria-hidden="true"><span v-for="(time, index) in model.times" :key="index">{{ timeLabel(time) }}</span></div>
    </div>
    <div class="trend-reading" :title="$t('采样时间')" aria-live="off"><template v-if="selected"><time :datetime="new Date(selected.at).toISOString()">{{ timeLabel(selected.at) }}</time><strong>{{ formatTrendValue(selected.value!, unit) }}</strong></template><span v-else>{{ emptyText || $t('等待采样…') }}</span></div>
  </div>
</template>

<style scoped>
.trend-chart{--trend-color:var(--accent-bg);min-width:0;margin-top:14px}.trend-memory{--trend-color:var(--status-success)}.trend-gpu{--trend-color:var(--status-warning)}
.trend-frame{display:grid;grid-template-columns:58px minmax(0,1fr);grid-template-rows:112px auto;column-gap:8px;row-gap:8px;padding-top:4px;padding-right:4px}
.trend-y-axis{display:flex;flex-direction:column;justify-content:space-between;text-align:right;margin-top:-6px;margin-bottom:-6px;font-size:10px;line-height:12px;color:var(--text-secondary);font-variant-numeric:tabular-nums;white-space:nowrap}
.trend-plot{position:relative;min-width:0;background:linear-gradient(to bottom,color-mix(in srgb,var(--trend-color) 5%,transparent),transparent)}
.trend-plot svg{display:block;overflow:visible;width:100%;height:100%;border-radius:var(--radius-small);outline-offset:5px}.trend-plot svg:focus-visible{outline:2px solid var(--accent-bg)}
.trend-grid,.trend-axis{stroke:var(--border-subtle);stroke-width:1;vector-effect:non-scaling-stroke}.trend-grid:not(:last-of-type){stroke-dasharray:3 4}.trend-line{fill:none;stroke:var(--trend-color);stroke-width:1.75;stroke-linejoin:round;stroke-linecap:round;vector-effect:non-scaling-stroke}.trend-crosshair{stroke:var(--text-secondary);stroke-width:1;stroke-dasharray:3 3;vector-effect:non-scaling-stroke}
.trend-dot{position:absolute;width:6px;height:6px;background:var(--trend-color);border-radius:50%;transform:translate(-50%,-50%);box-shadow:0 0 0 2px var(--surface-bg);pointer-events:none}
.trend-x-axis{grid-column:2;display:flex;justify-content:space-between;gap:4px;font-size:9px;line-height:14px;white-space:nowrap;color:var(--text-secondary);font-variant-numeric:tabular-nums}.trend-x-axis span:first-child{margin-left:-4px}.trend-x-axis span:last-child{margin-right:-4px}
.trend-reading{display:flex;justify-content:space-between;align-items:baseline;gap:8px;margin-top:10px;padding-top:8px;border-top:1px solid var(--border-subtle);font-size:11px;line-height:16px;font-variant-numeric:tabular-nums;color:var(--text-secondary)}.trend-reading strong{color:var(--text-primary);font-weight:500}.trend-empty{position:absolute;inset:0;display:grid;place-items:center;color:var(--text-secondary);font-size:11px}
</style>
