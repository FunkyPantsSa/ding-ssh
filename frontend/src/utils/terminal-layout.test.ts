import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {createTerminalLayout, type LayoutWork} from './terminal-layout'

const layouts: ReturnType<typeof createTerminalLayout>[] = []
let measure: () => void
beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { measure = callback }
    observe() {}
    disconnect() {}
  })
})
afterEach(() => {
  for (const layout of layouts.splice(0)) layout.dispose()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

function pane() {
  const element = document.createElement('div')
  let shown = true, active = true
  Object.defineProperties(element, {clientWidth: {get: () => shown ? 100 : 0}, clientHeight: {value: 100}})
  const release = vi.fn(() => { active = false })
  const render = vi.fn((work: LayoutWork) => { if (work.renderer) active = true })
  const layout = createTerminalLayout(() => element, render, {active: () => active, release})
  layout.mount()
  layouts.push(layout)
  const resize = measure
  return {render, release, show: () => { shown = true; resize() }, hide: () => { shown = false; resize() }}
}

it('retires cold WebGL renderers without evicting visible panes or rapidly revisited ones', () => {
  const visible = pane()
  const old = pane()
  old.hide()
  const recent = Array.from({length: 6}, () => pane())
  recent.forEach(item => item.hide())
  expect(old.release).toHaveBeenCalledOnce()
  recent[0].show()
  vi.advanceTimersByTime(30_001)
  expect(visible.release).not.toHaveBeenCalled()
  expect(recent[0].release).not.toHaveBeenCalled()
  expect(recent[1].release).toHaveBeenCalledOnce()
  old.show()
  vi.advanceTimersByTime(32)
  expect(old.render).toHaveBeenLastCalledWith({redraw: true})
  old.hide()
  vi.advanceTimersByTime(300)
  expect(old.render).toHaveBeenCalledTimes(2)
  old.show()
  vi.advanceTimersByTime(300)
  expect(old.render).toHaveBeenLastCalledWith({renderer: true})
})
