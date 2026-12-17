<script setup lang="ts">
const checked = defineModel<boolean>({default: false})
defineProps<{disabled?: boolean; label?: string}>()
</script>
<template><button type="button" class="ui-switch" :class="checked && 'on'" role="switch" :aria-checked="checked" :aria-label="label" :disabled="disabled" @click="checked=!checked"><span /></button></template>
<style scoped>
.ui-switch {
  width: 32px;
  height: 18px;
  flex: 0 0 32px;
  padding: 2px;
  border-radius: var(--radius-pill);
  background: var(--border-strong);
  transition: background-color var(--duration-slow) ease-out;
}
.ui-switch span {
  display: block;
  width: 14px;
  height: 14px;
  border-radius: 50%;
  background: var(--control-thumb);
  transition: transform var(--duration-slow) var(--ease-out);
  box-shadow: 0 1px 3px rgb(0 0 0 / 18%);
}
.ui-switch.on { background: var(--primary); }
.ui-switch.on span { transform: translateX(14px); }
.ui-switch:active:not(:disabled) span { transform: translateX(1px) scaleX(1.14); }
.ui-switch.on:active:not(:disabled) span { transform: translateX(13px) scaleX(1.14); }
</style>
