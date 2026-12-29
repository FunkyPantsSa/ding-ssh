<script lang="ts" setup>
import {errorText} from '../../i18n'

import {t} from '../../i18n'

import {ref} from 'vue'
import ImportExportSection from './ImportExportSection.vue'
import {withMasterPassword} from '../../services/masterPrompt'
import {securityService} from '../../services/security'
import {useCredentialsStore} from '../../stores/credentials'
import {useServersStore} from '../../stores/servers'

const servers = useServersStore()
const credentials = useCredentialsStore()

const packOverwrite = ref(false)
const exportError = ref('')
const exportMsg = ref('')
const exportBusy = ref(false)
const importError = ref('')
const importMsg = ref('')
const importBusy = ref(false)

async function exportPack() {
  exportError.value = ''
  exportMsg.value = ''
  if (exportBusy.value) return
  exportBusy.value = true
  try {
    const path = await withMasterPassword(t('导出配置包'), password => securityService.exportConfig(password))
    if (path) {
      exportMsg.value = t("已导出到 {0}", [path])
    }
  } catch (e) {
    exportError.value = errorText(e)
  } finally {
    exportBusy.value = false
  }
}

async function importPack() {
  importError.value = ''
  importMsg.value = ''
  if (importBusy.value) return
  importBusy.value = true
  try {
    const overwrite = packOverwrite.value
    const r = await withMasterPassword(t(overwrite ? '覆盖导入配置' : '导入配置包'), (password, originalPassword) =>
      securityService.importConfig(password, overwrite, originalPassword))
    if (!r) return
    importMsg.value = t("已导入服务器 {0}、凭证 {1}、分组 {2}", [r.servers, r.credentials, r.groups])
    await servers.load()
    await credentials.load()
  } catch (e) {
    importError.value = errorText(e)
  } finally {
    importBusy.value = false
  }
}
</script>

<template>
  <ImportExportSection
    v-model:overwrite="packOverwrite"
    :export-error="exportError"
    :export-msg="exportMsg"
    :export-busy="exportBusy"
    :import-error="importError"
    :import-msg="importMsg"
    :import-busy="importBusy"
    @export="exportPack"
    @import="importPack"
  />
</template>
