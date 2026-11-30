package apphost

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"ding-ssh/internal/models"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const webReplayBytes = 256 * 1024

type webRuntime struct {
	mu          sync.Mutex
	sessions    map[string]*webSession
	allowLocal  bool
	retention   time.Duration
	sockets     map[*webSocket]struct{}
	events      map[*webSocket]struct{}
	socketCount int
	closed      bool
}

type webTerminalConn interface {
	Receive() ([]byte, error)
	TrySend([]byte) error
	Close() error
}

type webSession struct {
	info        WebSessionInfo
	buffer      []byte
	offset      uint64
	controller  webTerminalConn
	timer       *time.Timer
	expiry      uint64
	unsubscribe func()
}

type WebSessionInfo struct {
	SessionID  string               `json:"sessionId"`
	ServerName string               `json:"serverName"`
	Host       string               `json:"host"`
	User       string               `json:"user"`
	Kind       string               `json:"kind"`
	Status     models.SessionStatus `json:"status"`
	Node       models.ServerNode    `json:"node"`
}

// ConfigureWeb keeps Wails RPC while the authenticated gateway serves browser
// events and terminal streams, and omits native UI setup.
// It is deliberately not a method on a registered RPC service.
func ConfigureWeb(a *App, runtime *application.App) {
	a.desktop = runtime
}

func (w *webRuntime) close() {
	w.mu.Lock()
	w.closed = true
	entries := w.sessions
	w.sessions = make(map[string]*webSession)
	sockets := w.sockets
	w.sockets = make(map[*webSocket]struct{})
	w.events = make(map[*webSocket]struct{})
	w.mu.Unlock()
	for socket := range sockets {
		socket.abort()
	}
	for _, entry := range entries {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		if entry.controller != nil {
			_ = entry.controller.Close()
		}
		if entry.unsubscribe != nil {
			entry.unsubscribe()
		}
	}
}

func (w *webRuntime) updateStatus(id string, status models.SessionStatus) {
	w.mu.Lock()
	if entry := w.sessions[id]; entry != nil {
		entry.info.Status = status
	}
	w.mu.Unlock()
}

func (f *WebFacade) remember(id string, node models.ServerNode, kind string) error {
	w := f.app.web
	node.Password, node.KeyContent, node.KeyPath = "", "", ""
	node.RuntimePassphrases, node.ResolvedJumps = nil, nil
	w.mu.Lock()
	if _, exists := w.sessions[id]; exists || w.closed {
		w.mu.Unlock()
		return errors.New("session ID already exists")
	}
	entry := &webSession{info: WebSessionInfo{SessionID: id, ServerName: node.Name, Host: node.Host, User: node.User, Kind: kind, Status: models.StatusConnecting, Node: node}}
	w.sessions[id] = entry
	// Publish the subscription and entry together so an overlapping disconnect
	// cannot remove the entry before its unsubscribe function is installed.
	entry.unsubscribe = f.app.RegisterTerminalStream(id, func(data []byte) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.sessions[id] != entry {
			return
		}
		start := entry.offset
		entry.offset += uint64(len(data))
		entry.buffer = append(entry.buffer, data...)
		if len(entry.buffer) > webReplayBytes {
			entry.buffer = append([]byte(nil), entry.buffer[len(entry.buffer)-webReplayBytes:]...)
		}
		if entry.controller != nil {
			frame := webOutputFrame(start, data)
			if err := entry.controller.TrySend(frame); err != nil {
				go entry.controller.Close()
			}
		}
	})
	w.mu.Unlock()
	return nil
}

func webOutputFrame(offset uint64, data []byte) []byte {
	frame := make([]byte, 8+len(data))
	binary.BigEndian.PutUint64(frame, offset)
	copy(frame[8:], data)
	return frame
}

func (f *WebFacade) forget(id string) {
	w := f.app.web
	w.mu.Lock()
	entry := w.sessions[id]
	delete(w.sessions, id)
	w.mu.Unlock()
	if entry == nil {
		return
	}
	if entry.timer != nil {
		entry.timer.Stop()
	}
	if entry.controller != nil {
		_ = entry.controller.Close()
	}
	if entry.unsubscribe != nil {
		entry.unsubscribe()
	}
}

func (f *WebFacade) markConnected(id string) {
	w := f.app.web
	w.mu.Lock()
	if entry := w.sessions[id]; entry != nil {
		entry.info.Status = models.StatusConnected
		f.armExpiryLocked(id, entry)
	}
	w.mu.Unlock()
}

// Caller holds the runtime lock. The timer rechecks identity and attachment,
// so a stale browser cannot expire a session another connection has reclaimed.
func (f *WebFacade) armExpiryLocked(id string, entry *webSession) {
	if entry.timer != nil {
		entry.timer.Stop()
	}
	entry.expiry++
	expiry := entry.expiry
	entry.timer = time.AfterFunc(f.app.web.retention, func() {
		w := f.app.web
		w.mu.Lock()
		if w.sessions[id] != entry || entry.controller != nil || entry.expiry != expiry {
			w.mu.Unlock()
			return
		}
		delete(w.sessions, id)
		w.mu.Unlock()
		if entry.unsubscribe != nil {
			entry.unsubscribe()
		}
		_ = f.app.Disconnect(id)
	})
}

func (f *WebFacade) GetWebSessions() []WebSessionInfo {
	w := f.app.web
	w.mu.Lock()
	defer w.mu.Unlock()
	list := make([]WebSessionInfo, 0, len(w.sessions))
	for _, entry := range w.sessions {
		if entry.info.Status == models.StatusConnected && entry.controller == nil {
			list = append(list, entry.info)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].SessionID < list[j].SessionID })
	return list
}

func (f *WebFacade) AttachWebSession(id string, cols, rows int) (models.ConnectResult, error) {
	if err := f.app.ensureUnlocked(); err != nil {
		return models.ConnectResult{}, err
	}
	w := f.app.web
	w.mu.Lock()
	entry := w.sessions[id]
	if entry != nil {
		f.armExpiryLocked(id, entry)
	}
	w.mu.Unlock()
	if entry == nil {
		return models.ConnectResult{}, errors.New("session no longer exists")
	}
	if cols > 0 && rows > 0 {
		_ = f.app.Resize(id, cols, rows)
	}
	return models.ConnectResult{SessionID: id, Server: entry.info.ServerName}, nil
}

func (f *WebFacade) DetachWebSession(id string) {
	w := f.app.web
	w.mu.Lock()
	defer w.mu.Unlock()
	if entry := w.sessions[id]; entry != nil && entry.controller == nil {
		f.armExpiryLocked(id, entry)
	}
}

func (a *App) handleWebTerminal(c webTerminalConn) {
	defer c.Close()
	f := &WebFacade{app: a}
	w := a.web
	var current string
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if entry := w.sessions[current]; entry != nil && entry.controller == c {
			entry.controller = nil
			f.armExpiryLocked(current, entry)
		}
	}()
	for {
		data, err := c.Receive()
		if err != nil {
			return
		}
		if a.ensureUnlocked() != nil {
			return
		}
		var msg struct {
			terminalControlMessage
			Offset uint64 `json:"offset"`
		}
		if len(data) > 0 && data[0] == '{' && json.Unmarshal(data, &msg) == nil && msg.Action != "" {
			if msg.Action == "attach" {
				if current != "" {
					return
				}
				w.mu.Lock()
				entry := w.sessions[msg.SessionID]
				if entry == nil {
					w.mu.Unlock()
					return
				}
				if old := entry.controller; old != nil && old != c {
					_ = old.TrySend(webOutputFrame(^uint64(0), []byte(`{"action":"taken-over"}`)))
					_ = old.Close()
				}
				current = msg.SessionID
				entry.controller = c
				if entry.timer != nil {
					entry.timer.Stop()
				}
				base := entry.offset - uint64(len(entry.buffer))
				start := max(base, min(msg.Offset, entry.offset))
				if len(entry.buffer) > 0 && start < entry.offset {
					err = c.TrySend(webOutputFrame(start, entry.buffer[start-base:]))
				}
				w.mu.Unlock()
				if err != nil {
					return
				}
				continue
			}
			w.mu.Lock()
			entry := w.sessions[current]
			active := entry != nil && entry.controller == c
			w.mu.Unlock()
			if !active {
				return
			}
			if msg.SessionID != "" && msg.SessionID != current {
				return
			}
			switch msg.Action {
			case "resize":
				if msg.Cols > 0 && msg.Rows > 0 {
					_ = a.Resize(current, msg.Cols, msg.Rows)
				}
			case "input":
				_ = a.WriteRaw(current, []byte(msg.Data))
			case "input_interactive":
				_ = a.WriteRawInteractive(current, []byte(msg.Data), msg.Command)
			}
			continue
		}
		w.mu.Lock()
		entry := w.sessions[current]
		active := entry != nil && entry.controller == c
		w.mu.Unlock()
		if !active {
			return
		}
		_ = a.WriteRaw(current, data)
	}
}
