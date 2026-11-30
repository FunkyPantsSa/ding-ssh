//go:build !windows

package resourcemonitor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPlatformProcessSourcePreservesRealExecutableName(t *testing.T) {
	sleepPath, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(sleepPath)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "a very long executable directory with spaces")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ding-ssh")
	if err := os.WriteFile(path, binary, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	rows, err := platformProcessSource(cmd.Process.Pid)(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range rows {
		if p.PID != cmd.Process.Pid {
			continue
		}
		if filepath.Base(p.Name) != "ding-ssh" {
			t.Fatalf("real executable name truncated: %q", p.Name)
		}
		if runtime.GOOS == "darwin" && filepath.Clean(p.Name) != filepath.Clean(path) {
			t.Fatalf("real macOS executable path=%q, want %q", p.Name, path)
		}
		if p.Role != "go-main" {
			t.Fatalf("root process misidentified: %+v", p)
		}
		return
	}
	t.Fatalf("root process %d not returned: %+v", cmd.Process.Pid, rows)
}
