package apphost

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"

	"ding-ssh/internal/models"
	"ding-ssh/internal/webserver"
	"github.com/coder/websocket"
)

func TestWebSocketHandlerRequiresGatewayAuthentication(t *testing.T) {
	f := NewWebFacade(&App{}, false)
	for _, path := range []string{"/wails/events", "/wails/stream/ws?name=terminal"} {
		w := httptest.NewRecorder()
		WebFileHandler(f).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("direct %s returned %d, want 401", path, w.Code)
		}
	}
}

func TestWebSocketGatewayEventsReplayTakeoverAndLogout(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("server gateway authentication requires POSIX file permissions")
	}
	host := &App{vault: unlockedTestVault(t)}
	f := NewWebFacade(host, false)
	t.Cleanup(host.web.close)
	if err := f.remember("session", models.ServerNode{Name: "example"}, "ssh"); err != nil {
		t.Fatal(err)
	}
	host.web.mu.Lock()
	host.web.sessions["session"].buffer = []byte("replayed terminal output")
	host.web.sessions["session"].offset = uint64(len(host.web.sessions["session"].buffer))
	host.web.mu.Unlock()

	upstream := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	target, _ := url.Parse(upstream.URL)
	dir := t.TempDir()
	const password = "test-admin-password-123"
	if err := webserver.InitAdmin(dir, password); err != nil {
		t.Fatal(err)
	}
	gate, err := webserver.New(webserver.Options{DataDir: dir, Upstream: target, UpstreamSecret: strings.Repeat("x", 48), Extra: WebFileHandler(f)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gate.Close() })
	public := httptest.NewServer(gate)
	t.Cleanup(public.Close)
	request := func(path, body, cookie, csrf string) *http.Response {
		t.Helper()
		r, err := http.NewRequest("POST", public.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", public.URL)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", cookie)
		r.Header.Set(webserver.CSRFHeader, csrf)
		response, err := public.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		if response.StatusCode != http.StatusOK {
			data, _ := io.ReadAll(response.Body)
			t.Fatalf("%s: %d %s", path, response.StatusCode, data)
		}
		return response
	}
	login := request("/api/auth/login", `{"password":"`+password+`"}`, "", "")
	var auth struct {
		CSRF string `json:"csrfToken"`
	}
	if err := json.NewDecoder(login.Body).Decode(&auth); err != nil {
		t.Fatal(err)
	}
	cookie := login.Cookies()[0].String()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dial := func(path string) *websocket.Conn {
		t.Helper()
		headers := http.Header{"Origin": {public.URL}, "Cookie": {cookie}}
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(public.URL, "http")+path, &websocket.DialOptions{HTTPHeader: headers})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
		return conn
	}
	read := func(conn *websocket.Conn) []byte {
		t.Helper()
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	events := dial("/wails/events")
	deadline := time.Now().Add(time.Second)
	for {
		host.web.mu.Lock()
		ready := len(host.web.events) == 1
		host.web.mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("events subscription was not registered")
		}
		time.Sleep(time.Millisecond)
	}
	host.emit("ssh:status:session", models.StatusEvent{SessionID: "session", Status: models.StatusConnected})
	var event struct {
		Name string             `json:"name"`
		Data models.StatusEvent `json:"data"`
	}
	if err := json.Unmarshal(read(events), &event); err != nil || event.Name != "ssh:status:session" || event.Data.Status != models.StatusConnected {
		t.Fatalf("unexpected event: %+v, %v", event, err)
	}
	attach := func(conn *websocket.Conn) {
		t.Helper()
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"action":"attach","sessionId":"session","offset":9}`)); err != nil {
			t.Fatal(err)
		}
		data := read(conn)
		if len(data) < 8 || binary.BigEndian.Uint64(data) != 9 || string(data[8:]) != "terminal output" {
			t.Fatalf("unexpected replay: %q", data)
		}
	}
	first := dial("/wails/stream/ws?name=terminal")
	attach(first)
	second := dial("/wails/stream/ws?name=terminal")
	attach(second)
	control := read(first)
	if len(control) < 8 || binary.BigEndian.Uint64(control) != ^uint64(0) || !strings.Contains(string(control[8:]), "taken-over") {
		t.Fatalf("takeover notification was lost: %q", control)
	}
	request("/api/auth/logout", "{}", cookie, auth.CSRF)
	for _, conn := range []*websocket.Conn{second, events} {
		closeCtx, stop := context.WithTimeout(context.Background(), time.Second)
		_, _, err := conn.Read(closeCtx)
		stop()
		if err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("logout did not close socket promptly: %v", err)
		}
	}
}
