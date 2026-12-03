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
