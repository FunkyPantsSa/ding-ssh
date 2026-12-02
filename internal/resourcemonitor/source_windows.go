//go:build windows

package resourcemonitor

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getProcessMemoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

// PROCESS_MEMORY_COUNTERS uses pointer-sized SIZE_T fields on 32-bit and 64-bit
// Windows. WorkingSetSize is the resident-memory equivalent of RSS.
type processMemoryCounters struct {
	size, pageFaultCount                     uint32
	peakWorkingSet, workingSet               uintptr
	quotaPeakPagedPool, quotaPagedPool       uintptr
	quotaPeakNonPagedPool, quotaNonPagedPool uintptr
	pagefileUsage, peakPagefileUsage         uintptr
}

func platformProcessSource(rootPID int) ProcessSource {
	return func(ctx context.Context) ([]Process, error) {
		if rootPID <= 0 {
			return nil, fmt.Errorf("root process PID must be positive: %d", rootPID)
		}
		rows, err := windowsProcessRows(ctx)
		if err != nil {
			return nil, err
		}
		rootFound := false
		for _, p := range rows {
			if p.PID == rootPID {
				rootFound = true
				break
			}
		}
		if !rootFound {
			return nil, fmt.Errorf("root process %d was not found in the process snapshot", rootPID)
		}
		// Preserve all parent links until ownership is known, then open only
		// application processes. Protected system processes are irrelevant.
		rows = normalizeRows(rows, rootPID)
		for i := range rows {
			p := &rows[i]
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := readWindowsProcessUsage(p); err != nil {
				if p.PID == rootPID {
					return nil, fmt.Errorf("read root process %d: %w", rootPID, err)
				}
				// Preserve ancestry for local-task attribution. The monitor
				// removes this row before publishing metrics or computing totals.
				p.metricsUnavailable = true
			}
		}
		return rows, nil
	}
}

func windowsProcessRows(ctx context.Context) ([]Process, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot: %w", err)
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var rows []Process
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows = append(rows, Process{
			PID:       int(entry.ProcessID),
			ParentPID: int(entry.ParentProcessID),
			Name:      windows.UTF16ToString(entry.ExeFile[:]),
		})
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, fmt.Errorf("enumerate process snapshot: %w", err)
	}
	return rows, nil
}

func readWindowsProcessUsage(p *Process) error {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(p.PID))
	if err != nil {
		return fmt.Errorf("OpenProcess: %w", err)
	}
	defer windows.CloseHandle(process)

	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(process, &created, &exited, &kernel, &user); err != nil {
		return fmt.Errorf("GetProcessTimes: %w", err)
	}
	var memory processMemoryCounters
	memory.size = uint32(unsafe.Sizeof(memory))
	result, _, err := getProcessMemoryInfo.Call(uintptr(process), uintptr(unsafe.Pointer(&memory)), uintptr(memory.size))
	if result == 0 {
		if err == windows.ERROR_SUCCESS {
			err = windows.ERROR_GEN_FAILURE
		}
		return fmt.Errorf("GetProcessMemoryInfo: %w", err)
	}
	// CPU FILETIMEs are cumulative 100-nanosecond durations, not timestamps.
	kernelTicks := uint64(kernel.HighDateTime)<<32 | uint64(kernel.LowDateTime)
	userTicks := uint64(user.HighDateTime)<<32 | uint64(user.LowDateTime)
	p.CPUTimeNS = int64((kernelTicks + userTicks) * 100)
	p.CPUTimeAvailable = true
	p.RSSBytes = int64(memory.workingSet)
	return nil
}
