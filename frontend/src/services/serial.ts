import * as api from '../../bindings/ding-ssh/internal/apphost/serialservice'
import type {SerialError, SerialResult} from '../../bindings/ding-ssh/internal/models/models'
import {t} from '../i18n'
import {isWebMode} from './web-runtime'

export type {SerialOptions, SerialDeviceHint, SerialProfile, SerialPortInfo, SerialOpenRequest, SerialReadBatch} from '../../bindings/ding-ssh/internal/models/models'

const messages: Record<string, string> = {
  unsupported_runtime: '当前窗口不支持串口',
  locked: '请先解锁应用',
  page_expired: '串口页面已更新，请重新打开应用',
  profiles_unavailable: '暂时无法读取或保存串口配置',
  profile_missing: '此串口配置已删除，请刷新列表',
  enumeration_failed: '暂时无法读取端口列表',
  port_not_found: '未找到原端口，请刷新并重新选择',
  identity_changed: '同名端口的设备身份已变化，请刷新并重新选择设备',
  port_busy: '串口正在使用，请检查其他终端或串口工具',
  permission_denied: '当前用户没有访问此串口的权限',
  invalid_options: '请检查串口参数',
  unsupported_mode: '设备驱动不支持当前串口参数',
  open_failed: '打开串口失败，请检查端口占用、驱动和权限',
  open_timeout: '打开串口超时，请等待端口释放后重试',
  closing: '端口正在释放，请稍后重试',
  device_lost: '设备已移除，请检查连接后重新打开',
  read_failed: '串口读取已中断，请检查设备连接',
  write_failed: '串口写入中断。部分输入可能已送达，请核对设备状态',
  write_timeout: '串口写入超时。部分输入可能已送达，请核对设备状态',
  write_busy: '串口正在处理上一次写入',
  rx_overflow: '接收过快，部分输出未显示',
  session_expired: '串口会话已结束，末尾输出可能未显示',
  invalid_read: '串口读取顺序异常',
  recent_write_failed: '已打开串口，最近使用时间未保存',
  transport_failed: '无法与桌面串口服务通信',
}

export function serialMessage(code: string): string {
  return t(messages[code] || messages.transport_failed)
}

export class SerialFailure extends Error {
  constructor(readonly detail: SerialError) {
    super(serialMessage(detail.code))
  }
}

export function serialErrorText(error: unknown): string {
  return error instanceof SerialFailure ? serialMessage(error.detail.code) : serialMessage('transport_failed')
}

async function result<T>(request: Promise<SerialResult<T>>): Promise<T> {
  const response = await request
  if (!response.ok || response.value === undefined) {
    throw new SerialFailure(response.error ?? {code: 'transport_failed', retryable: true})
  }
  return response.value
}

let page = ''
function pageId(): string {
  if (!page || isWebMode()) throw new SerialFailure({code: 'unsupported_runtime', retryable: false})
  return page
}

export const serialService = {
  async init() {
    if (isWebMode()) return
    const info = await result(api.InitSerialPage())
    if (info.enabled) page = info.pageId
    return info
  },
  ports: async () => result(api.ListSerialPorts(pageId())),
  profiles: async () => result(api.ListSerialProfiles(pageId())),
  save: async (profile: Parameters<typeof api.SaveSerialProfile>[1]) => result(api.SaveSerialProfile(pageId(), profile)),
  remove: async (id: string) => result(api.DeleteSerialProfile(pageId(), id)),
  connect: async (request: Parameters<typeof api.ConnectSerial>[1]) => result(api.ConnectSerial(pageId(), request)),
  read: async (id: string, offset: number) => result(api.ReadSerial(pageId(), id, offset)),
  write: async (id: string, data: string) => result(api.WriteSerial(pageId(), id, data)),
  disconnect: async (id: string) => result(api.DisconnectSerial(pageId(), id)),
}
