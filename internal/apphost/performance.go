package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"ding-ssh/internal/logx"
	"ding-ssh/internal/resourcemonitor"
)

const performanceHistoryWindow = 5 * time.Minute

func (a *App) performanceSampler() *resourcemonitor.Monitor {
	a.performanceMu.Lock()
	defer a.performanceMu.Unlock()
	if a.resourceMonitor == nil {
		a.resourceMonitor = resourcemonitor.New(resourcemonitor.Options{
			RootPID: os.Getpid(), Interval: 2 * time.Second, HistoryWindow: performanceHistoryWindow,
			LocalTaskRoots: func() []int {
				if a.local == nil {
					return nil
				}
				return a.local.RootPIDs()
			},
		})
	}
	return a.resourceMonitor
}

// GetPerformanceSnapshot returns process and Go-runtime metrics for Settings → Performance.
// In web-server mode the process metrics describe the server host; they cannot
// be attributed to a visitor's browser process.
func (a *App) GetPerformanceSnapshot() map[string]any {
	monitor := a.performanceSampler()
	a.performanceMu.Lock()
	enabled := a.performanceEnabled || a.performanceBackground
	ctx := a.ctx
	a.performanceMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	var snap resourcemonitor.Snapshot
	var err error
	if enabled {
		snap, err = monitor.Snapshot(ctx)
	} else {
		snap, err = monitor.Sample(ctx)
	}
	if err != nil {
		return map[string]any{
			"platform": runtime.GOOS, "sampledAt": time.Now().UnixMilli(),
			"supported": false, "supportMessage": fmt.Sprintf("进程资源采集失败：%v", err),
			"scope": a.performanceScope(), "cpuReady": false,
		}
	}

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	var lastPause uint64
	if mem.NumGC > 0 {
		lastPause = mem.PauseNs[(mem.NumGC+255)%256]
	}
	backend := map[string]any{
		"heapBytes":     int64(mem.HeapAlloc),
		"runtimeBytes":  int64(mem.Sys - mem.HeapReleased),
		"goroutines":    runtime.NumGoroutine(),
		"gcCount":       mem.NumGC,
		"pauseTotalNs":  mem.PauseTotalNs,
		"lastGcPauseNs": lastPause,
	}
	if a.manager != nil {
		backend["sessionCount"] = len(a.manager.List())
	}
	// Runtime-only values are part of the performance snapshot so the UI has a
	// single source of truth instead of polling a second status endpoint.
	var runtimeStatus = map[string]int64{}
	if a.startedAt > 0 {
		runtimeStatus["uptimeSec"] = (time.Now().UnixMilli() - a.startedAt) / 1000
	}
	addProcessUsage(runtimeStatus)
	backend["uptimeSec"] = runtimeStatus["uptimeSec"]
	if peak, ok := runtimeStatus["processPeakRSSBytes"]; ok {
		backend["processPeakRSSBytes"] = peak
	}
	summary := map[string]any{
		"cpuPercent":          snap.Summary.CPUPercent,
		"rssBytes":            snap.Summary.RSSBytes,
		"processCount":        snap.Summary.ProcessCount,
		"localTaskCpuPercent": snap.Summary.LocalTaskCPUPercent,
		"localTaskRssBytes":   snap.Summary.LocalTaskRSSBytes,
		"combinedCpuPercent":  snap.Summary.CombinedCPUPercent,
		"combinedRssBytes":    snap.Summary.CombinedRSSBytes,
	}
	if snap.Summary.DirectGPUTimeMS != nil {
		summary["directGpuTimeMs"] = *snap.Summary.DirectGPUTimeMS
	}
	if snap.Summary.DirectGPUPercent != nil {
		summary["directGpuPercent"] = *snap.Summary.DirectGPUPercent
	}

	return map[string]any{
		"platform": snap.Platform, "sampledAt": snap.SampledAt.UnixMilli(),
		"intervalMs": snap.IntervalMS, "scope": a.performanceScope(),
		"cpuReady":       snap.CPUReady,
		"supported":      snap.Capabilities.ProcessTree,
		"supportMessage": snap.Capabilities.Reason,
		"capabilities":   snap.Capabilities,
		"summary":        summary, "processes": snap.Processes,
		"frontend": snap.Frontend, "backend": backend, "gpu": snap.GPU, "history": snap.History,
	}
}

func (a *App) performanceScope() string {
	if a.web != nil {
		return "server"
	}
	return "application"
}

// SetPerformanceMonitoring controls the shared sampler. The same monitor is
// used by every native window; background recording keeps it active when the
// settings page is not visible.
func (a *App) SetPerformanceMonitoring(enabled bool, intervalMs int, background bool) error {
	monitor := a.performanceSampler()
	if intervalMs == 0 {
		intervalMs = 2000
	}
	if intervalMs != 1000 && intervalMs != 2000 {
		return errors.New("sampling interval must be 1000ms or 2000ms")
	}
	if err := monitor.SetInterval(time.Duration(intervalMs) * time.Millisecond); err != nil {
		return err
	}
	a.performanceMu.Lock()
	a.performanceEnabled = enabled
	a.performanceBackground = background
	ctx := a.ctx
	running := enabled || background
	a.performanceMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	if running {
		monitor.Start(ctx)
	} else {
		monitor.Stop()
	}
	return nil
}

// ExportPerformanceDiagnostics writes a single private-by-default JSON snapshot
// under the application's log directory. No terminal output or credentials
// are included.
func (a *App) ExportPerformanceDiagnostics() (map[string]any, error) {
	snapshot := a.GetPerformanceSnapshot()
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, err
	}
	dir := logx.LogDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create diagnostics directory: %w", err)
	}
	f, err := os.CreateTemp(dir, "performance-*.json")
	if err != nil {
		return nil, fmt.Errorf("create performance diagnostics: %w", err)
	}
	path := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write performance diagnostics: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("finish performance diagnostics: %w", err)
	}
	return map[string]any{"path": filepath.Clean(path), "bytes": len(data)}, nil
}
