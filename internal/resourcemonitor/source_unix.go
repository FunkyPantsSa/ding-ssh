//go:build !windows && !darwin

package resourcemonitor

func platformProcessSource(rootPID int) ProcessSource {
	return psProcessSource(rootPID)
}
