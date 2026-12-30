package recording

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"sync/atomic"
	"time"
)

const (
	sessionQueue = 256
	queueBudget  = 16 << 20
)

type Terminal struct {
	SessionID string
	Kind      string
	Target    string
	Name      string
	ServerID  string
	Encoding  string
	Cols      int
	Rows      int
}

type State struct {
	Status        string `json:"status"`
	Detail        string `json:"detail"`
	ID            string `json:"id"`
	CompactStatus bool   `json:"compactStatus"`
}

type Capture struct {
	service                            *Service
	term                               Terminal
	number                             uint64
	previous                           string
	current                            *captureWriter
	paused, transfer, muted, submitted bool
	problem                            bool
	failure                            string
	input                              lineText
	decoder                            streamDecoder
	prompt                             lineText
	// Prefixes are recognized before either direction reaches the writer.
	zOut, zIn                   []byte
	finishIn, finishOut         bool
	finishSender                byte
	finishTailIn, finishTailOut []byte
}

type captureWriter struct {
	events    chan Event
	done      chan struct{}
	config    Config
	roots     []string
	key, salt []byte
	groupKey  []byte
	metadata  Metadata
	start     time.Time
	failed    atomic.Bool
}

func randomID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func (s *Service) Begin(term Terminal) *Capture {
	if term.Cols <= 0 {
		term.Cols = 80
	}
	if term.Rows <= 0 {
		term.Rows = 24
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.number++
	c := &Capture{service: s, term: term, number: s.number, decoder: newDecoder(term.Encoding)}
	if prior := s.live[term.SessionID]; prior != nil {
		prior.finishLocked(false)
		c.previous = prior.previous
	} else if old := s.recent[term.SessionID]; old != "" {
		c.previous = old
		delete(s.recent, term.SessionID)
	}
	if s.closed {
		return nil
	}
	s.live[term.SessionID] = c
	c.startLocked(false)
	return c
}

func (c *Capture) enabledLocked() bool {
	config := c.service.config
	if !config.Enabled {
		return false
	}
	switch c.term.Kind {
	case "local":
		return config.Local
	case "serial":
		return config.Serial
	case "ssh":
		if config.SSH {
			for _, id := range config.Excluded {
				if c.term.ServerID == id {
					return false
				}
			}
			return true
		}
	}
	return false
}

func (c *Capture) startLocked(midway bool) {
	s := c.service
	if !c.enabledLocked() || s.locked || c.paused || c.transfer || c.current != nil || c.problem ||
		(s.config.Format == "encrypted" && len(s.key) == 0) {
		return
	}
	now := time.Now()
	_, zone := now.Zone()
	enc := c.term.Encoding
	if enc == "" {
		enc = "utf-8"
	}
	w := &captureWriter{
		events: make(chan Event, sessionQueue), done: make(chan struct{}), groupKey: s.config.GroupKey,
		start: now, config: s.config.Config, roots: s.config.Roots, key: bytes.Clone(s.key), salt: bytes.Clone(s.config.Salt),
		metadata: Metadata{ID: randomID(), Previous: c.previous, Kind: c.term.Kind, Target: c.term.Target,
			Name: c.term.Name, Encoding: enc, Number: c.number, OutputOnly: s.config.OutputOnly, Started: now.UnixMilli(), Zone: zone, Midway: midway},
	}
	if w.key != nil {
		s.rememberDisplayNameLocked(serverBucket(w.metadata, w.groupKey), w.metadata.Name)
	}
	c.current = w
	c.previous = w.metadata.ID
	s.active[w.metadata.ID] = w
	s.writers.Add(1)
	go s.writeCapture(c, w)
	c.queueLocked(Event{Kind: "resize", Cols: max(1, min(500, c.term.Cols)), Rows: max(1, min(300, c.term.Rows))}, now)
}

func (c *Capture) queueLocked(event Event, now time.Time) {
	w := c.current
	if w == nil || w.failed.Load() {
		return
	}
	event.At = now.UnixMilli()
	event.Offset = max(0, now.Sub(w.start).Milliseconds())
	cost := int64(len(event.Data) + len(event.Text) + 128)
	if len(w.events) == cap(w.events) || c.service.queued.Load()+cost > queueBudget {
		w.failed.Store(true)
		c.problem = true
		c.failure = "录制写入队列已满"
		c.finishLocked(false)
		return
	}
	c.service.queued.Add(cost)
	w.events <- event
}

func (c *Capture) resetInputLocked() {
	clear(c.input.line)
	c.input = lineText{}
	c.decoder = newDecoder(c.term.Encoding)
}

func (c *Capture) finishLocked(normal bool) {
	c.resetInputLocked()
	if w := c.current; w != nil {
		c.current = nil
		if !normal {
			w.failed.Store(true)
		}
		close(w.events)
	}
}

func (c *Capture) Close(normal bool) {
	if c == nil {
		return
	}
	s := c.service
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live[c.term.SessionID] != c {
		return
	}
	c.finishLocked(normal)
	delete(s.live, c.term.SessionID)
	if len(s.recent) >= 1024 {
		clear(s.recent)
	}
	if c.previous != "" {
		s.recent[c.term.SessionID] = c.previous
	}
}

func (c *Capture) Size(cols, rows int) {
	if c == nil {
		return
	}
	s := c.service
	s.mu.Lock()
	defer s.mu.Unlock()
	c.term.Cols, c.term.Rows = cols, rows
	if !c.paused && !s.locked && !c.transfer && cols > 0 && cols <= 500 && rows > 0 && rows <= 300 {
		c.queueLocked(Event{Kind: "resize", Cols: cols, Rows: rows}, time.Now())
	}
}

var passwordPrompt = regexp.MustCompile(`(?i)(?:password|passphrase|密码|口令)[^\r\n:：]{0,80}[:：][ \t]*$`)
var transferSignatures = [][]byte{[]byte("**\x18B"), []byte("*\x18A"), []byte("*\x18C"), []byte("*\x18B"), []byte("\x18\x18\x18\x18\x18")}

// Keep only a possible protocol prefix, never a terminal or file payload.
func protocolBoundary(tail *[]byte, data []byte) (safe []byte, found bool) {
	if len(*tail) > 0 {
		data = append(bytes.Clone(*tail), data...)
	}
	*tail = (*tail)[:0]
	cut := len(data)
	for _, signature := range transferSignatures {
		if i := bytes.Index(data, signature); i >= 0 {
			cut = min(cut, i)
			found = true
		}
	}
	if !found {
		for _, signature := range transferSignatures {
			for n := 1; n < len(signature) && n <= len(data); n++ {
				if bytes.HasSuffix(data, signature[:n]) {
					cut = min(cut, len(data)-n)
				}
			}
		}
		*tail = append(*tail, data[cut:]...)
	}
	return data[:cut], found
}

func (c *Capture) beginSensitiveLocked(now time.Time) {
	if !c.muted {
		c.queueLocked(Event{Kind: "filtered"}, now)
	}
	c.muted = true
	c.resetInputLocked()
}

// Sensitive is called before writing a known credential, so its immediate echo
// cannot race with a subsequent input callback.
func (c *Capture) ExpectSensitive() {
	if c == nil {
		return
	}
	c.service.mu.Lock()
	defer c.service.mu.Unlock()
	c.beginSensitiveLocked(time.Now())
}

func (c *Capture) Sensitive() {
	if c == nil {
		return
	}
	c.service.mu.Lock()
	defer c.service.mu.Unlock()
	c.beginSensitiveLocked(time.Now())
	c.submitted = true
}

func (c *Capture) Output(data []byte) {
	c.stream(data, false)
}

func (c *Capture) Input(data []byte) {
	c.stream(data, true)
}

// ZFIN uses the hexadecimal ZMODEM header with zero flags and its CRC16.
// Require ZFIN from both endpoints and the sender's final OO. With an
// aborted or unrecognized exchange, the safe boundary is a new connection.
var zfin = []byte("**\x18B0800000000022d")

func (c *Capture) finishTransferLocked(data []byte, input bool, now time.Time) {
	tail, own, other, direction := &c.finishTailOut, &c.finishOut, &c.finishIn, byte(1)
	if input {
		tail, own, other, direction = &c.finishTailIn, &c.finishIn, &c.finishOut, byte(2)
	}
	if len(*tail) > 0 {
		data = append(bytes.Clone(*tail), data...)
	}
	*tail = (*tail)[:0]
	if !*own {
		i := bytes.Index(data, zfin)
		if i < 0 {
			for n := min(len(data), len(zfin)-1); n > 0; n-- {
				if bytes.HasSuffix(data, zfin[:n]) {
					*tail = append(*tail, data[len(data)-n:]...)
					break
				}
			}
			return
		}
		*own = true
		if !*other {
			c.finishSender = direction
		}
		data = data[i+len(zfin):]
	}
	if !*other || c.finishSender != direction {
		return
	}
	data = bytes.TrimLeft(data, "\r\n\x11\x13\x8a")
	if bytes.HasPrefix(data, []byte("OO")) {
		c.transfer = false
		c.finishSender = 0
		c.finishIn, c.finishOut = false, false
		c.finishTailIn, c.finishTailOut = nil, nil
		c.zOut, c.zIn = nil, nil
		c.prompt = lineText{}
		if !c.paused && !c.service.locked {
			c.startLocked(true)
			c.queueLocked(Event{Kind: "transfer-end"}, now)
		}
	} else if string(data) == "O" {
		*tail = append(*tail, 'O')
	}
}

func (c *Capture) stream(data []byte, input bool) {
	if c == nil || len(data) == 0 {
		return
	}
	s := c.service
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.live[c.term.SessionID] != c {
		return
	}
	now := time.Now()
	if c.transfer {
		c.finishTransferLocked(data, input, now)
		return
	}
	tail := &c.zOut
	if input {
		tail = &c.zIn
	}
	data, transfer := protocolBoundary(tail, data)
	if transfer {
		c.transfer = true
		c.resetInputLocked()
		if !c.paused && !s.locked {
			c.queueLocked(Event{Kind: "transfer"}, now)
		}
		return
	}
	if c.paused || s.locked || c.current == nil {
		return
	}
	if input {
		if c.muted {
			c.submitted = c.submitted || bytes.ContainsAny(data, "\r\n\x03\x04")
			return
		}
		if !s.config.OutputOnly {
			data = c.decoder.feed(data)
			c.input.feed(data, now, true, func(at time.Time, text string) {
				c.queueLocked(Event{Kind: "input", Text: text}, at)
			})
		}
		return
	}
	if c.muted {
		if !c.submitted {
			return
		}
		end := bytes.IndexByte(data, '\n')
		if end < 0 {
			// Retain only a sanitized suffix to detect a password retry
			// with no line break. The suppressed bytes never hit disk.
			return
		}
		data = data[end+1:]
		c.muted, c.submitted = false, false
		c.prompt = lineText{}
	}
	if len(data) > 0 {
		// A bounded suffix suffices for split or colored password prompts.
		c.prompt.feed(data, now, false, func(time.Time, string) {})
		for len(data) > 0 {
			n := min(maxData, len(data))
			c.queueLocked(Event{Kind: "output", Data: bytes.Clone(data[:n])}, now)
			data = data[n:]
		}
		if passwordPrompt.Match(c.prompt.line) {
			c.beginSensitiveLocked(now)
		}
	}
}

func (s *Service) States() map[string]State {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]State)
	for id, c := range s.live {
		if !c.enabledLocked() {
			continue
		}
		state := State{ID: c.previous, Status: "recording", CompactStatus: s.config.CompactStatus}
		switch {
		case c.problem || (c.current != nil && c.current.failed.Load()):
			state.Status, state.Detail = "error", c.failure
		case c.transfer:
			state.Status = "transfer"
		case c.paused:
			state.Status = "paused"
		case s.locked || c.current == nil:
			state.Status = "locked"
			if !s.locked && s.reloadWriter != nil && len(s.key) == 0 {
				state.Detail = "录制密钥不可用，请重新保存录制设置"
			}
		}
		out[id] = state
	}
	return out
}

func (s *Service) Pause(ids []string, pause bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed {
		return ErrLocked
	}
	if !pause {
		for _, id := range ids {
			if c := s.live[id]; c != nil && c.enabledLocked() && c.transfer {
				return errors.New("请等待 Zmodem 完成；无法识别结束时请重新连接终端")
			}
		}
	}
	found := false
	for _, id := range ids {
		c := s.live[id]
		if c == nil || !c.enabledLocked() {
			continue
		}
		found = true
		now := time.Now()
		if pause {
			if !c.paused {
				c.queueLocked(Event{Kind: "pause"}, now)
				c.paused = true
			}
			c.resetInputLocked()
			c.prompt = lineText{}
		} else if c.paused || c.problem {
			retrying := c.problem
			c.paused, c.problem = false, false
			c.zOut, c.zIn = nil, nil
			c.startLocked(true)
			kind := "resume"
			if retrying {
				kind = "gap"
			}
			c.queueLocked(Event{Kind: kind}, now)
		}
	}
	if !found {
		return errors.New("当前终端没有启用录制")
	}
	return nil
}

func (s *Service) Protects(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.live[id]
	return c != nil && c.enabledLocked()
}

func (s *Service) lockCaptures() {
	for _, c := range s.live {
		if !c.paused && !c.transfer {
			c.queueLocked(Event{Kind: "pause"}, time.Now())
		}
		c.finishLocked(true)
		c.prompt = lineText{}
	}
	clear(s.key)
	s.key = nil
}

func (s *Service) Size(id string, cols, rows int) {
	s.mu.Lock()
	c := s.live[id]
	s.mu.Unlock()
	if c != nil && c.term.Kind == "serial" {
		c.Size(cols, rows)
	}
}
