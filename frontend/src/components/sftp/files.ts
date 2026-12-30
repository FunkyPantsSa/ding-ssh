import type {SFTPEntry} from '../../types'

export type Side = 'local' | 'remote'
export interface Directory {
  side: Side
  path: string
  entries: SFTPEntry[]
  selected?: SFTPEntry
  loading: boolean
  error: string
}

const collator = new Intl.Collator(undefined, {numeric: true, sensitivity: 'base'})
export function sortDirectory(entries: SFTPEntry[], field: 'name' | 'size' | 'modTime' = 'name', reverse = false) {
  return [...entries].sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1
    const diff = field === 'name' ? 0 : a[field] - b[field]
    return (diff || collator.compare(a.name, b.name)) * (reverse ? -1 : 1)
  })
}

export function childPath(parent: string, name: string) {
  return parent.replace(/\/$/, '') + '/' + name
}

/** The desktop API returns slash-separated paths on all platforms. */
export function breadcrumbs(path: string) {
  const root = path.match(/^(?:[a-z]:\/|\/\/[^/]+\/[^/]+\/?)/i)?.[0] || '/'
  const crumbs = [{name: root, path: root}]
  for (const name of path.slice(root.length).split('/').filter(Boolean)) {
    crumbs.push({name, path: childPath(crumbs.at(-1)!.path, name)})
  }
  return crumbs
}

export function parentPath(path: string) {
  return breadcrumbs(path).at(-2)?.path || path
}

export function bytes(value: number) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let index = 0
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024
    index++
  }
  return Number(value.toFixed(index ? 1 : 0)) + ' ' + units[index]
}

export function dateTime(ms: number) {
  if (!ms) return '—'
  const date = new Date(ms)
  const pad = (n: number) => String(n).padStart(2, '0')
  return date.getFullYear() + '-' + pad(date.getMonth() + 1) + '-' + pad(date.getDate()) + ' ' +
    pad(date.getHours()) + ':' + pad(date.getMinutes())
}
