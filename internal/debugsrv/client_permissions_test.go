package debugsrv

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientPermissionRequestIssuesOnlyEditedPolicy(t *testing.T) {
	ensureAllRegistrations(t)
	registry := NewClientRegistry()
	requester, sourceToken, err := registry.Issue(ClientPolicy{Name: "requester", ExpiresAt: time.Now().Add(time.Hour).UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeHandler{}
	var approveCalls atomic.Int32
	s := New(Options{
		Addr: "127.0.0.1:0", Token: "test-token", Handler: host, Clients: registry, Gate: &stubGate{},
		Confirms: NewConfirmManager(DefaultConfirmTTL), RemoteFSPaths: &sftpStubScope{list: []string{"/srv"}},
		Approver: func(context.Context, ApprovalRequest) (ApprovalDecision, error) {
			approveCalls.Add(1)
			return ApprovalDecision{}, nil
		},
	})
	addr, err := s.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	call := func(token, tool, args string) (map[string]any, string) {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
		status, _, result := protocolRequest(t, "http://"+addr, "POST", body, map[string]string{"Authorization": "Bearer " + token})
		var envelope struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if err := json.Unmarshal([]byte(result), &envelope); status != http.StatusOK || err != nil || len(envelope.Result.Content) != 1 {
			t.Fatalf("bad %s response: %d %s", tool, status, result)
		}
		content := envelope.Result.Content[0].Text
		if envelope.Result.IsError {
			return nil, content
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(content), &out); err != nil {
			t.Fatal(err)
		}
		return out, ""
	}
	args := `{"name":"Publisher","reason":"Upload an artifact","capabilities":["fs.remote.write","terminal.read"],"sessionIds":["s1","s2"],"writePaths":["/srv"]}`
	pending, msg := call(sourceToken, OpClientPermissionRequest, args)
	id, _ := pending["requestId"].(string)
	if msg != "" || id == "" || pending["status"] != "pending" || pending["token"] != nil || len(s.ListClients()) != 1 {
		t.Fatalf("unexpected submit result: %s %#v", msg, pending)
	}
	if retry, _ := call(sourceToken, OpClientPermissionRequest, args); retry["requestId"] != id {
		t.Fatal("identical pending request was duplicated")
	}
	statusArgs := `{"requestId":"` + id + `"}`
	if _, msg := call("test-token", OpClientPermissionStatus, statusArgs); msg == "" {
		t.Fatal("another identity could see the request")
	}
	reviews := s.ListClientPermissionRequests()
	if len(reviews) != 1 || reviews[0].RequesterID != requester.ID || reviews[0].Draft.DurationMinutes != 60 {
		t.Fatalf("unexpected pending rules: %#v", reviews)
	}
	draft := reviews[0].Draft
	draft.Name, draft.DurationMinutes = "Reviewed Publisher", 15
	draft.Capabilities, draft.SessionIDs, draft.WritePaths = []string{"fs.remote.write"}, []string{"s1"}, []string{"/srv//releases/./", "/srv/releases"}
	if err := s.ResolveClientPermissionRequest(id, &draft); err != nil {
		t.Fatal(err)
	}
	if err := s.ResolveClientPermissionRequest(id, &draft); !errors.Is(err, ErrNotFound) {
		t.Fatalf("request approved twice: %v", err)
	}
	result, msg := call(sourceToken, OpClientPermissionStatus, statusArgs)
	issued, _ := result["token"].(string)
	if msg != "" || issued == "" || result["status"] != "approved" {
		t.Fatal("requester could not retrieve its approved credential")
	}
	if retry, _ := call(sourceToken, OpClientPermissionStatus, statusArgs); retry["token"] != issued {
		t.Fatal("retry before first use failed to recover the same credential")
	}
	approved, ok := registry.Authenticate(issued)
	if !ok || approved.Name != draft.Name || len(approved.Capabilities) != 1 || len(approved.SessionIDs) != 1 || len(approved.WritePaths) != 1 ||
		approved.WritePaths[0] != "/srv/releases" || time.Until(time.UnixMilli(approved.ExpiresAt)) > 15*time.Minute {
		t.Fatalf("approved token did not use reviewed policy: %#v", approved)
	}
	if claimed, _ := call(sourceToken, OpClientPermissionStatus, statusArgs); claimed["token"] != nil {
		t.Fatal("credential remained available after first use")
	}
	deniedArgs := `{"sessionId":"s2","path":"/srv/other/file","base64":"AA=="}`
	if _, msg := call(issued, OpSftpUpload, deniedArgs); msg == "" {
		t.Fatal("scope removed during review still allowed access")
	}
	siblingArgs := `{"sessionId":"s1","path":"/srv/releases-sibling/file","base64":"AA=="}`
	if _, msg := call(issued, OpSftpUpload, siblingArgs); !strings.Contains(msg, "不在客户端授权范围内") {
		t.Fatal("client path matched outside its directory")
	}
	allowedArgs := `{"sessionId":"s1","path":"/srv/releases/file","base64":"AA=="}`
	if _, msg := call(issued, OpSftpUpload, allowedArgs); !strings.Contains(msg, "confirm.prepare") {
		t.Fatal("approved client did not require separate upload approval")
	}
	prepare := `{"tool":"sftp.upload","action":"sftp.upload","args":` + allowedArgs + `}`
	if _, msg := call(issued, "confirm.prepare", prepare); msg == "" || approveCalls.Load() != 1 || host.count() != 0 {
		t.Fatal("upload confirmation did not use the independent approver")
	}
}

func TestClientPermissionRequestDenialAndRevocation(t *testing.T) {
	s := policyTestServer(t, approveTestOperation)
	ctx, p, _ := policyTestCaller(t, s)
	args := map[string]any{
		"name": "Terminal viewer", "reason": "Read the terminal buffer", "capabilities": []string{"terminal.read"}, "sessionIds": []string{"s1"},
	}
	request, err := s.submitClientPermissionRequest(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ResolveClientPermissionRequest(request.ID, nil); err != nil {
		t.Fatal(err)
	}
	status, err := s.clientPermissionStatus(ctx, request.ID)
	if err != nil || status["status"] != "denied" || status["token"] != nil {
		t.Fatalf("denial returned an invalid result: %#v, %v", status, err)
	}
	request, err = s.submitClientPermissionRequest(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	s.RevokeClient(p.ID)
	if err := s.ResolveClientPermissionRequest(request.ID, &request.Draft); !errors.Is(err, ErrNotFound) || len(s.ListClients()) != 0 {
		t.Fatal("revoked requester still obtained an authorization")
	}
}
