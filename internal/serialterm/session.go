package serialterm

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"ding-ssh/internal/models"
	"ding-ssh/internal/recording"
)

const (
	readLimit   = 16 << 10
	bufferLimit = 512 << 10
	WriteLimit  = 4 << 10
)

type session struct {
	capture                            *recording.Capture
	id                                 string
	mu                                 sync.Mutex
	done, stopping, cancelled, changed chan struct{}
	port                               Port
	info                               models.SerialPortInfo
	status, code                       string
	buffer                             []byte
	offset                             int64
	pending                            models.SerialReadBatch
	reading                            bool
	writer                             chan struct{}
}

func newSession(id string) *session {
	return &session{id: id, status: "opening", done: make(chan struct{}), stopping: make(chan struct{}), cancelled: make(chan struct{}), changed: make(chan struct{}, 1)}
}

func (s *session) isStopping() bool {
	select {
	case <-s.stopping:
		return true
	default:
		return false
	}
}

func (s *session) signal() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

func (s *session) stop(status, code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if status == "closed" {
		select {
		case <-s.cancelled:
		default:
			close(s.cancelled)
		}
	}
	if !s.isStopping() {
		s.status, s.code = status, code
		close(s.stopping)
	}
}

func (s *session) readDevice() {
	var block [4096]byte
	for !s.isStopping() {
		n, err := s.port.Read(block[:])
		s.mu.Lock()
		space := bufferLimit - len(s.buffer)
		n = max(0, min(n, len(block)))
		s.capture.Output(block[:n])
		stored := min(n, space)
		if wanted := len(s.buffer) + stored; wanted > cap(s.buffer) {
			capacity := min(bufferLimit, max(wanted, 4096, cap(s.buffer)*2))
			expanded := make([]byte, len(s.buffer), capacity)
			copy(expanded, s.buffer)
			s.buffer = expanded
		}
		s.buffer = append(s.buffer, block[:stored]...)
		if n > 0 {
			s.signal()
		}
		s.mu.Unlock()
		if n > space {
			s.stop("disconnected", "rx_overflow")
			return
		}
		if err != nil {
			code := "read_failed"
			if errors.Is(err, io.EOF) {
				code = "device_lost"
			}
			s.stop("disconnected", code)
			return
		}
		if n == 0 {
			// Some devices/drivers return early even when a read timeout is set.
			select {
			case <-time.After(5 * time.Millisecond):
			case <-s.stopping:
			}
		}
	}
}

func (m *Manager) Read(ctx context.Context, id string, offset int64) (models.SerialReadBatch, *models.SerialError) {
	s := m.get(id)
	if s == nil {
		return models.SerialReadBatch{}, failure("session_expired")
	}
	s.mu.Lock()
	if s.reading || s.status == "opening" {
		s.mu.Unlock()
		return models.SerialReadBatch{}, failure("invalid_read")
	}
	s.reading = true
	defer func() { s.reading = false; s.mu.Unlock() }()
	if s.pending.NextOffset > s.offset && offset == s.pending.NextOffset {
		s.buffer = s.buffer[offset-s.offset:]
		s.offset = offset
		s.pending = models.SerialReadBatch{}
	}
	if s.offset != offset {
		return models.SerialReadBatch{}, failure("invalid_read")
	}
	if s.pending.NextOffset > offset {
		return s.pending, nil
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	for len(s.buffer) == 0 && !s.isStopping() {
		s.mu.Unlock()
		ready := true
		select {
		case <-ctx.Done():
			s.mu.Lock()
			return models.SerialReadBatch{}, failure("closing")
		case <-s.stopping:
		case <-s.changed:
		case <-timer.C:
			ready = false
		}
		s.mu.Lock()
		if !ready {
			break
		}
	}
	if len(s.buffer) > 0 && len(s.buffer) < readLimit && !s.isStopping() {
		s.mu.Unlock()
		select {
		case <-time.After(5 * time.Millisecond):
		case <-s.stopping:
		case <-ctx.Done():
		}
		s.mu.Lock()
	}
	n := min(len(s.buffer), readLimit)
	batch := models.SerialReadBatch{
		SessionID: id, Offset: offset, NextOffset: offset + int64(n), Status: "connected",
		DataBase64: base64.StdEncoding.EncodeToString(s.buffer[:n]),
	}
	// Read the final tail before reporting disconnection. The reader can have
	// one final block in flight when another operation initiates cancellation.
	if n == len(s.buffer) && s.isStopping() {
		s.mu.Unlock()
		select {
		case <-s.done:
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
		s.mu.Lock()
		select {
		case <-s.done:
			if n == len(s.buffer) {
				batch.Status, batch.ErrorCode = s.status, s.code
			}
		default:
		}
	}
	if n > 0 {
		s.pending = batch
	}
	return batch, nil
}

func (m *Manager) Write(ctx context.Context, id string, bytes []byte) (int, *models.SerialError) {
	s := m.get(id)
	if s == nil {
		return 0, failure("session_expired")
	}
	if len(bytes) == 0 || len(bytes) > WriteLimit {
		return 0, Invalid("data")
	}
	s.mu.Lock()
	if s.status != "connected" {
		s.mu.Unlock()
		return 0, failure("closing")
	}
	if s.writer != nil {
		s.mu.Unlock()
		return 0, failure("write_busy")
	}
	done := make(chan struct{})
	s.writer = done
	s.mu.Unlock()
	type outcome struct {
		n   int
		err error
	}
	results := make(chan outcome, 1)
	go func() {
		n := 0
		var err error
		for n < len(bytes) && !s.isStopping() {
			var count int
			count, err = s.port.Write(bytes[n:])
			count = max(0, min(count, len(bytes)-n))
			s.capture.Input(bytes[n : n+count])
			n += count
			if err != nil {
				break
			}
			if count <= 0 {
				err = io.ErrShortWrite
				break
			}
		}
		if err == nil && n < len(bytes) {
			err = io.ErrShortWrite
		}
		if err != nil {
			code := "write_failed"
			if errors.Is(err, os.ErrDeadlineExceeded) {
				code = "write_timeout"
			}
			s.stop("disconnected", code)
		}
		s.mu.Lock()
		s.writer = nil
		close(done)
		s.mu.Unlock()
		results <- outcome{n, err}
	}()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case result := <-results:
		if result.err != nil {
			code := "write_failed"
			if errors.Is(result.err, os.ErrDeadlineExceeded) {
				code = "write_timeout"
			}
			return result.n, &models.SerialError{Code: code, Written: result.n, Retryable: true}
		}
		return result.n, nil
	case <-timer.C:
		s.stop("disconnected", "write_timeout")
		return 0, failure("write_timeout")
	case <-ctx.Done():
		s.stop("disconnected", "write_failed")
		return 0, failure("write_failed")
	}
}
