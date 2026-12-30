import {flushPromises, mount} from '@vue/test-utils'
import {createPinia, setActivePinia} from 'pinia'
import {afterEach, beforeEach, expect, it, vi} from 'vitest'
import {reactive} from 'vue'
import {useSettingsStore} from '../../stores/settings'
import {useToast} from '../../composables/useToast'
import type {ServerSessionTab} from '../../types'
import TerminalFileDrop from './TerminalFileDrop.vue'

const mocks = vi.hoisted(() => ({
  web: true,
  directory: vi.fn(),
  browserUpload: vi.fn(),
  nativeUpload: vi.fn(),
  target: vi.fn(),
  listen: vi.fn(),
}))
vi.mock('../../services/backend', () => ({TerminalDirectory: mocks.directory}))
vi.mock('../../services/browser-files', () => ({uploadBrowserFile: mocks.browserUpload}))
vi.mock('../../services/ssh', () => ({sshService: {sftpUpload: mocks.nativeUpload, sftpUploadTarget: mocks.target}}))
vi.mock('../../services/web-runtime', () => ({isWebMode: () => mocks.web}))
vi.mock('../../services/desktop', () => ({EventsOn: mocks.listen}))

const settings = () => useSettingsStore()
const toast = useToast()
const file = new File(['contents'], 'notes 1.txt')
let wrapper: ReturnType<typeof mount>
let tab: ServerSessionTab
beforeEach(() => {
  setActivePinia(createPinia())
  mocks.web = true
  mocks.target.mockResolvedValue(null)
  mocks.directory.mockResolvedValue('/work/project')
  tab = reactive({clientId: 'pane', sessionId: 'ssh', status: 'connected', sftpPath: '/other'} as ServerSessionTab)
  settings().terminalToSftpSync = false
})
afterEach(() => {
  wrapper.unmount()
  for (const item of [...toast.items]) toast.dismiss(item.id)
  vi.clearAllMocks()
})
function open() {
  wrapper = mount(TerminalFileDrop, {props: {tab}, global: {mocks: {$t: (s: string) => s}, stubs: {teleport: true}}})
}
async function drop() {
  await wrapper.get('[data-file-drop-target]').trigger('drop', {dataTransfer: {files: [file], items: []}})
  await flushPromises()
}

it('shows the filenames and the terminal directory, supports cancel, and uploads to the confirmed snapshot', async () => {
  open()
  await drop()
  expect(wrapper.get('[role="dialog"]').text()).toContain('/work/project')
  expect(wrapper.text()).toContain(file.name)
  expect(mocks.browserUpload).not.toHaveBeenCalled()
  await wrapper.get('[data-upload-cancel]').trigger('click')
  expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  expect(mocks.browserUpload).not.toHaveBeenCalled()
  await drop()
  mocks.directory.mockResolvedValue('/later')
  await wrapper.get('footer button:last-child').trigger('click')
  await flushPromises()
  expect(mocks.browserUpload).toHaveBeenCalledExactlyOnceWith('ssh', '/work/project/notes 1.txt', file, null)
  expect(toast.items.at(-1)?.tone).toBe('success')
})

it('always announces the target and a failed upload when confirmation is disabled', async () => {
  open()
  settings().confirmTerminalUpload = false
  mocks.browserUpload.mockRejectedValueOnce(new Error('permission denied'))
  await drop()
  expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  expect(toast.items[0]?.detail).toContain('notes 1.txt 上传到 /work/project')
  expect(toast.items.at(-1)?.detail).toContain('/work/project/notes 1.txt · Error: permission denied')
})

it('declines a drop with an unknown directory and expires a pending confirmation on disconnect', async () => {
  open()
  mocks.directory.mockResolvedValueOnce('')
  await drop()
  expect(toast.items.at(-1)?.tone).toBe('error')
  expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  await drop()
  tab.status = 'disconnected'
  await flushPromises()
  expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
  expect(mocks.browserUpload).not.toHaveBeenCalled()
})

it('routes native drops only to the matching window and pane', async () => {
  mocks.web = false
  tab.attached = true
  settings().confirmTerminalUpload = false
  open()
  const receive = mocks.listen.mock.calls[0][1]
  const paths = ['C:\\tmp\\one.txt', 'C:\\tmp\\two.txt']
  receive({target: 'terminal-drop-pane', paths})
  expect(mocks.directory).not.toHaveBeenCalled()
  receive({target: wrapper.get('[data-file-drop-target]').attributes('id'), paths})
  await flushPromises()
  expect(mocks.nativeUpload.mock.calls).toEqual([
    ['ssh', paths[0], '/work/project/one.txt', null],
    ['ssh', paths[1], '/work/project/two.txt', null],
  ])
})

it('requires separate overwrite approval even with the initial drop prompt disabled', async () => {
  const entry = {name: file.name, path: '/work/project/' + file.name, revision: 'abc'}
  mocks.target.mockResolvedValue(entry)
  settings().confirmTerminalUpload = false
  open()
  await drop()
  expect(mocks.browserUpload).not.toHaveBeenCalled()
  await wrapper.get('[data-upload-skip]').trigger('click')
  await flushPromises()
  expect(mocks.browserUpload).not.toHaveBeenCalled()
  await drop()
  await wrapper.get('[data-upload-replace]').trigger('click')
  await flushPromises()
  expect(mocks.browserUpload).toHaveBeenCalledExactlyOnceWith('ssh', entry.path, file, entry)
})
