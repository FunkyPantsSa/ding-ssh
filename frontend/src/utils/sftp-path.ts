export function normalizeRemotePath(value: string): string {
  const parts: string[] = []
  for (const part of value.split('/')) {
    if (!part || part === '.') continue
    if (part === '..') parts.pop()
    else parts.push(part)
  }
  return '/' + parts.join('/')
}
export function withinRemoteRoot(value: string, root: string): boolean {
  const path = normalizeRemotePath(value)
  return path === root || path.startsWith(root + '/')
}

export function parseRemotePathScopes(value: string) {
  const paths = new Set<string>()
  const invalidLines: number[] = []
  for (const [index, line] of value.split(/\r\n?|\n/).entries()) {
    const path = line.trim()
    if (!path) continue
    const normalized = normalizeRemotePath(path)
    if (!path.startsWith('/') || path.includes('\0') || path.split('/').includes('..') ||
        normalized === '/' || normalized.trim() !== normalized) {
      invalidLines.push(index + 1)
    } else {
      paths.add(normalized)
    }
  }
  return {paths: [...paths], invalidLines}
}
