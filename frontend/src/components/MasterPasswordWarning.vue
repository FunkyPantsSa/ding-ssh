<script setup lang="ts">
import {ShieldAlert} from 'lucide-vue-next'
import {t} from '../i18n'
</script>

<template>
  <aside class="password-note" role="note">
    <ShieldAlert :size="18" aria-hidden="true" />
    <div>
      <strong>{{ t('请务必牢记主密码') }}</strong>
      <p>{{ t('主密码无法找回。忘记后将无法解锁保险库，也无法恢复其中的密码和私钥。') }}</p>
      <p>{{ t('建议使用独立的长密码，并将它保存在密码管理器中。') }}</p>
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
