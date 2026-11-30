//go:build !windows

package resourcemonitor

import (
	"context"
	"fmt"
	"os/exec"
)

func psProcessSource(rootPID int) ProcessSource {
	return func(ctx context.Context) ([]Process, error) {
		// The final command column has no fixed width. -ww prevents terminal
		// width truncation, and keeping only comm preserves executable paths
		// containing spaces without exposing terminal command arguments.
		cmd := exec.CommandContext(ctx, "ps", "-ww", "-axo", "pid=,ppid=,pcpu=,rss=,comm=")
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("ps: %w", err)
		}
		rows, err := parseProcessRowsRaw(string(out), rootPID)
		if err != nil {
			return nil, err
		}
		// ps sees itself in its own output; it is sampling overhead, not an
		// application helper or an interactive terminal command.
		rows = excludeProcess(rows, cmd.Process.Pid)
		return normalizeRows(rows, rootPID), nil
	}
}
