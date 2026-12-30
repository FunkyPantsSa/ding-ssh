import {createPinia, setActivePinia} from 'pinia'
import {beforeEach, expect, it, vi} from 'vitest'
import {nextTick} from 'vue'
import {useSessionsStore} from '../stores/sessions'
import {openWorkspace, restoreWorkspace} from './workspace'
import type {DesktopSession} from './backend'

const call = vi.hoisted(() => vi.fn())
vi.mock('@wailsio/runtime', async original => ({
  ...await original<typeof import('@wailsio/runtime')>(), Call: {ByName: call},
}))
function live(id: string, kind: 'local' | 'ssh' = 'local'): DesktopSession {
  return {kind, sessionId:id, serverName:id, host:'localhost',user:'user',createdAt:120,status:'connected',
    node: {id, name:id, host:'localhost', user:'user', group:'', port:22, authType:'password',bgImage:'', blurAmount:0, envVars:{}}}
}
beforeEach(() => {setActivePinia(createPinia()); call.mockReset()})
it('restores only live tabs, retaining order, names, split weights and focus without replaying logins', async () => {
  const s = useSessionsStore()
  call.mockResolvedValueOnce({epoch:1,layout:'',sessions:[]}).mockResolvedValue(undefined)
  const stop = await openWorkspace(s, [], () => true)
  s.openLocalTab('one','1')
  s.openLocalTab('two','2')
  s.openTab({...live('3','ssh').node,password:'secret',keyContent:'secret',envVars:{token:'secret'}},true,undefined,'3')
  s.renameTerminal('2','编译')
  s.panes = {id:'root', direction:'row', children:[
    {id:'left', direction:'row',paneActiveId:'1',size:0.4,children:[]},
    {id:'right', direction:'row',paneActiveId:'2',size:0.6,children:[]},
  ]}
  s.activateTab('2')
  await nextTick()
  const layout = call.mock.calls.at(-1)![3]
  expect(layout).not.toContain('secret')
  stop!()
  s.$reset()
  restoreWorkspace(s,{epoch:2,layout,sessions:[live('2'),live('3','ssh'),live('1')]},[])
  expect(s.tabs.map(t=>t.clientId)).toEqual(['1','2','3'])
  expect(s.activeId).toBe('2')
  expect(s.tabs[1]?.terminalAlias).toBe('编译')
  expect(s.panes?.children[1]?.size).toBe(0.6)
  expect(s.focusedPaneId).toBe('right')
  expect(s.tabs.every(t=>t.kind!=='serial' && t.recovered && !t.attached)).toBe(true)
  s.$reset()
  restoreWorkspace(s,{epoch:3,layout,sessions:[live('1')]},[])
  expect(s.tabs).toHaveLength(1)
  expect(s.panes).toBeNull()
  expect(s.activeId).toBe('1')
})
it('does not deliver workspace data after the screen locks', async () => {
  call.mockResolvedValueOnce({epoch:1,layout:'',sessions:[live('1')]})
  const s = useSessionsStore()
  expect(await openWorkspace(s, [], () => false)).toBeUndefined()
  expect(s.tabs).toEqual([])
})
