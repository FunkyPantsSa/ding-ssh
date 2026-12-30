// Web 浏览器本地历史，以及桌面端首次升级时的旧数据导入。
import type {SFTPSkips, TransferRecord} from '../types'
import {t} from '../i18n'

export function skippedDetail(record: SFTPSkips) {
  if (!record.skipped) return ''
  const message = t('已跳过 {0} 个符号链接或特殊文件', [record.skipped])
  return record.skippedExample ? message + ' · ' + record.skippedExample : message
}

export const TRANSFER_HISTORY_KEY = 'ding-ssh:sftp-transfer-history'
/** 最多保留的记录条数：只留最近的一批，避免 localStorage 无限增长。 */
export const TRANSFER_HISTORY_LIMIT = 200

export function reviveTransferRecords(list: unknown): TransferRecord[] {
  if (!Array.isArray(list)) return []
  const out: TransferRecord[] = []
  for (const item of list) {
    if (!item || typeof item !== 'object') continue
    const r = item as Partial<TransferRecord>
    if (typeof r.id !== 'string' || !r.id || typeof r.name !== 'string' || !r.name) continue
    out.push({
      id: r.id,
      isDir: r.isDir === true,
      skipped: Number.isSafeInteger(r.skipped) && r.skipped! > 0 ? r.skipped : undefined,
      skippedExample: typeof r.skippedExample === 'string' ? r.skippedExample : undefined,
      endpoint: typeof r.endpoint === 'string' ? r.endpoint : '',
      direction: r.direction === 'download' ? 'download' : 'upload',
      name: r.name,
      size: Number(r.size) || 0,
      transferred: Number(r.transferred) || 0,
      startedAt: Number(r.startedAt) || 0,
      finishedAt: Number(r.finishedAt) || 0,
      durationMs: Number(r.durationMs) || 0,
      avgBytesPerSec: Number(r.avgBytesPerSec) || 0,
      serverName: typeof r.serverName === 'string' ? r.serverName : '',
      host: typeof r.host === 'string' ? r.host : '',
      remotePath: typeof r.remotePath === 'string' ? r.remotePath : '',
      localPath: typeof r.localPath === 'string' ? r.localPath : '',
      status: r.status === 'error' ? 'error' : r.status === 'cancelled' ? 'cancelled' : 'done',
      error: typeof r.error === 'string' ? r.error : '',
    })
  }
  return out
}

/** 读取全部传输记录（最新的在最前）。 */
export function loadTransferHistory(): TransferRecord[] {
  try {
    const raw = localStorage.getItem(TRANSFER_HISTORY_KEY)
    if (!raw) return []
    return reviveTransferRecords(JSON.parse(raw))
  } catch {
    // 存储不可用 / 数据损坏：当作空历史，不影响主流程
    return []
  }
}

/** 覆盖写入传输记录（调用方负责截断与排序）。 */
export function saveTransferHistory(list: TransferRecord[]): void {
  try {
    localStorage.setItem(TRANSFER_HISTORY_KEY, JSON.stringify(list.slice(0, TRANSFER_HISTORY_LIMIT)))
  } catch {
    // 配额不足 / 隐私模式：忽略，历史记录不是关键路径
  }
}
