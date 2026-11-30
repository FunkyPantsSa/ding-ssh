//go:build !darwin

package resourcemonitor

func platformGPUProbe(int) GPUProbe { return nil }
