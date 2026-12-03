import {describe, expect, it} from 'vitest'
import {paneDropTarget} from './drop'
import {layoutPanes} from './layout'

const layout = layoutPanes({id: 'root', direction: 'row', children: [
  {id: 'a', direction: 'row', children: [], paneActiveId: 'one'},
  {id: 'b', direction: 'row', children: [], paneActiveId: 'two'},
]}, 1005, 600)

describe('split pane drop targeting', () => {
  it('targets the pane under the pointer instead of the focused pane', () => {
    expect(paneDropTarget(layout, 995, 300)).toEqual({paneId: 'b', direction: 'right'})
    expect(paneDropTarget(layout, 515, 300)).toEqual({paneId: 'b', direction: 'left'})
    expect(paneDropTarget(layout, 250, 10)).toEqual({paneId: 'a', direction: 'up'})
    expect(paneDropTarget(layout, 750, 590)).toEqual({paneId: 'b', direction: 'down'})
  })
  it('uses the middle of a pane for swapping instead of splitting', () => {
    expect(paneDropTarget(layout, 750, 300)).toEqual({paneId: 'b', direction: null})
  })
  it('ignores dividers and coordinates outside the terminal', () => {
    expect(paneDropTarget(layout, 502, 300)).toBeNull()
    expect(paneDropTarget(layout, -1, 100)).toBeNull()
  })
})
