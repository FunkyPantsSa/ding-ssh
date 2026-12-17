<script lang="ts" setup>
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {t as $t, errorText} from '../../i18n'
import Icon from '../Icon.vue'
import ToggleSwitch from '../ToggleSwitch.vue'
import PerformanceTrendChart from './PerformanceTrendChart.vue'
import {sampleTime} from './performance-chart'
import {Button, Select} from '../ui'
import {isWebMode} from '../../services/web-runtime'
import {frontendRuntimeStatus} from '../../utils/runtime-status'
import {ExportPerformanceDiagnostics, GetPerformanceSnapshot, SetPerformanceMonitoring, type PerformanceProcess, type PerformanceSnapshot} from '../../services/backend'

const props = withDefaults(defineProps<{active?: boolean}>(), {active: true})
function storedBackgroundRecording() {
  try { return localStorage.getItem('ding-ssh.performance.background-recording') === 'true' }
  catch { return false }
}
const snapshot = ref<PerformanceSnapshot | null>(null)
const localHistory = ref<NonNullable<PerformanceSnapshot['history']>>([])
const loading = ref(false)
const refreshing = ref(false)
const error = ref('')
const monitoring = ref(true)
const backgroundRecord = ref(storedBackgroundRecording())
const intervalMs = ref(2000)
const sortKey = ref<'cpuPercent' | 'rssBytes'>('cpuPercent')
const expanded = ref(false)
const exportMessage = ref('')
const bridgeMs = ref<number>()
let timer: number | undefined

const webMode = computed(() => isWebMode())
const summary = computed(() => snapshot.value?.summary ?? {})
const backend = computed(() => snapshot.value?.backend ?? {})
const frontend = computed(() => snapshot.value?.frontend ?? {})
const gpu = computed(() => snapshot.value?.gpu)
const processes = computed(() => {
  const list = Array.isArray(snapshot.value?.processes) ? [...snapshot.value!.processes!] : []
  return list.sort((a, b) => Number(b[sortKey.value] ?? 0) - Number(a[sortKey.value] ?? 0))
})
const history = computed(() => {
  const source = Array.isArray(snapshot.value?.history) && snapshot.value!.history!.length ? snapshot.value!.history! : localHistory.value
  const end = sampleTime(snapshot.value?.sampledAt) ?? Date.now()
  return source.filter(item => (sampleTime(item.at) ?? end) >= end - 300000).slice(-300)
})

function hasValue(value: unknown): value is number {
  return value !== null && value !== undefined && value !== '' && Number.isFinite(Number(value))
}
function fmtBytes(value: unknown) {
  if (!hasValue(value)) return $t('不可用')
  const n = Number(value)
  if (n < 1024) return `${Math.round(n)} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1024 * 1024 * 1024) return `${(n / 1048576).toFixed(1)} MiB`
  return `${(n / 1073741824).toFixed(2)} GiB`
}
function fmtNumber(value: unknown, digits = 1) {
  return hasValue(value) ? Number(value).toFixed(digits) : $t('不可用')
}
function fmtPercent(value: unknown) {
  return hasValue(value) ? `${Number(value).toFixed(1)}%` : $t('不可用')
}
const cpuSamples = computed(() => history.value.map(item => ({at: item.at, value: item.cpuPercent})))
const memorySamples = computed(() => history.value.map(item => ({at: item.at, value: item.rssBytes})))
const gpuSamples = computed(() => {
  const reportedInterval = Number(snapshot.value?.intervalMs)
  const sampleInterval = reportedInterval > 0 ? reportedInterval : intervalMs.value
  return history.value.map((item, index, entries) => {
    const previousTime = sampleTime(entries[index - 1]?.at)
    const currentTime = sampleTime(item.at)
    const elapsed = previousTime !== null && currentTime !== null && currentTime > previousTime ? currentTime - previousTime : sampleInterval
    return {at: item.at, value: hasValue(item.gpuPercent) ? Number(item.gpuPercent) : hasValue(item.gpuTimeMs) ? Number(item.gpuTimeMs) / elapsed * 100 : null}
  })
})
const gpuValueAvailable = computed(() => gpu.value?.status === 'available' && hasValue(gpu.value.directTimeMs))
const gpuStateText = computed(() => {
  if (gpu.value?.status === 'unavailable') return $t('读取失败')
  if (gpu.value?.status === 'unsupported') return $t('不支持')
  if (gpu.value?.status === 'available' && !gpuValueAvailable.value) return $t('等待采样…')
  return $t('不可用')
})

function mergeFrontend(s: PerformanceSnapshot): PerformanceSnapshot {
  const browser = frontendRuntimeStatus()
  return {
    ...s,
    frontend: {
      ...(s.frontend ?? {}),
      mainThreadLatencyMs: browser.lastDelayMs ?? s.frontend?.mainThreadLatencyMs,
      terminalCount: browser.terminalCount ?? s.frontend?.terminalCount,
      webglCount: browser.webglCount,
      domCount: browser.domCount,
      pendingOutputBytes: browser.pendingOutputBytes ?? s.frontend?.outputBacklog,
      jsHeapBytes: browser.jsHeapBytes,
      maxDelayMs: browser.maxDelayMs,
      peakOutputBytes: browser.peakOutputBytes,
    },
  }
}

async function refresh() {
  if (!props.active || refreshing.value) return
  refreshing.value = true
  error.value = ''
  const started = performance.now()
  try {
    const next = mergeFrontend(await GetPerformanceSnapshot())
    snapshot.value = next
    bridgeMs.value = Math.round(performance.now() - started)
    localHistory.value = [...localHistory.value, {
      at: next.sampledAt || Date.now(),
      cpuPercent: Number(next.summary?.cpuPercent),
      rssBytes: Number(next.summary?.rssBytes),
      gpuTimeMs: hasValue(next.gpu?.directTimeMs) ? Number(next.gpu?.directTimeMs) : null,
      gpuPercent: hasValue(next.gpu?.directPercent) ? Number(next.gpu?.directPercent) : null,
    }].filter((item) => Number.isFinite(item.cpuPercent) || Number.isFinite(item.rssBytes)).slice(-300)
  } catch (e) {
    error.value = errorText(e)
  } finally {
    loading.value = false
    refreshing.value = false
  }
}

function restartTimer() {
  window.clearInterval(timer)
  timer = undefined
  if (!props.active || !monitoring.value) return
  loading.value = !snapshot.value
  void refresh()
  timer = window.setInterval(refresh, intervalMs.value)
}

async function syncSampling() {
  const enabled = (props.active && monitoring.value) || backgroundRecord.value
  try {
    await SetPerformanceMonitoring(enabled, intervalMs.value, backgroundRecord.value)
  } catch (e) {
    error.value = errorText(e)
  }
}
async function updateMonitoring(enabled: boolean) {
  monitoring.value = enabled
  await syncSampling()
  restartTimer()
}
async function updateInterval(value?: string | number) {
  intervalMs.value = Number(value) === 1000 ? 1000 : 2000
  await syncSampling()
  restartTimer()
}
async function updateBackground(value: boolean) {
  backgroundRecord.value = value
  try { localStorage.setItem('ding-ssh.performance.background-recording', String(value)) } catch { /* The session preference still applies. */ }
  await syncSampling()
}
async function exportDiagnostics() {
  exportMessage.value = ''
  try {
    const result = await ExportPerformanceDiagnostics()
    exportMessage.value = result?.path ? $t('诊断数据已导出：{0}', [result.path]) : $t('诊断数据已生成')
  } catch (e) {
    exportMessage.value = errorText(e)
  }
}

function roleLabel(role?: string) {
  const labels: Record<string, string> = {
    'go-main': $t('Go 主进程'),
    'webkit-renderer': $t('WebKit 页面渲染'),
    gpu: $t('GPU 辅助进程'),
    network: $t('网络辅助进程'),
    'system-ui-helper': $t('系统界面辅助进程'),
    'app-helper': $t('应用子进程（未识别）'),
    'local-task': $t('本地终端任务'),
  }
  return role ? labels[role] ?? role : '—'
}

function processName(process: PerformanceProcess) {
  return process.name?.split(/[\\/]/).pop() || roleLabel(process.role)
}
function ownershipLabel(process: PerformanceProcess) {
  if (process.role === 'local-task') return $t('本地任务')
  return process.appOwned ? $t('应用自身') : $t('归属未确认')
}

watch(() => props.active, async (active) => {
  await syncSampling()
  if (active) restartTimer()
  else window.clearInterval(timer)
})
onMounted(() => {
  void syncSampling()
  restartTimer()
})
onBeforeUnmount(() => {
  window.clearInterval(timer)
  if (!backgroundRecord.value) void SetPerformanceMonitoring(false, intervalMs.value, false).catch(() => {})
})
</script>

<template>
  <section class="max-w-4xl space-y-6 fade-rise" data-section-content="performance" aria-labelledby="settings-performance-title">
    <div>
      <div class="flex items-center gap-3">
        <h3 id="settings-performance-title" class="text-[18px] font-semibold text-white tracking-tight">{{ $t('性能') }}</h3>
        <span v-if="snapshot?.platform" class="chip">{{ snapshot.platform }}</span>
      </div>
      <p class="text-[13px] text-mist mt-1.5 leading-relaxed">{{ webMode ? $t('浏览器模式下分别显示服务端资源和当前浏览器页面状态。') : $t('查看 ding-ssh 应用自身的资源占用。CPU 按单核 100% 计算；本地终端任务单独列出。') }}</p>
    </div>

    <div v-if="webMode" class="neo px-5 py-3 text-xs leading-relaxed text-slate-400">{{ $t('服务端资源属于运行 ding-ssh 服务的主机；浏览器页面指标只反映当前页面，无法读取远端浏览器的完整进程资源。') }}</div>

    <div class="neo px-5 py-4 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap items-center gap-3 whitespace-nowrap">
          <ToggleSwitch :model-value="monitoring" :aria-label="$t('暂停监控')" @update:model-value="updateMonitoring" />
          <span class="text-sm text-slate-300">{{ monitoring ? $t('监控中') : $t('已暂停') }}</span>
          <label class="text-xs text-slate-500" for="performance-interval">{{ $t('刷新频率') }}</label>
          <Select id="performance-interval" :model-value="intervalMs" class="basis-28 shrink-0" :disabled="!monitoring" @update:model-value="updateInterval">
            <option :value="1000">{{ $t('1 秒') }}</option><option :value="2000">{{ $t('2 秒') }}</option>
          </Select>
        </div>
        <div class="flex items-center gap-2">
          <Button variant="ghost" size="sm" :disabled="refreshing" @click="refresh"><Icon name="refresh" :size="14" />{{ $t('刷新') }}</Button>
          <Button variant="ghost" size="sm" :disabled="webMode" @click="exportDiagnostics">{{ $t('导出诊断数据') }}</Button>
        </div>
      </div>
      <div class="flex items-center justify-between gap-4 border-t border-slate-800/50 pt-3">
        <div><p class="text-sm text-slate-300">{{ $t('后台记录') }}</p><p class="text-xs text-slate-500 mt-1">{{ $t('离开性能页后仍保留采样，默认关闭。') }}</p></div>
        <ToggleSwitch :model-value="backgroundRecord" @update:model-value="updateBackground" />
      </div>
      <p v-if="error" class="text-xs performance-error" role="alert">{{ error }}</p>
      <p v-if="exportMessage" class="text-xs text-slate-400" aria-live="polite">{{ exportMessage }}</p>
    </div>

    <div v-if="loading && !snapshot" class="neo px-5 py-8 text-sm text-slate-500">{{ $t('等待采样…') }}</div>
    <div v-else-if="snapshot?.supported === false || snapshot?.capabilities?.processTree === false" class="neo px-5 py-5 text-sm text-slate-400">{{ snapshot.supportMessage || snapshot.capabilities?.reason || $t('当前系统不支持进程资源采集') }}</div>
    <template v-else-if="snapshot">
      <div class="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ webMode ? $t('服务端 CPU（单核 100%）') : $t('应用 CPU（单核 100%）') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ fmtPercent(summary.cpuPercent) }}</p></div>
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ webMode ? $t('服务端进程 RSS 合计') : $t('应用进程 RSS 合计') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ fmtBytes(summary.rssBytes) }}</p></div>
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ $t('应用组直接 GPU 时间') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ gpuValueAvailable ? `${fmtNumber(gpu?.directTimeMs)} ms` : gpuStateText }}</p><p v-if="gpuValueAvailable" class="text-[11px] text-slate-500 mt-1">{{ fmtPercent(gpu?.directPercent) }} · {{ $t('占采样时长') }}</p></div>
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ $t('所属进程数') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ summary.processCount ?? processes.length }}</p></div>
      </div>

      <div class="neo px-5 py-4">
        <div class="flex items-center justify-between gap-3">
          <h4 class="text-sm font-medium text-slate-200">{{ $t('应用运行状态') }}</h4>
          <span class="text-xs text-slate-500">{{ snapshot.sampledAt ? $t('性能采样：{0}', [new Date(snapshot.sampledAt).toLocaleString()]) : '—' }}</span>
        </div>
        <div class="metric-list mt-2">
          <div><span>{{ $t('应用桥接') }}</span><b>{{ bridgeMs === undefined ? $t('不可用') : $t('已响应（{0} ms）', [bridgeMs]) }}</b></div>
          <div><span>{{ $t('已运行') }}</span><b>{{ hasValue(backend.uptimeSec) ? $t('{0} 秒', [backend.uptimeSec]) : $t('不可用') }}</b></div>
          <div><span>{{ $t('主进程峰值常驻内存') }}</span><b>{{ fmtBytes(backend.processPeakRSSBytes) }}</b></div>
          <div><span>{{ $t('前端定时器峰值延迟') }}</span><b>{{ hasValue(frontend.maxDelayMs) ? `${fmtNumber(frontend.maxDelayMs, 0)} ms` : $t('不可用') }}</b></div>
          <div><span>{{ $t('单终端待解析输出峰值') }}</span><b>{{ fmtBytes(frontend.peakOutputBytes) }}</b></div>
        </div>
      </div>

      <div class="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ $t('本地终端任务 CPU') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ fmtPercent(summary.localTaskCpuPercent) }}</p></div>
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ $t('本地终端任务 RSS') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ fmtBytes(summary.localTaskRssBytes) }}</p></div>
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ $t('含本地任务 CPU 总计') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ fmtPercent(summary.combinedCpuPercent) }}</p></div>
        <div class="neo px-4 py-3"><p class="text-[11px] text-slate-500">{{ $t('含本地任务 RSS 总计') }}</p><p class="mt-1.5 text-lg font-semibold font-mono text-slate-100">{{ fmtBytes(summary.combinedRssBytes) }}</p></div>
      </div>

      <div class="neo px-5 py-4 space-y-4">
        <div class="flex items-center justify-between"><h4 class="text-sm font-medium text-slate-200">{{ $t('最近 5 分钟') }}</h4><span class="text-xs text-slate-500">{{ snapshot.sampledAt ? new Date(snapshot.sampledAt).toLocaleTimeString() : '—' }}</span></div>
        <div class="performance-trends">
          <div class="min-w-0"><div class="flex justify-between gap-2 text-xs text-slate-500"><span>{{ $t('CPU') }}</span><span class="shrink-0 font-mono">{{ fmtPercent(summary.cpuPercent) }}</span></div><PerformanceTrendChart :samples="cpuSamples" unit="%" :label="$t('CPU 趋势')" :sampled-at="snapshot.sampledAt" :interval-ms="intervalMs" /></div>
          <div class="min-w-0"><div class="flex justify-between gap-2 text-xs text-slate-500"><span>{{ $t('内存（RSS）') }}</span><span class="shrink-0 font-mono">{{ fmtBytes(summary.rssBytes) }}</span></div><PerformanceTrendChart :samples="memorySamples" unit="bytes" :label="$t('内存趋势')" tone="memory" :sampled-at="snapshot.sampledAt" :interval-ms="intervalMs" /></div>
          <div class="min-w-0"><div class="flex justify-between gap-2 text-xs text-slate-500"><span>{{ $t('直接 GPU 时间占比') }}</span><span class="shrink-0 font-mono">{{ gpuValueAvailable ? fmtPercent(gpu?.directPercent) : gpuStateText }}</span></div><PerformanceTrendChart :samples="gpuSamples" unit="%" :label="$t('GPU 趋势')" tone="gpu" :sampled-at="snapshot.sampledAt" :interval-ms="intervalMs" :empty-text="gpuStateText" /></div>
        </div>
      </div>

      <div class="grid lg:grid-cols-2 gap-4">
        <div class="neo px-5 py-4"><h4 class="text-sm font-medium text-slate-200">{{ webMode ? $t('当前浏览器页面状态') : $t('当前窗口前端状态') }}</h4><div class="metric-list"><div><span>{{ $t('主线程延迟') }}</span><b>{{ hasValue(frontend.mainThreadLatencyMs) ? `${fmtNumber(frontend.mainThreadLatencyMs, 0)} ms` : $t('不可用') }}</b></div><div><span>{{ $t('终端数量') }}</span><b>{{ frontend.terminalCount ?? '—' }}</b></div><div><span>{{ $t('WebGL / DOM 渲染') }}</span><b>{{ frontend.webglCount ?? '—' }} / {{ frontend.domCount ?? '—' }}</b></div><div><span>{{ $t('输出积压') }}</span><b>{{ fmtBytes(frontend.pendingOutputBytes ?? frontend.outputBacklog) }}</b></div><div><span>{{ $t('JS 堆（可选）') }}</span><b>{{ fmtBytes(frontend.jsHeapBytes) }}</b></div></div></div>
        <div class="neo px-5 py-4"><h4 class="text-sm font-medium text-slate-200">{{ $t('后端状态') }}</h4><div class="metric-list"><div><span>{{ $t('Go 堆') }}</span><b>{{ fmtBytes(backend.heapBytes) }}</b></div><div><span>{{ $t('运行时内存') }}</span><b>{{ fmtBytes(backend.runtimeBytes) }}</b></div><div><span>{{ $t('协程数') }}</span><b>{{ backend.goroutines ?? '—' }}</b></div><div><span>{{ $t('GC 次数') }}</span><b>{{ backend.gcCount ?? '—' }}</b></div><div><span>{{ $t('最近 GC 暂停') }}</span><b>{{ hasValue(backend.lastGcPauseNs) ? `${fmtNumber(Number(backend.lastGcPauseNs) / 1e6, 2)} ms` : '—' }}</b></div><div><span>{{ $t('会话数') }}</span><b>{{ backend.sessionCount ?? '—' }}</b></div></div></div>
      </div>

      <div class="neo px-5 py-4">
        <h4 class="text-sm font-medium text-slate-200">{{ $t('系统参考') }}</h4>
        <div class="metric-list"><div><span>{{ $t('整机 GPU 负载') }}</span><b>{{ hasValue(gpu?.systemLoad) ? fmtPercent(gpu?.systemLoad) : snapshot.capabilities?.systemGpu ? $t('读取失败') : $t('当前系统不支持') }}</b></div></div>
        <p class="text-xs leading-relaxed text-slate-500">{{ $t('应用组直接 GPU 计时不包含 WindowServer 代做的窗口合成；直接计时为零不代表整个应用没有 GPU 成本。') }}</p>
      </div>

      <div class="neo overflow-hidden">
        <button type="button" class="flex w-full items-center justify-between px-5 py-4 text-left" @click="expanded = !expanded"><span class="text-sm font-medium text-slate-200">{{ $t('进程明细') }}</span><span class="text-xs text-slate-500">{{ processes.length }} · {{ expanded ? $t('收起') : $t('展开') }}</span></button>
        <div v-if="expanded" class="border-t border-slate-800/50 overflow-x-auto">
          <div class="px-5 py-2 text-xs text-slate-500">{{ $t('前端 CPU 按 WebKit 渲染进程统计，无法精确拆分到 Vue 组件或单个终端标签。') }}</div>
          <div class="flex items-center justify-end gap-3 px-5 py-3">
            <span class="text-xs text-slate-500">{{ $t('排序') }}</span>
            <div class="process-sort" role="group" :aria-label="$t('排序')">
              <button type="button" :aria-pressed="sortKey === 'cpuPercent'" @click="sortKey = 'cpuPercent'">{{ $t('CPU') }}</button>
              <button type="button" :aria-pressed="sortKey === 'rssBytes'" @click="sortKey = 'rssBytes'">{{ $t('内存') }}</button>
            </div>
          </div>
          <p class="px-5 pb-3 text-xs text-slate-500">{{ $t('本地终端任务仅包含本应用已打开的本地终端及其子进程；进程数不等于终端数量。') }}</p>
          <table class="w-full text-xs"><thead><tr><th>{{ $t('进程 / 角色') }}</th><th>PID</th><th>CPU</th><th>{{ $t('内存（RSS）') }}</th></tr></thead><tbody>
            <tr v-for="process in processes" :key="process.pid"><td><span class="process-name" :title="process.name">{{ processName(process) }}</span><small class="ownership">{{ roleLabel(process.role) }} · {{ ownershipLabel(process) }}</small></td><td class="font-mono">{{ process.pid ?? '—' }}</td><td class="font-mono">{{ fmtPercent(process.cpuPercent) }}</td><td class="font-mono">{{ fmtBytes(process.rssBytes ?? process.memoryBytes) }}</td></tr>
            <tr v-if="!processes.length"><td colspan="4" class="py-5 text-center text-slate-500">{{ $t('暂无进程明细') }}</td></tr>
          </tbody></table>
        </div>
      </div>
      <p class="text-xs leading-relaxed text-slate-500">{{ $t('RSS 为进程常驻内存之和，可能重复计算共享页；Go 堆已包含在 Go 主进程 RSS 中，请勿重复相加。') }} {{ $t('仅统计可确认归属的进程；开发启动时，系统托管的辅助进程可能未计入。') }}</p>
    </template>
  </section>
</template>

<style scoped>
.performance-trends{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,240px),1fr));gap:24px}
.metric-list>div{display:flex;align-items:center;justify-content:space-between;gap:16px;padding:9px 0;border-bottom:1px solid var(--border-subtle);font-size:12px}.metric-list>div:last-child{border-bottom:0}.metric-list span{color:var(--text-secondary)}.metric-list b{font-family:var(--font-mono);font-weight:500;color:var(--text-primary)}
table th,table td{padding:10px 20px;text-align:left;border-bottom:1px solid var(--border-subtle);white-space:nowrap}table th{color:var(--text-secondary);font-weight:500}table td{color:var(--text-primary)}.process-name{display:block;max-width:24rem;overflow:hidden;text-overflow:ellipsis}.ownership{display:block;margin-top:3px;color:var(--text-secondary);font-size:11px}.performance-error{color:var(--status-error)}
.process-sort{display:inline-flex;gap:2px;padding:3px;border:1px solid var(--border-subtle);border-radius:var(--radius-md);background:var(--surface-1)}
.process-sort button{min-width:58px;height:28px;padding:0 10px;border-radius:calc(var(--radius-md) - 3px);color:var(--text-secondary);font-size:12px;transition:background-color var(--duration-base),color var(--duration-base)}
.process-sort button:hover{color:var(--text-primary);background:var(--hover)}
.process-sort button[aria-pressed='true']{color:var(--text-primary);background:var(--primary-weak);box-shadow:inset 0 0 0 1px var(--primary-border)}
</style>
