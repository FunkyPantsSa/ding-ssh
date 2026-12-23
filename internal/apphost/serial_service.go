//go:build !server && (darwin || linux || windows)

package apphost

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"
	"ding-ssh/internal/serialterm"
	"ding-ssh/internal/store"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type SerialService struct {
	app         *App
	manager     *serialterm.Manager
	mu          sync.Mutex
	pageID      string
	stopped     bool
	cancelWatch context.CancelFunc
}

func NewSerialService(app *App) *SerialService {
	if os.Getenv("DING_SSH_DISABLE_SERIAL") == "1" || app.debugBoot.CDPEnabled {
		return nil
	}
	s := &SerialService{app: app, manager: serialterm.New(serialterm.NativeDriver{})}
	app.serial = s
	return s
}

func (s *SerialService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.manager.SetRecorder(s.app.recordings)
	path := filepath.Join(s.app.dataDir, "serial_profiles.json")
	if s.app.db == nil {
		s.app.serialProfiles = store.NewJSONSerialProfiles(path)
	} else {
		profiles, err := store.NewSQLiteSerialProfiles(s.app.db)
		if err != nil {
			logx.Warnf("[serial] profile schema unavailable")
		} else {
			s.app.serialProfiles = profiles
			conflicts, err := profiles.MigrateJSON(path)
			if err != nil || conflicts != 0 {
				logx.Warnf("[serial] profile migration: conflicts=%d incomplete=%t", conflicts, err != nil)
			}
		}
	}
	watchCtx, cancel := context.WithCancel(ctx)
	s.cancelWatch = cancel
	go s.manager.WatchUSB(watchCtx)
	return nil
}

func (s *SerialService) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.manager.CancelAll(false)
}

func (s *SerialService) shutdown() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	if s.cancelWatch != nil {
		s.cancelWatch()
	}
	s.mu.Unlock()
	if remaining := s.manager.Shutdown(); remaining > 0 {
		logx.Warnf("[serial] shutdown waiting on %d driver operations", remaining)
	}
}

func serialResult[T any](value T, err *models.SerialError) models.SerialResult[T] {
	return models.SerialResult[T]{OK: err == nil, Value: value, Error: err}
}

func serialFailure(code string) *models.SerialError {
	return &models.SerialError{Code: code, Retryable: true}
}

func (s *SerialService) authorize(ctx context.Context, page string, release bool) *models.SerialError {
	window, _ := ctx.Value(application.WindowKey).(application.Window)
	if s.stopped || s.app.web != nil || s.app.window == nil || window == nil || window.ID() != s.app.window.ID() {
		return serialFailure("unsupported_runtime")
	}
	if page != s.pageID {
		return serialFailure("page_expired")
	}
	if !release && (s.app.vault == nil || s.app.ensureUnlocked() != nil) {
		return serialFailure("locked")
	}
	return nil
}

func (s *SerialService) InitSerialPage(ctx context.Context) models.SerialResult[models.SerialPage] {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.authorize(ctx, s.pageID, false); err != nil {
		return serialResult(models.SerialPage{}, err)
	}
	s.manager.CancelAll(false)
	s.pageID = uuid.NewString()
	return serialResult(models.SerialPage{PageID: s.pageID, Enabled: true, ProfilesAvailable: s.app.serialProfiles != nil}, nil)
}

func (s *SerialService) check(ctx context.Context, page string) *models.SerialError {
	s.mu.Lock()
	defer s.mu.Unlock()
	if page == "" {
		return serialFailure("page_expired")
	}
	return s.authorize(ctx, page, false)
}

func (s *SerialService) ListSerialPorts(ctx context.Context, page string) models.SerialResult[[]models.SerialPortInfo] {
	if err := s.check(ctx, page); err != nil {
		return serialResult([]models.SerialPortInfo{}, err)
	}
	ports, err := s.manager.Ports()
	if ports == nil {
		ports = []models.SerialPortInfo{}
	}
	return serialResult(ports, err)
}

func (s *SerialService) ListSerialProfiles(ctx context.Context, page string) models.SerialResult[[]models.SerialProfile] {
	result := []models.SerialProfile{}
	if err := s.check(ctx, page); err != nil {
		return serialResult(result, err)
	}
	if s.app.serialProfiles == nil {
		return serialResult(result, serialFailure("profiles_unavailable"))
	}
	profiles, err := s.app.serialProfiles.List()
	if err != nil {
		return serialResult(result, serialFailure("profiles_unavailable"))
	}
	return serialResult(profiles, nil)
}

func (s *SerialService) SaveSerialProfile(ctx context.Context, page string, profile models.SerialProfile) models.SerialResult[models.SerialProfile] {
	s.mu.Lock()
	defer s.mu.Unlock()
	if page == "" {
		return serialResult(models.SerialProfile{}, serialFailure("page_expired"))
	}
	if err := s.authorize(ctx, page, false); err != nil {
		return serialResult(models.SerialProfile{}, err)
	}
	if s.app.serialProfiles == nil {
		return serialResult(models.SerialProfile{}, serialFailure("profiles_unavailable"))
	}
	if strings.ContainsFunc(profile.Name, unicode.IsControl) || !utf8.ValidString(profile.Name) {
		return serialResult(models.SerialProfile{}, serialterm.Invalid("name"))
	}
	profile.Name = strings.TrimSpace(profile.Name)
	if len(profile.Name) == 0 || utf8.RuneCountInString(profile.Name) > 80 {
		return serialResult(models.SerialProfile{}, serialterm.Invalid("name"))
	}
	group, groupErr := store.NormalizeLegacyGroupPath(profile.Group)
	if groupErr != nil {
		return serialResult(models.SerialProfile{}, serialterm.Invalid("group"))
	}
	profile.Group = group
	options, invalid := serialterm.Validate(profile.Options)
	if invalid != nil {
		return serialResult(models.SerialProfile{}, invalid)
	}
	profile.Options = options
	s.app.connectionGroupsMu.Lock()
	saved, err := s.app.serialProfiles.Save(profile)
	s.app.connectionGroupsMu.Unlock()
	if errors.Is(err, sql.ErrNoRows) {
		return serialResult(models.SerialProfile{}, serialFailure("profile_missing"))
	}
	if err != nil {
		return serialResult(models.SerialProfile{}, serialFailure("profiles_unavailable"))
	}
	return serialResult(saved, nil)
}

func (s *SerialService) DeleteSerialProfile(ctx context.Context, page, id string) models.SerialResult[bool] {
	s.mu.Lock()
	defer s.mu.Unlock()
	if page == "" {
		return serialResult(false, serialFailure("page_expired"))
	}
	if err := s.authorize(ctx, page, false); err != nil {
		return serialResult(false, err)
	}
	if s.app.serialProfiles == nil {
		return serialResult(false, serialFailure("profiles_unavailable"))
	}
	s.app.connectionGroupsMu.Lock()
	deleted, err := s.app.serialProfiles.Delete(id)
	s.app.connectionGroupsMu.Unlock()
	if err != nil {
		return serialResult(false, serialFailure("profiles_unavailable"))
	}
	return serialResult(deleted, nil)
}

func (s *SerialService) ConnectSerial(ctx context.Context, page string, request models.SerialOpenRequest) models.SerialResult[models.SerialConnection] {
	s.mu.Lock()
	if err := s.authorize(ctx, page, false); err != nil || page == "" {
		s.mu.Unlock()
		if err == nil {
			err = serialFailure("page_expired")
		}
		return serialResult(models.SerialConnection{}, err)
	}
	s.app.serialPrivacyMu.Lock()
	s.app.serialPrivacy = true
	s.app.serialPrivacyMu.Unlock()
	pending, err := s.manager.Begin(request)
	s.mu.Unlock()
	if err != nil {
		return serialResult(models.SerialConnection{}, err)
	}
	result, err := pending.Wait(ctx)
	if err != nil {
		return serialResult(result, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.authorize(ctx, page, false); err != nil {
		s.manager.Cancel(request.SessionID)
		return serialResult(models.SerialConnection{}, err)
	}
	if pending.Cancelled() {
		return serialResult(models.SerialConnection{}, serialFailure("closing"))
	}
	if request.ProfileID != "" && s.app.serialProfiles != nil {
		if err := s.app.serialProfiles.TouchLastOpened(request.ProfileID, time.Now().UnixMilli()); err != nil {
			result.Warning = "recent_write_failed"
		}
	}
	return serialResult(result, nil)
}

func (s *SerialService) ReadSerial(ctx context.Context, page, sessionID string, offset int64) models.SerialResult[models.SerialReadBatch] {
	if err := s.check(ctx, page); err != nil {
		return serialResult(models.SerialReadBatch{}, err)
	}
	batch, err := s.manager.Read(ctx, sessionID, offset)
	return serialResult(batch, err)
}

func (s *SerialService) WriteSerial(ctx context.Context, page, sessionID, dataBase64 string) models.SerialResult[int] {
	if err := s.check(ctx, page); err != nil {
		return serialResult(0, err)
	}
	if len(dataBase64) > base64.StdEncoding.EncodedLen(serialterm.WriteLimit) || strings.ContainsAny(dataBase64, "\r\n") {
		return serialResult(0, serialterm.Invalid("data"))
	}
	data, err := base64.StdEncoding.Strict().DecodeString(dataBase64)
	if err != nil || len(data) == 0 || len(data) > serialterm.WriteLimit {
		return serialResult(0, serialterm.Invalid("data"))
	}
	n, failure := s.manager.Write(ctx, sessionID, data)
	return serialResult(n, failure)
}

func (s *SerialService) DisconnectSerial(ctx context.Context, page, sessionID string) models.SerialResult[bool] {
	s.mu.Lock()
	err := s.authorize(ctx, page, true)
	s.mu.Unlock()
	if err != nil || page == "" {
		if err == nil {
			err = serialFailure("page_expired")
		}
		return serialResult(false, err)
	}
	err = s.manager.Disconnect(sessionID)
	return serialResult(err == nil, err)
}
