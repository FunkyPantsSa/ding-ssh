import type {PaneLayout} from './layout'
import type {SplitDirection} from '../types'

/** Coordinates are relative to the terminal area in layout pixels. */
export function paneDropTarget(layout: PaneLayout, x: number, y: number): {paneId: string; direction: SplitDirection | null} | null {
  for (const [paneId, rect] of layout.leafRects) {
    if (rect.width <= 0 || rect.height <= 0 || x < rect.left || x > rect.left + rect.width || y < rect.top || y > rect.top + rect.height) continue
    const dx = (x - rect.left) / rect.width - 0.5
    const dy = (y - rect.top) / rect.height - 0.5
    const direction = Math.abs(dx) < 0.25 && Math.abs(dy) < 0.25 ? null
      : Math.abs(dx) >= Math.abs(dy) ? (dx < 0 ? 'left' : 'right') : (dy < 0 ? 'up' : 'down')
    return {paneId, direction}
  }
  return null
}
