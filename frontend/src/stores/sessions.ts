import {sshTarget, terminalGroupKey, terminalGroups, terminalName, type TerminalGroup} from '../utils/terminal-groups'
import {useServersStore} from './servers'
import {portKey} from '../utils/serial'
import type {SerialOptions} from '../services/serial'
import {confirmTabs, needsTabConfirmation} from '../services/closeConfirmation'
import {t} from '../i18n'
import {localTerminalLabel, serverTerminalEnabled} from '../services/web-runtime'
import {defineStore} from 'pinia'
import {layoutPanes, minimumPaneSize, MIN_PANE_WIDTH, MIN_PANE_HEIGHT, DIVIDER_PX} from '../panes/layout'
import {withoutTab, insertBeside} from '../panes/operations'
import type {PaneDirection, PaneNode, ServerNode, SessionTab, SSHTarget, SerialSessionTab, ServerSessionTab, SplitDirection} from '../types'

let seq = 0

function paneId(): string {
  return `pane-${Date.now()}-${seq++}`
}

/** 是否叶子节点（children 为空）。 */
function isLeaf(node: PaneNode): boolean {
  return !node.children || node.children.length === 0
}

/** 收集树中所有叶子节点。 */
export function collectLeaves(node: PaneNode): PaneNode[] {
  if (isLeaf(node)) return [node]
  return node.children.flatMap((c) => collectLeaves(c))
}

/** 按 paneId 查找节点（含非叶子）。 */
export function findPaneById(node: PaneNode, paneId: string): PaneNode | null {
  if (node.id === paneId) return node
  for (const c of node.children) {
    const found = findPaneById(c, paneId)
    if (found) return found
  }
  return null
}

/** 递归查找绑定某标签的叶子节点。 */
export function findLeafByTab(node: PaneNode, tabId: string): PaneNode | null {
  if (isLeaf(node)) {
    return node.paneActiveId === tabId ? node : null
  }
  for (const c of node.children) {
    const hit = findLeafByTab(c, tabId)
    if (hit) return hit
  }
  return null
}

/** 把 oldId 节点替换为 newNode（沿树查找并替换）。 */
export function replacePaneIn(node: PaneNode, oldId: string, newNode: PaneNode): boolean {
  const idx = node.children.findIndex((c) => c.id === oldId)
  if (idx >= 0) {
    node.children[idx] = newNode
    return true
  }
  for (const c of node.children) {
    if (replacePaneIn(c, oldId, newNode)) return true
  }
  return false
}

/** 从树中删除节点（非叶子时保留其子节点上提一级）。 */
export function removePaneIn(node: PaneNode, paneId: string): boolean {
  const idx = node.children.findIndex((c) => c.id === paneId)
  if (idx >= 0) {
    const [removedNode] = node.children.splice(idx, 1)
    if (!isLeaf(removedNode)) {
      // 非叶子被删：其子节点上提
      node.children.splice(idx, 0, ...removedNode.children)
    }
    return true
  }
  for (const c of node.children) {
    if (removePaneIn(c, paneId)) return true
  }
  return false
}

interface SuspendedSplit {
  panes: PaneNode
  focusedPaneId: string
  splitVisible: boolean
  paneZoomed: boolean
  sftpVisible: boolean
  sftpVisibleBeforeSplit: boolean
}

export const useSessionsStore = defineStore('sessions', {
  state: () => ({
    tabs: [] as SessionTab[],
    // Exact tab targets awaiting the user's close decision. MCP can observe
    // these states but cannot manufacture an approval.
    closeRequests: {} as Record<string, 'confirmation_required' | 'cancelled'>,
    activeId: '',
    mergeTerminals: false,
    groupFocus: {} as Record<string, string>,
    suspendedSplit: null as SuspendedSplit | null,
    sftpVisible: true, // 右侧 SFTP 面板显隐
    rightPanel: 'sftp' as 'sftp' | 'sysinfo' | 'transfers', // 右侧面板模式
    // 进入分屏前右侧工具面板的显隐状态（取消分屏时自动恢复）。
    sftpVisibleBeforeSplit: true,
    // 分屏树：null = 未分屏（当前形态）。根节点 direction + children 递归嵌套。
    // 分屏树在「切到独立标签」时保留，只是不显示（见 splitVisible）。
    panes: null as PaneNode | null,
    // 分屏布局当前是否显示：false 时工作区显示 activeId 的独立标签，分屏组留在标签栏。
    splitVisible: false,
    paneZoomed: false,
    paneViewport: {width: 0, height: 0, widthWithoutTools: 0},
    splitNotice: 0,
    // 最近一次获得焦点的分屏格（用于右键分屏/拖拽的锚点；未分屏时为空）。
    focusedPaneId: '',
    // 当前正在拖拽的标签 id（用于让分屏格子的拖放热区在拖拽期间接管 pointer 事件）。
    draggingTabId: '',
    // 合并标签的拖动只用于移出整个分屏组；格头使用 draggingTabId。
    draggingSplitGroup: false,
  }),
  getters: {
    groups: (state) => terminalGroups(state.tabs),
    activeGroup(): TerminalGroup | undefined {
      const tab = this.activeTab
      return tab && this.groups.find(group => group.key === terminalGroupKey(tab))
    },
    activeTab(): SessionTab | undefined {
      return this.tabs.find((t) => t.clientId === this.activeId)
    },
    /** 是否存在分屏布局（可能当前未显示）。 */
    isSplit(): boolean {
      return this.panes !== null
    },
    /** 工作区当前是否按分屏布局渲染。 */
    splitShown(): boolean {
      return this.panes !== null && this.splitVisible
    },
    /** 分屏状态下，当前焦点格内活跃的标签 id（未分屏时 = activeId）。 */
    activePaneTabId(): string {
      if (!this.panes || !this.splitVisible) return this.activeId
      const leaf = findPaneById(this.panes, this.focusedPaneId)
      return leaf?.paneActiveId || this.activeId
    },
    /** 找出绑定某标签的叶子节点（一个标签同一时刻至多在一个叶子；未分屏返回 null）。 */
    leafByTabId(): (tabId: string) => PaneNode | null {
      return (tabId: string): PaneNode | null => {
        if (!this.panes) return null
        return findLeafByTab(this.panes, tabId)
      }
    },
  },
  actions: {
    targetFor(node: ServerNode, clientId: string, isolated = false) {
      return sshTarget(node, clientId, useServersStore().servers, isolated)
    },
    assignTerminalNumber(tab: SessionTab) {
      const key = terminalGroupKey(tab)
      const occupied = new Set(this.tabs
        .filter(member => member.clientId !== tab.clientId && terminalGroupKey(member) === key)
        .map(member => member.terminalNumber))
      let number = 1
      while (occupied.has(number)) number++
      tab.terminalNumber = number
    },
    updateTarget(clientId: string, target: SSHTarget) {
      const tab = this.tabs.find(item => item.clientId === clientId)
      if (!tab || tab.kind === 'serial' || tab.kind === 'local' || tab.attached) return
      const previous = tab.sshTarget?.key
      tab.sshTarget = target
      if (previous === target.key) return
      this.assignTerminalNumber(tab)
      if (this.activeId === clientId) this.groupFocus[target.key] = clientId
      if (this.mergeTerminals && this.leafByTabId(clientId)) this.detachTabFromSplit(clientId, this.activeId === clientId)
      if (previous) this.clearEmptyGroup(previous)
    },
    clearEmptyGroup(key: string) {
      if (this.tabs.some(tab => terminalGroupKey(tab) === key)) return
      delete this.groupFocus[key]
    },
    activateGroup(key: string) {
      const group = this.groups.find(item => item.key === key)
      if (!group) return
      const last = this.groupFocus[key]
      this.activateTab(group.tabs.find(tab => tab.clientId === last)?.clientId ?? group.tabs[0]!.clientId)
    },
    renameTerminal(id: string, value: string) {
      const tab = this.tabs.find(item => item.clientId === id)
      if (tab) tab.terminalAlias = Array.from(value.trim()).slice(0, 32).join('') || undefined
    },
    canGroupSplit(sourceId: string, targetId: string): boolean {
      if (!this.mergeTerminals) return true
      const source = this.tabs.find(tab => tab.clientId === sourceId)
      const target = this.tabs.find(tab => tab.clientId === targetId)
      return !!source && !!target && sourceId !== targetId &&
        source.kind !== 'serial' && terminalGroupKey(source) === terminalGroupKey(target)
    },
    singlePaneSplitTarget(sourceId: string) {
      if (sourceId !== this.activeId) return this.activeId
      return this.tabs.find(tab => tab.clientId !== sourceId && this.canGroupSplit(sourceId, tab.clientId))?.clientId ?? ''
    },
    setMergeTerminals(enabled: boolean) {
      if (this.mergeTerminals === enabled) return
      this.mergeTerminals = enabled
      if (this.activeTab) this.groupFocus[terminalGroupKey(this.activeTab)] = this.activeId
      if (enabled && this.panes) {
        const ids = collectLeaves(this.panes).map(leaf => leaf.paneActiveId!)
        if (!ids.slice(1).every(id => this.canGroupSplit(id, ids[0]!))) {
          const {panes, focusedPaneId, splitVisible, paneZoomed, sftpVisible, sftpVisibleBeforeSplit} = this
          this.suspendedSplit = {panes, focusedPaneId, splitVisible, paneZoomed, sftpVisible, sftpVisibleBeforeSplit}
          this.cancelSplit()
        }
      } else if (!enabled && this.suspendedSplit) {
        const saved = this.suspendedSplit
        this.suspendedSplit = null
        const activeId = this.activeId
        this.$patch({...saved, splitVisible: false})
        this.normalizeTree()
        const activeLeaf = this.leafByTabId(activeId)
        if (activeLeaf) {
          this.splitVisible = true
          this.setFocusedPane(activeLeaf.id)
          this.paneZoomed = saved.paneZoomed && activeLeaf.id === saved.focusedPaneId
        } else {
          this.paneZoomed = false
        }
      }
    },
    openTab(node: ServerNode, securityPrompts = true, sourceTarget?: SSHTarget, clientId = `tab-${Date.now()}-${seq++}`): ServerSessionTab {
      const tab: ServerSessionTab = {
        securityPrompts,
        clientId,
        sshTarget: sourceTarget ?? this.targetFor(node, clientId),
        sessionId: '',
        serverName: node.name || `${node.user}@${node.host}`,
        host: node.host,
        user: node.user,
        node,
        status: 'connecting',
        createdAt: Date.now(),
        sftpPath: '/',
        kind: 'ssh',
      }
      this.assignTerminalNumber(tab)
      this.tabs.push(tab)
      this.activateTab(tab.clientId)
      return tab
    },
    openLocalTab(shellLabel = '', clientId = `tab-${Date.now()}-${seq++}`): ServerSessionTab {
      if (!serverTerminalEnabled()) throw new Error(t('服务端终端未启用'))
      shellLabel = shellLabel.trim() || t(localTerminalLabel())
      const node: ServerNode = {
        id: '__local__',
        name: shellLabel,
        group: '',
        host: 'localhost',
        port: 0,
        user: '',
        authType: 'password',
        bgImage: '',
        blurAmount: 0,
        envVars: {},
      }
      const tab: ServerSessionTab = {
        clientId,
        sessionId: '',
        serverName: shellLabel,
        host: 'localhost',
        user: '',
        node,
        status: 'connecting',
        createdAt: Date.now(),
        sftpPath: '/',
        kind: 'local',
      }
      this.assignTerminalNumber(tab)
      this.tabs.push(tab)
      this.activateTab(tab.clientId)
      return tab
    },
    openSerialTab(name: string, options: SerialOptions, profileId?: string, group = ''): SerialSessionTab {
      const existing = this.tabs.find((tab): tab is SerialSessionTab => tab.kind === 'serial' &&
        portKey(tab.options.portName) === portKey(options.portName) &&
        (tab.status === 'connecting' || tab.status === 'connected'))
      if (existing) {
        this.activateTab(existing.clientId)
        return existing
      }
      const prior = profileId && this.tabs.find((tab): tab is SerialSessionTab =>
        tab.kind === 'serial' && tab.profileId === profileId)
      if (prior) {
        this.activateTab(prior.clientId)
        window.dispatchEvent(new CustomEvent('terminal:reconnect-active', {detail: prior.clientId}))
        return prior
      }
      const tab: SerialSessionTab = {
        kind: 'serial', clientId: `tab-${Date.now()}-${seq++}`, sessionId: '', profileId, group,
        options: {...options, deviceHint: {...options.deviceHint}}, serverName: name.trim() || options.portName,
        status: 'connecting', createdAt: Date.now(),
      }
      this.assignTerminalNumber(tab)
      this.tabs.push(tab)
      this.activateTab(tab.clientId)
      return tab
    },
    bindSession(clientId: string, sessionId: string, serverName?: string) {
      const tab = this.tabs.find((t) => t.clientId === clientId)
      if (!tab) return
      tab.sessionId = sessionId
      if (tab.kind !== 'serial') {
        tab.connectionGeneration = (tab.connectionGeneration ?? 0) + 1
        tab.bindingPending = false
      }
      if (tab.kind === 'local') {
        tab.serverName = serverName?.trim() || t(localTerminalLabel())
        tab.node.name = tab.serverName
      }
    },
    /**
     * 激活标签：
     * - 该标签已在某个分屏格内 → 显示分屏并聚焦该格；
     * - 否则（含分屏时新开的终端）→ 作为独立标签全屏展示，分屏布局保留在分屏组标签里。
     */
    activateTab(clientId: string) {
      const tab = this.tabs.find(t => t.clientId === clientId)
      if (!tab) return
      this.groupFocus[terminalGroupKey(tab)] = clientId
      if (this.panes) {
        const bound = this.findLeafByTab(this.panes, clientId)
        if (bound) {
          this.splitVisible = true
          this.paneZoomed = false
          this.setFocusedPane(bound.id)
          return
        }
      }
      this.splitVisible = false
      this.paneZoomed = false
      this.activeId = clientId
    },
    /** 按后端 sessionId（或兜底 clientId）切换到对应标签页。 */
    openSessionById(sessionOrClientId: string): boolean {
      const target = this.tabs.find((t) => t.sessionId === sessionOrClientId || t.clientId === sessionOrClientId)
      if (!target) return false
      this.activateTab(target.clientId)
      return true
    },

    /** 显示分屏布局（点击分屏组标签）：聚焦上次的焦点格。 */
    showSplit() {
      if (!this.panes) return
      this.paneZoomed = false
      this.splitVisible = true
      const leaf = this.findPane(this.focusedPaneId) ?? this.collectLeaves(this.panes)[0]
      if (leaf) this.setFocusedPane(leaf.id)
    },

    setStatus(clientId: string, status: SessionTab['status'], message?: string) {
      const tab = this.tabs.find((t) => t.clientId === clientId)
      if (tab) {
        tab.status = status
        if (message !== undefined) tab.message = message
      }
    },
    setSftpSyncPath(clientId: string, dir: string) {
      const tab = this.tabs.find((t) => t.clientId === clientId)
      if (tab && tab.kind !== 'serial') tab.sftpSyncPath = dir
    },
    /** 服务器配置保存后同步引用它的标签，重试连接才会使用新的主机 / 凭据。 */
    syncServerNode(node: ServerNode) {
      for (const tab of this.tabs) {
        if (tab.kind === 'serial' || tab.node.id !== node.id) continue
        tab.node = node
        tab.serverName = node.name || `${node.user}@${node.host}`
        tab.host = node.host
        tab.user = node.user
      }
    },
    closeTab(clientId: string, confirmed = false): void {
      if (!this.tabs.some(tab => tab.clientId === clientId)) return
      if (!confirmed && needsTabConfirmation()) {
        if (this.closeRequests[clientId] === 'confirmation_required') return
        this.closeRequests[clientId] = 'confirmation_required'
        const tab = this.tabs.find(tab => tab.clientId === clientId)!
        const targetName = this.mergeTerminals ? `${tab.serverName} / ${terminalName(tab)}` : tab.serverName || clientId
        void confirmTabs(1, [targetName]).then(ok => {
          if (ok) this.closeTab(clientId, true)
          else if (this.tabs.some(tab => tab.clientId === clientId)) this.closeRequests[clientId] = 'cancelled'
        })
        return
      }
      const idx = this.tabs.findIndex((t) => t.clientId === clientId)
      if (idx < 0) return
      delete this.closeRequests[clientId]
      const key = terminalGroupKey(this.tabs[idx]!)
      const group = this.groups.find(group => group.key === key)
      const memberIndex = group?.tabs.findIndex(tab => tab.clientId === clientId) ?? -1
      const nextMember = group?.tabs[memberIndex + 1] ?? group?.tabs[memberIndex - 1]
      const groupIndex = group ? this.groups.indexOf(group) : -1
      const adjacentGroup = this.groups[groupIndex + 1] ?? this.groups[groupIndex - 1]
      this.tabs.splice(idx, 1)
      if (this.groupFocus[key] === clientId) delete this.groupFocus[key]
      if (nextMember && !this.groupFocus[key]) this.groupFocus[key] = nextMember.clientId
      this.clearEmptyGroup(key)
      if (this.activeId === clientId) {
        this.activeId = this.mergeTerminals
          ? nextMember?.clientId ?? adjacentGroup?.tabs.find(tab => tab.clientId === this.groupFocus[adjacentGroup.key])?.clientId ?? adjacentGroup?.tabs[0]?.clientId ?? ''
          : this.tabs[idx]?.clientId ?? this.tabs[idx - 1]?.clientId ?? ''
      }
      if (this.suspendedSplit) {
        const tree = withoutTab(this.suspendedSplit.panes, clientId)
        if (tree) this.suspendedSplit.panes = tree
        else this.suspendedSplit = null
      }
      // Remove the closed tab from its pane without pulling in independent tabs.
      if (this.panes) {
        const leaf = this.findLeafByTab(this.panes, clientId)
        if (leaf) {
          leaf.paneActiveId = undefined
        }
        this.normalizeTree()
        this.syncActiveAfterClose()
      }
      if (this.activeTab) this.groupFocus[terminalGroupKey(this.activeTab)] = this.activeId
    },

    /** 关闭标签后校正：分屏显示态下活跃标签须落在某格内；隐藏态下若活跃标签属于分屏则回到分屏。 */
    syncActiveAfterClose() {
      if (!this.panes) return
      const bound = this.findLeafByTab(this.panes, this.activeId)
      if (!this.splitVisible) {
        if (bound) {
          this.splitVisible = true
          this.setFocusedPane(bound.id)
        }
        return
      }
      if (bound) {
        this.focusedPaneId = bound.id
        return
      }
      const leaf = this.findPane(this.focusedPaneId) ?? this.collectLeaves(this.panes)[0]
      if (leaf) {
        this.focusedPaneId = leaf.id
        this.activeId = leaf.paneActiveId ?? ''
      }
    },

    async closeTerminalGroup(ids: string[], name: string) {
      const targets = this.tabs.filter(tab => ids.includes(tab.clientId)).map(tab => tab.clientId)
      if (targets.length && await confirmTabs(targets.length, [name], true)) {
        this.closeTabs(targets, true)
      }
    },
    closeTabs(ids: string[], confirmed = false, names: string[] = []): void {
      const targets = [...new Set(ids)].filter(id => this.tabs.some(tab => tab.clientId === id))
      if (!targets.length) return
      if (!confirmed && needsTabConfirmation()) {
        void (names.length ? confirmTabs(targets.length, names) : confirmTabs(targets.length)).then(ok => { if (ok) this.closeTabs(targets, true) })
        return
      }
      for (const id of targets) this.closeTab(id, true)
    },
    closeAll(confirmed = false): void {
      if (!confirmed && this.tabs.length && needsTabConfirmation()) {
        const ids = this.tabs.map(tab => tab.clientId)
        void confirmTabs(ids.length).then(ok => { if (ok) this.closeTabs(ids, true) })
        return
      }
      if (this.panes) this.sftpVisible = this.sftpVisibleBeforeSplit
      this.tabs = []
      this.closeRequests = {}
      this.groupFocus = {}
      this.suspendedSplit = null
      this.activeId = ''
      this.panes = null
      this.paneZoomed = false
      this.splitVisible = false
      this.focusedPaneId = ''
      this.draggingTabId = ''
      this.draggingSplitGroup = false
    },
    moveTab(clientId: string, targetId: string, position: 'before' | 'after' = 'before') {
      if (!clientId || !targetId || clientId === targetId) return
      const fromIndex = this.tabs.findIndex((t) => t.clientId === clientId)
      const targetIndex = this.tabs.findIndex((t) => t.clientId === targetId)
      if (fromIndex < 0 || targetIndex < 0) return
      const [tab] = this.tabs.splice(fromIndex, 1)
      let insertIndex = targetIndex
      if (fromIndex < targetIndex) insertIndex -= 1
      if (position === 'after') insertIndex += 1
      this.tabs.splice(Math.max(0, Math.min(insertIndex, this.tabs.length)), 0, tab)
    },
    moveGroupTab(clientId: string, targetId: string, position: 'before' | 'after') {
      const group = this.groups.find(group => group.tabs.some(tab => tab.clientId === clientId))
      if (!group || clientId === targetId || !group.tabs.some(tab => tab.clientId === targetId)) return
      const ids = new Set(group.tabs.map(tab => tab.clientId))
      const ordered = group.tabs.filter(tab => tab.clientId !== clientId)
      const destination = ordered.findIndex(tab => tab.clientId === targetId) + (position === 'after' ? 1 : 0)
      ordered.splice(destination, 0, group.tabs.find(tab => tab.clientId === clientId)!)
      let index = 0
      this.tabs = this.tabs.map(tab => ids.has(tab.clientId) ? ordered[index++]! : tab)
    },
    moveTabToEnd(clientId: string) {
      const fromIndex = this.tabs.findIndex((t) => t.clientId === clientId)
      if (fromIndex < 0) return
      const [tab] = this.tabs.splice(fromIndex, 1)
      this.tabs.push(tab)
    },
    toggleSftp() {
      this.sftpVisible = !this.sftpVisible
    },
    showRightPanel(panel: 'sftp' | 'sysinfo' | 'transfers') {
      this.rightPanel = panel
      this.sftpVisible = true
    },

    // ============ 分屏 (Split Panes) ============

    /** 收集树中所有叶子节点。 */
    collectLeaves(node: PaneNode): PaneNode[] {
      return collectLeaves(node)
    },
    /** 按 paneId 查找节点（含非叶子）。 */
    findPane(paneId: string, node?: PaneNode | null): PaneNode | null {
      const root = node ?? this.panes
      if (!root) return null
      return findPaneById(root, paneId)
    },

    /** 递归查找绑定某标签的叶子节点。 */
    findLeafByTab(node: PaneNode, tabId: string): PaneNode | null {
      return findLeafByTab(node, tabId)
    },

    /**
     * 分屏：把 targetTabId 拆到一个新格，锚点格保留 anchorPaneId 当前内容。
     * - panes 为 null：首次分屏，锚点 = activeId（或第一个标签）。
     * - panes 非空：在 anchorPaneId 叶子处拆分。
     * - 未指定目标时选择尚未分屏的其他标签；不重复绑定同一个终端。
     */
    splitPane(anchorPaneId: string, direction: SplitDirection, targetTabId?: string) {
      const anchor = anchorPaneId ? this.findPane(anchorPaneId) : null
      if (anchorPaneId && (!anchor || !isLeaf(anchor))) return
      const anchorId = anchor?.paneActiveId || this.activeId
      const targetId = targetTabId ?? this.tabs.find(tab =>
        tab.clientId !== anchorId && (!this.panes || !this.findLeafByTab(this.panes, tab.clientId)),
      )?.clientId
      if (!targetId || targetId === anchorId) return
      this.mergeTabsForSplit(targetId, anchorId, direction)
    },

    /** 把 oldId 节点替换为 newNode（沿树查找并替换）。 */
    replacePane(oldId: string, newNode: PaneNode, node?: PaneNode | null): boolean {
      const root = node ?? this.panes
      if (!root) return false
      if (root.id === oldId) {
        this.panes = newNode
        return true
      }
      return replacePaneIn(root, oldId, newNode)
    },

    /** 设置某格的活跃标签：已在其他格的标签与目标格交换，保留两格内容。 */
    setPaneActive(paneId: string, tabId: string) {
      const leaf = this.findPane(paneId)
      if (!leaf || !isLeaf(leaf) || !this.tabs.some(tab => tab.clientId === tabId)) return
      const fromLeaf = this.panes ? this.findLeafByTab(this.panes, tabId) : null
      // Moving an already visible tab swaps the two panes; unrelated tabs stay independent.
      if (fromLeaf && fromLeaf.id !== paneId) fromLeaf.paneActiveId = leaf.paneActiveId
      leaf.paneActiveId = tabId
      if (this.focusedPaneId === paneId) this.activeId = tabId
      else if (fromLeaf?.id === this.focusedPaneId && fromLeaf.paneActiveId) this.activeId = fromLeaf.paneActiveId
    },

    /**
     * 找一个未绑定到任何格子的标签 id（用于原格回退）。
     * @param excludePaneId 排除的格子（正在被操作/移动标签的原格）
     * @param excludeTabId  排除的标签（正在被移动的标签，不能算作 free 回退给原格）
     */
    nextFreeTabId(excludePaneId: string, excludeTabId?: string): string | null {
      if (!this.panes) return null
      const used = new Set<string>()
      for (const l of this.collectLeaves(this.panes)) {
        if (l.id !== excludePaneId && l.paneActiveId) used.add(l.paneActiveId)
      }
      return this.tabs.find((t) => t.clientId !== excludeTabId && !used.has(t.clientId))?.clientId ?? null
    },

    /** 设置焦点格。 */
    setFocusedPane(paneId: string) {
      this.focusedPaneId = paneId
      const leaf = this.findPane(paneId)
      if (leaf?.paneActiveId) {
        this.activeId = leaf.paneActiveId
        if (this.activeTab) this.groupFocus[terminalGroupKey(this.activeTab)] = this.activeId
      }
    },

    /** 关闭一个分屏格（叶子）。布局回退：父节点只剩 1 子则上提，整树只剩 1 叶则 panes=null。 */
    closePane(paneId: string) {
      if (!this.panes) return
      const target = this.findPane(paneId)
      if (!target) return
      // 叶子内标签不关闭，回到标签栏（本来就在标签栏）
      // 删除叶子
      const removed = this.removePane(this.panes, paneId)
      if (!removed) return
      this.normalizeTree()
    },

    /** 从树中删除节点（非叶子时保留其子节点上提一级）。 */
    removePane(node: PaneNode, paneId: string): boolean {
      return removePaneIn(node, paneId)
    },

    /** 树规范化：清理空叶子、上提单子节点、整树剩 1 叶时回退未分屏。 */
    normalizeTree() {
      if (!this.panes) return
      const normalized = this.normalizeNode(this.panes)
      this.panes = normalized
      const leaves = normalized ? this.collectLeaves(normalized) : []
      if (leaves.length <= 1) {
        // 只剩一个格：回退未分屏，该格内容回到全局 activeId
        if (this.splitVisible && leaves[0]?.paneActiveId) this.activeId = leaves[0].paneActiveId
        this.panes = null
        this.paneZoomed = false
        this.splitVisible = false
        this.focusedPaneId = ''
        this.sftpVisible = this.sftpVisibleBeforeSplit
      } else if (!leaves.some(leaf => leaf.id === this.focusedPaneId)) {
        this.focusedPaneId = leaves[0]!.id
        if (this.splitVisible) this.activeId = leaves[0]!.paneActiveId!
      }
    },

    normalizeNode(node: PaneNode): PaneNode | null {
      if (isLeaf(node)) {
        return node.paneActiveId ? node : null
      }
      // 递归清理子节点
      const kept: PaneNode[] = []
      for (const c of node.children) {
        const n = this.normalizeNode(c)
        if (n) kept.push(n)
      }
      node.children = kept
      if (node.children.length === 0) return null
      if (node.children.length === 1) {
        // 单子上提
        const only = node.children[0]
        only.size = node.size
        return only
      }
      return node
    },

    /** 拖拽标签到指定格：drop 到内部 = 切换该格会话；drop 到边缘 = 分屏。 */
    dropTabOnPane(tabId: string, paneId: string, edge: SplitDirection | null) {
      if (!this.panes) return
      const targetId = this.findPane(paneId)?.paneActiveId
      if (this.mergeTerminals && (!targetId || !this.canGroupSplit(tabId, targetId))) return
      if (edge) {
        // 分屏：锚点为该格，被拖标签放边缘方向
        const leaf = this.findPane(paneId)
        if (!leaf) return
        const currentTab = leaf.paneActiveId || this.activeId
        // 被拖标签与锚点标签相同则只切不拆
        if (currentTab === tabId) {
          this.setFocusedPane(paneId)
          return
        }
        this.splitPane(paneId, edge, tabId)
      } else {
        // 内部：切换该格会话
        this.setPaneActive(paneId, tabId)
        this.setFocusedPane(paneId)
      }
    },

    /**
     * 把 sourceTabId 合并到 targetTabId 所在格，开启分屏。
     * - 首次分屏（panes 为 null）：两个标签合成一组，目标标签保持为活跃标签。
     * - 已分屏：以 targetTabId 所在叶子为锚点，把 source 拆到 direction 方向。
     * - 分屏期间自动隐藏右侧工具面板，并在取消分屏时恢复。
     */
    mergeTabsForSplit(sourceTabId: string, targetTabId: string, direction: SplitDirection, replace = false) {
      const plan = this.planSplit(sourceTabId, targetTabId, direction, true, replace)
      if (!plan) { this.splitNotice++; return false }
      if (replace) this.cancelSplit()
      const wasSplit = !!this.panes
      if (!wasSplit) {
        this.sftpVisibleBeforeSplit = this.sftpVisible
        this.sftpVisible = false
      }
      this.panes = plan
      this.paneZoomed = false
      this.splitVisible = true
      const leaf = findLeafByTab(plan, wasSplit ? sourceTabId : targetTabId) ?? collectLeaves(plan)[0]!
      this.setFocusedPane(leaf.id)
      return true
    },

    /** Build a candidate without touching the live tree; shared by preview and commit. */
    planSplit(sourceId: string, targetId: string, direction: SplitDirection, commit = false, replace = false): PaneNode | null {
      if (sourceId === targetId || !this.tabs.some(tab => tab.clientId === sourceId) || !this.tabs.some(tab => tab.clientId === targetId)) return null
      if (!this.canGroupSplit(sourceId, targetId)) return null
      if (this.mergeTerminals && this.panes && !replace && !this.leafByTabId(targetId)) return null
      let sequence = 0
      const nextId = () => commit ? paneId() : `preview-${sequence++}`
      const original = (replace ? null : this.panes) ?? {id: nextId(), direction: 'row' as const, children: [], paneActiveId: targetId}
      const target = findLeafByTab(original, targetId)
        ?? collectLeaves(original).find(leaf => leaf.id === this.focusedPaneId && leaf.paneActiveId !== sourceId)
        ?? collectLeaves(original).find(leaf => leaf.paneActiveId !== sourceId)
      if (!target?.paneActiveId || target.paneActiveId === sourceId) return null
      const base = withoutTab(original, sourceId)
      if (!base) return null
      const plan = insertBeside(original, sourceId, target.paneActiveId, direction, nextId)
      if (!plan) return null
      const {height, width: visibleWidth, widthWithoutTools} = this.paneViewport
      const width = replace || !this.panes ? Math.max(visibleWidth, widthWithoutTools) : visibleWidth
      if (width > 0 && height > 0) {
        const minimum = minimumPaneSize(plan)
        if (minimum.width > width || minimum.height > height) return null
        const leaf = findLeafByTab(base, target.paneActiveId)!
        const rect = layoutPanes(base, width, height).leafRects.get(leaf.id)!
        const row = direction === 'left' || direction === 'right'
        if (row ? rect.width < MIN_PANE_WIDTH * 2 + DIVIDER_PX : rect.height < MIN_PANE_HEIGHT * 2 + DIVIDER_PX) return null
      }
      return plan
    },

    setPaneViewport(width: number, height: number, widthWithoutTools = width) {
      if (width <= 0 || height <= 0) return
      const viewport = this.paneViewport
      if (width !== viewport.width || height !== viewport.height || widthWithoutTools !== viewport.widthWithoutTools) {
        this.paneViewport = {width, height, widthWithoutTools}
      }
    },

    /** Detach a terminal without closing its session or rebuilding the other branches. */
    detachTabFromSplit(tabId: string, activate = true) {
      if (!this.panes || !findLeafByTab(this.panes, tabId)) return
      this.panes = withoutTab(this.panes, tabId)
      this.paneZoomed = false
      this.normalizeTree()
      if (activate) this.activateTab(tabId)
    },

    togglePaneFocus(tabId: string) {
      const leaf = this.panes ? findLeafByTab(this.panes, tabId) : null
      if (!leaf) return
      const exit = this.paneZoomed && this.activeId === tabId
      this.splitVisible = true
      this.setFocusedPane(leaf.id)
      this.paneZoomed = !exit
    },

    equalizeSplit() {
      if (!this.panes) return
      const equalize = (node: PaneNode) => {
        for (const child of node.children) { child.size = 1; equalize(child) }
      }
      equalize(this.panes)
    },

    /** 取消分屏：恢复每个标签独立展示，并恢复分屏前的右侧工具面板显隐。 */
    cancelSplit() {
      if (!this.panes) return
      this.panes = null
      this.paneZoomed = false
      this.splitVisible = false
      this.focusedPaneId = ''
      this.sftpVisible = this.sftpVisibleBeforeSplit
    },

    /** 重新设置分屏方向：把当前分屏组按现有叶子顺序重排为 row/column 单层树。 */
    reorientSplit(direction: PaneDirection) {
      if (!this.panes) return
      const tabs: string[] = []
      for (const leaf of this.collectLeaves(this.panes)) {
        if (leaf.paneActiveId) tabs.push(leaf.paneActiveId)
      }
      if (tabs.length < 2) return
      const currentTab = this.findPane(this.focusedPaneId)?.paneActiveId
      const children: PaneNode[] = tabs.map((tabId) => ({
        id: paneId(),
        direction,
        children: [],
        paneActiveId: tabId,
      }))
      const proposed = {id: paneId(), direction, children}
      const minimum = minimumPaneSize(proposed)
      if (this.paneViewport.width > 0 && this.paneViewport.height > 0 &&
        (minimum.width > this.paneViewport.width || minimum.height > this.paneViewport.height)) { this.splitNotice++; return false }
      this.panes = proposed
      this.paneZoomed = false
      this.splitVisible = true
      const focusLeaf = children.find((c) => c.paneActiveId === currentTab) ?? children[0]
      this.focusedPaneId = focusLeaf.id
      this.activeId = focusLeaf.paneActiveId ?? tabs[0]
    },

    /** 关闭整个分屏组（合并标签的关闭按钮）。 */
    closeSplitGroup(confirmed = false): void {
      if (!this.panes) return
      const ids = this.collectLeaves(this.panes).map(leaf => leaf.paneActiveId).filter((id): id is string => !!id)
      if (confirmed) this.closeTabs(ids, true)
      else void this.closeTerminalGroup(ids, t('分屏组'))
    },

    /** 调整分隔条：更新 parent 下 index 位置的子节点 size（权重）。 */
    resizePane(parentId: string, index: number, deltaPct: number) {
      const parent = this.findPane(parentId)
      if (!parent || index < 1 || index >= parent.children.length || !Number.isFinite(deltaPct)) return
      const layout = this.panes && this.paneViewport.width > 0 && this.paneViewport.height > 0
        ? layoutPanes(this.panes, this.paneViewport.width, this.paneViewport.height) : null
      const divider = layout?.dividers.find(item => item.parentId === parentId && item.index === index)
      const weights = parent.children.map(child => {
        const rect = layout?.nodeRects?.get(child.id)
        return rect ? (parent.direction === 'row' ? rect.width : rect.height) : child.size ?? 1
      })
      const total = weights.reduce((sum, weight) => sum + weight, 0)
      const a = parent.children[index - 1]!
      const b = parent.children[index]!
      const pair = weights[index - 1]! + weights[index]!
      const ratio = Math.max(divider?.minRatio ?? 0.1, Math.min(divider?.maxRatio ?? 0.9, weights[index - 1]! / pair + deltaPct))
      parent.children.forEach((child, i) => { child.size = weights[i]! / total })
      a.size = pair / total * ratio
      b.size = pair / total * (1 - ratio)
    },
  },
})
