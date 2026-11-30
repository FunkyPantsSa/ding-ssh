package webserver

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	CookieName         = "ding_ssh_session"
	CSRFHeader         = "X-Ding-CSRF"
	UpstreamAuthHeader = "X-Ding-Internal-Secret"
	DefaultSessionTTL  = 12 * time.Hour
	maxSessions        = 128
)

type Options struct {
	DataDir               string
	Upstream              *url.URL
	PublicOrigin          string
	AllowServerTerminal   bool
	Extra                 http.Handler // Authenticated /api/* routes and public event/terminal WebSockets.
	UpstreamSecret        string
	SessionTTL            time.Duration
	ContentSecurityPolicy string
}

type Server struct {
	opts     Options
	admin    adminConfig
	origin   *url.URL
	proxy    *httputil.ReverseProxy
	mu       sync.Mutex
	sessions map[string]*session
	limits   map[string]*loginLimit
	// When the per-IP table is full, previously unseen sources share a bounded
	// fallback limiter. This keeps memory bounded without turning a burst of
	// distinct source addresses into a temporary global login outage.
	overflowLimiter *rate.Limiter
	closed          bool
	done            chan struct{}
	workers         chan struct{}
}

type loginLimit struct {
	limiter *rate.Limiter
	seen    time.Time
}

type session struct {
	id        string
	csrf      string
	expires   time.Time
	ctx       context.Context
	cancel    context.CancelFunc
	transport *http.Transport
	mu        sync.Mutex
	bodies    map[*trackedBody]struct{}
	closed    bool
}

// New constructs a gateway to an explicitly private, authenticated loopback
// upstream. It never starts a listener or initializes administrator credentials.
func New(opts Options) (*Server, error) {
	if opts.Upstream == nil || opts.Upstream.Scheme != "http" || opts.Upstream.User != nil || opts.Upstream.RawQuery != "" || opts.Upstream.Fragment != "" || (opts.Upstream.Path != "" && opts.Upstream.Path != "/") {
		return nil, errors.New("upstream must be an HTTP loopback origin")
	}
	ip := net.ParseIP(opts.Upstream.Hostname())
	if ip == nil || !ip.IsLoopback() || opts.Upstream.Port() == "" {
		return nil, errors.New("upstream must use a literal loopback IP and port")
	}
	if len(opts.UpstreamSecret) < 32 {
		return nil, errors.New("upstream secret must contain at least 32 bytes")
	}
	if err := privateDir(opts.DataDir); err != nil {
		return nil, err
	}
	admin, err := readAdmin(opts.DataDir)
	if err != nil {
		return nil, err
	}
	if opts.SessionTTL == 0 {
		opts.SessionTTL = DefaultSessionTTL
	}
	if opts.SessionTTL < 0 || opts.SessionTTL > 30*24*time.Hour {
		return nil, errors.New("session TTL must be positive and no more than 30 days")
	}
	var publicOrigin *url.URL
	if opts.PublicOrigin != "" {
		publicOrigin, err = parseOrigin(opts.PublicOrigin)
		if err != nil {
			return nil, fmt.Errorf("invalid public origin: %w", err)
		}
	}
	s := &Server{opts: opts, admin: admin, origin: publicOrigin, sessions: map[string]*session{}, limits: map[string]*loginLimit{}, overflowLimiter: rate.NewLimiter(rate.Every(12*time.Second), 5), done: make(chan struct{}), workers: make(chan struct{}, 2)}
	s.proxy = &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(opts.Upstream)
			p.Out.Host = opts.Upstream.Host
			// The gateway validates the public origin before proxying. Present
			// only the private origin internally so Wails' loopback Host guard
			// also accepts direct DNS deployments without --public-origin.
			if p.In.Header.Get("Origin") != "" {
				p.Out.Header.Set("Origin", opts.Upstream.Scheme+"://"+opts.Upstream.Host)
			} else {
				p.Out.Header.Del("Origin")
			}
			// Never allow client-supplied forwarding headers or internal
			// credentials to reach the service.
			p.Out.Header.Del("Forwarded")
			p.Out.Header.Del("X-Forwarded-For")
			p.Out.Header.Del("X-Forwarded-Host")
			p.Out.Header.Del("X-Forwarded-Proto")
			p.Out.Header.Del("Cookie")
			p.Out.Header.Del(CSRFHeader)
			p.Out.Header.Set(UpstreamAuthHeader, opts.UpstreamSecret)
		},
		Transport:     sessionRoundTripper{},
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "application service unavailable"})
		},
	}
	go s.sweep()
	return s, nil
}

func (s *Server) Handler() http.Handler { return s }

func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	close(s.done)
	all := s.sessions
	s.sessions = map[string]*session{}
	s.mu.Unlock()
	for _, current := range all {
		current.stop()
	}
	return nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if s.opts.ContentSecurityPolicy != "" {
		w.Header().Set("Content-Security-Policy", s.opts.ContentSecurityPolicy)
	}
	if !s.sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "request origin is not allowed"})
		return
	}
	if r.URL.Path == "/login" {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		s.loginPage(w, r)
		return
	}
	if r.URL.Path == "/api/auth/login" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.login(w, r)
		return
	}
	current := s.authenticate(r)
	if r.URL.Path == "/api/auth/session" {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		s.authSession(w, current)
		return
	}
	if current == nil {
		if r.Method == http.MethodGet && !isWebSocket(r) && (r.URL.Path == "/" || strings.Contains(r.Header.Get("Accept"), "text/html")) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		} else {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "authentication required", "authenticated": false, "mode": "web"})
		}
		return
	}
	if !safeMethod(r.Method) && subtle.ConstantTimeCompare([]byte(r.Header.Get(CSRFHeader)), []byte(current.csrf)) != 1 {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "invalid CSRF token"})
		return
	}
	if r.URL.Path == "/api/auth/logout" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.revoke(current)
		s.setCookie(w, r, "", -1)
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	if r.URL.Path == "/api/bootstrap" {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		s.authSession(w, current)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(current.ctx, cancel)
	defer func() { stop(); cancel() }()
	r = r.WithContext(context.WithValue(ctx, sessionContextKey{}, current))
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/wails/events" || r.URL.Path == "/wails/stream/ws" {
		if s.opts.Extra != nil {
			s.opts.Extra.ServeHTTP(w, r)
		} else {
			http.NotFound(w, r)
		}
		return
	}
	s.proxy.ServeHTTP(w, r)
}

func (s *Server) authSession(w http.ResponseWriter, current *session) {
	result := map[string]any{"authenticated": current != nil, "mode": "web", "serverPlatform": runtime.GOOS, "capabilities": map[string]bool{"serverTerminal": s.opts.AllowServerTerminal}}
	if current != nil {
		result["csrfToken"] = current.csrf
		result["expiresAt"] = current.expires.UnixMilli()
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"error": "Content-Type must be application/json"})
		return
	}
	if !s.allowLogin(r.RemoteAddr) {
		w.Header().Set("Retry-After", "60")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "too many login attempts; try again later"})
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || len(input.Password) > 1024 || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid login request"})
		return
	}
	select {
	case s.workers <- struct{}{}:
		defer func() { <-s.workers }()
	default:
		w.Header().Set("Retry-After", "1")
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "login service busy"})
		return
	}
	if !s.admin.verify(input.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid password"})
		return
	}
	id, err := randomToken()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "unable to create session"})
		return
	}
	csrf, err := randomToken()
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "unable to create session"})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // Internal traffic must never follow environment proxies.
	current := &session{id: id, csrf: csrf, expires: time.Now().Add(s.opts.SessionTTL), ctx: ctx, cancel: cancel, transport: transport, bodies: map[*trackedBody]struct{}{}}
	previousID := ""
	if cookie, err := r.Cookie(CookieName); err == nil {
		previousID = cookie.Value
	}
	if !s.replaceSession(current, previousID) {
		current.stop()
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "session capacity reached"})
		return
	}
	s.setCookie(w, r, id, int(s.opts.SessionTTL.Seconds()))
	s.authSession(w, current)
}

// Expired sessions and this browser's previous session do not consume a new
// login slot. Replace under the same lock as the capacity check so concurrent
// logins cannot exceed the limit or leave the replaced session registered.
func (s *Server) replaceSession(current *session, previousID string) bool {
	var retired []*session
	accepted := false
	s.mu.Lock()
	if !s.closed {
		now := time.Now()
		for id, candidate := range s.sessions {
			if !now.Before(candidate.expires) {
				delete(s.sessions, id)
				retired = append(retired, candidate)
			}
		}
		previous := s.sessions[previousID]
		if len(s.sessions) < maxSessions || previous != nil {
			if previous != nil {
				delete(s.sessions, previousID)
				retired = append(retired, previous)
			}
			s.sessions[current.id] = current
			accepted = true
		}
	}
	s.mu.Unlock()
	for _, candidate := range retired {
		candidate.stop()
	}
	return accepted
}

func (s *Server) allowLogin(remote string) bool {
	ip, _, err := net.SplitHostPort(remote)
	if err != nil {
		ip = remote
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.limits[ip]
	if entry == nil {
		if len(s.limits) >= 4096 {
			return s.overflowLimiter.Allow()
		}
		entry = &loginLimit{limiter: rate.NewLimiter(rate.Every(12*time.Second), 5)}
		s.limits[ip] = entry
	}
	entry.seen = now
	return entry.limiter.Allow()
}

func (s *Server) authenticate(r *http.Request) *session {
	cookie, err := r.Cookie(CookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}
	s.mu.Lock()
	current := s.sessions[cookie.Value]
	s.mu.Unlock()
	if current != nil && !time.Now().Before(current.expires) {
		s.revoke(current)
		return nil
	}
	return current
}

func (s *Server) revoke(current *session) {
	s.mu.Lock()
	delete(s.sessions, current.id)
	s.mu.Unlock()
	current.stop()
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, id string, maxAge int) {
	secure := r.TLS != nil || (s.origin != nil && s.origin.Scheme == "https")
	if maxAge == 0 {
		maxAge = 1
	}
	cookie := &http.Cookie{Name: CookieName, Value: id, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge}
	if maxAge > 0 {
		cookie.Expires = time.Now().Add(s.opts.SessionTTL)
	} else {
		cookie.Expires = time.Unix(1, 0)
	}
	http.SetCookie(w, cookie)
}

func (s *Server) sameOrigin(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	want := &url.URL{Scheme: scheme, Host: r.Host}
	want.Host = originHost(want)
	if s.origin != nil {
		want = s.origin
		if !strings.EqualFold(originHost(&url.URL{Scheme: want.Scheme, Host: r.Host}), want.Host) {
			return false
		}
	}
	raw := r.Header.Get("Origin")
	if raw == "" {
		return safeMethod(r.Method) && !isWebSocket(r)
	}
	got, err := parseOrigin(raw)
	return err == nil && strings.EqualFold(got.Scheme, want.Scheme) && strings.EqualFold(got.Host, want.Host)
}

// CanonicalOrigin validates a public HTTP(S) origin and removes its default
// port, matching the origin and Host values serialized by browsers.
func CanonicalOrigin(raw string) (string, error) {
	u, err := parseOrigin(raw)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func parseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(u.Host, "\r\n") {
		return nil, errors.New("expected an HTTP(S) origin without a path or credentials")
	}
	if u.Port() != "" {
		if port, err := strconv.Atoi(u.Port()); err != nil || port < 0 || port > 65535 {
			return nil, errors.New("origin port must be between 0 and 65535")
		}
	}
	u.Path = ""
	u.Host = originHost(u)
	return u, nil
}

func originHost(u *url.URL) string {
	host, port := u.Hostname(), u.Port()
	if port != "" {
		if parsed, err := strconv.Atoi(port); err == nil {
			port = strconv.Itoa(parsed)
		}
		if !((u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443")) {
			return net.JoinHostPort(host, port)
		}
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

func safeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}
func isWebSocket(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}
func randomToken() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b), err
}
func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *Server) sweep() {
	interval := min(time.Minute, max(10*time.Millisecond, s.opts.SessionTTL/10))
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case now := <-ticker.C:
			var expired []*session
			s.mu.Lock()
			for id, current := range s.sessions {
				if !now.Before(current.expires) {
					delete(s.sessions, id)
					expired = append(expired, current)
				}
			}
			for ip, entry := range s.limits {
				if now.Sub(entry.seen) > 10*time.Minute {
					delete(s.limits, ip)
				}
			}
			s.mu.Unlock()
			for _, current := range expired {
				current.stop()
			}
		}
	}
}

// UpstreamAuth prevents accidental access to the private application's HTTP
// routes without crossing the browser session gateway. The listener must also
// bind to loopback; this secret is an additional boundary, never a public login.
func UpstreamAuth(secret string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(secret) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get(UpstreamAuthHeader)), []byte(secret)) != 1 {
			http.Error(w, "private application endpoint", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type sessionContextKey struct{}
type sessionRoundTripper struct{}

// IsAuthenticatedRequest identifies requests admitted by this gateway without
// trusting headers, which a direct client could forge. Extra handlers can use
// it to ensure they are never accidentally mounted outside the gateway.
func IsAuthenticatedRequest(r *http.Request) bool {
	if r == nil || r.Context().Err() != nil {
		return false
	}
	current, ok := r.Context().Value(sessionContextKey{}).(*session)
	return ok && current != nil && current.ctx.Err() == nil && time.Now().Before(current.expires)
}

func (sessionRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	current, ok := r.Context().Value(sessionContextKey{}).(*session)
	if !ok {
		return nil, errors.New("missing authenticated session")
	}
	response, err := current.transport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	body := &trackedBody{ReadCloser: response.Body, session: current}
	if rw, ok := response.Body.(io.Writer); ok {
		body.writer = rw
	}
	current.mu.Lock()
	if current.closed {
		current.mu.Unlock()
		_ = response.Body.Close()
		return nil, context.Canceled
	}
	current.bodies[body] = struct{}{}
	current.mu.Unlock()
	response.Body = body
	return response, nil
}

type trackedBody struct {
	io.ReadCloser
	writer  io.Writer
	session *session
	once    sync.Once
}

func (b *trackedBody) Write(p []byte) (int, error) {
	if b.writer == nil {
		return 0, errors.New("response is not a bidirectional stream")
	}
	return b.writer.Write(p)
}
func (b *trackedBody) Close() error {
	var err error
	b.once.Do(func() {
		b.session.mu.Lock()
		delete(b.session.bodies, b)
		b.session.mu.Unlock()
		err = b.ReadCloser.Close()
	})
	return err
}
func (s *session) stop() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	bodies := make([]*trackedBody, 0, len(s.bodies))
	for body := range s.bodies {
		bodies = append(bodies, body)
	}
	s.mu.Unlock()
	s.cancel()
	for _, body := range bodies {
		_ = body.Close()
	}
	s.transport.CloseIdleConnections()
}
