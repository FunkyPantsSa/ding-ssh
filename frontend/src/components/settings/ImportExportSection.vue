<script setup lang="ts">
import {t as $t} from '../../i18n'

import {t} from '../../i18n'

import {Button} from '../ui'
import {withoutMaster} from '../../composables/securityState'
import {useUIStore} from '../../stores/ui'

const props = defineProps<{ exportError: string; exportMsg: string; exportBusy: boolean; importError: string; importMsg: string; importBusy: boolean; overwrite: boolean }>()
const emit = defineEmits<{ 'update:overwrite': [value: boolean]; export: []; import: [] }>()
</script>

<template>
  <section class="max-w-2xl space-y-6 fade-rise" aria-labelledby="settings-import-export-title">
    <div>
      <h3 id="settings-import-export-title" class="text-[18px] font-semibold text-white tracking-tight">{{ $t('导入导出') }}</h3>
      <p class="text-[13px] text-mist mt-1.5 leading-relaxed">{{ $t('导入和导出 .dingpack 都需要验证主密码。配置包包含 SSH 连接、凭证和分组。') }}</p>
    </div>
    <div v-if="withoutMaster" class="neo p-4 space-y-3 text-sm">
      <p>{{ t('请先开启主密码，再导入或导出配置包。') }}</p>
      <Button variant="primary" size="sm" @click="useUIStore().showSettings('security')">{{ t('前往安全设置') }}</Button>
    </div>
    <div v-else class="grid gap-4 md:grid-cols-2">
      <div class="neo">
        <div class="px-5 py-4 border-b border-slate-800/60"><p class="text-sm font-medium text-slate-200">{{ $t('导出 .dingpack') }}</p></div>
        <div class="px-5 py-4 space-y-3">
          <p class="text-xs text-mist leading-relaxed">{{ t('配置包使用当前主密码加密。更换主密码后，请重新导出备份。') }}</p>
          <div class="flex items-center justify-between gap-3">
            <p v-if="props.exportError" class="text-xs text-rose-400 break-all" role="alert">{{ props.exportError }}</p>
            <p v-else-if="props.exportMsg" class="text-xs text-emerald-400 break-all" role="status">{{ props.exportMsg }}</p>
            <Button variant="primary" size="sm" class="ml-auto" :loading="props.exportBusy" data-testid="settings-export" @click="emit('export')">{{ props.exportBusy ? t('处理中…') : t('导出…') }}</Button>
          </div>
        </div>
      </div>
      <div class="neo">
        <div class="px-5 py-4 border-b border-slate-800/60"><p class="text-sm font-medium text-slate-200">{{ $t('导入 .dingpack') }}</p></div>
        <div class="px-5 py-4 space-y-3">
          <p class="text-xs text-mist leading-relaxed">{{ t('先用当前主密码解密。如果文件使用其他密码，会提示输入原文件密码。') }}</p>
          <label class="flex items-center gap-2 text-xs text-slate-400">
            <input :checked="props.overwrite" type="checkbox" class="rounded border-slate-600" @change="emit('update:overwrite', ($event.target as HTMLInputElement).checked)" />{{ $t('同 ID 覆盖已有服务器 / 凭证') }}</label>
          <div class="flex items-center justify-between gap-3">
            <p v-if="props.importError" class="text-xs text-rose-400 break-all" role="alert">{{ props.importError }}</p>
            <p v-else-if="props.importMsg" class="text-xs text-emerald-400 break-all" role="status">{{ props.importMsg }}</p>
            <Button variant="primary" size="sm" class="ml-auto" :loading="props.importBusy" data-testid="settings-import" @click="emit('import')">{{ props.importBusy ? t('处理中…') : t('导入…') }}</Button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
