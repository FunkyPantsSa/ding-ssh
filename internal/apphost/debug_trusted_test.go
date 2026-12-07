package apphost

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"ding-ssh/internal/i18n"
)

func TestTrustedDebugSessionIsolatedAndRevocable(t *testing.T) {
	a := newReloadTestApp(t)
	normal := snapshotDebug(a.debug)
	normalURL := "http://" + normal.addr
	if err := a.SetCapability("config.write", true); err != nil {
		t.Fatal(err)
	}
	promptCount := 0
	approved := false
	a.debugDialog = func(opts approvalDialogOptions) (string, error) {
		promptCount++
		if opts.Title != i18n.T("本机 AI 完全调试") {
			t.Fatalf("unexpected operation approval: %s", opts.Title)
		}
		if !approved {
			return opts.CancelButton, nil
		}
		return opts.Buttons[1], nil
	}
	if _, err := a.StartTrustedDebugSession(60); err == nil || a.TrustedDebugSession() != nil {
		t.Fatal("cancelled approval opened the full-access listener")
	}
	approved = true
	grant, err := a.StartTrustedDebugSession(60)
	if err != nil {
		t.Fatal(err)
	}
	endpoint, token := grant["url"].(string), grant["token"].(string)
	base := strings.TrimSuffix(endpoint, "/mcp")
	if !strings.HasPrefix(base, "http://127.0.0.1:") || base == normalURL || token == normal.tok {
		t.Fatal("full-access session reused the normal listener or bearer")
	}
	descriptor, err := os.ReadFile(DebugInfoPath())
	if err != nil || strings.Contains(string(descriptor), token) || a.TrustedDebugSession()["token"] != nil {
		t.Fatal("temporary full-access credential appeared in later discovery")
	}

	client := &http.Client{Timeout: 4 * time.Second}
	do := func(method, url, bearer, body string) (int, string, error) {
		t.Helper()
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data), err
	}
	for _, attempt := range [][2]string{{base, normal.tok}, {normalURL, token}} {
		if status, _, err := do(http.MethodGet, attempt[0]+"/v1/health", attempt[1], ""); err != nil || status != http.StatusUnauthorized {
			t.Fatalf("a bearer crossed between listeners: HTTP %d, %v", status, err)
		}
	}
	mcp := func(tool, args string) string {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
		status, result, err := do(http.MethodPost, endpoint, token, body)
		if err != nil || status != http.StatusOK {
			t.Fatalf("%s failed: HTTP %d, %v", tool, status, err)
		}
		return result
	}
	if result := mcp("app.permissions", "{}"); !strings.Contains(result, "trusted_local") || !strings.Contains(result, `"exec.local":true`) {
		t.Fatal("full-access session did not advertise its effective policy")
	}
	if result := mcp("app.preflight", `{"tool":"update_settings","args":{"settings":{"uiScale":125}}}`); !strings.Contains(result, `"confirmationRequired":false`) {
		t.Fatal("full-access preflight reported a confirmation requirement")
	}
	if result := mcp("exec.start", `{"local":true,"command":"echo ding-ssh-local-ai","waitMs":3000}`); !strings.Contains(result, "ding-ssh-local-ai") || strings.Contains(result, `"isError":true`) {
		t.Fatal("full-access session could not run a benign local task")
	}
	if result := mcp("update_settings", `{"settings":{"uiScale":125}}`); strings.Contains(result, `"isError":true`) || a.GetSettings().UIScale != 125 {
		t.Fatal("full-access session could not update test settings directly")
	}
	if status, _, err := do(http.MethodPut, base+"/v1/settings", token, `{"uiScale":120}`); err != nil || status != http.StatusOK || a.GetSettings().UIScale != 120 {
		t.Fatalf("trusted HTTP route could not update test settings: HTTP %d, %v", status, err)
	}
	if status, result, err := do(http.MethodPut, normalURL+"/v1/settings", normal.tok, `{"uiScale":115}`); err != nil || status != http.StatusForbidden || !strings.Contains(result, "confirm.prepare") {
		t.Fatalf("normal HTTP route lost its approval requirement: HTTP %d, %v", status, err)
	}
	if result := mcp("app.preflight", `{"tool":"sftp.mkdir","args":{"sessionId":"test-session","path":"/tmp/example"}}`); !strings.Contains(result, `"allowed":false`) {
		t.Fatal("full-access session bypassed the empty SFTP write allowlist")
	}
	if promptCount != 2 {
		t.Fatalf("unexpected native approval count: %d", promptCount)
	}
	a.StopTrustedDebugSession()
	if status, _, err := do(http.MethodPost, endpoint, token, ""); err == nil && status != http.StatusUnauthorized || a.TrustedDebugSession() != nil {
		t.Fatal("stopped local session was still accepting requests")
	}
	if status, _, err := do(http.MethodGet, normalURL+"/v1/health", normal.tok, ""); err != nil || status != http.StatusOK {
		t.Fatalf("normal listener was affected by revocation: HTTP %d, %v", status, err)
	}
}

func TestTrustedDebugSessionExpires(t *testing.T) {
	a := newReloadTestApp(t)
	c := a.debug
	if _, err := c.startTrustedDebugSession(25 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		stopped := c.trustedAI == nil
		c.mu.Unlock()
		if stopped && a.TrustedDebugSession() == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expired local AI listener was not removed")
}
