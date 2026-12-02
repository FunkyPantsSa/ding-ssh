<script setup lang="ts">
import {nextTick, onBeforeUnmount, onMounted, ref} from 'vue'
import {t} from '../../i18n'
import {useMenuKeyboard} from '../../composables/useMenuKeyboard'
import {useMenuPlacement} from '../../composables/useMenuPlacement'
import {copyText} from '../../utils/clipboard'
import {getDisplayRect} from '../../utils/dom'
import Icon from '../Icon.vue'

defineProps<{host: string; name: string}>()
const emit = defineEmits<{tab: [backward: boolean]; duplicate: []}>()
const root = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()
const menuOpen = ref(false)
const {menuEl, menuStyle, place} = useMenuPlacement()

function closeMenu() {
  if (menuEl.value?.contains(document.activeElement)) trigger.value?.focus()
  menuOpen.value = false
}

const {onKeydown, focusAt} = useMenuKeyboard(menuEl, closeMenu, {
  initialFocus: false, restoreOnUnmount: false, trigger: () => trigger.value,
})

function onMenuKeydown(event: KeyboardEvent) {
  if (event.key === 'Tab' && !event.defaultPrevented && !event.isComposing && event.keyCode !== 229 && !event.altKey && !event.ctrlKey && !event.metaKey) {
    event.preventDefault()
    event.stopPropagation()
    closeMenu()
    emit('tab', event.shiftKey)
    return
  }
  onKeydown(event)
}

async function openMenu() {
  menuOpen.value = true
  const rect = getDisplayRect(trigger.value)
  await place(rect.left, rect.bottom + 4, {anchor: rect, flipX: false})
  await nextTick()
  if (menuOpen.value) focusAt(0)
}

function toggleMenu() {
  if (menuOpen.value) closeMenu()
  else void openMenu()
}

function onTriggerKeydown(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || event.altKey || event.ctrlKey || event.metaKey) return
  if (!['ArrowDown', 'ArrowUp'].includes(event.key)) return
  event.preventDefault()
  event.stopPropagation()
  void openMenu()
}

async function copy(value: string) {
  closeMenu()
  if (!value) return
  try { await copyText(value) } catch { /* copyText reports the error through a toast. */ }
}

function duplicate() {
  closeMenu()
  emit('duplicate')
}

function onDocumentPointerDown(event: PointerEvent) {
  if (!menuOpen.value) return
  const target = event.target
  if (target instanceof Node && (root.value?.contains(target) || menuEl.value?.contains(target))) return
  closeMenu()
}

function onMenuFocusOut(event: FocusEvent) {
  const target = event.relatedTarget
  if (target instanceof Node && !root.value?.contains(target) && !menuEl.value?.contains(target)) closeMenu()
}

function onScroll(event: Event) {
  if (event.target instanceof Node && menuEl.value?.contains(event.target)) return
  closeMenu()
}

onMounted(() => {
  document.addEventListener('pointerdown', onDocumentPointerDown)
  document.addEventListener('scroll', onScroll, true)
  window.addEventListener('resize', closeMenu)
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocumentPointerDown)
  document.removeEventListener('scroll', onScroll, true)
  window.removeEventListener('resize', closeMenu)
})
</script>

<template>
  <div ref="root" class="command-copy" @click.stop>
    <button type="button" class="command-copy-main" data-testid="command-copy-ip" :disabled="!host" :title="t('复制 IP {0}', [host])" @click="copy(host)">{{ t('复制') }}</button>
    <button ref="trigger" type="button" class="command-copy-toggle" data-testid="command-copy-toggle" :aria-label="t('更多复制选项')" aria-haspopup="menu" :aria-expanded="menuOpen" @click="toggleMenu" @keydown="onTriggerKeydown">
      <Icon name="chevron-down" :size="12" />
    </button>
    <Teleport to="body">
      <div v-if="menuOpen" ref="menuEl" class="menu-pop command-copy-menu" role="menu" :aria-label="t('复制')" data-keyboard-nav="vertical" :style="menuStyle" @keydown="onMenuKeydown" @focusout="onMenuFocusOut" @click.stop>
        <button type="button" role="menuitem" :disabled="!name" @click="copy(name)"><Icon name="clipboard-copy" :size="13" />{{ t('复制名称') }}</button>
        <button type="button" role="menuitem" data-testid="command-duplicate-server" @click="duplicate"><Icon name="copy" :size="13" />{{ t('复制成.new') }}</button>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.command-copy {
  display: inline-flex;
  align-items: stretch;
  flex-shrink: 0;
  color: var(--text-secondary);
  font-size: 12px;
}
.command-copy-main,
.command-copy-toggle {
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: var(--radius-small, 4px);
}
.command-copy-main {
  padding: 5px 8px;
  border-top-right-radius: 0;
  border-bottom-right-radius: 0;
  white-space: nowrap;
}
.command-copy-toggle {
  width: 22px;
  border-left: 1px solid var(--border-subtle);
  border-top-left-radius: 0;
  border-bottom-left-radius: 0;
}
.command-copy button:hover,
.command-copy button:focus-visible {
  background: var(--interactive-hover-bg);
  color: var(--text-primary);
}
.command-copy button:disabled {
  opacity: .4;
  cursor: not-allowed;
}
.command-copy-menu { position: fixed; z-index: 110; }
.command-copy-menu button { gap: 6px; }
</style>
