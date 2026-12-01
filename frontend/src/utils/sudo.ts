// Keep these defaults and bounds aligned with internal/models/sudo.go.
export const DEFAULT_SUDO_AUTO_SUBMIT_DELAY_SECONDS = 5
export const MIN_SUDO_AUTO_SUBMIT_DELAY_SECONDS = 1
export const MAX_SUDO_AUTO_SUBMIT_DELAY_SECONDS = 20

export function normalizeSudoAutoSubmitDelaySeconds(value: unknown): number {
  return typeof value === 'number' && Number.isInteger(value)
    && value >= MIN_SUDO_AUTO_SUBMIT_DELAY_SECONDS && value <= MAX_SUDO_AUTO_SUBMIT_DELAY_SECONDS
    ? value
    : DEFAULT_SUDO_AUTO_SUBMIT_DELAY_SECONDS
}
