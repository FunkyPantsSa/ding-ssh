import type {SFTPEntry} from '../types'

export function chooseBrowserFiles(options: {multiple?: boolean; accept?: string; directory?: boolean} = {}): Promise<File[]> {
  return new Promise(resolve => {
    const input = document.createElement('input')
    input.type = 'file'
    input.multiple = options.multiple ?? false
    input.accept = options.accept ?? ''
    if (options.directory) input.setAttribute('webkitdirectory', '')
    input.style.display = 'none'
    const finish = (files: File[]) => {input.remove(); resolve(files)}
    input.addEventListener('change', () => finish(Array.from(input.files ?? [])), {once: true})
    input.addEventListener('cancel', () => finish([]), {once: true})
    document.body.append(input)
    input.click()
  })
}

export async function requireOK(response: Response): Promise<Response> {
  if (!response.ok) {
    const text = await response.text()
    try { const data = JSON.parse(text); throw new Error(data.message || data.error || text) }
    catch (error) { if (error instanceof SyntaxError) throw new Error(text || `HTTP ${response.status}`); throw error }
  }
  return response
}

export async function uploadBrowserFile(sessionId: string, path: string, file: File, expected: SFTPEntry | null): Promise<void> {
  const query = new URLSearchParams({sessionId, path})
  const headers = new Headers({'Content-Type': 'application/octet-stream'})
  if (expected) headers.set('X-Ding-Upload-Expected', encodeURIComponent(JSON.stringify(expected)))
  await requireOK(await fetch(`/api/files/upload?${query}`, {method: 'POST', body: file, headers}))
}

export function downloadBrowserFile(sessionId: string, path: string): void {
  const link = document.createElement('a')
  link.href = `/api/files/download?${new URLSearchParams({sessionId, path})}`
  link.download = path.split('/').pop() || 'download'
  document.body.append(link)
  link.click()
  link.remove()
}

export async function saveBrowserResponse(response: Response, name: string): Promise<void> {
  await requireOK(response)
  const url = URL.createObjectURL(await response.blob())
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.append(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 60_000)
}
