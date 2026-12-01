import {computed} from 'vue'
import {t} from '../i18n'

/** Keep navigation metadata reactive to both the current view and language. */
export function usePageMeta(view: () => string) {
  const pageMeta = computed<Record<string, [string, string]>>(() => ({
    home: [t('首页'), t('连接 · 会话 · 概览')],
    workspace: [t('终端'), t('终端 · 会话 · 文件')],
    servers: [t('服务器管理'), t('节点 · 分组 · 在线状态')],
    tunnel: [t('SSH 隧道'), t('本地 / 远程 / 动态转发')],
    settings: [t('设置'), t('通用 · 连接说明 · 外观 · 安全 · 迁移')],
  }))
  const pageTitle = computed(() => pageMeta.value[view()]?.[0] ?? t('工作区'))
  const pageSub = computed(() => pageMeta.value[view()]?.[1] ?? '')
  return {pageTitle, pageSub}
}
