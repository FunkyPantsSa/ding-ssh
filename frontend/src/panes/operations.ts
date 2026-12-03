import type {PaneNode, SplitDirection} from '../types'

/** Remove only the requested terminal, preserving surviving branches and their outer weights. */
export function withoutTab(node: PaneNode, tabId: string): PaneNode | null {
  if (!node.children.length) return node.paneActiveId === tabId ? null : {...node, children: []}
  const children = node.children.map(child => withoutTab(child, tabId)).filter((child): child is PaneNode => !!child)
  if (!children.length) return null
  if (children.length === 1) return {...children[0]!, size: node.size}
  return {...node, children}
}

export function insertBeside(root: PaneNode, sourceId: string, targetId: string, direction: SplitDirection, nextId: () => string): PaneNode | null {
  if (sourceId === targetId) return null
  const base = withoutTab(root, sourceId)
  if (!base) return null
  let inserted = false
  function visit(node: PaneNode): PaneNode {
    if (!node.children.length && node.paneActiveId === targetId) {
      inserted = true
      const axis = direction === 'left' || direction === 'right' ? 'row' : 'column'
      const source: PaneNode = {id: nextId(), direction: axis, children: [], paneActiveId: sourceId}
      const target = {...node, size: undefined}
      return {id: nextId(), direction: axis, size: node.size,
        children: direction === 'left' || direction === 'up' ? [source, target] : [target, source]}
    }
    return {...node, children: node.children.map(visit)}
  }
  const result = visit(base)
  return inserted ? result : null
}
