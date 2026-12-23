import type {SerialSessionTab} from '../types'
import {defineStore} from 'pinia'

export type ViewName = 'home' | 'workspace' | 'servers' | 'tunnel' | 'settings'

export type SettingsSection = 'general' | 'hotkeys' | 'connectionInfo' | 'theme' | 'credentials' | 'security' | 'performance' | 'debug' | 'logs' | 'recording' | 'audit' | 'migrate' | 'about'

// 主导航视图切换（左侧导航轨）。
export const useUIStore = defineStore('ui', {
  state: () => ({
    view: 'home' as ViewName,
    cmdOpen: false,
    recordingPanel: 'settings',
    recordingSelection: '',
    recordingFormat: '',
    recordingVisit: 0,
    settingsSection: 'general' as SettingsSection,
    newServerTick: 0,
    // 从任意页面请求编辑某台服务器：ServerList 常驻，由其打开编辑弹窗
    editServerId: '',
    serialDialog: null as {tab: SerialSessionTab; mode: 'modify' | 'duplicate'} | null,
    editServerTick: 0,
    duplicateServerId: '',
    duplicateServerTick: 0,
    // 终端页左侧「快速连接」侧边栏是否展开
    terminalSidebarOpen: false,
  }),
  actions: {
    showHome() { this.view = 'home'; this.terminalSidebarOpen = false },
    showWorkspace() {
      this.view = 'workspace'
      this.terminalSidebarOpen = false
    },
    showServers() {
      this.view = 'servers'
      this.terminalSidebarOpen = false
    },
    showTunnel() {
      this.view = 'tunnel'
      this.terminalSidebarOpen = false
    },
    showRecordings(id = '', format = '') {
      this.showSettings('recording')
      this.recordingPanel = 'playback'
      this.recordingSelection = id
      this.recordingFormat = format
      this.recordingVisit++
    },
    showSettings(section?: SettingsSection) {
      if (section) this.settingsSection = section
      if (section === 'recording') this.recordingPanel = 'settings'
      this.view = 'settings'
      this.terminalSidebarOpen = false
    },
    openCommandPalette() {
      this.cmdOpen = true
    },
    closeCommandPalette() {
      this.cmdOpen = false
    },
    requestNewServer() {
      this.showServers()
      this.newServerTick++
    },
    requestEditServer(id: string) {
      if (!id) return
      this.editServerId = id
      this.editServerTick++
    },
    requestSerialParameters(tab: SerialSessionTab, mode: 'modify' | 'duplicate') {
      this.serialDialog = {tab, mode}
    },
    requestDuplicateServer(id: string) {
      if (!id) return
      this.duplicateServerId = id
      this.duplicateServerTick++
    },
    openTerminalSidebar() {
      this.terminalSidebarOpen = true
    },
    closeTerminalSidebar() {
      this.terminalSidebarOpen = false
    },
    toggleTerminalSidebar() {
      this.terminalSidebarOpen = !this.terminalSidebarOpen
    },
    // 打开浮层时保留当前页面，选择连接后才进入工作区。
    toggleQuickConnect() {
      this.toggleTerminalSidebar()
    },
  },
})
