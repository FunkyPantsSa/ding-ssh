package resourcemonitor

import (
	"context"
	"testing"
	"time"
)

func TestParseProcessRowsAndTree(t *testing.T) {
	rows, err := parseProcessRows("10 1 1.5 1000 /app/main\n11 10 2.0 500 WebKit\n12 11 4.0 250 sh\n99 1 20.0 900 other\n", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows=%d, want 3 descendants of root", len(rows))
	}
	if !rows[0].AppOwned || rows[0].Role != "go-main" {
		t.Fatalf("root=%+v", rows[0])
	}
	if rows[1].Role != "webkit-renderer" || !rows[1].AppOwned {
		t.Fatalf("webkit=%+v", rows[1])
	}
	if rows[2].Role != "app-helper" || !rows[2].AppOwned {
		t.Fatalf("unidentified descendant=%+v", rows[2])
	}
}

func TestParseProcessRowsPreservesLongExecutablePathsWithSpaces(t *testing.T) {
	const rootPath = "/Users/example/Projects/very long application directory/ding-ssh.app/Contents/MacOS/ding-ssh"
	const helperPath = "/Library/Application Support/long  directory/WebKit.framework/Versions/A/XPCServices/com.apple.WebKit.GPU.xpc/Contents/MacOS/com.apple.WebKit.GPU"
	rows, err := parseProcessRowsRaw("  10    1  1.5  1024 "+rootPath+"\n\t11\t10\t2.5\t512\t"+helperPath+"\n12 10 0.0 1\ninvalid process row\n", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Name != rootPath || rows[1].Name != helperPath {
		t.Fatalf("executable paths were truncated or split: %+v", rows)
	}
	if rows[0].Role != "go-main" || rows[1].Role != "gpu" || rows[1].RSSBytes != 512*1024 {
		t.Fatalf("incorrect parsed identity or metrics: %+v", rows)
	}
	if rows[0].Command != "" || rows[1].Command != "" {
		t.Fatal("process sampling must not expose shell command arguments")
	}
}

func TestClassifyUsesExecutableIdentityInsteadOfCommandSubstrings(t *testing.T) {
	for _, tc := range []struct{ name, command, want string }{
		{"/project/build/node_modules/@esbuild/darwin-arm64/bin/esbuild", "esbuild --service", "app-helper"},
		{"/usr/local/bin/node", "node ui/network-gpu-tests.js", "app-helper"},
		{"/bin/zsh", "zsh -c theme-ui-build", "app-helper"},
		{"/System/com.apple.WebKit.WebContent", "WebContent", "webkit-renderer"},
		{"/System/com.apple.WebKit.GPU", "com.apple.WebKit.GPU", "gpu"},
		{"/System/com.apple.WebKit.Networking", "Networking", "network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := classify(tc.name, tc.command, 11, 10); got != tc.want {
				t.Fatalf("classify(%q, %q)=%s, want %s", tc.name, tc.command, got, tc.want)
			}
		})
	}
}

func TestOwnedRowsExcludeUnrelatedProcessesAndConstrainCoalitionHelpers(t *testing.T) {
	rows := []Process{
		{PID: 10, ParentPID: 1, Name: "ding-ssh"},
		{PID: 11, ParentPID: 10, Name: "unknown-helper"},
		{PID: 20, ParentPID: 1, Name: "com.apple.WebKit.WebContent"},
		{PID: 21, ParentPID: 1, Name: "com.apple.WebKit.GPU"},
		{PID: 22, ParentPID: 1, Name: "/project/frontend/node_modules/@esbuild/bin/esbuild"},
		{PID: 23, ParentPID: 1, Name: "node", Command: "vite ui build"},
	}
	if got := normalizeRows(rows, 10); len(got) != 2 || got[1].Role != "app-helper" {
		t.Fatalf("subtree admitted unrelated processes: %+v", got)
	}
	got := selectOwnedRows(rows, 10, func(pid int) bool { return pid != 21 })
	if len(got) != 3 || got[2].PID != 20 {
		t.Fatalf("coalition helpers must be recognized and match the root coalition: %+v", got)
	}
}

func TestDedicatedCoalitionRejectsInheritedAndUnknownLauncherScopes(t *testing.T) {
	for _, tc := range []struct {
		name string
		ids  map[int]uint64
		want bool
	}{
		{"dedicated application", map[int]uint64{10: 100, 1: 1}, true},
		{"inherited development launcher", map[int]uint64{10: 100, 1: 100}, false},
		{"unknown parent", map[int]uint64{10: 100}, false},
		{"unknown root", map[int]uint64{1: 1}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got := dedicatedCoalition(10, 1, func(pid int) (uint64, bool) { id, ok := tc.ids[pid]; return id, ok })
			if got != tc.want {
				t.Fatalf("dedicated=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestMonitorLocalTasksFollowOnlyActiveTerminalRoots(t *testing.T) {
	rows := []Process{
		{PID: 10, ParentPID: 1, Name: "ding-ssh", Role: "go-main", AppOwned: true, CPUPercent: 1, RSSBytes: 100},
		{PID: 11, ParentPID: 10, Name: "unknown-helper", Role: "app-helper", AppOwned: true, CPUPercent: 2, RSSBytes: 200},
		{PID: 20, ParentPID: 10, Name: "bash", Role: "app-helper", AppOwned: true, CPUPercent: 3, RSSBytes: 300},
		{PID: 21, ParentPID: 20, Name: "node", Command: "network-ui-test.js", Role: "app-helper", AppOwned: true, CPUPercent: 4, RSSBytes: 400},
		{PID: 22, ParentPID: 21, Name: "com.apple.WebKit.GPU", Role: "gpu", AppOwned: true, CPUPercent: 5, RSSBytes: 500},
	}
	active := []int{20}
	m := New(Options{RootPID: 10,
		Source:         func(context.Context) ([]Process, error) { return rows, nil },
		LocalTaskRoots: func() []int { return active },
	})
	snapshot, err := m.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Summary.ProcessCount != 2 || snapshot.Summary.CPUPercent != 3 || snapshot.Summary.RSSBytes != 300 || snapshot.Summary.LocalTaskCPUPercent != 12 || snapshot.Summary.LocalTaskRSSBytes != 1200 {
		t.Fatalf("incorrect application/task totals: %+v", snapshot.Summary)
	}
	for _, p := range snapshot.Processes {
		if p.PID >= 20 && (p.Role != "local-task" || p.AppOwned) {
			t.Fatalf("terminal descendant not recognized: %+v", p)
		}
	}
	active = nil // Closed session, including a briefly surviving child tree.
	snapshot, err = m.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Summary.LocalTaskCPUPercent != 0 || snapshot.Summary.LocalTaskRSSBytes != 0 {
		t.Fatalf("closed terminal still counted: %+v", snapshot.Summary)
	}
	for _, p := range snapshot.Processes {
		if p.Role == "local-task" {
			t.Fatalf("stale task role after terminal closed: %+v", p)
		}
	}
}

func TestSamplerExcludesOnlyItsOwnPSProcess(t *testing.T) {
	rows := []Process{{PID: 10, ParentPID: 1, Name: "ding-ssh"}, {PID: 11, ParentPID: 10, Name: "ps"}, {PID: 20, ParentPID: 10, Name: "bash"}, {PID: 21, ParentPID: 20, Name: "ps"}}
	got := normalizeRows(excludeProcess(rows, 11), 10)
	if len(got) != 3 || got[2].PID != 21 {
		t.Fatalf("sampler should exclude its ps while preserving terminal ps: %+v", got)
	}
}

func TestMonitorKeepsTaskAncestryThroughUnreadableProcesses(t *testing.T) {
	rows := []Process{
		{PID: 10, ParentPID: 1, Role: "go-main", AppOwned: true, CPUPercent: 1, RSSBytes: 100},
		{PID: 20, ParentPID: 10, Role: "app-helper", AppOwned: true, CPUPercent: 2, RSSBytes: 200},
		{PID: 21, ParentPID: 20, Role: "app-helper", AppOwned: true, metricsUnavailable: true},
		{PID: 22, ParentPID: 21, Role: "app-helper", AppOwned: true, CPUPercent: 4, RSSBytes: 400},
	}
	m := New(Options{
		RootPID:        10,
		Source:         func(context.Context) ([]Process, error) { return rows, nil },
		LocalTaskRoots: func() []int { return []int{20} },
	})
	for range 2 {
		snapshot, err := m.Sample(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Processes) != 3 {
			t.Fatalf("unreadable process was published: %+v", snapshot.Processes)
		}
		if snapshot.Summary.ProcessCount != 1 || snapshot.Summary.CPUPercent != 1 || snapshot.Summary.RSSBytes != 100 ||
			snapshot.Summary.LocalTaskCPUPercent != 6 || snapshot.Summary.LocalTaskRSSBytes != 600 ||
			snapshot.Summary.CombinedCPUPercent != 7 || snapshot.Summary.CombinedRSSBytes != 700 {
			t.Fatalf("unreadable ancestor changed task attribution: %+v", snapshot.Summary)
		}
		for _, p := range snapshot.Processes {
			if p.PID == 21 {
				t.Fatalf("unreadable process was published: %+v", p)
			}
			if p.PID == 22 && (p.Role != "local-task" || p.AppOwned) {
				t.Fatalf("readable descendant lost task attribution: %+v", p)
			}
		}
	}
}

func TestMonitorHistoryBounded(t *testing.T) {
	now := time.Now()
	source := func(context.Context) ([]Process, error) {
		return []Process{{PID: 1, Role: "go-main", AppOwned: true, CPUPercent: 1, RSSBytes: 100}}, nil
	}
	m := New(Options{RootPID: 1, Source: source, HistoryWindow: time.Millisecond})
	if _, err := m.Sample(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err := m.Sample(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(m.History()) == 0 {
		t.Fatal("history unexpectedly empty")
	}
	_ = now
}

func TestMonitorUsesIntervalCPUTimeWhenAvailable(t *testing.T) {
	rootPID := 42
	sample := 0
	source := func(context.Context) ([]Process, error) {
		sample++
		cpu := int64(1_000_000_000)
		if sample > 1 {
			cpu += 10_000_000
		}
		return []Process{{
			PID: rootPID, Role: "go-main", AppOwned: true,
			CPUPercent: 75, CPUTimeNS: cpu, CPUTimeAvailable: true,
		}}, nil
	}
	m := New(Options{RootPID: rootPID, Source: source})
	first, err := m.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.CPUReady || first.Processes[0].CPUPercent != 0 {
		t.Fatalf("first sample should wait for an interval: %+v", first)
	}
	time.Sleep(100 * time.Millisecond)
	second, err := m.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !second.CPUReady {
		t.Fatalf("second sample did not become ready: %+v", second)
	}
	if got := second.Processes[0].CPUPercent; got < 5 || got > 15 {
		t.Fatalf("interval cpu percent=%f, want near 10%%", got)
	}
	if second.IntervalMS != 2000 {
		t.Fatalf("intervalMs=%d, want 2000", second.IntervalMS)
	}
}

func TestMonitorKeepsMeasuredZeroGPUDistinctFromUnsupported(t *testing.T) {
	rootPID := 77
	gpuSample := 0
	m := New(Options{
		RootPID: rootPID,
		Source: func(context.Context) ([]Process, error) {
			return []Process{{PID: rootPID, Role: "go-main", AppOwned: true, CPUPercent: 1, RSSBytes: 1}}, nil
		},
		GPUProbe: func(context.Context) (uint64, error) {
			gpuSample++
			return uint64(gpuSample-1) * 2_000_000, nil
		},
	})
	first, err := m.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.GPU.Status != GPUAvailable || first.GPU.DirectTimeMS != nil {
		t.Fatalf("first GPU sample=%+v, want available and waiting", first.GPU)
	}
	time.Sleep(10 * time.Millisecond)
	second, err := m.Sample(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second.GPU.Status != GPUAvailable || second.GPU.DirectTimeMS == nil || *second.GPU.DirectTimeMS != 2 {
		t.Fatalf("second GPU sample=%+v, want measured 2ms", second.GPU)
	}
}
