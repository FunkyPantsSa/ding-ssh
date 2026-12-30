import {computed, shallowRef} from 'vue'
import type {SecurityStatus} from '../types'

// Only capability flags are shared. The host authorizes each operation anew.
export const securityStatus = shallowRef<SecurityStatus>()
export const withoutMaster = computed(() => securityStatus.value?.masterPasswordEnabled === false)
export const temporarySecretsOnly = computed(() => withoutMaster.value && !securityStatus.value?.canStoreSecrets)
// Password changes and recovery resets replace the profile revision even
// when both the previous and current profiles require a master password.
export const protectionRevision = computed(() =>
  withoutMaster.value ? 'system' : securityStatus.value?.recoveryGuideId)
