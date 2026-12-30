import {reactive, shallowReactive, shallowRef} from 'vue'
import {errorText} from '../i18n'
import {terminalGroupKey} from '../utils/terminal-groups'
import {cacheServerSnapshot} from './serverSnapshot'
import {
  SetSysInfoIdle,
  SetSysInfoRealtime,
  StartSysInfoCollector,
  StopSysInfoCollector,
} from './backend'
import {EventsOn} from './desktop'
import type {ServerNode, ServerSessionTab, SessionTab, SysInfoSnapshot} from '../types'

export const sysInfoService = {
  start: (sessionId: string): Promise<void> => StartSysInfoCollector(sessionId),
  stop: (sessionId: string): Promise<void> => StopSysInfoCollector(sessionId),
  setIdle: (sessionId: string, idle: boolean): Promise<void> => SetSysInfoIdle(sessionId, idle),
}

// 会话级实时刷新覆盖：只在本次终端有效，不写全局设置；终端关闭由后端清理。
// 前端只记录「用户显式切换过」的会话，未切换的会话回落到全局设置。
const sessionRealtime = reactive<Record<string, boolean>>({})

/** 当前会话的有效实时刷新状态：有会话级覆盖用覆盖值，否则用全局默认。 */
export function sysInfoRealtimeFor(sessionId: string | undefined, fallback: boolean): boolean {
  if (!sessionId) return fallback
  return sessionId in sessionRealtime ? sessionRealtime[sessionId] : fallback
}

/** 切换当前会话的实时刷新（不修改全局设置）；成功后更新本地覆盖。 */
export async function setSysInfoRealtime(sessionId: string, enabled: boolean): Promise<void> {
  await SetSysInfoRealtime(sessionId, enabled)
  sessionRealtime[sessionId] = enabled
}

/** 会话结束/标签关闭时丢弃本地覆盖（后端也会清除）。 */
export function forgetSysInfoRealtime(sessionId: string): void {
  delete sessionRealtime[sessionId]
}

export function onSysInfoSnapshot(sessionId: string, handler: (snap: SysInfoSnapshot) => void): () => void {
  const event = `sysinfo:snapshot:${sessionId}`
  return EventsOn(event, (payload: SysInfoSnapshot) => handler(payload))
}

/** Retain the last usable fields when a collection only returns a partial result. */
export function mergeSysInfoSnapshot(previous: SysInfoSnapshot | null, next: SysInfoSnapshot): SysInfoSnapshot {
  if (!previous) return next
  const hasMem = (next.memTotalMb ?? 0) > 0
  const hasDisk = (next.diskUsage?.length ?? 0) > 0
  const hasNet = (next.netIfaces?.length ?? 0) > 0
  if (next.error && !hasMem && !hasDisk && !hasNet) {
    return {...previous, error: next.error, collectedAt: next.collectedAt || previous.collectedAt}
  }
  return {
    ...previous,
    ...next,
    memUsedMb: hasMem ? next.memUsedMb : previous.memUsedMb,
    memTotalMb: hasMem ? next.memTotalMb : previous.memTotalMb,
    diskUsage: hasDisk ? next.diskUsage : previous.diskUsage,
    netIfaces: hasNet ? next.netIfaces : previous.netIfaces,
    uptime: next.uptime || previous.uptime,
    error: next.error || undefined,
  }
}

export interface WorkspaceMetrics {
  readonly sessionId: string
  readonly clientId: string
  readonly snapshot: SysInfoSnapshot | null
  readonly realtime: boolean
  refresh(): Promise<void>
  setRealtime(value: boolean): Promise<void>
}

interface CollectorSource {
  clientId: string
  sessionId: string
  key: string
  grouped: boolean
  generation: number
  node: ServerNode
  currentTarget: boolean
}
type WorkspaceSource = WorkspaceMetrics & {source: CollectorSource; dispose: () => void}

function matchesSource(a: CollectorSource | undefined, b: CollectorSource | undefined) {
  return !!a && !!b && a.sessionId === b.sessionId && a.clientId === b.clientId && a.key === b.key && a.generation === b.generation
}

function collectorKey(tab: SessionTab, grouped: boolean) {
  return grouped ? 'group:' + terminalGroupKey(tab) : 'session:' + tab.clientId
}

/** The workspace owns the collector lifecycle. Views only read the current source and request explicit updates. */
export function createWorkspaceCollectors() {
  const entries = shallowReactive(new Map<string, WorkspaceSource>())
  const desired = shallowRef(new Map<string, CollectorSource>())
  const groupRealtime = reactive(new Map<string, boolean>())
  const appliedRealtime = new Map<string, boolean>()
  const idleSessions = new Set<string>()
  let visibleSession: string | undefined
  const defaultRealtime = shallowRef(false)
  let queue = Promise.resolve()

  function enqueue(operation: () => Promise<void>) {
    const pending = queue.then(operation)
    queue = pending.catch(() => {})
    return pending
  }

  function isCurrent(source: CollectorSource) {
    return matchesSource(desired.value.get(source.key), source)
  }

  async function applyRealtime(id: string, value: boolean) {
    if (appliedRealtime.get(id) === value) return
    await SetSysInfoRealtime(id, value)
    appliedRealtime.set(id, value)
  }

  async function applyIdle(sessionId: string) {
    // The status bar and monitor share the active group's collector.
    const idle = document.hidden || (visibleSession !== undefined && visibleSession !== sessionId)
    if (idle === idleSessions.has(sessionId)) return
    await sysInfoService.setIdle(sessionId, idle)
    if (idle) idleSessions.add(sessionId)
    else idleSessions.delete(sessionId)
  }

  async function retire(entry: WorkspaceSource) {
    entry.dispose()
    appliedRealtime.delete(entry.sessionId)
    idleSessions.delete(entry.sessionId)
    await sysInfoService.stop(entry.sessionId).catch(() => {})
  }

  function setSessions(tabs: SessionTab[], grouped: boolean, enabled: boolean, fallback: boolean, isCurrentTarget: (tab: ServerSessionTab) => boolean) {
    defaultRealtime.value = fallback
    const next = new Map<string, CollectorSource>()
    const liveGroups = new Set<string>()
    for (const tab of tabs) {
      if (tab.kind === 'serial' || tab.kind === 'local' || tab.attached) continue
      const key = collectorKey(tab, grouped)
      liveGroups.add(key)
      if (!enabled || tab.bindingPending || tab.status !== 'connected' || !tab.sessionId) continue
      const source: CollectorSource = {key, clientId: tab.clientId, sessionId: tab.sessionId, grouped, generation: tab.connectionGeneration ?? 0, node: tab.node,
        currentTarget: isCurrentTarget(tab)}
      if (!next.has(key) || matchesSource(desired.value.get(key), source)) next.set(key, source)
    }
    for (const key of groupRealtime.keys()) if (!liveGroups.has(key)) groupRealtime.delete(key)
    desired.value = next
    return enqueue(async () => {
      for (const [key, entry] of entries) {
        if (isCurrent(entry.source)) continue
        entries.delete(key)
        await retire(entry)
      }
      for (const source of desired.value.values()) {
        if (!isCurrent(source)) continue
        // Explicitly restore the individual preference after grouped ownership ends.
        const current = entries.get(source.key)
        if (current) {
          if (!source.grouped) await applyRealtime(source.sessionId, sysInfoRealtimeFor(source.sessionId, defaultRealtime.value)).catch(() => {})
          continue
        }
        if (source.grouped && !groupRealtime.has(source.key)) {
          groupRealtime.set(source.key, sysInfoRealtimeFor(source.sessionId, defaultRealtime.value))
        }
        const realtime = () => source.grouped
          ? groupRealtime.get(source.key) ?? defaultRealtime.value
          : sysInfoRealtimeFor(source.sessionId, defaultRealtime.value)
        const snapshot = shallowRef<SysInfoSnapshot | null>(null)
        let accepting = true
        const unsubscribe = onSysInfoSnapshot(source.sessionId, snap => {
          const wanted = desired.value.get(source.key)
          if (!accepting || !wanted || !matchesSource(wanted, source)) return
          snapshot.value = mergeSysInfoSnapshot(snapshot.value, snap)
          if (wanted.currentTarget) cacheServerSnapshot(wanted.node, snapshot.value)
        })
        let refreshPending: Promise<void> | undefined
        const refresh = () => {
          if (!refreshPending) {
            refreshPending = enqueue(async () => {
              if (accepting && isCurrent(source)) await sysInfoService.start(source.sessionId)
            }).finally(() => { refreshPending = undefined })
          }
          return refreshPending
        }
        const entry: WorkspaceSource = {
          source,
          clientId: source.clientId,
          sessionId: source.sessionId,
          get snapshot() { return snapshot.value },
          get realtime() { return realtime() },
          refresh,
          setRealtime: value => enqueue(async () => {
            if (!accepting || !isCurrent(source)) return
            if (source.grouped) {
              await applyRealtime(source.sessionId, value)
              if (isCurrent(source)) groupRealtime.set(source.key, value)
            } else {
              await setSysInfoRealtime(source.sessionId, value)
              appliedRealtime.set(source.sessionId, value)
            }
            if (value && isCurrent(source)) await sysInfoService.start(source.sessionId)
          }),
          dispose: () => { accepting = false; unsubscribe() },
        }
        entries.set(source.key, entry)
        try {
          await applyRealtime(source.sessionId, realtime())
          if (isCurrent(source)) {
            await sysInfoService.start(source.sessionId)
            if (isCurrent(source)) await applyIdle(source.sessionId).catch(() => {})
          }
        } catch (error) {
          if (isCurrent(source)) {
            snapshot.value = {sessionId: source.sessionId, collectedAt: Date.now(), error: errorText(error)} as SysInfoSnapshot
          }
        }
      }
    })
  }

  function visibilityChanged(sessionId: string) {
    visibleSession = sessionId
    return enqueue(async () => {
      await Promise.allSettled([...entries.values()].filter(entry => isCurrent(entry.source))
        .map(entry => applyIdle(entry.sessionId)))
    })
  }

  function metricsFor(tab: SessionTab | undefined, grouped: boolean): WorkspaceMetrics | null {
    if (!tab) return null
    const entry = entries.get(collectorKey(tab, grouped))
    return entry && isCurrent(entry.source) ? entry : null
  }

  return {setSessions, metricsFor, visibilityChanged}
}
