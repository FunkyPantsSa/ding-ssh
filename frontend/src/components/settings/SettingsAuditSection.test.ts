import {flushPromises, mount} from '@vue/test-utils'
import {expect, it, vi} from 'vitest'
import SettingsAuditSection from './SettingsAuditSection.vue'
import {GetAuditRecords} from '../../services/backend'

vi.mock('../../services/backend', () => ({
  GetCapabilities: vi.fn().mockResolvedValue(null),
  GetAuditRecords: vi.fn(),
  UndoAuditRecord: vi.fn(),
}))
vi.mock('../../services/desktop', () => ({EventsOn: vi.fn(() => vi.fn())}))

it('shows a local calendar date for each record so activity across midnight is unambiguous', async () => {
  const times = [new Date(2026, 11, 1, 0, 1, 2), new Date(2026, 10, 30, 23, 59, 58)]
  vi.mocked(GetAuditRecords).mockResolvedValue(times.map((date, index) => ({
    id: String(index), ts: date.getTime(), source: 'ui', tool: 'authorization.settings',
    cap: '', args: '{}', ok: true, durationMs: 0, reversible: false,
  })))
  const wrapper = mount(SettingsAuditSection)
  await flushPromises()
  const entries = wrapper.findAll('time')
  expect(entries.map(entry => entry.text())).toEqual(['2026-12-01 00:01:02', '2026-11-30 23:59:58'])
  expect(entries.map(entry => entry.attributes('datetime'))).toEqual(times.map(date => date.toISOString()))
  wrapper.unmount()
})
