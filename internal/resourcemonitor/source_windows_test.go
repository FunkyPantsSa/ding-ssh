//go:build windows

package resourcemonitor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsProcessSamplingHelper(t *testing.T) {
	if os.Getenv("DING_SSH_RESOURCE_MONITOR_HELPER") != "1" {
		return
	}
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func startWindowsSamplingChild(t *testing.T) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestWindowsProcessSamplingHelper$")
	cmd.Env = append(os.Environ(), "DING_SSH_RESOURCE_MONITOR_HELPER=1")
	cmd.Stderr = os.Stderr
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = input.Close() })
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	scanner := bufio.NewScanner(output)
	if !scanner.Scan() || scanner.Text() != "ready" {
		t.Fatalf("child did not become ready: output=%q, error=%v", scanner.Text(), scanner.Err())
	}
	return cmd
}

func TestWindowsProcessSourceIncludesCurrentProcessAndChild(t *testing.T) {
	child := startWindowsSamplingChild(t)
	rows, err := platformProcessSource(os.Getpid())(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rootFound, childFound := false, false
	for _, p := range rows {
		if !p.AppOwned || !p.CPUTimeAvailable || p.RSSBytes <= 0 || p.Command != "" {
			t.Fatalf("incorrect process metrics or command arguments exposed: %+v", p)
		}
		switch p.PID {
		case os.Getpid():
			rootFound = true
			if p.Role != "go-main" || !strings.EqualFold(p.Name, filepath.Base(executable)) {
				t.Fatalf("root identity=%+v", p)
			}
		case child.Process.Pid:
			childFound = true
			if p.ParentPID != os.Getpid() || p.Role != "app-helper" {
				t.Fatalf("child identity=%+v", p)
			}
		}
	}
	if !rootFound || !childFound {
		t.Fatalf("root or child missing from process tree: %+v", rows)
	}

	rows, err = platformProcessSource(child.Process.Pid)(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].PID != child.Process.Pid || rows[0].Role != "go-main" {
		t.Fatalf("child subtree included unrelated processes: %+v", rows)
	}

	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	if _, err := platformProcessSource(os.Getpid())(t.Context()); err != nil {
		t.Fatalf("exited child prevented sampling the parent: %v", err)
	}
	if _, err := platformProcessSource(child.Process.Pid)(t.Context()); err == nil {
		t.Fatal("exited root process should fail sampling")
	}
}

func TestWindowsProcessSourceHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := platformProcessSource(os.Getpid())(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("sampling canceled context: %v", err)
	}
}

func TestWindowsProcessSourceRejectsMissingRoot(t *testing.T) {
	if _, err := platformProcessSource(0)(t.Context()); err == nil {
		t.Fatal("missing root process should fail sampling")
	}
}

func TestWindowsMonitorUsesNativeProcessMetrics(t *testing.T) {
	monitor := New(Options{RootPID: os.Getpid()})
	first, err := monitor.Sample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !first.Capabilities.ProcessTree || first.CPUReady || first.Summary.RSSBytes <= 0 || first.Summary.ProcessCount < 1 {
		t.Fatalf("first native snapshot=%+v", first)
	}
	time.Sleep(10 * time.Millisecond)
	second, err := monitor.Sample(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !second.CPUReady || len(second.History) != 2 {
		t.Fatalf("native CPU sampling did not become ready: %+v", second)
	}
	if second.GPU.Status != GPUUnsupported || second.GPU.DirectTimeMS != nil {
		t.Fatalf("unexpected Windows GPU capability: %+v", second.GPU)
	}
}
