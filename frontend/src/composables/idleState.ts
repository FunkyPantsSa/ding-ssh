import {computed, shallowRef} from 'vue'
import type {IdleLockState} from '../../bindings/ding-ssh/internal/apphost/models'

// Sensitive controls can clear their state on lock without loading the desktop runtime.
export const idleState = shallowRef<IdleLockState>()
export const idleLocked = computed(() => !!idleState.value?.locked)
