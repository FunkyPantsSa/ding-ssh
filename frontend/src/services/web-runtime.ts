import {ref} from 'vue'

export interface WebBootstrap {
  mode: 'web'
  serverPlatform: string
  csrfToken?: string
  capabilities: {nativeWindow?: boolean; browserFiles?: boolean; terminalStream?: boolean; serverTerminal?: boolean}
}

export const webBootstrap = ref<WebBootstrap | null>(null)
export const isWebMode = () => webBootstrap.value?.mode === 'web'
export const serverTerminalEnabled = () => !isWebMode() || webBootstrap.value?.capabilities.serverTerminal === true
export const localTerminalLabel = () => isWebMode() ? '服务端终端' : '本地终端'
let csrfToken = ''
let transportInstalled = false

type WebEventCallback = (data: unknown) => void
const webEventListeners = new Map<string, Set<WebEventCallback>>()
let webEventSocket: WebSocket | null = null
let webEventRetry: ReturnType<typeof setTimeout> | undefined
let webEventAttempt = 0

function webEventsURL(): string {
  const url = new URL('/wails/events', window.location.href)
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
  return url.toString()
}

function closeWebEventsSocket() {
  if (webEventRetry !== undefined) {
    clearTimeout(webEventRetry)
    webEventRetry = undefined
  }
  const socket = webEventSocket
  webEventSocket = null
  if (socket) {
    try { socket.close() } catch { /* socket may already be closed */ }
  }
}

function connectWebEvents() {
  if (!isWebMode() || webEventListeners.size === 0 || webEventSocket) return
  let socket: WebSocket
  try {
    socket = new WebSocket(webEventsURL())
  } catch {
    webEventRetry = setTimeout(() => { webEventRetry = undefined; connectWebEvents() }, Math.min(1000 * 2 ** webEventAttempt++, 15_000))
    return
  }
  webEventSocket = socket
  socket.addEventListener('open', () => { webEventAttempt = 0 })
  socket.addEventListener('message', event => {
    if (typeof event.data !== 'string') return
    let message: unknown
    try { message = JSON.parse(event.data) } catch { return }
    if (!message || typeof message !== 'object') return
    const name = (message as {name?: unknown}).name
    if (typeof name !== 'string') return
    const data = (message as {data?: unknown}).data
    for (const callback of webEventListeners.get(name) ?? []) callback(data)
  })
  socket.addEventListener('close', () => {
    if (webEventSocket !== socket) return
    webEventSocket = null
    if (webEventListeners.size > 0 && isWebMode()) {
      webEventRetry = setTimeout(() => { webEventRetry = undefined; connectWebEvents() }, Math.min(1000 * 2 ** webEventAttempt++, 15_000))
    }
  })
  socket.addEventListener('error', () => { /* close schedules reconnect */ })
}

/** Subscribe to the authenticated browser event stream used in Web mode. */
export function webEventsOn<T>(name: string, callback: (data: T) => void): () => void {
  let listeners = webEventListeners.get(name)
  if (!listeners) {
    listeners = new Set()
    webEventListeners.set(name, listeners)
  }
  listeners.add(callback as WebEventCallback)
  connectWebEvents()
  return () => {
    const current = webEventListeners.get(name)
    current?.delete(callback as WebEventCallback)
    if (current?.size === 0) webEventListeners.delete(name)
    if (webEventListeners.size === 0) closeWebEventsSocket()
  }
}

/** Bootstrap precedes component setup, so no host call can race Web authentication. */
export async function initializeWebRuntime(): Promise<void> {
  let response: Response
  try {response = await fetch('/api/bootstrap', {credentials: 'same-origin', headers: {Accept: 'application/json'}})}
  catch {return} // Native desktop asset schemes do not necessarily support arbitrary HTTP endpoints.
  if (response.status === 404) return
  if (!response.headers.get('content-type')?.includes('application/json')) return
  if (!response.ok) {
    if (response.status === 401) window.location.replace('/')
    throw new Error('无法读取 Web 服务状态，请重新登录')
  }
  const data = await response.json() as WebBootstrap
  if (data.mode !== 'web') return
  webBootstrap.value = data
  csrfToken = data.csrfToken ?? ''
  if (!csrfToken) {
    const session = await fetch('/api/auth/session', {credentials: 'same-origin'})
    if (!session.ok) throw new Error('登录已失效，请重新登录')
    csrfToken = String((await session.json()).csrfToken ?? '')
  }
  if (!csrfToken) throw new Error('Web 服务缺少会话校验信息，请重新登录')
  installWebFetch()
}

/** Only authenticated, same-origin application endpoints receive the CSRF token. */
export function installWebFetch(): void {
  if (transportInstalled) return
  transportInstalled = true
  const nativeFetch = globalThis.fetch.bind(globalThis)
  globalThis.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    if (!isWebMode()) return nativeFetch(input, init)
    const urlText = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const url = new URL(urlText, window.location.href)
    const ownEndpoint = url.origin === window.location.origin && (url.pathname.startsWith('/api/') || url.pathname === '/wails/runtime')
    if (!ownEndpoint) return nativeFetch(input, init)
    const merged = input instanceof Request ? new Request(input, init) : new Request(url, init)
    const headers = new Headers(merged.headers)
    if (!['GET', 'HEAD', 'OPTIONS'].includes(merged.method.toUpperCase())) headers.set('X-Ding-CSRF', csrfToken)
    const response = await nativeFetch(new Request(merged, {headers, credentials: 'same-origin'}))
    if (response.status === 401) window.location.replace('/')
    return response
  }
}

export async function logoutWeb(): Promise<void> {
  const response = await fetch('/api/auth/logout', {method: 'POST'})
  if (!response.ok && response.status !== 401) throw new Error('退出登录失败，请重试')
  window.location.replace('/')
}

export function webTerminalSocket(): WebSocket {
  const url = new URL('/wails/stream/ws', window.location.href)
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
  url.searchParams.set('name', 'terminal')
  return new WebSocket(url)
}
