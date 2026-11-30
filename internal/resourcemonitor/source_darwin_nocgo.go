//go:build darwin && !cgo

package resourcemonitor

func platformProcessSource(rootPID int) ProcessSource {
	return psProcessSource(rootPID)
}

func platformGPUProbe(int) GPUProbe { return nil }
