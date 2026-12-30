package recording

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ding-ssh/internal/cryptox"
)

type Config struct {
	Enabled       bool     `json:"enabled"`
	Format        string   `json:"format"`
	OutputOnly    bool     `json:"outputOnly"`
	CompactStatus bool     `json:"compactStatus"`
	SSH           bool     `json:"ssh"`
	Local         bool     `json:"local"`
	Serial        bool     `json:"serial"`
	Excluded      []string `json:"excluded"`
	Directory     string   `json:"directory"`
	Auto          bool     `json:"auto"`
	Days          int      `json:"days"`
	LimitGiB      int      `json:"limitGiB"`
}

type storedConfig struct {
	GroupKey []byte `json:"groupKey"`
	Config
	Roots        []string          `json:"roots"`
	Salt         []byte            `json:"salt"`
	Verifier     []byte            `json:"verifier"`
	Protected    map[string]bool   `json:"protected"`
	DisplayNames map[string]string `json:"displayNames,omitempty"`
	// Bound to exactly the approved configuration. Generic configuration APIs
	// never read or write this state.
	PlainGrant *Config `json:"plainGrant,omitempty"`
}

type Settings struct {
	Config
	DefaultDirectory string `json:"defaultDirectory"`
	Unlocked         bool   `json:"unlocked"`
	Online           int    `json:"online"`
	Traced           int    `json:"traced"`
}

type Change struct {
	PlainToken      string `json:"plainToken"`
	Config          Config `json:"config"`
	Password        string `json:"password"`
	Confirmation    string `json:"confirmation"`
	CurrentPassword string `json:"currentPassword"`
	UnlockPassword  string `json:"unlockPassword"`
}

type plainGrant struct {
	scope   Config
	expires time.Time
	epoch   uint64
}

type Store interface {
	LoadRecording() ([]byte, error)
	SaveRecording([]byte) error
}

// MasterKey is supplied only after desktop authentication. Reload retrieves
// this generation's key from the unlocked vault, never from recording metadata.
type MasterKey struct {
	Salt   [16]byte
	Key    []byte
	Reload func() ([]byte, error)
}

type Service struct {
	grants         map[string]plainGrant
	systemLocks    uint8
	idleLocked     bool
	op             sync.Mutex
	mu             sync.Mutex
	store          Store
	config         storedConfig
	defaultRoot    string
	logRoot        string
	key            []byte
	reloadWriter   func() ([]byte, error)
	live           map[string]*Capture
	recent         map[string]string
	active         map[string]*captureWriter
	imported       map[string][]source
	players        map[string]*player
	plans          map[string]cleanupPlan
	writers        sync.WaitGroup
	queued         atomic.Int64
	number         uint64
	locked, closed bool
	epoch          uint64
	stop           chan struct{}
	displayNames   map[string]string
	importedNames  map[string]string
	namesChanged   chan struct{}
	stopped        chan struct{}
}

func NewService(store Store, logRoot string) (*Service, error) {
	root, _ := documents()
	if root != "" {
		root = filepath.Join(root, "DING-SSH", "Recordings")
	}
	s := &Service{
		grants: map[string]plainGrant{}, store: store, defaultRoot: root, logRoot: logRoot,
		config: storedConfig{Config: Config{Format: "encrypted", SSH: true, Local: true, Serial: true, Days: 30, LimitGiB: 10}},
		live:   map[string]*Capture{}, recent: map[string]string{}, active: map[string]*captureWriter{},
		imported: map[string][]source{}, players: map[string]*player{}, plans: map[string]cleanupPlan{}, stop: make(chan struct{}), stopped: make(chan struct{}), namesChanged: make(chan struct{}, 1), importedNames: map[string]string{},
	}
	raw, err := store.LoadRecording()
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &s.config); err != nil {
			return nil, err
		}
	}
	if len(s.config.GroupKey) != 32 {
		s.config.GroupKey = make([]byte, 32)
		rand.Read(s.config.GroupKey)
	}
	if s.config.Format == "plain" && s.config.Enabled && s.config.needsPlainGrant(s.config.Config) {
		s.config.Enabled = false
	}
	s.displayNames = maps.Clone(s.config.DisplayNames)
	if s.displayNames == nil {
		s.displayNames = make(map[string]string)
	}
	go s.maintain()
	return s, nil
}

func (s *Service) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Settings{Config: s.config.Config, DefaultDirectory: s.defaultRoot,
		Unlocked: len(s.key) != 0, Online: len(s.live)}
}

func (c storedConfig) needsPlainGrant(next Config) bool {
	if !next.Enabled || next.Format != "plain" {
		return false
	}
	grant := c.PlainGrant
	if !c.Enabled || c.Format != "plain" || grant == nil || grant.Directory != next.Directory ||
		(!grant.SSH && next.SSH) || (!grant.Local && next.Local) || (!grant.Serial && next.Serial) ||
		(grant.OutputOnly && !next.OutputOnly) {
		return true
	}
	for _, id := range grant.Excluded {
		if next.SSH && !slices.Contains(next.Excluded, id) {
			return true
		}
	}
	return false
}

func (s *Service) rootFor(c Config) string {
	if c.Directory != "" {
		return c.Directory
	}
	return s.defaultRoot
}

func ChooseDirectory(parent string) string {
	if parent == "" {
		return ""
	}
	return filepath.Join(parent, "DING-SSH Recordings")
}

func overlaps(root, other string) bool {
	if other == "" {
		return false
	}
	a, err := filepath.Rel(root, other)
	return err == nil && a != ".." && !strings.HasPrefix(a, ".."+string(filepath.Separator))
}

func (s *Service) validateRoot(path string) (*os.Root, error) {
	if path == "" || !filepath.IsAbs(path) || filepath.Dir(path) == path || filepath.Clean(path) != path {
		return nil, errors.New("无法定位录制目录，请选择保存位置")
	}
	logPath := s.logRoot
	if resolved, err := filepath.EvalSymlinks(logPath); err == nil {
		logPath = resolved
	}
	if overlaps(path, logPath) || overlaps(logPath, path) {
		return nil, errors.New("录制目录与运行日志目录重叠")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	resolved := filepath.Join(parent, filepath.Base(path))
	if overlaps(resolved, logPath) || overlaps(logPath, resolved) {
		return nil, errors.New("录制目录与运行日志目录重叠")
	}
	if err = os.Mkdir(resolved, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	root, err := openManagedRoot(resolved)
	if err != nil {
		return nil, err
	}
	probe := ".write-" + randomID()
	if err = privateDirectory(resolved); err == nil {
		var test *os.File
		test, err = root.OpenFile(probe, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			err = errors.Join(test.Close(), root.Remove(probe))
		}
	}
	if err == nil {
		if free, errFree := diskFree(resolved); errFree != nil || free < 1<<20 {
			err = errors.New("录制目录剩余空间不足或无法读取")
		}
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

func (s *Service) persist(config storedConfig) error {
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	return s.store.SaveRecording(data)
}

func (s *Service) AuthorizePlain(config Config, acknowledged bool, verify func() error) (string, error) {
	if !acknowledged || verify == nil || !config.Enabled || config.Format != "plain" {
		return "", errors.New("明文录制需要重新验证身份")
	}
	s.mu.Lock()
	epoch := s.epoch
	blocked := s.locked || s.closed
	s.mu.Unlock()
	if blocked {
		return "", ErrLocked
	}
	if err := verify(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || s.closed || epoch != s.epoch {
		return "", ErrLocked
	}
	now := time.Now()
	for token, grant := range s.grants {
		if now.After(grant.expires) {
			delete(s.grants, token)
		}
	}
	if len(s.grants) >= 8 {
		clear(s.grants)
	}
	token := randomID()
	config.Excluded = slices.Compact(slices.Sorted(slices.Values(config.Excluded)))
	s.grants[token] = plainGrant{scope: config, expires: now.Add(time.Minute), epoch: epoch}
	return token, nil
}

func sameConfig(a, b Config) bool {
	if !slices.Equal(a.Excluded, b.Excluded) {
		return false
	}
	a.Excluded = nil
	b.Excluded = nil
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}

// Change is used by standalone recorders. The desktop bridge only exposes
// ConfigureMaster, which cannot accept a caller-selected recording password.
func (s *Service) Change(change Change) error {
	return s.change(change, nil)
}

func (s *Service) ConfigureMaster(cfg Config, token string, master MasterKey) error {
	return s.change(Change{Config: cfg, PlainToken: token}, &master)
}

// SetMasterKey rolls active captures at a master-password change. Existing
// writers retain their own key copies until they finish flushing.
func (s *Service) SetMasterKey(master MasterKey) error {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.config.Enabled || s.config.Format != "encrypted" {
		return ErrLocked
	}
	if len(master.Key) == 32 && bytes.Equal(s.key, master.Key) && bytes.Equal(s.config.Salt, master.Salt[:]) {
		return nil
	}
	s.lockCaptures()
	s.reloadWriter = nil
	if len(master.Key) != 32 {
		return ErrLocked
	}
	s.config.Salt, s.config.Verifier = bytes.Clone(master.Salt[:]), nil
	s.reloadWriter = master.Reload
	// The workspace may unlock before the final OS wake notification.
	if s.locked {
		return nil
	}
	s.key = bytes.Clone(master.Key)
	for _, c := range s.live {
		c.startLocked(true)
	}
	return nil
}

func (s *Service) change(change Change, master *MasterKey) error {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	old, epoch := s.config, s.epoch
	grant := s.grants[change.PlainToken]
	delete(s.grants, change.PlainToken)
	blocked := s.locked || s.closed
	s.mu.Unlock()
	if blocked {
		return ErrLocked
	}
	next := change.Config
	if next.Format != "plain" && next.Format != "encrypted" {
		return ErrFormat
	}
	if next.Directory != "" && next.Directory != old.Directory && filepath.Base(next.Directory) != "DING-SSH Recordings" {
		return errors.New("请通过文件夹选择器选择录制目录")
	}
	next.Excluded = slices.Compact(slices.Sorted(slices.Values(next.Excluded)))
	if next.Days < 1 || next.Days > 36500 || next.LimitGiB < 1 || next.LimitGiB > 100000 {
		return errors.New("保留时间或容量限制无效")
	}
	if next.Enabled && !next.SSH && !next.Local && !next.Serial {
		return errors.New("请选择至少一种终端")
	}
	candidate := old
	candidate.Config = next
	if old.needsPlainGrant(next) {
		if grant.epoch != epoch || time.Now().After(grant.expires) || !sameConfig(grant.scope, next) {
			return errors.New("明文录制需要重新验证身份")
		}
		candidate.PlainGrant = &next
	} else if next.Enabled && next.Format == "plain" {
		// A scope reduction becomes the new authorized scope.
		candidate.PlainGrant = &next
	} else {
		candidate.PlainGrant = nil
	}
	var key []byte
	defer func() { clear(key) }()
	if master != nil {
		if next.Enabled && next.Format == "encrypted" {
			if len(master.Key) == 32 {
				key = bytes.Clone(master.Key)
				candidate.Salt, candidate.Verifier = bytes.Clone(master.Salt[:]), nil
			} else if !old.Enabled || old.Format != "encrypted" {
				return ErrLocked
			}
		}
	} else if change.Password != "" || change.Confirmation != "" {
		if next.Format != "encrypted" || len(change.Password) < 8 || len(change.Password) > 1024 ||
			change.Password != change.Confirmation {
			return errors.New("请输入至少 8 字节且两次一致的录制密码")
		}
		if len(old.Verifier) > 0 {
			oldKey, err := derive(old, change.CurrentPassword)
			if err != nil {
				return err
			}
			clear(oldKey)
		}
		candidate.Salt = make([]byte, 16)
		rand.Read(candidate.Salt)
		key = cryptox.DeriveKey(change.Password, candidate.Salt)
		wrapper, err := newCipher(key)
		if err != nil {
			return err
		}
		candidate.Verifier = wrapper.Seal(nil, nil, []byte("DING-SSH recordings"), []byte("recording password v1"))
	}
	if master == nil && next.Enabled && next.Format == "encrypted" && len(candidate.Verifier) == 0 {
		return errors.New("请先设置录制密码")
	}
	if next.Enabled && next.Format == "encrypted" && len(key) == 0 && (!old.Enabled || old.Format != "encrypted") {
		var err error
		key, err = derive(old, change.UnlockPassword)
		if err != nil {
			return errors.New("录制密码不正确")
		}
	}
	if next.Enabled {
		root, err := s.validateRoot(s.rootFor(next))
		if err != nil {
			return err
		}
		resolved := root.Name()
		root.Close()
		// Keep canonical roots independently from the display configuration.
		if !slices.Contains(candidate.Roots, resolved) {
			candidate.Roots = append(slices.Clone(candidate.Roots), resolved)
		}
	}
	s.mu.Lock()
	allowed := !s.locked && !s.closed && epoch == s.epoch
	s.mu.Unlock()
	if !allowed {
		return ErrLocked
	}
	if err := s.persist(candidate); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	captureChanged := old.Enabled != next.Enabled || old.Format != next.Format || old.Directory != next.Directory ||
		old.OutputOnly != next.OutputOnly || old.SSH != next.SSH || old.Local != next.Local || old.Serial != next.Serial ||
		!slices.Equal(old.Excluded, next.Excluded) || len(key) > 0
	s.config = candidate
	if !captureChanged {
		return nil
	}
	for _, c := range s.live {
		c.finishLocked(true)
		c.problem = false
	}
	if next.Format != "encrypted" || !next.Enabled || len(key) > 0 {
		clear(s.key)
		s.key = nil
		s.reloadWriter = nil
	}
	if len(key) > 0 && next.Enabled && !s.closed {
		if master != nil {
			s.reloadWriter = master.Reload
		}
		if !s.locked {
			if s.epoch == epoch {
				s.key = bytes.Clone(key)
			} else {
				// A complete sleep/wake cycle raced the settings write.
				s.restoreWriterLocked()
			}
		}
	}
	for _, c := range s.live {
		c.startLocked(true)
	}
	return nil
}

func derive(cfg storedConfig, password string) ([]byte, error) {
	if len(cfg.Salt) != 16 || len(cfg.Verifier) != len("DING-SSH recordings")+28 || password == "" || len(password) > 1024 {
		return nil, ErrPassword
	}
	key := cryptox.DeriveKey(password, cfg.Salt)
	wrapper, err := newCipher(key)
	if err == nil {
		var verifier []byte
		verifier, err = wrapper.Open(nil, nil, cfg.Verifier, []byte("recording password v1"))
		if err == nil && string(verifier) == "DING-SSH recordings" {
			return key, nil
		}
	}
	clear(key)
	return nil, ErrPassword
}

func (s *Service) Unlock(password string) error {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	cfg, epoch := s.config, s.epoch
	s.mu.Unlock()
	key, err := derive(cfg, password)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.locked || s.epoch != epoch {
		clear(key)
		return ErrLocked
	}
	clear(s.key)
	s.key = key
	for _, c := range s.live {
		c.startLocked(true)
	}
	return nil
}

func (s *Service) ScreenLock(locked bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idleLocked = locked
	s.applyLock()
}

func (s *Service) SystemLock(mask uint8, locked bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if locked {
		s.systemLocks |= mask
	} else {
		s.systemLocks &^= mask
	}
	s.applyLock()
	return s.systemLocks != 0
}

// DisableMaster serializes the policy change with settings updates. The
// caller commits the updated settings and rotated credentials in one SQLite
// transaction. A failure leaves active writers and their settings untouched.
func (s *Service) DisableMaster(commit func([]byte) error) error {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	if s.closed || s.locked {
		s.mu.Unlock()
		return ErrLocked
	}
	next := s.config
	s.mu.Unlock()
	var settings []byte
	if next.Enabled && next.Format == "encrypted" {
		next.Enabled = false
		var err error
		settings, err = json.Marshal(next)
		if err != nil {
			return err
		}
	}
	if err := commit(settings); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invalidateAccessLocked()
	if next.Format == "encrypted" {
		s.config = next
		s.reloadWriter = nil
		s.lockCaptures()
	}
	return nil
}

// Grants and open playback readers are scoped to a single authorization.
func (s *Service) InvalidateAccess() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invalidateAccessLocked()
}

func (s *Service) invalidateAccessLocked() {
	s.epoch++
	for id, p := range s.players {
		p.close()
		delete(s.players, id)
	}
	clear(s.plans)
	clear(s.grants)
	clear(s.importedNames)
}

func (s *Service) applyLock() {
	locked := s.idleLocked || s.systemLocks != 0
	if s.locked == locked || s.closed {
		return
	}
	s.locked = locked
	if locked {
		s.lockCaptures()
		s.invalidateAccessLocked()
		return
	}
	s.epoch++
	s.restoreWriterLocked()
	for _, c := range s.live {
		c.startLocked(true)
	}
}

// Only restore the previously authorized writer, never playback tokens.
// A missing or locked vault must leave encrypted capture stopped.
func (s *Service) restoreWriterLocked() {
	if s.reloadWriter == nil || !s.config.Enabled || s.config.Format != "encrypted" {
		return
	}
	key, err := s.reloadWriter()
	if err != nil || len(key) != 32 {
		clear(key)
		return
	}
	s.key = key
}

func (s *Service) Shutdown() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.stop)
		s.lockCaptures()
		s.reloadWriter = nil
		for id, p := range s.players {
			p.close()
			delete(s.players, id)
		}
	}
	s.mu.Unlock()
	s.writers.Wait()
	<-s.stopped
	s.saveDisplayNames()
	// Let a settings or cleanup operation already in progress finish before
	// apphost closes its settings database.
	s.op.Lock()
	s.op.Unlock()
}

// Keep labels in the private app library, outside portable recording packages.
func (s *Service) rememberDisplayNameLocked(bucket, name string) {
	if !strings.HasPrefix(bucket, "srv-") || name == "" || s.displayNames[bucket] == name {
		return
	}
	s.displayNames[bucket] = name
	select {
	case s.namesChanged <- struct{}{}:
	default:
	}
}

func (s *Service) saveDisplayNames() {
	s.op.Lock()
	defer s.op.Unlock()
	s.mu.Lock()
	if maps.Equal(s.config.DisplayNames, s.displayNames) {
		s.mu.Unlock()
		return
	}
	config := s.config
	config.DisplayNames = maps.Clone(s.displayNames)
	s.mu.Unlock()
	if s.persist(config) == nil {
		s.mu.Lock()
		s.config.DisplayNames = config.DisplayNames
		s.mu.Unlock()
	}
}

func (s *Service) maintain() {
	defer close(s.stopped)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.autoCleanup()
			s.saveDisplayNames()
		case <-s.namesChanged:
			s.saveDisplayNames()
		case <-s.stop:
			return
		}
	}
}
