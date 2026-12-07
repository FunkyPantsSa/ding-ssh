package debugsrv

import "context"

func dedicatedRemoteCapability(tool string) Capability {
	switch tool {
	case OpExecStart, OpExecPlan, OpExecBatch:
		return CapRemoteExec
	case OpHostsMetrics, OpProcessesList, OpServicesStatus, OpServicesLogs:
		return CapRemoteDiagnostics
	case OpServicesRestart:
		return CapServiceRestart
	}
	return ""
}

// Existing deployments keep their terminal-based rules. A restricted caller
// must satisfy one complete set of global and client grants.
func remoteToolCapabilities(ctx context.Context, gate Gate, tool string, legacy []Capability) []Capability {
	dedicated := dedicatedRemoteCapability(tool)
	if dedicated == "" {
		return legacy
	}
	p, restricted := ctx.Value(callerKey{}).(ClientPolicy)
	restricted = restricted && p.ID != "local-owner"
	if restricted && !hasString(p.Capabilities, string(dedicated)) {
		return legacy
	}
	global := gate.Snapshot()
	if global[dedicated] {
		return []Capability{dedicated}
	}
	if restricted {
		for _, cap := range legacy {
			if !global[cap] || !hasString(p.Capabilities, string(cap)) {
				return []Capability{dedicated}
			}
		}
	}
	return legacy
}

// AllowRemoteJobTool repeats the global check at the SSH execution boundary.
func AllowRemoteJobTool(ctx context.Context, gate Gate, tool, session string) error {
	if dedicatedRemoteCapability(tool) == "" {
		return ErrBadInput
	}
	legacy, _ := ToolCapabilities(tool)
	for _, cap := range remoteToolCapabilities(ctx, gate, tool, legacy) {
		if err := gate.Allow(cap, session); err != nil {
			return err
		}
	}
	return nil
}
