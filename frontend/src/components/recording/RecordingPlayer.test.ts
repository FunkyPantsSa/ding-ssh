import {flushPromises, mount} from '@vue/test-utils'
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest'
import {createPinia, setActivePinia} from 'pinia'
import type {ITerminalOptions} from '@xterm/xterm'
import {Event, Metadata, Page, Playback} from '../../../bindings/ding-ssh/internal/recording/models'
import RecordingPlayer from './RecordingPlayer.vue'
import {useSettingsStore} from '../../stores/settings'
import {monoFontStack} from '../../theme/engine'
import {loadTerminalFonts} from '../../theme/terminal-fonts'

const fixture = vi.hoisted(() => ({
  read: vi.fn(),
  inputs: vi.fn(),
  close: vi.fn().mockResolvedValue(undefined),
  search: vi.fn(),
  buffer: {baseY: 0, viewportY: 0, cursorY: 0},
  terminalText: '',
  geometry: [] as Array<[number, number]>,
  terminalOptions: {} as ITerminalOptions,
}))

vi.mock('../../../bindings/ding-ssh/internal/apphost/recordingservice', () => ({
  Read: fixture.read, ReadInputs: fixture.inputs, Close: fixture.close, Search: fixture.search,
}))
vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    rows = 24
    buffer = {active: fixture.buffer}
    constructor(public options: ITerminalOptions) { fixture.terminalOptions = options }
    open(surface: HTMLElement) {
      const screen = document.createElement('div')
      screen.className = 'xterm-screen'
      surface.append(screen)
    }
    scrollToBottom() { fixture.buffer.viewportY = fixture.buffer.baseY }
    loadAddon() {}
    dispose() {}
    reset() { fixture.terminalText = '' }
    resize(cols: number, rows: number) { this.rows = rows; fixture.geometry.push([cols, rows]) }
    write(data: string, callback: () => void) { fixture.terminalText += data; callback() }
  },
}))
vi.mock('@xterm/addon-serialize', () => ({
  SerializeAddon: class { serialize() { return fixture.terminalText } },
}))
vi.mock('../../theme/terminal-fonts', {spy:true})

let frames: FrameRequestCallback[]
beforeEach(() => {
  setActivePinia(createPinia())
  vi.mocked(loadTerminalFonts).mockResolvedValue(undefined)
  fixture.terminalText = ''
  fixture.geometry = []
  Object.assign(fixture.buffer, {baseY:0, viewportY:0, cursorY:0})
  fixture.read.mockReset()
  fixture.inputs.mockReset()
  fixture.close.mockClear()
  fixture.search.mockReset()
  frames = []
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => frames.push(callback))
  vi.stubGlobal('cancelAnimationFrame', vi.fn())
})
afterEach(() => vi.unstubAllGlobals())

const e = (kind: string, sequence: number, offset: number, rest: Partial<Event> = {}) =>
  new Event({kind, sequence, offset, ...rest})
const playback = (outputOnly = false) => new Playback({
  token:'fixture', duration:20_200, metadata:new Metadata({name:'QA Server', encoding:'utf-8', started:1700000000000, outputOnly}),
})
const first = [
  e('resize', 0, 0, {cols:105,rows:34}),
  e('output', 1, 1240, {data:btoa('A')}),
  e('text', 2, 1240, {text:'A\n'}),
]
const second = [
  e('input', 3, 1240, {text:'ls -la'}),
  e('output', 4, 1240, {data:btoa('B')}),
  e('pause', 5, 1300),
  e('resume', 6, 19_000),
  e('end', 7, 20_200),
]

function pagedFixture() {
  fixture.read.mockImplementation(async (_token: string, reset: boolean) => new Page(reset
    ? {events:first, eof:false}
    : {events:second, eof:true}))
}
function button(wrapper: ReturnType<typeof mount<typeof RecordingPlayer>>, label: string) {
  return wrapper.findAll('button').find(item => item.text() === label)!
}

describe('recording player', () => {
  it('uses the terminal font settings and removes the text shadow in light mode', async () => {
    pagedFixture()
    const settings = useSettingsStore()
    settings.fonts.terminalFont = 'system'
    settings.fonts.terminalFontSize = 17
    settings.appearance.baseTone = 'light'
    settings.theme.textShadow = true
    const wrapper = mount(RecordingPlayer, {props:{playback:playback()}})
    await flushPromises()
    expect(fixture.terminalOptions).toMatchObject({fontFamily:monoFontStack('system'), fontSize:17})
    expect(wrapper.get('.player-screen').attributes('style')).toContain('--replay-text-shadow: none')
    settings.fonts.terminalFontSize = 19
    await flushPromises()
    expect(fixture.terminalOptions.fontSize).toBe(19)
    wrapper.unmount()
  })

  it('moves between real events at the same millisecond across pages and restores the previous screen', async () => {
    pagedFixture()
    const wrapper = mount(RecordingPlayer, {props:{playback:playback()}})
    await flushPromises()
    expect(fixture.geometry).toContainEqual([105, 34])
    expect(button(wrapper, '上一事件').attributes('disabled')).toBeDefined()
    await button(wrapper, '下一事件').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('00:01.240 · 终端输出 · #2')
    expect(fixture.terminalText).toBe('A')
    await button(wrapper, '下一事件').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('00:01.240 · 终端输入 · #4')
    expect(fixture.terminalText).toBe('A')
    await button(wrapper, '下一事件').trigger('click')
    await flushPromises()
    expect(fixture.terminalText).toBe('AB')
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('#5')
    await button(wrapper, '上一事件').trigger('click')
    await flushPromises()
    expect(fixture.terminalText).toBe('A')
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('#4')
    wrapper.unmount()
  })

  it('shows submitted input before playback starts and clicking a row seeks to its event', async () => {
    pagedFixture()
    fixture.inputs.mockResolvedValue(new Page({events:[second[0]!,e('filtered', 8, 20_300)],eof:true}))
    const wrapper = mount(RecordingPlayer, {props:{playback:playback()}})
    await flushPromises()
    await button(wrapper, '输入记录').trigger('click')
    await flushPromises()
    const rows = wrapper.findAll('button.input-event')
    expect(rows.map(row => row.text())).toEqual(['00:01.240ls -la', '00:20.300已自动过滤密码'])
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('#1')
    expect(fixture.read).toHaveBeenCalledTimes(1)
    await rows[0]!.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('#4')
    expect(fixture.terminalText).toBe('A')
    wrapper.unmount()
    expect(fixture.close).toHaveBeenCalledWith('fixture')
  })

  it('explains why output-only input history is empty without scanning the recording', async () => {
    pagedFixture()
    const wrapper = mount(RecordingPlayer, {props:{playback:playback(true)}})
    await flushPromises()
    await button(wrapper, '输入记录').trigger('click')
    expect(wrapper.text()).toContain('本次录制仅保存输出')
    expect(fixture.inputs).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('seeks with the timeline and skips a long idle interval while playing', async () => {
    pagedFixture()
    const wrapper = mount(RecordingPlayer, {props:{playback:playback()}})
    await flushPromises()
    const scrubber = wrapper.get('input[type=range]')
    await scrubber.setValue('1300')
    await flushPromises()
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('录制已暂停')
    await wrapper.get('input[type=checkbox]').setValue(true)
    await button(wrapper, '播放').trigger('click')
    frames.shift()!(performance.now() + 17)
    await flushPromises()
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('00:19.000 · 已继续录制')
    expect(button(wrapper, '暂停')).toBeDefined()
    wrapper.unmount()
  })

  it.each([0.8, 1, 1.25])('follows the xterm buffer and recorded cursor through backward seeks at zoom %s', async zoom => {
    pagedFixture()
    const wrapper = mount(RecordingPlayer, {props:{playback:playback()}})
    await flushPromises()
    const pane = wrapper.get<HTMLElement>('.player-screen').element
    const cells = wrapper.get('.xterm-screen').element
    Object.defineProperty(pane, 'clientHeight', {value: 100})
    Object.defineProperty(cells, 'offsetHeight', {value: 340})
    vi.spyOn(cells, 'getBoundingClientRect').mockImplementation(() => new DOMRect(0, (22 - pane.scrollTop) * zoom, 800, 340 * zoom))
    Object.assign(fixture.buffer, {baseY:15, viewportY:2, cursorY:18})
    await button(wrapper, '下一事件').trigger('click')
    await flushPromises()
    expect(fixture.buffer.viewportY).toBe(15)
    expect(pane.scrollTop).toBeGreaterThanOrEqual(112)
    expect(pane.scrollTop).toBeLessThan(124)
    fixture.buffer.cursorY = 0
    await wrapper.get('input[type=range]').setValue('0')
    await flushPromises()
    expect(pane.scrollTop).toBe(0)
    wrapper.unmount()
  })

  it('follows the transcript on view changes and respects manual scrolling when disabled', async () => {
    pagedFixture()
    const wrapper = mount(RecordingPlayer, {props:{playback:playback()}})
    await flushPromises()
    await button(wrapper, '时间文本').trigger('click')
    const transcript = wrapper.get<HTMLElement>('.player-text').element
    Object.defineProperty(transcript, 'scrollHeight', {value: 500})
    const follow = wrapper.findAll('label').find(label => label.text() === '自动滚动')!.get('input')
    await follow.setValue(false)
    transcript.scrollTop = 12
    await wrapper.get('input[type=range]').setValue('1240')
    await flushPromises()
    expect(transcript.textContent).toContain('A')
    expect(transcript.scrollTop).toBe(12)
    await follow.setValue(true)
    expect(transcript.scrollTop).toBe(500)
    wrapper.unmount()
  })

  it('measures the full three-second gap in recorded time and stops at resize events', async () => {
    fixture.read.mockResolvedValue(new Page({events:[
      first[0]!, e('resize', 1, 3000, {cols:90, rows:30}), e('output', 2, 5999, {data:btoa('late')}),
    ], eof:true}))
    const wrapper = mount(RecordingPlayer, {props:{playback:playback()}})
    await flushPromises()
    await wrapper.get('input[type=checkbox]').setValue(true)
    await button(wrapper, '播放').trigger('click')
    frames.shift()!(performance.now() + 17)
    await flushPromises()
    expect(fixture.geometry.at(-1)).toEqual([90,30])
    frames.shift()!(performance.now() + 34)
    await flushPromises()
    expect(fixture.terminalText).toBe('')
    expect(wrapper.get('[data-ui="recording-event-position"]').text()).toContain('00:03.000')
    wrapper.unmount()
  })
})
