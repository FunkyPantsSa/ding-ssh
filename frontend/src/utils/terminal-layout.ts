/** View-only work. PTY output and xterm parsing never wait on this scheduler. */
export type LayoutWork = {
  theme?: boolean
  fonts?: boolean
  fontsLoaded?: boolean
  renderer?: boolean
  redraw?: boolean
  resizePTY?: boolean
}

// A Chromium view can start evicting contexts around 16. Reserve headroom for
// split panes and keep only the most recent hidden renderers for fast returns.
const hiddenRenderers = new Set<() => void>()
const listeners = new Set<() => void>()
function windowChanged() {
  for (const update of listeners) update()
}

/** A ResizeObserver reports every visible split pane, including the unfocused ones.
 * A hidden view retains dirty flags, not a queue of operations to replay. */
export function createTerminalLayout(
  surface: () => HTMLElement | undefined,
  render: (work: LayoutWork) => void,
  webgl: {active: () => boolean; release: () => void},
) {
  let pending: LayoutWork = {theme: true, fonts: true, renderer: true}
  let frame: number | undefined
  let observer: ResizeObserver | undefined
  let visible = false
  let disposed = false
  let releaseTimer: number | undefined
  let upgradeTimer: number | undefined

  function forgetHiddenRenderer() {
    clearTimeout(releaseTimer)
    hiddenRenderers.delete(release)
  }

  function release() {
    forgetHiddenRenderer()
    if (!visible && webgl.active()) {
      webgl.release()
      pending.renderer = true
    }
  }

  function setVisible(next: boolean) {
    if (next === visible) return
    visible = next
    if (!visible) {
      if (upgradeTimer !== undefined) {
        clearTimeout(upgradeTimer)
        upgradeTimer = undefined
        pending.renderer = true
      }
      if (webgl.active()) {
        releaseTimer = window.setTimeout(release, 30_000)
        hiddenRenderers.add(release)
        if (hiddenRenderers.size > 6) hiddenRenderers.values().next().value?.()
      }
    } else {
      forgetHiddenRenderer()
      // Show the existing DOM renderer immediately. Rapid tab traversal should
      // not allocate a fresh GPU context for every tab the user passes through.
      if (pending.renderer && !webgl.active()) {
        delete pending.renderer
        upgradeTimer = window.setTimeout(() => {
          upgradeTimer = undefined
          request({renderer: true})
        }, 150)
      }
    }
  }

  function canDraw() {
    const el = surface()
    return !document.hidden && !!el?.clientWidth && !!el.clientHeight
  }

  function flush() {
    frame = undefined
    // v-show may have changed since scheduling, before ResizeObserver runs.
    if (disposed || !canDraw()) {
      setVisible(false)
      return
    }
    const work = pending
    pending = {}
    render(work)
  }

  function request(work?: LayoutWork) {
    if (disposed) return
    if (work) Object.assign(pending, work)
    if (visible && frame === undefined) frame = requestAnimationFrame(flush)
  }

  function measure() {
    const wasVisible = visible
    setVisible(canDraw())
    if (visible) request(wasVisible ? undefined : {redraw: true})
  }

  function focus() {
    setVisible(canDraw())
    request({redraw: true, resizePTY: true})
  }

  function mount() {
    if (disposed || !surface()) return
    if (!listeners.size) {
      window.addEventListener('focus', windowChanged)
      document.addEventListener('visibilitychange', windowChanged)
    }
    listeners.add(focus)
    observer = new ResizeObserver(measure)
    observer.observe(surface()!)
    // The initial visible connection needs the actual grid before Connect.
    visible = canDraw()
    if (visible) flush()
  }

  function dispose() {
    disposed = true
    observer?.disconnect()
    clearTimeout(upgradeTimer)
    forgetHiddenRenderer()
    if (frame !== undefined) cancelAnimationFrame(frame)
    listeners.delete(focus)
    if (!listeners.size) {
      window.removeEventListener('focus', windowChanged)
      document.removeEventListener('visibilitychange', windowChanged)
    }
  }

  return {mount, request, dispose, isVisible: () => visible && !disposed}
}
