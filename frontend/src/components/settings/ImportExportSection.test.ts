import {securityStatus} from '../../composables/securityState'
import {mount} from '@vue/test-utils'
import {describe, expect, it} from 'vitest'
import ImportExportSection from './ImportExportSection.vue'

const props = {exportError: '', exportMsg: '', exportBusy: false, importError: '', importMsg: '', importBusy: false, overwrite: false}

describe('settings import/export contract', () => {
  it('uses the master prompt for both operations without asking for a separate password', async () => {
    const wrapper = mount(ImportExportSection, {props})
    expect(wrapper.find('input[type=password]').exists()).toBe(false)
    expect(wrapper.text()).toContain('当前主密码加密')
    await wrapper.get('[data-testid="settings-export"]').trigger('click')
    await wrapper.get('[data-testid="settings-import"]').trigger('click')
    expect(wrapper.emitted('export')).toHaveLength(1)
    expect(wrapper.emitted('import')).toHaveLength(1)
    wrapper.unmount()
  })

  it('keeps overwrite an explicit import choice', async () => {
    const wrapper = mount(ImportExportSection, {props})
    await wrapper.get('input[type=checkbox]').setValue(true)
    expect(wrapper.emitted('update:overwrite')?.[0]).toEqual([true])
    wrapper.unmount()
  })
})

it('explains why encrypted backup is unavailable without a master password', () => {
  securityStatus.value = {masterPasswordEnabled:false, keyringAvailable:true, unlocked:true, needsUnlock:false}
  const wrapper = mount(ImportExportSection, {props})
  try {
    expect(wrapper.text()).toContain('请先开启主密码')
    expect(wrapper.find('[data-testid="settings-import"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="settings-export"]').exists()).toBe(false)
  } finally { wrapper.unmount(); securityStatus.value = undefined }
})
