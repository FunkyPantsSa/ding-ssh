package apphost

import (
	"context"
	"os"
	"runtime"
	"testing"
	"time"

	"ding-ssh/internal/localterm"
	"ding-ssh/internal/resourcemonitor"
)

func testPerformanceApp() *App {
	a := NewApp(DebugBoot{})
	a.resourceMonitor = resourcemonitor.New(resourcemonitor.Options{
		RootPID: os.Getpid(),
		Source: func(context.Context) ([]resourcemonitor.Process, error) {
			return []resourcemonitor.Process{{
				PID: os.Getpid(), Role: "go-main", AppOwned: true, CPUPercent: 12.5, RSSBytes: 1024,
			}}, nil
		},
	})
	return a
}

func TestGetPerformanceSnapshotUsesFrontendShapeAndBackendMetrics(t *testing.T) {
	a := testPerformanceApp()
	snapshot := a.GetPerformanceSnapshot()
	if snapshot["supported"] != true {
		t.Fatalf("supported=%v, want true", snapshot["supported"])
	}
	if snapshot["scope"] != "application" {
		t.Fatalf("scope=%v, want application", snapshot["scope"])
	}
	summary, ok := snapshot["summary"].(map[string]any)
	if !ok || summary["cpuPercent"] != 12.5 || summary["rssBytes"] != int64(1024) {
		t.Fatalf("summary=%v", snapshot["summary"])
	}
	backend, ok := snapshot["backend"].(map[string]any)
	if !ok || backend["heapBytes"] == nil || backend["goroutines"] == nil || backend["gcCount"] == nil || backend["uptimeSec"] == nil || backend["processPeakRSSBytes"] == nil {
		t.Fatalf("backend runtime metrics missing: %v", snapshot["backend"])
	}
	if gpu, ok := snapshot["gpu"].(resourcemonitor.GPU); !ok || gpu.Status == "" {
		t.Fatalf("gpu capability missing: %v", snapshot["gpu"])
	}
	if snapshot["sampledAt"] == nil {
		t.Fatal("sampledAt missing")
	}
}

func TestWebPerformanceSnapshotIdentifiesServerScope(t *testing.T) {
	a := testPerformanceApp()
	NewWebFacade(a, false)
	if got := a.GetPerformanceSnapshot()["scope"]; got != "server" {
		t.Fatalf("scope=%v, want server", got)
	}
}

func TestSetPerformanceMonitoringValidatesInterval(t *testing.T) {
	a := testPerformanceApp()
	if err := a.SetPerformanceMonitoring(false, 500, false); err == nil {
		t.Fatal("expected invalid interval error")
	}
	if err := a.SetPerformanceMonitoring(false, 1000, false); err != nil {
		t.Fatalf("valid interval rejected: %v", err)
	}
	if a.performanceEnabled || a.performanceBackground {
		t.Fatal("disabled sampler state changed unexpectedly")
	}
	if got := a.performanceSampler(); got == nil {
		t.Fatal("sampler missing")
	}
}

func TestPerformanceSamplerUsesLiveLocalTerminalRoots(t *testing.T) {
	shell := "bash"
	if runtime.GOOS == "windows" {
		shell = "cmd"
	}
	t.Setenv("HOME", t.TempDir())
	a := NewApp(DebugBoot{})
	a.local = localterm.NewManager(func(string, interface{}) {})
	t.Cleanup(a.local.CloseAll)
	monitor := a.performanceSampler()
	t.Cleanup(monitor.Stop)
	if err := a.local.Connect("performance-attribution", shell, 80, 24); err != nil {
		t.Fatal(err)
	}
	roots := a.local.RootPIDs()
	if len(roots) != 1 {
		t.Fatalf("expected one live terminal root, got %v", roots)
	}
	// CreateProcess may return before the Windows shell has initialized its
	// working set. Wait for measurable usage before asserting the totals.
	deadline := time.Now().Add(10 * time.Second)
	for {
		snapshot, err := monitor.Sample(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range snapshot.Processes {
			if p.PID == roots[0] {
				found = true
				if p.Role != "local-task" || p.AppOwned {
					t.Fatalf("live terminal shell attributed to application: %+v", p)
				}
			}
			if p.Name == "/bin/ps" || p.Name == "ps" {
				t.Fatalf("sampler included its own ps process: %+v", p)
			}
		}
		if found && snapshot.Summary.LocalTaskRSSBytes > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("live terminal did not become measurable: %+v", snapshot)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := a.local.Disconnect("performance-attribution"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := monitor.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Summary.LocalTaskRSSBytes != 0 || snapshot.Summary.LocalTaskCPUPercent != 0 {
		t.Fatalf("closed terminal still counted: %+v", snapshot.Summary)
	}
}
