import {describe, expect, it} from 'vitest'
import {layoutPanes, minimumPaneSize} from './layout'
import type {PaneNode} from '../types'
const leaf = (id: string, size?: number): PaneNode => ({id, size, direction: 'row', children: [], paneActiveId: id})
const nested = (): PaneNode => ({id: 'root', direction: 'row', children: [leaf('a', 0.01), {
  id: 'stack', size: 0.99, direction: 'column', children: [leaf('b'), leaf('c')],
}]})

describe('pixel-constrained pane layout', () => {
  it('calculates recursive minimum dimensions including dividers', () => {
    expect(minimumPaneSize(nested())).toEqual({width: 565, height: 365})
  })
  it('keeps all leaves usable on a smaller viewport and grows the scrollable canvas', () => {
    const tree = nested()
    const before = JSON.stringify(tree)
    const layout = layoutPanes(tree, 400, 200)
    expect(layout.width).toBe(565)
    expect(layout.height).toBe(365)
    for (const rect of layout.leafRects.values()) {
      expect(rect.width).toBeGreaterThanOrEqual(280)
      expect(rect.height).toBeGreaterThanOrEqual(180)
    }
    expect(JSON.stringify(tree)).toBe(before)
  })
  it('clamps small saved weights while preserving all available space', () => {
    const tree = nested()
    const layout = layoutPanes(tree, 1000, 600)
    expect(layout.leafRects.get('a')!.width).toBe(280)
    expect(layout.leafRects.get('b')!.width).toBe(715)
    const divider = layout.dividers.find(item => item.parentId === 'root')!
    expect(divider.minRatio).toBeCloseTo(280 / 995)
    expect(divider.ratio).toBeCloseTo(280 / 995)
  })
  it('recovers the original proportions when the window grows again', () => {
    const tree = nested()
    tree.children[0]!.size = 0.4
    tree.children[1]!.size = 0.6
    layoutPanes(tree, 400, 200)
    const wide = layoutPanes(tree, 1200, 600)
    expect(wide.leafRects.get('a')!.width).toBeCloseTo(1195 * 0.4)
  })
})
