package serialterm

import (
	"context"
	"errors"
	"sync"
	"time"

	"ding-ssh/internal/models"
	"ding-ssh/internal/recording"
)

type Port interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	SetReadTimeout(time.Duration) error
	Close() error
}

type Driver interface {
	Enumerate() ([]models.SerialPortInfo, error)
	Open(models.SerialPortInfo, models.SerialOptions) (Port, error)
}

const (
	openTimeout  = 5 * time.Second
	closeTimeout = 2 * time.Second
	retention    = 30 * time.Second
	maxSessions  = 128
)

func failure(code string) *models.SerialError {
	return &models.SerialError{Code: code, Retryable: true}
}

type Manager struct {
	recorder  *recording.Service
	driver    Driver
	mu        sync.Mutex
	sessions  map[string]*session
	owners    map[string]string
	cancelled map[string]time.Time
	stopped   bool
}

func New(driver Driver) *Manager {
	return &Manager{
		driver: driver, sessions: make(map[string]*session),
		owners: make(map[string]string), cancelled: make(map[string]time.Time),
	}
}

func (m *Manager) SetRecorder(r *recording.Service) { m.recorder = r }

func (m *Manager) Ports() ([]models.SerialPortInfo, *models.SerialError) {
	ports, err := m.driver.Enumerate()
	if err != nil {
		return nil, failure("enumeration_failed")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range ports {
		ports[i].BusyInApp = m.owners[ports[i].Key] != ""
	}
	return ports, nil
}

// Begin registers synchronously so page invalidation can cancel every prior call.
func (m *Manager) Begin(request models.SerialOpenRequest) (*Pending, *models.SerialError) {
	if !ValidSessionID(request.SessionID) {
		return nil, Invalid("sessionId")
	}
	options, err := Validate(request.Options)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for id, until := range m.cancelled {
		if !until.After(now) {
			delete(m.cancelled, id)
		}
	}
	id := request.SessionID
	if m.stopped || m.cancelled[id].After(now) || m.sessions[id] != nil || len(m.sessions) >= maxSessions {
		return nil, failure("closing")
	}
	s := newSession(id)
	m.sessions[id] = s
	p := &Pending{session: s, result: make(chan openResult, 1)}
	go m.run(p, options)
	return p, nil
}

type openResult struct {
	connection models.SerialConnection
	err        *models.SerialError
}

type Pending struct {
	session *session
	result  chan openResult
}

func (p *Pending) Wait(ctx context.Context) (models.SerialConnection, *models.SerialError) {
	timer := time.NewTimer(openTimeout)
	defer timer.Stop()
	select {
	case result := <-p.result:
		if p.Cancelled() || ctx.Err() != nil {
			p.session.stop("closed", "")
			return models.SerialConnection{}, failure("closing")
		}
		return result.connection, result.err
	case <-ctx.Done():
		p.session.stop("closed", "")
		return models.SerialConnection{}, failure("closing")
	case <-timer.C:
		p.session.stop("closed", "")
		return models.SerialConnection{}, failure("open_timeout")
	case <-p.session.cancelled:
		return models.SerialConnection{}, failure("closing")
	}
}

func (p *Pending) Cancelled() bool {
	select {
	case <-p.session.cancelled:
		return true
	default:
		return false
	}
}

func (m *Manager) run(p *Pending, options models.SerialOptions) {
	s := p.session
	key := ""
	keep := false
	var rejected *models.SerialError
	defer func() {
		if rejected != nil {
			p.result <- openResult{err: rejected}
		}
	}()
	defer func() {
		m.mu.Lock()
		if m.owners[key] == s.id {
			delete(m.owners, key)
		}
		remove := func() {
			if m.sessions[s.id] == s {
				delete(m.sessions, s.id)
			}
		}
		if keep {
			time.AfterFunc(retention, func() {
				m.mu.Lock()
				defer m.mu.Unlock()
				remove()
			})
		} else {
			remove()
		}
		close(s.done)
		m.mu.Unlock()
	}()
	reject := func(err *models.SerialError) { rejected = err }
	ports, err := m.Ports()
	if err != nil {
		reject(err)
		return
	}
	var target models.SerialPortInfo
	for _, port := range ports {
		if PortKey(port.PortName) == PortKey(options.PortName) {
			target = port
			break
		}
	}
	if target.PortName == "" {
		reject(failure("port_not_found"))
		return
	}
	if identityChanged(options.DeviceHint, target.DeviceHint) {
		reject(failure("identity_changed"))
		return
	}
	key = target.Key
	m.mu.Lock()
	owner := m.owners[key]
	if owner == "" && !s.isStopping() {
		m.owners[key] = s.id
	}
	m.mu.Unlock()
	if owner != "" {
		reject(&models.SerialError{Code: "port_busy", Retryable: true, OwnerSessionID: owner})
		return
	}
	if s.isStopping() {
		return
	}
	port, openErr := m.driver.Open(target, options)
	if openErr != nil {
		var serialErr *models.SerialError
		if !errors.As(openErr, &serialErr) {
			serialErr = failure("open_failed")
		}
		reject(serialErr)
		return
	}
	if s.isStopping() {
		_ = port.Close()
		return
	}
	if err := port.SetReadTimeout(200 * time.Millisecond); err != nil {
		_ = port.Close()
		reject(failure("unsupported_mode"))
		return
	}
	s.mu.Lock()
	if s.isStopping() {
		s.mu.Unlock()
		_ = port.Close()
		return
	}
	if m.recorder != nil {
		hint := target.DeviceHint
		identity := hint.VID + "\x00" + hint.PID + "\x00" + hint.SerialNumber
		if hint.SerialNumber == "" {
			identity += "\x00" + key
		}
		s.capture = m.recorder.Begin(recording.Terminal{SessionID: s.id, Kind: "serial", Target: identity, Name: target.DisplayName + " " + target.PortName, Cols: 80, Rows: 24})
		defer func() { s.mu.Lock(); normal := s.status == "closed"; s.mu.Unlock(); s.capture.Close(normal) }()
	}
	s.port, s.info, s.status = port, target, "connected"
	s.mu.Unlock()
	keep = true
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		s.readDevice()
	}()
	options.PortName = target.PortName
	if target.DeviceHint != (models.SerialDeviceHint{}) {
		options.DeviceHint = target.DeviceHint
	}
	p.result <- openResult{connection: models.SerialConnection{SessionID: s.id, Options: options}}
	<-s.stopping
	_ = port.Close()
	<-readerDone
	s.mu.Lock()
	writer := s.writer
	s.mu.Unlock()
	if writer != nil {
		<-writer
	}
}

func (m *Manager) get(id string) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[id]
}

func (m *Manager) Cancel(id string) {
	if s := m.get(id); s != nil {
		s.stop("closed", "")
	}
}

func (m *Manager) Disconnect(id string) *models.SerialError {
	if !ValidSessionID(id) {
		return Invalid("sessionId")
	}
	m.mu.Lock()
	s := m.sessions[id]
	if len(m.cancelled) >= 2*maxSessions {
		for old := range m.cancelled {
			if m.cancelled[old].Before(time.Now()) {
				delete(m.cancelled, old)
			}
		}
	}
	if len(m.cancelled) < 2*maxSessions {
		m.cancelled[id] = time.Now().Add(retention)
	}
	m.mu.Unlock()
	if s == nil {
		return nil
	}
	s.stop("closed", "")
	timer := time.NewTimer(closeTimeout)
	defer timer.Stop()
	select {
	case <-s.done:
		m.mu.Lock()
		if m.sessions[id] == s {
			delete(m.sessions, id)
		}
		m.mu.Unlock()
		return nil
	case <-timer.C:
		return failure("closing")
	}
}

func (m *Manager) CancelAll(shutdown bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = m.stopped || shutdown
	for _, s := range m.sessions {
		s.stop("closed", "")
	}
}

func (m *Manager) Shutdown() int {
	m.CancelAll(true)
	m.mu.Lock()
	sessions := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.Unlock()
	deadline := time.After(closeTimeout)
	for i, s := range sessions {
		select {
		case <-s.done:
		case <-deadline:
			return len(sessions) - i
		}
	}
	return 0
}

// WatchUSB detects silent removal using two successful passive snapshots.
func (m *Manager) WatchUSB(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	missing := make(map[string]bool)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		m.mu.Lock()
		var active []*session
		for _, s := range m.sessions {
			s.mu.Lock()
			if s.info.IsUSB && s.status == "connected" {
				active = append(active, s)
			}
			s.mu.Unlock()
		}
		m.mu.Unlock()
		if len(active) == 0 {
			clear(missing)
			continue
		}
		ports, err := m.Ports()
		if err != nil {
			continue
		}
		present := make(map[string]models.SerialDeviceHint, len(ports))
		for _, port := range ports {
			present[port.Key] = port.DeviceHint
		}
		nextMissing := make(map[string]bool)
		for _, s := range active {
			hint, found := present[s.info.Key]
			if !found || identityChanged(s.info.DeviceHint, hint) {
				if missing[s.id] {
					s.stop("disconnected", "device_lost")
				}
				nextMissing[s.id] = true
			}
		}
		missing = nextMissing
	}
}
