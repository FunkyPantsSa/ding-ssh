export const TAB_CONTEXT_MENU_REQUEST = 'ding-ssh:tab-context-menu-request'

export interface TabContextMenuRequest {
  clientId: string
  x: number
  y: number
  trigger: HTMLElement
}

/** Ask the mounted tab bar to open its standard session menu for a pane tab. */
export function requestTabContextMenu(request: TabContextMenuRequest): void {
  window.dispatchEvent(new CustomEvent<TabContextMenuRequest>(TAB_CONTEXT_MENU_REQUEST, {detail: request}))
}

export const TERMINAL_GROUP_MENU_REQUEST = 'ding-ssh:terminal-group-menu-request'

export type TerminalGroupMenuRequest = Omit<TabContextMenuRequest, 'clientId'> & {key: string; issues?: boolean; split?: boolean}

export function requestTerminalGroupMenu(request: TerminalGroupMenuRequest): void {
  window.dispatchEvent(new CustomEvent(TERMINAL_GROUP_MENU_REQUEST, {detail: request}))
}
