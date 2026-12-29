import {onBeforeUnmount, onMounted} from 'vue'
import type {HotkeyDefinition, HotkeyScope} from '@/hotkeys'
import {isWebMode} from '@/services/web-runtime'
import {hasOpenModal} from '@/utils/terminal-focus'

type HotkeyHandler = (event: KeyboardEvent) => void
export type HotkeyBinding = HotkeyDefinition & {run: HotkeyHandler; enabled?: () => boolean}

function editableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return !!target.closest('input, textarea, select, [contenteditable="true"]')
}

function normalizeEvent(event: KeyboardEvent, modifier: string): string {
  const parts: string[] = []
  if (event.metaKey || event.ctrlKey) parts.push(modifier)
  if (event.altKey) parts.push('Alt')
  if (event.shiftKey) parts.push('Shift')
  let key = event.key
  if (key === '+') key = '='
  if (key.length === 1) key = key.toUpperCase()
  parts.push(key)
  return parts.join('+')
}

function activeScope(): HotkeyScope {
  return document.activeElement?.closest?.('.xterm') ? 'terminal' : 'workspace'
}

export function useHotkeys(bindings: HotkeyBinding[]) {
  const unique: HotkeyBinding[] = []
  const seen = new Set<string>()
  for (const binding of bindings) {
    const key = `${binding.scope}:${binding.keys}`
    if (seen.has(key)) {
      if (import.meta.env.DEV) console.warn(`[hotkeys] duplicate ${key}; keeping the first binding`)
      continue
    }
    seen.add(key)
    unique.push(binding)
  }

  function onCaptureKeydown(event: KeyboardEvent) {
    // A WebView reload loses the whole workspace. Cancel the browser action
    // even in dialogs, but let xterm receive Ctrl+R (history search) and F5.
    if (!isWebMode() && !event.altKey && (event.key === 'F5'
      || ((event.metaKey || event.ctrlKey) && /^[rR]$/.test(event.key)))) {
      event.preventDefault()
      if (event.metaKey) event.stopPropagation()
      return
    }
    // Handle Command bindings before xterm. Ctrl+D belongs to the shell.
    if (event.metaKey && !event.ctrlKey) onKeydown(event, 'Command')
  }

  function onKeydown(event: KeyboardEvent, modifier = 'Mod') {
    if (event.defaultPrevented || event.isComposing || event.key === 'Process' || event.keyCode === 229) return
    const keys = normalizeEvent(event, modifier)
    const scope = activeScope()
    const binding = unique.find((item) => item.keys === keys && (
      item.scope === 'global' || item.scope === scope || (scope === 'terminal' && item.scope === 'workspace')
    ))
    if (!binding || binding.enabled?.() === false) return
    // Modal handlers own their keys, including when a button rather than an
    // editable field has focus. The palette keeps its own toggle shortcut.
    if (hasOpenModal() && !(binding.id === 'command-palette'
      && event.target instanceof HTMLElement && !!event.target.closest('[data-ui="command-palette"]'))) return
    const terminalInput = modifier === 'Command' && event.target instanceof HTMLElement
      && event.target.matches('.xterm .xterm-helper-textarea')
    if (!terminalInput && editableTarget(event.target) && binding.id !== 'command-palette' && binding.id !== 'close-overlay') return
    if (modifier === 'Command') {
      event.preventDefault()
      event.stopPropagation()
      if (event.repeat) return
    }
    binding.run(event)
  }

  onMounted(() => {
    window.addEventListener('keydown', onCaptureKeydown, true)
    window.addEventListener('keydown', onKeydown)
  })
  onBeforeUnmount(() => {
    window.removeEventListener('keydown', onCaptureKeydown, true)
    window.removeEventListener('keydown', onKeydown)
  })
  return {onKeydown}
}
