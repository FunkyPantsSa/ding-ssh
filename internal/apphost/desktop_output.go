package apphost

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"ding-ssh/internal/models"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const desktopReplayBudget = 32 << 20

// Each generation is owned by one local/SSH session, not by any one view.
// Streams consume from the same bounded replay ring at independent offsets.
type desktopOutputs struct {
	mu       sync.Mutex
	next     uint64
	sessions map[string]*desktopOutput
}

type desktopOutput struct {
	generation uint64
	mu         sync.Mutex
	ring       outputRing
	closed     bool
	wake       map[chan struct{}]struct{}
}

func (h *desktopOutputs) start(id string) *desktopOutput {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sessions == nil {
		h.sessions = make(map[string]*desktopOutput)
	}
	if old := h.sessions[id]; old != nil {
		old.close()
	}
	h.next++
	out := &desktopOutput{generation: h.next, wake: make(map[chan struct{}]struct{})}
	h.sessions[id] = out
	// Halve per-session storage only when the global budget would overflow.
	// Avoid resizing all rings for each additional shell.
	limit := terminalReplayBytes
	for len(h.sessions)*limit > desktopReplayBudget {
		limit /= 2
	}
	out.ring.resize(limit)
	if limit < terminalReplayBytes {
		for _, other := range h.sessions {
			other.mu.Lock()
			if len(other.ring.data) > limit {
				other.ring.resize(limit)
			}
			other.mu.Unlock()
		}
	}
	return out
}

func (h *desktopOutputs) stop(id string, out *desktopOutput) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sessions[id] == out {
		delete(h.sessions, id)
		out.close()
	}
}

func (h *desktopOutputs) generation(id string) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if out := h.sessions[id]; out != nil {
		return out.generation
	}
	return 0
}

func (h *desktopOutputs) lookup(id string, generation uint64) *desktopOutput {
	h.mu.Lock()
	defer h.mu.Unlock()
	if out := h.sessions[id]; out != nil && out.generation == generation {
		return out
	}
	return nil
}

// bindTerminalOutput runs before the first PTY read. Web mode already
// subscribes to raw output and maintains its own controller/replay buffer.
func (a *App) bindTerminalOutput(id string) (func([]byte), func()) {
	var out *desktopOutput
	release := func() {}
	if a.web == nil {
		out = a.outputs.start(id)
		release = func() { a.outputs.stop(id, out) }
	}
	return func(data []byte) {
		if out != nil {
			out.publish(data)
		}
		hub := a.debugEvents.Load()
		if hub == nil && !a.isTraced(id) {
			return
		}
		if a.recordings != nil && a.recordings.Protects(id) {
			return
		}
		name := traceOutputPrefix + id
		ev := models.OutputEvent{SessionID: id, Data: base64.StdEncoding.EncodeToString(data)}
		if hub != nil {
			hub.PublishRaw(name, ev)
		}
		a.traceEvent(name, ev)
	}, release
}

func (o *desktopOutput) publish(data []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return
	}
	o.ring.append(data)
	for wake := range o.wake {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (o *desktopOutput) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	for wake := range o.wake {
		close(wake)
	}
}

// Each view can have one frame in flight and one wake-up pending. Even when
// Send blocks on a full Wails window, PTY readers and other views never wait
// for it. The first frame (even if empty) acknowledges the subscription.
func (o *desktopOutput) stream(ctx context.Context, offset uint64, send func([]byte) error) {
	wake := make(chan struct{}, 1)
	o.mu.Lock()
	if o.closed || offset > o.ring.end {
		o.mu.Unlock()
		return
	}
	o.wake[wake] = struct{}{}
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		delete(o.wake, wake)
		o.mu.Unlock()
	}()
	for first := true; ; first = false {
		o.mu.Lock()
		var frame []byte
		if first || offset < o.ring.end {
			frame = o.ring.frame(offset)
			offset = o.ring.end
		}
		closed := o.closed
		o.mu.Unlock()
		if frame != nil && send(frame) != nil {
			return
		}
		if closed {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		}
	}
}

func terminalWindow(w application.Window, id string) bool {
	return w != nil && id != "" && !strings.HasPrefix(id, "serial-") && (w.Name() == "main" || w.Name() == "terminal-"+id)
}

// ReadDesktopOutput is invoked only while a native stream is unavailable.
// Use the same byte offsets and generation as the normal binary transport.
// An empty RPC result means this generation has permanently ended.
func (a *App) ReadDesktopOutput(ctx context.Context, id string, generation, offset uint64) (string, error) {
	window, _ := ctx.Value(application.WindowKey).(application.Window)
	if !terminalWindow(window, id) {
		return "", errors.New("终端窗口会话不匹配")
	}
	if err := a.ensureUnlocked(); err != nil {
		return "", err
	}
	out := a.outputs.lookup(id, generation)
	if out == nil {
		return "", nil
	}
	out.mu.Lock()
	frame := out.ring.frame(offset)
	out.mu.Unlock()
	return base64.StdEncoding.EncodeToString(frame), nil
}

func (a *App) handleDesktopTerminal(c *application.StreamConn) {
	defer c.Close()
	var attach struct {
		terminalControlMessage
		Generation uint64 `json:"generation"`
		Offset     uint64 `json:"offset"`
	}
	if c.ReceiveJSON(&attach) != nil || attach.Action != "attach" || !terminalWindow(c.Window(), attach.SessionID) || a.ensureUnlocked() != nil {
		return
	}
	id := attach.SessionID
	out := a.outputs.lookup(id, attach.Generation)
	if out == nil {
		return
	}
	go func() {
		defer c.Close()
		out.stream(c.Context(), attach.Offset, func(data []byte) error {
			if a.idleLocked() {
				return errors.New("请先解锁主密码")
			}
			return c.Send(data)
		})
	}()
	for {
		frame, err := c.Receive()
		if err != nil || len(frame) == 0 || a.idleLocked() || a.outputs.lookup(id, attach.Generation) != out {
			return
		}
		// Literal pasted JSON must never be interpreted as host control.
		if frame[0] == 0 {
			_ = a.WriteRaw(id, frame[1:])
			continue
		}
		var msg terminalControlMessage
		if json.Unmarshal(frame, &msg) != nil || msg.SessionID != id {
			return
		}
		switch msg.Action {
		case "resize":
			if msg.Cols > 0 && msg.Rows > 0 {
				_ = a.Resize(id, msg.Cols, msg.Rows)
			}
		case "input_interactive":
			_ = a.WriteRawInteractive(id, []byte(msg.Data), msg.Command)
		default:
			return
		}
	}
}
