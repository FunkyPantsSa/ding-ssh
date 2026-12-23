import {t} from '../../i18n'

export function bytesText(size: number) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const unit = Math.max(0, Math.min(units.length - 1, Math.floor(Math.log(Math.max(1, size)) / Math.log(1024))))
  return `${(size / 1024 ** unit).toLocaleString(undefined, {maximumFractionDigits: 1})} ${units[unit]}`
}

export function durationText(ms: number) {
  const seconds = Math.floor(Math.max(0, ms) / 1000)
  const time = [Math.floor(seconds / 60) % 60, seconds % 60].map(part => String(part).padStart(2, '0')).join(':')
  return seconds >= 3600 ? `${Math.floor(seconds / 3600)}:${time}` : time
}

const states: Record<string, string> = {
  complete: '完整', active: '录制中', incomplete: '不完整', text: '仅文本', imported: '已导入',
}

export const entryState = (state: string) => t(states[state] ?? state)

const skipReasons: Record<string, string> = {
  recording: '正在录制', playing: '正在回放', protected: '已保护',
  incomplete: '记录不完整', changed: '文件已变更或删除失败', locked: '录制已锁定', unregistered: '受管文件标记缺失',
}

export const skipLabel = (reason: string) => t(skipReasons[reason] ?? reason)
