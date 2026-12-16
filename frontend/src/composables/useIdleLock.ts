import {computed, onUnmounted, ref, shallowRef, watch} from 'vue'
import {GetIdleLockState, ReportWorkspaceActivity, SetIdleLockMinutes} from '../../bindings/ding-ssh/internal/apphost/app'
import type {IdleLockState} from '../../bindings/ding-ssh/internal/apphost/models'
import {EventsOn} from '../services/desktop'
import {isWebMode} from '../services/web-runtime'

const state = shallowRef<IdleLockState>()
const checking = ref(false)
export const idleMinutes = computed(() => state.value?.minutes ?? 0)
export const idleLocked = computed(() => !!state.value?.locked)
export const workspaceShielded = computed(() => checking.value || idleLocked.value)

function apply(next: IdleLockState) {
  // RPC replies and window broadcasts may arrive in either order.
  if (state.value && next.revision < state.value.revision) return
  state.value = next
  checking.value = false
}

export async function saveIdleMinutes(minutes: number) {
  apply(await SetIdleLockMinutes(minutes))
}

export async function refreshIdleLock() {
  apply(await GetIdleLockState())
}

export function useIdleLock() {
  if (isWebMode()) return
  checking.value = true
  let timer: number | undefined
  let retry: number | undefined
  let lastReport = -Infinity
  const sync = () => {
    window.clearTimeout(retry)
    refreshIdleLock().catch(() => {
      checking.value = true
      retry = window.setTimeout(sync, 2000)
    })
  }
  const checkDeadline = () => {
    const deadline = state.value?.deadline
    if (deadline && Date.now() >= deadline) checking.value = true
    sync()
  }
  const offState = EventsOn<IdleLockState>('security:idle-lock', apply)
  const offWake = EventsOn('system:did-wake', checkDeadline)
  watch(state, value => {
    window.clearTimeout(timer)
    if (value?.deadline) timer = window.setTimeout(checkDeadline, Math.max(0, value.deadline - Date.now()))
  })
  function input(event: Event) {
    if (state.value?.deadline && Date.now() >= state.value.deadline && !checking.value) checkDeadline()
    if (workspaceShielded.value) {
      if (!(event.target instanceof Element && event.target.closest('.idle-lock'))) {
        event.preventDefault()
        event.stopImmediatePropagation()
      } else if (event.type === 'keydown' || event.type === 'keyup') {
        event.stopImmediatePropagation()
      }
      return
    }
    if (!idleMinutes.value || !event.isTrusted || performance.now() - lastReport < 1000) return
    lastReport = performance.now()
    ReportWorkspaceActivity().then(apply).catch(sync)
  }
  const events = ['pointerdown', 'pointermove', 'wheel', 'keydown', 'keyup', 'paste', 'drop', 'click']
  for (const name of events) window.addEventListener(name, input, {capture:true, passive:false})
  window.addEventListener('focus', checkDeadline)
  document.addEventListener('visibilitychange', checkDeadline)
  sync()
  onUnmounted(() => {
    offState()
    offWake()
    window.clearTimeout(timer)
    window.clearTimeout(retry)
    for (const name of events) window.removeEventListener(name, input, true)
    window.removeEventListener('focus', checkDeadline)
    document.removeEventListener('visibilitychange', checkDeadline)
  })
}
