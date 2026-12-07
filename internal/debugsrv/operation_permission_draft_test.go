package debugsrv

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestApprovedUploadCreatesEditableClientRule(t *testing.T) {
	var approval ApprovalRequest
	s := policyTestServer(t, func(_ context.Context, req ApprovalRequest) (ApprovalDecision, error) {
		approval = req
		return ApprovalDecision{Approved: true}, nil
	})
	s.opts.RemoteFSPaths = &sftpStubScope{list: []string{"/srv/releases"}}
	args := map[string]any{"sessionId": "actual-session", "id": "unrelated-session", "serverId": "unrelated-server", "path": "/srv/releases//package.zip", "base64": "dGVzdC1wYXlsb2Fk"}
	prepare := func() (string, string) {
		t.Helper()
		isErr, text, protocolErr := callTool(t, s, "confirm.prepare", map[string]any{"tool": OpSftpUpload, "action": OpSftpUpload, "args": args})
		if isErr || protocolErr != "" {
			t.Fatalf("upload approval failed: %s %s", text, protocolErr)
		}
		var out struct {
			Token                 string `json:"token"`
			PermissionRequestID   string `json:"permissionRequestId"`
			PermissionDraftStatus string `json:"permissionDraftStatus"`
		}
		if err := json.Unmarshal([]byte(text), &out); err != nil || out.Token == "" || out.PermissionRequestID == "" || out.PermissionDraftStatus != "pending" {
			t.Fatal("confirm.prepare did not return both the execution token and a pending rule ID")
		}
		return out.Token, out.PermissionRequestID
	}
	token, id := prepare()
	if !approval.HasPermissionDraft || approval.Tool != OpSftpUpload {
		t.Fatalf("native approver was not told about the rule draft: %#v", approval)
	}
	requests := s.ListClientPermissionRequests()
	if len(requests) != 1 || requests[0].ID != id || requests[0].SourceTool != OpSftpUpload {
		t.Fatalf("expected exactly one editable file upload rule: %#v", requests)
	}
	draft := requests[0].Draft
	if !reflect.DeepEqual(draft.SessionIDs, []string{"actual-session"}) || !reflect.DeepEqual(draft.WritePaths, []string{"/srv/releases/package.zip"}) ||
		!reflect.DeepEqual(draft.Capabilities, []string{string(CapRemoteFSWrite)}) || len(draft.ServerIDs) > 0 || len(draft.ReadPaths) > 0 || draft.ServerSessions {
		t.Fatalf("draft included scope unrelated to the approved upload: %#v", draft)
	}
	draftJSON, err := json.Marshal(requests[0])
	if err != nil || strings.Contains(string(draftJSON), args["base64"].(string)) || len(s.ListClients()) != 0 {
		t.Fatal("pending draft included upload data or issued a client credential")
	}
	args["base64"] = "ZGlmZmVyZW50LWRhdGE="
	if _, again := prepare(); again != id || len(s.ListClientPermissionRequests()) != 1 {
		t.Fatal("the same permission scope created a duplicate draft")
	}
	draft.Name = "Release uploader"
	draft.WritePaths = []string{"/srv/releases"}
	if err := s.ResolveClientPermissionRequest(id, &draft); err != nil {
		t.Fatal(err)
	}
	clients := s.ListClients()
	if len(clients) != 1 || clients[0].Name != draft.Name || !reflect.DeepEqual(clients[0].WritePaths, draft.WritePaths) {
		t.Fatalf("issued policy did not use the edited draft: %#v", clients)
	}
	if isErr, msg, _ := callTool(t, s, "confirm.commit", map[string]any{"token": token}); isErr {
		t.Fatalf("the approved operation no longer executes independently: %s", msg)
	}
}

func TestOperationRuleDraftEligibilityAndDenial(t *testing.T) {
	s := policyTestServer(t, func(context.Context, ApprovalRequest) (ApprovalDecision, error) {
		return ApprovalDecision{}, nil
	})
	s.opts.RemoteFSPaths = &sftpStubScope{list: []string{"/srv/releases"}}
	args := map[string]any{"sessionId": "s1", "path": "/srv/releases/p.zip", "base64": ""}
	if _, err := s.confirmPrepareContext(context.Background(), map[string]any{"tool": OpSftpUpload, "action": OpSftpUpload, "args": args}); err == nil || len(s.ListClientPermissionRequests()) != 0 {
		t.Fatal("a denied upload generated an approval draft")
	}
	if _, ok := s.operationPermissionDraft("logs.clear", "clear_logs", nil); ok {
		t.Fatal("an owner-only operation generated a client permission draft")
	}
	draft, ok := s.operationPermissionDraft(OpServicesRestart, OpServicesRestart, map[string]any{"sessionId": "s1", "unit": "web.service"})
	if !ok || !reflect.DeepEqual(draft.Capabilities, []string{string(CapServiceRestart)}) {
		t.Fatalf("a service restart draft should use the dedicated capability: %#v", draft)
	}
}
