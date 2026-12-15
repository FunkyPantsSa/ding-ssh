//go:build darwin && cgo

package resourcemonitor

/*
#cgo LDFLAGS: -lproc
#cgo CFLAGS: -D_DARWIN_C_SOURCE
#include <libproc.h>
#include <errno.h>
#include <mach/mach.h>
#include <mach/mach_time.h>
#include <stdint.h>
#include <stddef.h>
#include <sys/resource.h>

#define DING_PROC_PIDCOALITIONINFO 20
#define DING_COALITION_TYPE_RESOURCE 0

struct ding_proc_pidcoalitioninfo {
	uint64_t coalition_id[2];
	uint64_t reserved1;
	uint64_t reserved2;
	uint64_t reserved3;
};

struct ding_coalition_resource_usage {
	uint64_t tasks_started, tasks_exited, time_nonempty, cpu_time;
	uint64_t interrupt_wakeups, platform_idle_wakeups, bytesread, byteswritten;
	uint64_t gpu_time, cpu_time_billed_to_me, cpu_time_billed_to_others, energy;
	uint64_t logical_immediate_writes, logical_deferred_writes, logical_invalidated_writes, logical_metadata_writes;
	uint64_t logical_immediate_writes_to_external, logical_deferred_writes_to_external;
	uint64_t logical_invalidated_writes_to_external, logical_metadata_writes_to_external;
	uint64_t energy_billed_to_me, energy_billed_to_others, cpu_ptime, cpu_time_eqos_len;
	uint64_t cpu_time_eqos[7];
	uint64_t cpu_instructions, cpu_cycles, fs_metadata_writes, pm_writes;
	uint64_t cpu_pinstructions, cpu_pcycles, conclave_mem;
};

static int ding_ssh_process_metrics(int pid, uint64_t *cpu_ns, uint64_t *rss_bytes) {
	struct rusage_info_v4 usage;
	if (proc_pid_rusage(pid, RUSAGE_INFO_V4, (rusage_info_t)&usage) != 0) {
		return -1;
	}
	mach_timebase_info_data_t timebase;
	if (mach_timebase_info(&timebase) != KERN_SUCCESS || timebase.denom == 0) {
		return -1;
	}
	__uint128_t ticks = (__uint128_t)usage.ri_user_time + usage.ri_system_time;
	*cpu_ns = (uint64_t)(ticks * timebase.numer / timebase.denom);
	*rss_bytes = usage.ri_resident_size;
	return 0;
}

static int ding_ssh_process_coalition(int pid, uint64_t *coalition_id) {
	struct ding_proc_pidcoalitioninfo info = {};
	int n = proc_pidinfo(pid, DING_PROC_PIDCOALITIONINFO, 0, &info, sizeof(info));
	if (n != sizeof(info) || info.coalition_id[DING_COALITION_TYPE_RESOURCE] == 0) return -1;
	*coalition_id = info.coalition_id[DING_COALITION_TYPE_RESOURCE];
	return 0;
}

// libSystem exports this wrapper, but the public SDK omits its header.
// Weak-link it so CPU and memory sampling also work without coalition GPU data.
extern int coalition_info_resource_usage(uint64_t, struct ding_coalition_resource_usage *, size_t)
	__attribute__((weak_import));

static int ding_ssh_coalition_gpu(uint64_t coalition_id, uint64_t *gpu_ns) {
	if (coalition_info_resource_usage == NULL) return ENOTSUP;
	struct ding_coalition_resource_usage usage = { .gpu_time = UINT64_MAX };
	if (coalition_info_resource_usage(coalition_id, &usage, sizeof(usage)) != 0)
		return errno ? errno : EIO;
	if (usage.gpu_time == UINT64_MAX) return ENOTSUP;
	*gpu_ns = usage.gpu_time;
	return 0;
}
*/
import "C"

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

func platformProcessSource(rootPID int) ProcessSource {
	return func(ctx context.Context) ([]Process, error) {
		cmd := exec.CommandContext(ctx, "ps", "-ww", "-axo", "pid=,ppid=,pcpu=,rss=,comm=")
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("ps: %w", err)
		}
		rows, err := parseProcessRowsRaw(string(out), rootPID)
		if err != nil {
			return nil, err
		}
		rows = excludeProcess(rows, cmd.Process.Pid)
		rows = normalizeDarwinCoalitionRows(rows, rootPID)
		for i := range rows {
			var cpuNS, rss C.uint64_t
			if C.ding_ssh_process_metrics(C.int(rows[i].PID), &cpuNS, &rss) != 0 {
				continue
			}
			rows[i].CPUTimeNS = int64(cpuNS)
			rows[i].CPUTimeAvailable = true
			if rss > 0 {
				rows[i].RSSBytes = int64(rss)
			}
		}
		return rows, nil
	}
}

func normalizeDarwinCoalitionRows(rows []Process, rootPID int) []Process {
	parentPID := 0
	for _, p := range rows {
		if p.PID == rootPID {
			parentPID = p.ParentPID
			break
		}
	}
	coalition, dedicated := dedicatedCoalition(rootPID, parentPID, processCoalition)
	if !dedicated {
		return normalizeRows(rows, rootPID)
	}
	return selectOwnedRows(rows, rootPID, func(pid int) bool {
		id, ok := processCoalition(pid)
		return ok && id == coalition
	})
}

func processCoalition(pid int) (uint64, bool) {
	var coalition C.uint64_t
	ok := pid > 0 && C.ding_ssh_process_coalition(C.int(pid), &coalition) == 0 && coalition != 0
	return uint64(coalition), ok
}

func platformGPUProbe(rootPID int) GPUProbe {
	// A coalition inherited from the launcher includes unrelated activity;
	// reporting its GPU time as this application's would be misleading.
	coalition, dedicated := dedicatedCoalition(rootPID, os.Getppid(), processCoalition)
	if !dedicated {
		return nil
	}
	return func(context.Context) (uint64, error) {
		var gpu C.uint64_t
		if code := C.ding_ssh_coalition_gpu(C.uint64_t(coalition), &gpu); code != 0 {
			return 0, fmt.Errorf("macOS coalition GPU timing unavailable (errno %d)", int(code))
		}
		return uint64(gpu), nil
	}
}
