package apphost

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"ding-ssh/internal/webserver"
	"github.com/coder/websocket"
)

const (
	webSocketQueueBytes     = 1 << 20
	webSocketQueueFrames    = 64
	webSocketMaxConnections = 256
	webSocketMaxInputBytes  = 64 << 20 // Matches Wails terminal input frames.
)

var errWebSocketClosed = errors.New("browser socket closed")

// Browser sockets are served by the authenticated gateway, rather than Wails'
// internal HTTP mux, whose WebSocket routes bypass asset middleware.
type webSocket struct {
	conn    *websocket.Conn
	ctx     context.Context
	kind    websocket.MessageType
	in      chan []byte
	out     chan []byte
	done    chan struct{}
	written chan struct{}
	mu      sync.Mutex
	closed  bool
	queued  int
}

func newWebSocket(ctx context.Context, conn *websocket.Conn, kind websocket.MessageType) *webSocket {
	s := &webSocket{conn: conn, ctx: ctx, kind: kind, in: make(chan []byte, 1), out: make(chan []byte, webSocketQueueFrames), done: make(chan struct{}), written: make(chan struct{})}
	if kind == websocket.MessageBinary {
		conn.SetReadLimit(webSocketMaxInputBytes)
	}
	go s.read()
	go s.write()
	return s
}

func (s *webSocket) Receive() ([]byte, error) {
	select {
	case <-s.done:
		return nil, errWebSocketClosed
	case data := <-s.in:
		return data, nil
	}
}

func (s *webSocket) TrySend(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return errWebSocketClosed
	}
	if len(data) > webSocketQueueBytes-s.queued {
		return errors.New("browser socket output buffer is full")
	}
	select {
	case s.out <- data:
		s.queued += len(data)
		return nil
	default:
		return errors.New("browser socket output buffer is full")
	}
}

// Close unblocks the terminal handler without performing network I/O under
// its runtime lock. The writer drains accepted frames (including takeover)
// before closing; request/session cancellation always aborts immediately.
func (s *webSocket) Close() error {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.done)
	}
	s.mu.Unlock()
	return nil
}

func (s *webSocket) abort() {
	_ = s.Close()
	_ = s.conn.CloseNow()
}

func (s *webSocket) read() {
	defer s.Close()
	for {
		_, data, err := s.conn.Read(s.ctx)
		if err != nil {
			return
		}
		select {
		case s.in <- data:
		case <-s.done:
			return
		}
	}
}

func (s *webSocket) write() {
	defer close(s.written)
	defer s.abort()
	write := func(data []byte) error {
		s.mu.Lock()
		s.queued -= len(data)
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		return s.conn.Write(ctx, s.kind, data)
	}
	for {
		select {
		case <-s.ctx.Done():
			return
		case data := <-s.out:
			if write(data) != nil {
				return
			}
		case <-s.done:
			for {
				select {
				case data := <-s.out:
					if write(data) != nil {
						return
					}
				default:
					return
				}
			}
		}
	}
}

func (f *WebFacade) acceptWebSocket(w http.ResponseWriter, r *http.Request, kind websocket.MessageType) *webSocket {
	if !webserver.IsAuthenticatedRequest(r) {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return nil
	}
	runtime := f.app.web
	runtime.mu.Lock()
	if runtime.closed || runtime.socketCount >= webSocketMaxConnections {
		runtime.mu.Unlock()
		http.Error(w, "browser socket capacity reached", http.StatusServiceUnavailable)
		return nil
	}
	runtime.socketCount++
	runtime.mu.Unlock()
	// The gateway has already validated Origin against --public-origin or
	// Host. Repeating a Host-only check would reject reverse-proxy origins.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		runtime.mu.Lock()
		runtime.socketCount--
		runtime.mu.Unlock()
		return nil
	}
	socket := newWebSocket(r.Context(), conn, kind)
	runtime.mu.Lock()
	if runtime.sockets == nil {
		runtime.sockets = make(map[*webSocket]struct{})
	}
	runtime.sockets[socket] = struct{}{}
	closed := runtime.closed
	runtime.mu.Unlock()
	if closed {
		socket.abort()
	}
	return socket
}

func (f *WebFacade) releaseWebSocket(socket *webSocket) {
	_ = socket.Close()
	<-socket.written
	w := f.app.web
	w.mu.Lock()
	delete(w.events, socket)
	delete(w.sockets, socket)
	w.socketCount--
	w.mu.Unlock()
}

func (f *WebFacade) serveWebEvents(w http.ResponseWriter, r *http.Request) {
	socket := f.acceptWebSocket(w, r, websocket.MessageText)
	if socket == nil {
		return
	}
	defer f.releaseWebSocket(socket)
	runtime := f.app.web
	runtime.mu.Lock()
	if runtime.events == nil {
		runtime.events = make(map[*webSocket]struct{})
	}
	runtime.events[socket] = struct{}{}
	runtime.mu.Unlock()
	for {
		if _, err := socket.Receive(); err != nil {
			return
		}
	}
}

func (f *WebFacade) serveWebTerminal(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("name") != "terminal" {
		http.NotFound(w, r)
		return
	}
	socket := f.acceptWebSocket(w, r, websocket.MessageBinary)
	if socket == nil {
		return
	}
	defer f.releaseWebSocket(socket)
	f.app.handleWebTerminal(socket)
}

func (w *webRuntime) emit(name string, data ...any) {
	var payload any
	if len(data) == 1 {
		payload = data[0]
	} else if len(data) > 1 {
		payload = data
	}
	frame, err := json.Marshal(struct {
		Name string `json:"name"`
		Data any    `json:"data"`
	}{name, payload})
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for socket := range w.events {
		if socket.TrySend(frame) != nil {
			_ = socket.Close()
		}
	}
}
