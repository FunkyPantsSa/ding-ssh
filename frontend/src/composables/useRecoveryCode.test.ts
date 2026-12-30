import {effectScope} from 'vue'
import {afterEach, expect, it, vi} from 'vitest'
import {idleState} from './idleState'
import {securityStatus} from './securityState'
import {dismissGuide, guideDismissed, useRecoveryCode} from './useRecoveryCode'

const status = {unlocked: true, masterPasswordEnabled: true, needsUnlock: false, keyringAvailable: false, recoveryGuideId: 'abc'}

afterEach(() => {
  securityStatus.value = undefined
  idleState.value = undefined
  localStorage.clear()
  sessionStorage.clear()
})

it('does not suppress other upgraded profiles when the current user postpones the recovery guide', () => {
  dismissGuide('profile-a')
  expect(guideDismissed('profile-a')).toBe(true)
  expect(guideDismissed('profile-b')).toBe(false)
  dismissGuide()
  sessionStorage.clear()
  expect(guideDismissed()).toBe(false)
})

it('drops an unacknowledged code on idle lock or when another window issues a new code', () => {
  securityStatus.value = status
  const scope = effectScope()
  const dismissed = vi.fn()
  const code = scope.run(() => useRecoveryCode(dismissed))!
  code.value = 'first'
  securityStatus.value = {...status}
  expect(code.value).toBe('first')
  securityStatus.value = {...status, recoveryGuideId: 'different'}
  expect(code.value).toBe('')
  expect(dismissed).toHaveBeenCalledOnce()
  code.value = 'second'
  idleState.value = {minutes: 1, deadline: 0, locked: true, revision: 1}
  idleState.value = {minutes: 1, deadline: 0, locked: false, revision: 2}
  expect(code.value).toBe('')
  expect(dismissed).toHaveBeenCalledTimes(2)
  expect(JSON.stringify(localStorage) + JSON.stringify(sessionStorage)).not.toContain('first')
  scope.stop()
})
