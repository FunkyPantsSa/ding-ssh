//go:build !windows

package webserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const testPassword = "correct-test-password-123"
const testSecret = "internal-application-secret-at-least-32-bytes"

func gateway(t *testing.T, handler http.Handler, edit func(*Options)) (*Server, *httptest.Server) {
	t.Helper()
	upstream := httptest.NewServer(UpstreamAuth(testSecret, handler))
	t.Cleanup(upstream.Close)
	target, _ := url.Parse(upstream.URL)
	dir := t.TempDir()
	if err := InitAdmin(dir, testPassword); err != nil {
		t.Fatal(err)
	}
	opts := Options{DataDir: dir, Upstream: target, UpstreamSecret: testSecret}
	if edit != nil {
		edit(&opts)
	}
	s, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	public := httptest.NewServer(s)
	t.Cleanup(public.Close)
	return s, public
}

func request(t *testing.T, public *httptest.Server, method, path, body string, cookie *http.Cookie, csrf string) *http.Response {
	t.Helper()
	r, err := http.NewRequest(method, public.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Origin", public.URL)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if csrf != "" {
		r.Header.Set(CSRFHeader, csrf)
	}
	response, err := public.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	return response
}

func login(t *testing.T, public *httptest.Server) (*http.Cookie, string) {
	t.Helper()
	response := request(t, public, "POST", "/api/auth/login", `{"password":"`+testPassword+`"}`, nil, "")
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("login %d: %s", response.StatusCode, data)
	}
	var body struct {
		CSRF          string `json:"csrfToken"`
		Authenticated bool   `json:"authenticated"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.CSRF == "" || !body.Authenticated || len(response.Cookies()) != 1 {
		t.Fatalf("invalid login response: %+v", body)
	}
	return response.Cookies()[0], body.CSRF
}

func TestGatewayRequiresAuthenticationOriginAndCSRF(t *testing.T) {
	var calls atomic.Int32
	var extraCalls atomic.Int32
	_, public := gateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(UpstreamAuthHeader) != testSecret {
			t.Error("private secret missing")
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get(CSRFHeader) != "" {
			t.Error("public credentials reached upstream")
		}
		fmt.Fprint(w, "application response")
	}), func(opts *Options) {
		opts.Extra = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { extraCalls.Add(1); w.WriteHeader(204) })
	})
	for _, path := range []string{"/wails/runtime", "/wails/events", "/wails/stream", "/api/files/upload", "/api/bootstrap"} {
		response := request(t, public, "GET", path, "", nil, "")
		if response.StatusCode != 401 {
			t.Errorf("anonymous %s = %d", path, response.StatusCode)
		}
	}
	if calls.Load() != 0 || extraCalls.Load() != 0 {
		t.Fatal("anonymous request reached private handler")
	}
	response := request(t, public, "POST", "/api/auth/login", `{"password":"incorrect password"}`, nil, "")
	if response.StatusCode != 401 {
		t.Fatalf("wrong password = %d", response.StatusCode)
	}
	cookie, csrf := login(t, public)
	if !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("HTTP cookie flags: %+v", cookie)
	}
	response = request(t, public, "GET", "/api/bootstrap", "", cookie, "")
	var info map[string]any
	_ = json.NewDecoder(response.Body).Decode(&info)
	if info["mode"] != "web" || info["csrfToken"] != csrf || info["serverPlatform"] == "" {
		t.Fatalf("bootstrap %+v", info)
	}
	response = request(t, public, "POST", "/wails/runtime", `{}`, cookie, "")
	if response.StatusCode != 403 {
		t.Fatalf("missing csrf = %d", response.StatusCode)
	}
	response = request(t, public, "POST", "/wails/runtime", `{}`, cookie, csrf)
	if response.StatusCode != 200 {
		t.Fatalf("valid rpc = %d", response.StatusCode)
	}
	response = request(t, public, "POST", "/api/files/upload", `{}`, cookie, csrf)
	if response.StatusCode != 204 {
		t.Fatalf("valid extra route = %d", response.StatusCode)
	}
	for _, test := range []struct{ origin, fetchSite string }{{"https://attacker.example", ""}, {"", ""}, {public.URL, "cross-site"}} {
		r, _ := http.NewRequest("POST", public.URL+"/wails/runtime", strings.NewReader(`{}`))
		r.AddCookie(cookie)
		r.Header.Set(CSRFHeader, csrf)
		r.Header.Set("Origin", test.origin)
		r.Header.Set("Sec-Fetch-Site", test.fetchSite)
		response, err := public.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 403 {
			t.Errorf("origin %q fetchSite %q = %d", test.origin, test.fetchSite, response.StatusCode)
		}
	}
	if calls.Load() != 1 || extraCalls.Load() != 1 {
		t.Fatalf("unexpected calls upstream=%d extra=%d", calls.Load(), extraCalls.Load())
	}
	response = request(t, public, "POST", "/api/auth/logout", `{}`, cookie, csrf)
	if response.StatusCode != 200 || response.Cookies()[0].MaxAge != -1 {
		t.Fatalf("logout = %d", response.StatusCode)
	}
	response = request(t, public, "POST", "/wails/runtime", `{}`, cookie, csrf)
	if response.StatusCode != 401 {
		t.Fatalf("revoked session = %d", response.StatusCode)
	}
}

func TestProxyUsesPrivateOriginAfterPublicValidation(t *testing.T) {
	for _, test := range []struct {
		name, origin, publicOrigin string
		secure                     bool
	}{
		{name: "direct DNS", origin: "http://ssh.example.test:20090"},
		{name: "TLS reverse proxy", origin: "https://ssh.example.test", publicOrigin: "https://ssh.example.test", secure: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var privateHost, privateOrigin string
			var calls atomic.Int32
			s, _ := gateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Host != privateHost {
					http.Error(w, "private Host guard rejected request", http.StatusForbidden)
					return
				}
				wantOrigin := privateOrigin
				if r.Method == http.MethodGet {
					wantOrigin = ""
				}
				if r.Header.Get("Origin") != wantOrigin {
					t.Errorf("upstream Origin = %q, want %q", r.Header.Get("Origin"), wantOrigin)
				}
				w.WriteHeader(http.StatusNoContent)
			}), func(opts *Options) {
				opts.PublicOrigin = test.publicOrigin
				privateHost = opts.Upstream.Host
				privateOrigin = opts.Upstream.Scheme + "://" + privateHost
			})
			publicURL, _ := url.Parse(test.origin)
			invoke := func(method, path, body, origin string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, "http://"+publicURL.Host+path, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Origin", origin)
				if cookie != nil {
					r.AddCookie(cookie)
				}
				r.Header.Set(CSRFHeader, csrf)
				w := httptest.NewRecorder()
				s.ServeHTTP(w, r)
				return w
			}
			loggedIn := invoke("POST", "/api/auth/login", `{"password":"`+testPassword+`"}`, test.origin, nil, "")
			if loggedIn.Code != http.StatusOK {
				t.Fatalf("login = %d: %s", loggedIn.Code, loggedIn.Body.String())
			}
			cookie := loggedIn.Result().Cookies()[0]
			if cookie.Secure != test.secure {
				t.Fatalf("cookie Secure = %v, want %v", cookie.Secure, test.secure)
			}
			var auth struct {
				CSRF string `json:"csrfToken"`
			}
			if err := json.Unmarshal(loggedIn.Body.Bytes(), &auth); err != nil {
				t.Fatal(err)
			}
			for _, request := range []struct{ method, path, origin string }{
				{"POST", "/wails/runtime", test.origin},
				{"GET", "/assets/index.js", ""},
			} {
				response := invoke(request.method, request.path, "{}", request.origin, cookie, auth.CSRF)
				if response.Code != http.StatusNoContent {
					t.Fatalf("authenticated %s = %d: %s", request.path, response.Code, response.Body.String())
				}
			}
			for _, untrusted := range []string{"https://attacker.example", privateOrigin} {
				if response := invoke("POST", "/wails/runtime", "{}", untrusted, cookie, auth.CSRF); response.Code != http.StatusForbidden {
					t.Fatalf("untrusted origin %q = %d", untrusted, response.Code)
				}
			}
			if calls.Load() != 2 {
				t.Fatalf("upstream calls = %d, want 2", calls.Load())
			}
		})
	}
}

func TestSessionLogoutClosesEventAndStreamWebSockets(t *testing.T) {
	for _, path := range []string{"/wails/events", "/wails/stream/ws"} {
		t.Run(path, func(t *testing.T) {
			closed := make(chan struct{})
			var extraCalls, upstreamCalls atomic.Int32
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				extraCalls.Add(1)
				if !IsAuthenticatedRequest(r) {
					t.Error("public WebSocket was not marked as authenticated")
				}
				connection, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer close(closed)
				defer connection.CloseNow()
				for {
					kind, data, err := connection.Read(r.Context())
					if err != nil {
						return
					}
					if connection.Write(r.Context(), kind, data) != nil {
						return
					}
				}
			})
			_, public := gateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				upstreamCalls.Add(1)
				http.NotFound(w, r)
			}), func(opts *Options) { opts.Extra = handler })
			cookie, csrf := login(t, public)
			headers := http.Header{"Cookie": {cookie.String()}, "Origin": {public.URL}}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			connection, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(public.URL, "http")+path, &websocket.DialOptions{HTTPHeader: headers})
			if err != nil {
				t.Fatal(err)
			}
			defer connection.CloseNow()
			if err := connection.Write(ctx, websocket.MessageBinary, []byte("terminal data")); err != nil {
				t.Fatal(err)
			}
			_, data, err := connection.Read(ctx)
			if err != nil || string(data) != "terminal data" {
				t.Fatalf("WS echo %q: %v", data, err)
			}
			response := request(t, public, "POST", "/api/auth/logout", `{}`, cookie, csrf)
			if response.StatusCode != 200 {
				t.Fatal(response.StatusCode)
			}
			select {
			case <-closed:
			case <-ctx.Done():
				t.Fatal("logout left private WebSocket open")
			}
			if _, _, err := connection.Read(ctx); err == nil {
				t.Fatal("public WebSocket survived logout")
			}
			if extraCalls.Load() != 1 || upstreamCalls.Load() != 0 {
				t.Fatalf("public WebSocket routing: extra=%d upstream=%d", extraCalls.Load(), upstreamCalls.Load())
			}
		})
	}
}

func TestSessionExpiryClosesLongRunningRequest(t *testing.T) {
	started, closed := make(chan struct{}), make(chan struct{})
	_, public := gateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	}), func(opts *Options) { opts.SessionTTL = 100 * time.Millisecond })
	cookie, _ := login(t, public)
	response := request(t, public, "GET", "/wails/long-stream", "", cookie, "")
	defer response.Body.Close()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not reach upstream")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("expired session left upstream request running")
	}
	if response := request(t, public, "GET", "/api/bootstrap", "", cookie, ""); response.StatusCode != 401 {
		t.Fatalf("expired bootstrap = %d", response.StatusCode)
	}
}

func TestLoginLimiterFallsBackWhenPerIPTableIsFull(t *testing.T) {
	server, _ := gateway(t, http.NotFoundHandler(), nil)
	server.mu.Lock()
	for i := 0; i < 4096; i++ {
		server.limits[fmt.Sprintf("192.0.2.%d", i)] = &loginLimit{seen: time.Now()}
	}
	server.mu.Unlock()

	// New addresses share a bounded fallback budget rather than being locked
	// out solely because the per-IP table reached its memory cap.
	for i := 0; i < 5; i++ {
		if !server.allowLogin(fmt.Sprintf("198.51.100.%d:1234", i)) {
			t.Fatalf("fallback limiter rejected burst attempt %d", i+1)
		}
	}
	if server.allowLogin("198.51.100.99:1234") {
		t.Fatal("fallback limiter allowed more than its burst budget")
	}
}

func TestLoginRateLimitAndForwardedHeaders(t *testing.T) {
	_, public := gateway(t, http.NotFoundHandler(), nil)
	for i := 0; i < 6; i++ {
		response := request(t, public, "POST", "/api/auth/login", `{"password":"wrong password"}`, nil, "")
		want := 401
		if i == 5 {
			want = 429
		}
		if response.StatusCode != want {
			t.Fatalf("attempt %d = %d, want %d", i, response.StatusCode, want)
		}
	}
	_, other := gateway(t, http.NotFoundHandler(), nil)
	r, _ := http.NewRequest("POST", other.URL+"/api/auth/login", strings.NewReader(`{"password":"`+testPassword+`"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", other.URL)
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("Forwarded", "proto=https")
	response, err := other.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.Cookies()[0].Secure {
		t.Fatal("untrusted forwarded headers changed cookie security")
	}
}

func TestTrustedPublicOriginAndPrivateUpstream(t *testing.T) {
	s, _ := gateway(t, http.NotFoundHandler(), func(opts *Options) { opts.PublicOrigin = "https://ssh.example.test" })
	r := httptest.NewRequest("POST", "http://ssh.example.test/api/auth/login", strings.NewReader(`{"password":"`+testPassword+`"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://ssh.example.test")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 200 || !w.Result().Cookies()[0].Secure {
		t.Fatalf("HTTPS origin cookie = %d %+v", w.Code, w.Result().Cookies())
	}
	r.Host = "attacker.example"
	w = httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("wrong public host = %d", w.Code)
	}
	private := UpstreamAuth(testSecret, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, secret := range []string{"", "wrong", testSecret} {
		r := httptest.NewRequest("GET", "http://127.0.0.1/", nil)
		r.Header.Set(UpstreamAuthHeader, secret)
		w := httptest.NewRecorder()
		private.ServeHTTP(w, r)
		want := 403
		if secret == testSecret {
			want = 204
		}
		if w.Code != want {
			t.Fatalf("private auth = %d, want %d", w.Code, want)
		}
	}
}

func TestAdminInitializationDoesNotOverwriteAndProtectsFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "server")
	if err := InitAdmin(dir, testPassword); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, adminFile))
	if strings.Contains(string(before), testPassword) {
		t.Fatal("plaintext administrator password persisted")
	}
	if err := InitAdmin(dir, "another-long-password"); err == nil {
		t.Fatal("initialization overwrote credentials")
	}
	after, _ := os.ReadFile(filepath.Join(dir, adminFile))
	if string(before) != string(after) {
		t.Fatal("failed initialization changed credentials")
	}
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, adminFile): 0o600} {
		stat, err := os.Stat(path)
		if err != nil || stat.Mode().Perm() != want {
			t.Fatalf("permissions %s = %v: %v", path, stat, err)
		}
	}
	if err := os.Chmod(filepath.Join(dir, adminFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readAdmin(dir); err == nil {
		t.Fatal("accepted world-readable password verifier")
	}
}

func TestAdminPasswordCanBeResetWithoutReinitializing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "server")
	if err := ResetAdmin(dir, testPassword); !errors.Is(err, ErrAdminNotInitialized) {
		t.Fatalf("reset before initialization = %v, want ErrAdminNotInitialized", err)
	}
	if err := InitAdmin(dir, testPassword); err != nil {
		t.Fatal(err)
	}
	before, err := readAdmin(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !before.verify(testPassword) {
		t.Fatal("initialized password did not verify")
	}
	const nextPassword = "next-correct-test-password-456"
	if err := ResetAdmin(dir, nextPassword); err != nil {
		t.Fatal(err)
	}
	after, err := readAdmin(dir)
	if err != nil {
		t.Fatal(err)
	}
	if after.verify(testPassword) || !after.verify(nextPassword) {
		t.Fatal("reset password verifier does not match expected password")
	}
	stat, err := os.Stat(filepath.Join(dir, adminFile))
	if err != nil || stat.Mode().Perm() != 0o600 {
		t.Fatalf("reset verifier permissions = %v: %v", stat, err)
	}
}

func TestAnonymousSessionAndWebSocketOrigin(t *testing.T) {
	var calls atomic.Int32
	_, public := gateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }), nil)
	response := request(t, public, "GET", "/api/auth/session", "", nil, "")
	var info map[string]any
	_ = json.NewDecoder(response.Body).Decode(&info)
	if response.StatusCode != 200 || info["authenticated"] != false || info["mode"] != "web" {
		t.Fatalf("anonymous session %+v", info)
	}
	cookie, _ := login(t, public)
	for _, origin := range []string{"", "https://attacker.example"} {
		r, _ := http.NewRequest("GET", public.URL+"/wails/events", nil)
		r.AddCookie(cookie)
		r.Header.Set("Upgrade", "websocket")
		r.Header.Set("Origin", origin)
		response, err := public.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 403 {
			t.Errorf("WS origin %q = %d", origin, response.StatusCode)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("untrusted WS reached upstream")
	}
}

func TestTrustedPublicOriginNormalizesDefaultPorts(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			port := "80"
			if scheme == "https" {
				port = "443"
			}
			origin := scheme + "://ssh.example.test"
			s, _ := gateway(t, http.NotFoundHandler(), func(opts *Options) { opts.PublicOrigin = origin + ":" + port })
			r := httptest.NewRequest("POST", "http://ssh.example.test/api/auth/login", strings.NewReader(`{"password":"`+testPassword+`"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Fatalf("browser-normalized origin = %d: %s", w.Code, w.Body.String())
			}
			r.Host += ":" + port
			if !s.sameOrigin(r) {
				t.Fatal("explicit default request port should match the public origin")
			}
			r.Host = "ssh.example.test:20090"
			if s.sameOrigin(r) {
				t.Fatal("different request port matched the public origin")
			}
		})
	}
}

func TestCanonicalOrigin(t *testing.T) {
	for input, want := range map[string]string{
		"http://ssh.example.test:080/":  "http://ssh.example.test",
		"https://ssh.example.test:443":  "https://ssh.example.test",
		"https://ssh.example.test:":     "https://ssh.example.test",
		"https://ssh.example.test:8443": "https://ssh.example.test:8443",
		"http://[::1]:80":               "http://[::1]",
		"https://[::1]:8443/":           "https://[::1]:8443",
	} {
		if got, err := CanonicalOrigin(input); err != nil || got != want {
			t.Errorf("CanonicalOrigin(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"https://:443", "https://ssh.example.test:65536", "https://ssh.example.test/?", "https://ssh.example.test/path", "https://user@ssh.example.test"} {
		if got, err := CanonicalOrigin(input); err == nil {
			t.Errorf("CanonicalOrigin(%q) accepted %q", input, got)
		}
	}
}

func TestAuthenticatedRequestRequiresLiveGatewayContext(t *testing.T) {
	r := httptest.NewRequest("GET", "/wails/events", nil)
	r.Header.Set(UpstreamAuthHeader, testSecret)
	r.Header.Set("Cookie", CookieName+"=forged")
	if IsAuthenticatedRequest(r) || IsAuthenticatedRequest(nil) {
		t.Fatal("direct request was accepted as gateway-authenticated")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	current := &session{ctx: ctx, expires: time.Now().Add(time.Hour)}
	r = r.WithContext(context.WithValue(r.Context(), sessionContextKey{}, current))
	if !IsAuthenticatedRequest(r) {
		t.Fatal("live gateway session was not authenticated")
	}
	cancel()
	if IsAuthenticatedRequest(r) {
		t.Fatal("revoked session was authenticated")
	}
	current.ctx = context.Background()
	current.expires = time.Now().Add(-time.Second)
	if IsAuthenticatedRequest(r) {
		t.Fatal("expired session was authenticated before the next sweep")
	}
}

func TestSessionCapacityAllowsReauthentication(t *testing.T) {
	s, public := gateway(t, http.NotFoundHandler(), nil)
	cookie, _ := login(t, public)
	previous := s.authenticate(&http.Request{Header: http.Header{"Cookie": {cookie.String()}}})
	fillSessions(t, s, maxSessions-1, time.Now().Add(time.Hour))
	response := request(t, public, "POST", "/api/auth/login", `{"password":"`+testPassword+`"}`, nil, "")
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("new browser at capacity = %d", response.StatusCode)
	}
	response = request(t, public, "POST", "/api/auth/login", `{"password":"`+testPassword+`"}`, cookie, "")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("reauthentication at capacity = %d", response.StatusCode)
	}
	select {
	case <-previous.ctx.Done():
	default:
		t.Fatal("reauthentication did not close the replaced session")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) != maxSessions || s.sessions[cookie.Value] != nil {
		t.Fatal("reauthentication did not replace the previous session")
	}
}

func TestExpiredSessionsDoNotConsumeLoginCapacity(t *testing.T) {
	s, public := gateway(t, http.NotFoundHandler(), nil)
	expired := fillSessions(t, s, maxSessions, time.Now().Add(-time.Second))
	login(t, public)
	for _, current := range expired {
		select {
		case <-current.ctx.Done():
		default:
			t.Fatal("expired session was removed without closing its connections")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) != 1 {
		t.Fatalf("login retained %d sessions, want 1", len(s.sessions))
	}
}

func fillSessions(t *testing.T, s *Server, count int, expires time.Time) []*session {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	added := make([]*session, 0, count)
	for i := range count {
		ctx, cancel := context.WithCancel(context.Background())
		id := fmt.Sprintf("synthetic-session-%d", i)
		current := &session{id: id, expires: expires, ctx: ctx, cancel: cancel, transport: &http.Transport{}, bodies: map[*trackedBody]struct{}{}}
		s.sessions[id] = current
		added = append(added, current)
	}
	return added
}
