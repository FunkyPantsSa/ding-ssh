<script setup lang="ts">
import {ShieldAlert} from 'lucide-vue-next'
import {t} from '../i18n'
</script>

<template>
  <aside class="password-note" role="note">
    <ShieldAlert :size="18" aria-hidden="true" />
    <div>
      <strong>{{ t('请务必牢记主密码') }}</strong>
      <p>{{ t('忘记主密码后，只能用恢复码重设。两者都丢失时，保存的密码和私钥将无法恢复。') }}</p>
      <p>{{ t('请使用独立的长密码，把恢复码单独存放。') }}</p>
      <slot />
    </div>
  </aside>
</template>

<style scoped>
.password-note {
  display: flex; gap: 10px; padding: 14px 16px; border-radius: var(--radius-card);
  background: rgba(239, 160, 30, .08); border: 1px solid rgba(213, 143, 28, .32);
  font-size: 12px; line-height: 1.65; color: var(--foreground);
}
.password-note svg { flex: none; margin-top: 2px; color: #d99323; }
.password-note strong { font-size: 14px; font-weight: 600; }
.password-note p, :slotted(p) { margin-top: 4px; }
</style>
