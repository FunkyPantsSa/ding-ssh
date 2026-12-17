<script setup lang="ts">
import {t as $t} from '../../i18n'

import {t} from '../../i18n'

import Icon from '../Icon.vue'
import {Button, Input} from '../ui'

defineProps<{
  modelValue: string
  total: number
  online: number
  testing: boolean
  serialEnabled?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
  refresh: []
  testAll: []
  credentials: []
  importConfig: []
  create: []
}>()
</script>

<template>
  <div class="server-toolbar flex flex-wrap items-center gap-2 shrink-0" data-testid="server-toolbar">
    <div class="search server-search">
      <Icon name="search" :size="14" extra-class="search-ico" />
      <Input
        :model-value="modelValue"
        type="text"
        class="server-search-input"
        :placeholder="$t(serialEnabled ? '搜索名称 / 主机 / 串口 / 分组…' : '搜索名称 / 主机 / 分组…')"
        :aria-label="$t('搜索连接')"
        data-testid="server-search"
        @update:model-value="emit('update:modelValue', String($event))"
      />
    </div>
    <div class="ml-auto flex flex-wrap items-center gap-2">
      <span class="chip" data-testid="server-online-count"><span class="dot"></span> {{ online }}/{{ total }} {{ $t('台在线') }}</span>
      <Button
        variant="ghost"
        size="sm"
        :title="testing ? t('正在测试 SSH 连接…') : t('测试所有 SSH 连接的在线状态')"
        :disabled="testing || !total"
        data-testid="server-test-all"
        @click="emit('testAll')"
      >
        <Icon name="activity" :size="14" :extra-class="testing ? 'animate-spin' : ''" />{{ $t(serialEnabled ? '测试全部 SSH' : '测试全部') }}</Button>
      <Button variant="ghost" size="sm" :title="$t('刷新')" :aria-label="$t('刷新')" data-testid="server-refresh" @click="emit('refresh')"><Icon name="refresh" :size="14" />{{ $t('刷新') }}</Button>
      <Button variant="secondary" size="sm" data-testid="server-credentials" @click="emit('credentials')">
        <Icon name="key" :size="14" />{{ $t('保存的凭证') }}
      </Button>
      <Button variant="secondary" size="sm" @click="emit('importConfig')">{{ $t('导入 SSH Config') }}</Button>
      <Button variant="primary" size="sm" data-testid="server-create" @click="emit('create')"><Icon name="plus" :size="14" />{{ $t('新建会话') }}</Button>
    </div>
  </div>
</template>

<style scoped>
.server-search { max-width: 340px; }
.server-search-input { height: 30px; }
.server-search :deep(input.server-search-input) { padding-left: 32px; }
</style>
