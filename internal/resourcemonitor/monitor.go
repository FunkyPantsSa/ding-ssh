// Package resourcemonitor samples the resource usage of the ding-ssh process
// tree.  It deliberately keeps platform-specific probes optional: a missing
// probe is represented as an unsupported/unavailable value instead of zero.
package resourcemonitor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// GPUStatus describes whether a GPU value is meaningful.
type GPUStatus string

const (
	GPUAvailable   GPUStatus = "available"
	GPUUnsupported GPUStatus = "unsupported"
	GPUUnavailable GPUStatus = "unavailable"
)

// Process is a process-tree entry. CPUPercent uses the single-core convention
// (one busy core is 100%). RSSBytes is resident memory, not an additive heap.
type Process struct {
	PID              int     `json:"pid"`
	ParentPID        int     `json:"parentPid"`
	Role             string  `json:"role"`
	Name             string  `json:"name"`
	Command          string  `json:"command,omitempty"`
	CPUPercent       float64 `json:"cpuPercent"`
	CPUTimeNS        int64   `json:"-"`
	CPUTimeAvailable bool    `json:"-"`
	CPUReady         bool    `json:"cpuReady,omitempty"`
	RSSBytes         int64   `json:"rssBytes"`
	AppOwned         bool    `json:"appOwned"`

	// Keep unreadable ancestors until task attribution has traversed the tree.
	metricsUnavailable bool
}

// Summary contains the additive application and local-task totals.
type Summary struct {
	CPUPercent          float64  `json:"cpuPercent"`
	RSSBytes            int64    `json:"rssBytes"`
	DirectGPUTimeMS     *float64 `json:"directGpuTimeMs,omitempty"`
	DirectGPUPercent    *float64 `json:"directGpuPercent,omitempty"`
	ProcessCount        int      `json:"processCount"`
	LocalTaskCPUPercent float64  `json:"localTaskCpuPercent"`
	LocalTaskRSSBytes   int64    `json:"localTaskRssBytes"`
	CombinedCPUPercent  float64  `json:"combinedCpuPercent"`
	CombinedRSSBytes    int64    `json:"combinedRssBytes"`
}

type Backend struct {
	HeapBytes     int64  `json:"heapBytes,omitempty"`
	RuntimeBytes  int64  `json:"runtimeBytes,omitempty"`
	Goroutines    int64  `json:"goroutines,omitempty"`
	SessionCount  int64  `json:"sessionCount,omitempty"`
	GCCount       uint32 `json:"gcCount,omitempty"`
	LastGCPauseNS uint64 `json:"lastGcPauseNs,omitempty"`
}

type Frontend struct {
	MainThreadLatencyMS *float64 `json:"mainThreadLatencyMs,omitempty"`
	TerminalCount       int64    `json:"terminalCount,omitempty"`
	WebGLMode           string   `json:"webglMode,omitempty"`
	DOMRenderMode       string   `json:"domRenderMode,omitempty"`
	OutputBacklog       int64    `json:"outputBacklog,omitempty"`
}

type GPU struct {
	DirectTimeMS  *float64  `json:"directTimeMs,omitempty"`
	DirectPercent *float64  `json:"directPercent,omitempty"`
	SystemLoad    *float64  `json:"systemLoad,omitempty"`
	Status        GPUStatus `json:"status"`
	Detail        string    `json:"detail,omitempty"`
}

type Capabilities struct {
	ProcessTree bool   `json:"processTree"`
	DirectGPU   bool   `json:"directGpu"`
	SystemGPU   bool   `json:"systemGpu"`
	Reason      string `json:"reason,omitempty"`
}

type Sample struct {
	At         time.Time `json:"at"`
	CPUPercent float64   `json:"cpuPercent"`
	RSSBytes   int64     `json:"rssBytes"`
	GPUTimeMS  *float64  `json:"gpuTimeMs,omitempty"`
}

type Snapshot struct {
	Platform     string       `json:"platform"`
	SampledAt    time.Time    `json:"sampledAt"`
	IntervalMS   int64        `json:"intervalMs"`
	CPUReady     bool         `json:"cpuReady"`
	Summary      Summary      `json:"summary"`
	Processes    []Process    `json:"processes"`
	Frontend     Frontend     `json:"frontend"`
	Backend      Backend      `json:"backend"`
	GPU          GPU          `json:"gpu"`
	Capabilities Capabilities `json:"capabilities"`
	History      []Sample     `json:"history,omitempty"`
}

// ProcessSource allows tests and platform adapters to provide process rows.
// A production monitor uses the platform's process source.
type ProcessSource func(context.Context) ([]Process, error)

// GPUProbe returns cumulative direct GPU time for the application's resource
// coalition in nanoseconds. A nil probe means the platform has no supported
// direct-GPU capability; a successful probe returning zero is a valid reading.
type GPUProbe func(context.Context) (uint64, error)

// Options controls sampling. History is bounded to the requested duration.
type Options struct {
	RootPID       int
	Interval      time.Duration
	HistoryWindow time.Duration
	Source        ProcessSource
	GPUProbe      GPUProbe
	// LocalTaskRoots returns the shell PIDs of currently registered local
	// terminal sessions. Only those processes and their descendants are tasks.
	LocalTaskRoots func() []int
}

type Monitor struct {
	sampleMu       sync.Mutex
	mu             sync.RWMutex
	rootPID        int
	interval       time.Duration
	window         time.Duration
	source         ProcessSource
	gpuProbe       GPUProbe
	localTaskRoots func() []int
	current        *Snapshot
	history        []Sample
	previousCPU    map[int]int64
	previousGPU    uint64
	gpuReady       bool
	lastSampleAt   time.Time
	cancel         context.CancelFunc
}

func New(opts Options) *Monitor {
	if opts.RootPID <= 0 {
		opts.RootPID = os.Getpid()
	}
	if opts.Interval <= 0 {
		opts.Interval = 2 * time.Second
	}
	if opts.HistoryWindow <= 0 {
		opts.HistoryWindow = 5 * time.Minute
	}
	source := opts.Source
	if source == nil {
		source = platformProcessSource(opts.RootPID)
	}
	gpuProbe := opts.GPUProbe
	if gpuProbe == nil {
		gpuProbe = platformGPUProbe(opts.RootPID)
	}
	return &Monitor{rootPID: opts.RootPID, interval: opts.Interval, window: opts.HistoryWindow, source: source, gpuProbe: gpuProbe, localTaskRoots: opts.LocalTaskRoots}
}

// Start samples in the background until ctx is cancelled. Calling Start more
// than once stops the previous sampler first.
func (m *Monitor) Start(ctx context.Context) {
	m.Stop()
	runCtx, cancel := context.WithCancel(ctx)
	m.mu.Lock()
	m.cancel = cancel
	interval := m.interval
	m.mu.Unlock()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		_, _ = m.Sample(runCtx)
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				_, _ = m.Sample(runCtx)
			}
		}
	}()
}

func (m *Monitor) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Monitor) Sample(ctx context.Context) (Snapshot, error) {
	m.sampleMu.Lock()
	defer m.sampleMu.Unlock()
	rows, err := m.source(ctx)
	now := time.Now()
	if err != nil {
		return Snapshot{}, err
	}
	var localRoots []int
	if m.localTaskRoots != nil {
		localRoots = m.localTaskRoots()
	}
	rows = assignLocalTasks(rows, m.rootPID, localRoots)
	measured := make([]Process, 0, len(rows))
	for _, p := range rows {
		if !p.metricsUnavailable {
			measured = append(measured, p)
		}
	}
	rows = measured
	m.mu.RLock()
	interval := m.interval
	m.mu.RUnlock()
	ready := false
	hasCPUTime := false
	prev := make(map[int]int64)
	if m.previousCPU == nil {
		m.previousCPU = make(map[int]int64)
	}
	for i := range rows {
		if rows[i].CPUTimeAvailable {
			hasCPUTime = true
			rows[i].CPUPercent = 0
			rows[i].CPUReady = false
		}
	}
	if hasCPUTime && !m.lastSampleAt.IsZero() && now.After(m.lastSampleAt) {
		elapsed := now.Sub(m.lastSampleAt)
		ready = true
		for i := range rows {
			p := &rows[i]
			if !p.CPUTimeAvailable {
				continue
			}
			last, exists := m.previousCPU[p.PID]
			if !exists || p.CPUTimeNS < last {
				p.CPUPercent = 0
				p.CPUReady = false
				ready = false
				continue
			}
			p.CPUPercent = float64(p.CPUTimeNS-last) / float64(elapsed.Nanoseconds()) * 100
			p.CPUReady = true
		}
	}
	ready = ready && hasCPUTime
	for _, p := range rows {
		if p.CPUTimeAvailable {
			prev[p.PID] = p.CPUTimeNS
		}
	}
	m.previousCPU = prev
	previousSampleAt := m.lastSampleAt
	m.lastSampleAt = now
	snap := buildSnapshot(m.rootPID, rows, now, runtime.GOOS)
	snap.IntervalMS = interval.Milliseconds()
	snap.CPUReady = ready
	if m.gpuProbe != nil {
		gpuNS, gpuErr := m.gpuProbe(ctx)
		if gpuErr != nil {
			snap.GPU.Status = GPUUnavailable
			snap.GPU.Detail = gpuErr.Error()
			snap.Capabilities.DirectGPU = false
			snap.Capabilities.Reason = gpuErr.Error()
		} else {
			snap.GPU.Status = GPUAvailable
			snap.GPU.Detail = "macOS application resource coalition"
			snap.Capabilities.DirectGPU = true
			m.mu.RLock()
			previousGPU, gpuReady := m.previousGPU, m.gpuReady
			m.mu.RUnlock()
			if gpuReady && gpuNS >= previousGPU && !previousSampleAt.IsZero() {
				elapsed := now.Sub(previousSampleAt)
				gpuMS := float64(gpuNS-previousGPU) / 1e6
				gpuPercent := float64(gpuNS-previousGPU) / float64(elapsed.Nanoseconds()) * 100
				snap.GPU.DirectTimeMS = &gpuMS
				snap.GPU.DirectPercent = &gpuPercent
				snap.Summary.DirectGPUTimeMS = &gpuMS
				snap.Summary.DirectGPUPercent = &gpuPercent
			}
			m.mu.Lock()
			m.previousGPU, m.gpuReady = gpuNS, true
			m.mu.Unlock()
		}
	}
	m.mu.Lock()
	m.history = append(m.history, Sample{At: now, CPUPercent: snap.Summary.CPUPercent, RSSBytes: snap.Summary.RSSBytes, GPUTimeMS: snap.GPU.DirectTimeMS})
	cutoff := now.Add(-m.window)
	first := 0
	for first < len(m.history) && m.history[first].At.Before(cutoff) {
		first++
	}
	if first > 0 {
		m.history = append([]Sample(nil), m.history[first:]...)
	}
	snap.History = append([]Sample(nil), m.history...)
	m.current = &snap
	m.mu.Unlock()
	return snap, nil
}

func (m *Monitor) Snapshot(ctx context.Context) (Snapshot, error) {
	m.mu.RLock()
	cur := m.current
	m.mu.RUnlock()
	if cur != nil {
		out := cloneSnapshot(*cur)
		return out, nil
	}
	return m.Sample(ctx)
}

func (m *Monitor) History() []Sample {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]Sample(nil), m.history...)
}

func (m *Monitor) SetInterval(d time.Duration) error {
	if d < time.Second || d > time.Minute {
		return fmt.Errorf("sampling interval must be between 1s and 1m")
	}
	m.mu.Lock()
	m.interval = d
	m.mu.Unlock()
	return nil
}

func cloneSnapshot(in Snapshot) Snapshot {
	in.Processes = append([]Process(nil), in.Processes...)
	in.History = append([]Sample(nil), in.History...)
	return in
}

func buildSnapshot(rootPID int, rows []Process, now time.Time, platform string) Snapshot {
	sort.Slice(rows, func(i, j int) bool { return rows[i].PID < rows[j].PID })
	appCPU, appRSS, taskCPU, taskRSS := 0.0, int64(0), 0.0, int64(0)
	count := 0
	for _, p := range rows {
		if p.AppOwned {
			appCPU += p.CPUPercent
			appRSS += p.RSSBytes
			count++
		} else if p.Role == "local-task" {
			taskCPU += p.CPUPercent
			taskRSS += p.RSSBytes
		}
	}
	gpuStatus, detail := gpuCapability(platform)
	return Snapshot{Platform: platform, SampledAt: now, IntervalMS: 0, Processes: rows,
		Summary: Summary{CPUPercent: appCPU, RSSBytes: appRSS, ProcessCount: count, LocalTaskCPUPercent: taskCPU, LocalTaskRSSBytes: taskRSS, CombinedCPUPercent: appCPU + taskCPU, CombinedRSSBytes: appRSS + taskRSS},
		GPU:     GPU{Status: gpuStatus, Detail: detail}, Capabilities: Capabilities{ProcessTree: len(rows) > 0, DirectGPU: gpuStatus == GPUAvailable, SystemGPU: false, Reason: detail}}
}

func gpuCapability(platform string) (GPUStatus, string) {
	switch platform {
	case "darwin":
		return GPUUnsupported, "macOS direct GPU coalition timing is unavailable on this system"
	default:
		return GPUUnsupported, "direct GPU timing is not supported on this platform"
	}
}

func classify(name, command string, pid, rootPID int) string {
	if pid == rootPID {
		return "go-main"
	}
	// The executable identifies a helper; arbitrary command arguments and
	// directory names (for example "build" or "network-test") do not.
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	switch strings.TrimSuffix(base, ".exe") {
	case "com.apple.webkit.gpu", "webkitgpuprocess":
		return "gpu"
	case "com.apple.webkit.networking", "webkitnetworkprocess":
		return "network"
	case "com.apple.webkit.webcontent", "com.apple.webkit.webcontent.development", "webkitwebprocess", "webkit":
		return "webkit-renderer"
	case "com.apple.appkit.xpc.openandsavepanelservice", "com.apple.appkit.xpc.colorpanelservice", "com.apple.appkit.xpc.fontpanelservice", "com.apple.viewbridgeauxiliaryservice":
		return "system-ui-helper"
	default:
		return "app-helper"
	}
}

func descendants(rows []Process, roots []int) map[int]bool {
	children := make(map[int][]int)
	for _, p := range rows {
		children[p.ParentPID] = append(children[p.ParentPID], p.PID)
	}
	owned := make(map[int]bool)
	queue := make([]int, 0, len(roots))
	for _, root := range roots {
		if root > 0 && !owned[root] {
			owned[root] = true
			queue = append(queue, root)
		}
	}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, child := range children[parent] {
			if !owned[child] {
				owned[child] = true
				queue = append(queue, child)
			}
		}
	}
	return owned
}

func normalizeRows(rows []Process, rootPID int) []Process {
	return selectOwnedRows(rows, rootPID, nil)
}

// sameCoalition must only be supplied when the root has its own coalition.
// Development launches can inherit an editor/terminal coalition, which is not
// evidence that the other processes in it belong to this application.
func selectOwnedRows(rows []Process, rootPID int, sameCoalition func(int) bool) []Process {
	owned := descendants(rows, []int{rootPID})
	out := make([]Process, 0, len(rows))
	for _, p := range rows {
		p.Role = classify(p.Name, p.Command, p.PID, rootPID)
		if !owned[p.PID] && (sameCoalition == nil || p.Role == "app-helper" || !sameCoalition(p.PID)) {
			continue
		}
		p.AppOwned = true
		out = append(out, p)
	}
	return out
}

func assignLocalTasks(rows []Process, rootPID int, roots []int) []Process {
	tasks := descendants(rows, roots)
	for i := range rows {
		p := &rows[i]
		if p.PID != rootPID && tasks[p.PID] {
			p.Role, p.AppOwned = "local-task", false
		} else if p.Role == "local-task" {
			// Reused source slices must not retain the role of a closed session.
			p.Role, p.AppOwned = classify(p.Name, p.Command, p.PID, rootPID), true
		}
	}
	return rows
}

func excludeProcess(rows []Process, pid int) []Process {
	out := rows[:0]
	for _, p := range rows {
		if p.PID != pid {
			out = append(out, p)
		}
	}
	return out
}

// A shared launcher coalition cannot attribute resources to one application.
// Treat lookup failures conservatively instead of admitting unrelated helpers.
func dedicatedCoalition(rootPID, parentPID int, lookup func(int) (uint64, bool)) (uint64, bool) {
	root, ok := lookup(rootPID)
	if !ok || root == 0 || parentPID <= 0 {
		return 0, false
	}
	parent, ok := lookup(parentPID)
	if !ok || parent == 0 || root == parent {
		return 0, false
	}
	return root, true
}

// parseProcessRows parses four numeric ps columns followed by an unbounded
// executable-path column. The final column can contain spaces.
func parseProcessRows(output string, rootPID int) ([]Process, error) {
	rows, err := parseProcessRowsRaw(output, rootPID)
	if err != nil {
		return nil, err
	}
	return normalizeRows(rows, rootPID), nil
}

func parseProcessRowsRaw(output string, rootPID int) ([]Process, error) {
	var rows []Process
	for _, line := range strings.Split(output, "\n") {
		var fields [4]string
		name := strings.TrimSpace(line)
		valid := true
		for i := range fields {
			end := strings.IndexFunc(name, unicode.IsSpace)
			if end < 0 {
				valid = false
				break
			}
			fields[i] = name[:end]
			name = strings.TrimLeftFunc(name[end:], unicode.IsSpace)
		}
		if !valid || name == "" {
			continue
		}
		pid, e1 := strconv.Atoi(fields[0])
		ppid, e2 := strconv.Atoi(fields[1])
		cpu, e3 := strconv.ParseFloat(fields[2], 64)
		rss, e4 := strconv.ParseInt(fields[3], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			continue
		}
		rows = append(rows, Process{PID: pid, ParentPID: ppid, Name: name, CPUPercent: cpu, RSSBytes: rss * 1024, Role: classify(name, "", pid, rootPID)})
	}
	if len(rows) == 0 {
		return nil, errors.New("no process rows returned")
	}
	return rows, nil
}
