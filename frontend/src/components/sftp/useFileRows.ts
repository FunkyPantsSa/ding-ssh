import {computed, nextTick, onBeforeUnmount, onMounted, ref, type Ref} from 'vue'
import type {SFTPEntry} from '../../types'

const overscan = 5

/** Both directory views use fixed-height rows. Keep the selected row mounted
 * outside the viewport so scrolling cannot interrupt a drag or inline edit. */
export function useFileRows(
  entries: Readonly<Ref<SFTPEntry[]>>,
  rowHeight: number,
  selectedPath: () => string | undefined,
  select: (entry: SFTPEntry) => void,
) {
  const viewport = ref<HTMLElement>()
  const content = ref<HTMLElement>()
  const first = ref(0)
  const page = ref(1)
  const contentStyle = computed(() => ({
    position: 'relative' as const,
    height: entries.value.length * rowHeight + 'px',
    overflowAnchor: 'none' as const,
  }))
  const selectedIndex = computed(() => {
    const path = selectedPath()
    return path ? entries.value.findIndex(entry => entry.path === path) : -1
  })
  const visibleRows = computed(() => {
    const items = entries.value
    const top = Math.min(first.value, Math.max(0, items.length - page.value))
    const start = Math.max(0, top - overscan)
    // Include the partially visible row at each edge.
    const end = Math.min(items.length, top + page.value + overscan + 2)
    const active = selectedIndex.value
    const indices: number[] = []
    if (active >= 0 && active < start) indices.push(active)
    for (let i = start; i < end; i++) indices.push(i)
    if (active >= end) indices.push(active)
    return indices.map(index => ({
      index, entry: items[index],
      tabIndex: index === (active < 0 ? top : active) ? 0 : -1,
      style: {
        position: 'absolute' as const, insetInline: 0,
        top: index * rowHeight + 'px', height: rowHeight + 'px',
      },
    }))
  })

  function measure() {
    const list = viewport.value
    if (!list) return
    page.value = Math.max(1, Math.floor(list.clientHeight / rowHeight))
    // The sidebar may have padding and a wrapped JumpServer notice above the rows.
    first.value = Math.max(0, Math.floor((list.scrollTop - (content.value?.offsetTop || 0)) / rowHeight))
  }
  function resetScroll() {
    if (viewport.value) viewport.value.scrollTop = 0
    first.value = 0
  }
  let observer: ResizeObserver | undefined
  onMounted(() => {
    measure()
    if (typeof ResizeObserver !== 'undefined' && viewport.value) {
      observer = new ResizeObserver(measure)
      observer.observe(viewport.value)
    }
  })
  onBeforeUnmount(() => observer?.disconnect())

  function navigateRows(event: KeyboardEvent) {
    const list = viewport.value
    const target = event.target
    if (!list || !entries.value.length || !(target instanceof HTMLElement)
      || event.defaultPrevented || event.isComposing || event.keyCode === 229
      || event.altKey || event.metaKey || event.ctrlKey || event.shiftKey) return
    // Leave text editing and the delete confirmation's controls to their own handlers.
    if (target !== list && target.dataset.fileIndex === undefined) return
    const last = entries.value.length - 1
    const current = Number(target.dataset.fileIndex)
    let index: number
    switch (event.key) {
      case 'Home': index = 0; break
      case 'End': index = last; break
      case 'ArrowDown': index = target === list ? first.value : current + 1; break
      case 'ArrowUp': index = target === list ? first.value : current - 1; break
      case 'PageDown': index = (target === list ? first.value : current) + page.value; break
      case 'PageUp': index = (target === list ? first.value : current) - page.value; break
      default: return
    }
    event.preventDefault()
    event.stopPropagation()
    index = Math.max(0, Math.min(last, index))
    const entry = entries.value[index]
    select(entry)
    const top = (content.value?.offsetTop || 0) + index * rowHeight
    const bottom = top + rowHeight
    if (top < list.scrollTop) list.scrollTop = top
    else if (bottom > list.scrollTop + list.clientHeight) list.scrollTop = bottom - list.clientHeight
    measure()
    void nextTick(() => {
      if (entries.value[index] !== entry) return
      content.value?.querySelector<HTMLElement>(`[data-file-index="${index}"]`)?.focus({preventScroll: true})
    })
  }

  return {viewport, content, contentStyle, visibleRows, measure, resetScroll, navigateRows}
}
