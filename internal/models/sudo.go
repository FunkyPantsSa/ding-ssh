package models

const (
	DefaultSudoAutoSubmitDelaySeconds = 5
	MinSudoAutoSubmitDelaySeconds     = 1
	MaxSudoAutoSubmitDelaySeconds     = 20
)

// NormalizeSudoAutoSubmitDelaySeconds supplies the default for legacy settings
// and leaves enough time to submit before the sudo challenge expires.
func NormalizeSudoAutoSubmitDelaySeconds(seconds int) int {
	if seconds < MinSudoAutoSubmitDelaySeconds || seconds > MaxSudoAutoSubmitDelaySeconds {
		return DefaultSudoAutoSubmitDelaySeconds
	}
	return seconds
}
