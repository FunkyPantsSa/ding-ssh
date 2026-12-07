package debugsrv

import (
	"context"
	"errors"
	"testing"
	"time"
)

type deploymentTargetHandler struct{ fakeHandler }

func (*deploymentTargetHandler) SessionServerID(id string) string {
	return map[string]string{"first": "staging", "later": "staging", "other": "production"}[id]
}

func TestDedicatedDeploymentGrantsAndSessionScope(t *testing.T) {
	for _, tc := range []struct {
		cap   Capability
		tools []string
	}{
		{CapRemoteExec, []string{OpExecStart}},
		{CapRemoteDiagnostics, []string{OpHostsMetrics, OpProcessesList, OpServicesStatus, OpServicesLogs}},
		{CapServiceRestart, []string{OpServicesRestart}},
	} {
		t.Run(string(tc.cap), func(t *testing.T) {
			s := policyTestServer(t, approveTestOperation)
			s.opts.Handler = &deploymentTargetHandler{}
			s.opts.Gate = &fakeGate{
				caps:   map[Capability]bool{tc.cap: true},
				denied: map[Capability]string{CapTerminalInput: "interactive execution disabled", CapTerminalRead: "terminal reads disabled"},
			}
			policy, _, err := s.opts.Clients.Issue(ClientPolicy{
				Name: "Deployment", Capabilities: []string{string(tc.cap)}, ServerIDs: []string{"staging"},
				SessionIDs: []string{"first"}, ServerSessions: true, ExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.WithValue(context.Background(), callerKey{}, policy)
			for _, tool := range tc.tools {
				if err := s.authorizeInvocation(ctx, tool, map[string]any{"sessionId": "later"}); err != nil {
					t.Fatalf("dedicated grant rejected %s on a later session: %v", tool, err)
				}
				if err := AllowRemoteJobTool(ctx, s.opts.Gate, tool, "later"); err != nil {
					t.Fatalf("host did not accept dedicated grant: %v", err)
				}
				for _, id := range []string{"other", "not-an-ssh-session"} {
					if err := s.authorizeInvocation(ctx, tool, map[string]any{"sessionId": id, "serverId": "staging"}); !errors.Is(err, ErrForbidden) {
						t.Fatalf("the requested server field masked the actual session %s: %v", id, err)
					}
				}
			}
			if err := s.authorizeInvocation(ctx, "send_input", map[string]any{"id": "later"}); !errors.Is(err, ErrForbidden) {
				t.Fatalf("dedicated grant allowed terminal input: %v", err)
			}
			policy.ServerSessions = false
			bounded := context.WithValue(context.Background(), callerKey{}, policy)
			if err := s.authorizeInvocation(bounded, tc.tools[0], map[string]any{"sessionId": "later"}); !errors.Is(err, ErrForbidden) {
				t.Fatalf("the legacy scope implicitly inherited a server session: %v", err)
			}
			if tc.cap == CapServiceRestart {
				args := map[string]any{"sessionId": "later", "unit": "api.service"}
				if _, _, err := s.mcpCallToolAudited(ctx, OpServicesRestart, args); err == nil {
					t.Fatal("a service restart passed without approval")
				}
				if _, err := s.confirmPrepareContext(ctx, map[string]any{"action": OpServicesRestart, "tool": OpServicesRestart, "args": args}); err != nil {
					t.Fatalf("dedicated grant could not request restart approval: %v", err)
				}
			}
			if tc.cap == CapRemoteExec {
				plan := map[string]any{"sessionIds": []any{"later"}, "command": "printf ready"}
				if err := s.authorizeInvocation(ctx, OpExecPlan, plan); err != nil {
					t.Fatalf("independent execution grant did not cover batch planning: %v", err)
				}
			}
		})
	}
}
