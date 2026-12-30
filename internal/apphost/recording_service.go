package apphost

import (
	"context"
	"errors"
	"slices"

	"ding-ssh/internal/i18n"
	"ding-ssh/internal/logx"
	"ding-ssh/internal/recording"
	"ding-ssh/internal/sshx"
	"ding-ssh/internal/store"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"runtime"
)

type RecordingService struct{ app *App }

func NewRecordingService(app *App) *RecordingService {
	return &RecordingService{app: app}
}

func (a *App) initRecordings() {
	if a.web != nil || a.desktop == nil {
		return
	}
	st, err := store.NewRecordingStore(a.db, a.dataDir)
	if err == nil {
		a.recordings, err = recording.NewService(st, logx.LogDir())
	}
	if err != nil {
		logx.Warnf("[recording] cannot initialize local recording storage")
		return
	}
	a.manager.SetRecorder(a.recordings)
	a.local.SetRecorder(a.recordings)
	recorder := a.recordings
	a.stopRecordingMonitor = watchNativeRecordingLock(a, func(locked bool) { a.emit("recording:screen-lock", recorder.SystemLock(8, locked)) })
	signal := func(mask uint8, locked bool) func(*application.ApplicationEvent) {
		return func(_ *application.ApplicationEvent) {
			a.emit("recording:screen-lock", recorder.SystemLock(mask, locked))
		}
	}
	a.desktop.Event.OnApplicationEvent(events.Common.SystemWillSleep, signal(1, true))
	a.desktop.Event.OnApplicationEvent(events.Common.SystemDidWake, signal(1, false))
	a.desktop.Event.OnApplicationEvent(events.Common.ScreenLocked, signal(2, true))
	a.desktop.Event.OnApplicationEvent(events.Common.ScreenUnlocked, signal(2, false))
	if runtime.GOOS == "darwin" {
		a.desktop.Event.OnApplicationEvent(events.Mac.ApplicationScreensDidSleep, signal(4, true))
		a.desktop.Event.OnApplicationEvent(events.Mac.ApplicationScreensDidWake, signal(4, false))
	}
}

func (s *RecordingService) service() (*recording.Service, error) {
	if s.app.recordings == nil || s.app.web != nil {
		return nil, errors.New(i18n.T("终端录制仅在桌面端可用"))
	}
	if s.app.idleLocked() || s.app.ensureUnlocked() != nil {
		return nil, errors.New(i18n.T("录制已锁定"))
	}
	return s.app.recordings, nil
}

func localizedRecordingError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(i18n.T(err.Error()))
}

func (s *RecordingService) Settings() (recording.Settings, error) {
	r, err := s.service()
	if err != nil {
		return recording.Settings{}, err
	}
	settings := r.Settings()
	s.app.traceMu.RLock()
	settings.Traced = len(s.app.traceTabs)
	s.app.traceMu.RUnlock()
	return settings, nil
}

func (s *RecordingService) Configure(config recording.Config, plainToken, masterPassword string) error {
	a := s.app
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	r, err := s.service()
	if err != nil {
		return err
	}
	current := r.Settings()
	var master recording.MasterKey
	if config.Enabled && config.Format == "encrypted" && !a.vault.Status().MasterPasswordEnabled {
		return i18n.NewError("请先设置主密码，再开启加密录制")
	}
	if config.Enabled && config.Format == "encrypted" && (!current.Enabled || current.Format != "encrypted" || !current.Unlocked) {
		if err := a.verifyMasterLocked(masterPassword); err != nil {
			return err
		}
		master, err = a.recordingMasterKey(masterPassword)
		if err != nil {
			return err
		}
		defer clear(master.Key)
	}
	return localizedRecordingError(r.ConfigureMaster(config, plainToken, master))
}

func (s *RecordingService) AuthorizePlain(config recording.Config, acknowledged bool, password string) (string, error) {
	s.app.unlockMu.Lock()
	defer s.app.unlockMu.Unlock()
	r, err := s.service()
	if err != nil {
		return "", err
	}
	token, err := r.AuthorizePlain(config, acknowledged, func() error {
		if !s.app.vault.Status().MasterPasswordEnabled {
			return nil // Explicit, scoped confirmation is still required by AuthorizePlain.
		}
		return s.app.verifyMasterLocked(password)
	})
	return token, localizedRecordingError(err)
}

// Caller holds unlockMu and has authenticated this master password.
func (a *App) recordingMasterKey(password string) (recording.MasterKey, error) {
	vault := a.vault
	var salt [16]byte
	var key []byte
	var err error
	if password == "" {
		// Quick unlock can resume an existing writer but cannot derive a
		// recording key from an empty password or authorize a new capture.
		salt, key, err = vault.CurrentRecordingWriterKey()
	} else {
		salt, key, err = vault.RecordingWriterKey(password)
	}
	if err != nil {
		return recording.MasterKey{}, err
	}
	// Retain only the vault and the authenticated salt across sleep.
	return recording.MasterKey{Salt: salt, Key: key, Reload: func() ([]byte, error) {
		return vault.RecordingKey(salt)
	}}, nil
}

func (a *App) resumeEncryptedRecording(password string) {
	if a.recordings == nil {
		return
	}
	cfg := a.recordings.Settings()
	if cfg.Enabled && cfg.Format == "encrypted" {
		master, err := a.recordingMasterKey(password)
		defer clear(master.Key)
		// On failure an empty key revokes the previous generation as well.
		if setErr := a.recordings.SetMasterKey(master); err == nil {
			err = setErr
		}
		if err != nil {
			logx.Warnf("[recording] encrypted recording remains locked: %v", err)
		}
	}
}

func (s *RecordingService) ChooseDirectory() (string, error) {
	if _, err := s.service(); err != nil {
		return "", err
	}
	parent, err := s.app.openDirectory(application.OpenFileDialogOptions{Title: i18n.T("选择录制文件夹")})
	return recording.ChooseDirectory(parent), err
}

func (s *RecordingService) RevealDirectory() error {
	r, err := s.service()
	if err != nil {
		return err
	}
	path, err := r.Directory()
	if err != nil {
		return localizedRecordingError(err)
	}
	return s.app.RevealLocalPath(path)
}

func (s *RecordingService) States() (map[string]recording.State, error) {
	r, err := s.service()
	if err != nil {
		return nil, err
	}
	return r.States(), nil
}

func (s *RecordingService) Pause(ids []string, pause bool) error {
	r, err := s.service()
	if err != nil {
		return err
	}
	return localizedRecordingError(r.Pause(ids, pause))
}

func (s *RecordingService) Library() (recording.Library, error) {
	r, err := s.service()
	if err != nil {
		return recording.Library{}, err
	}
	list, err := r.Library()
	if err == nil && s.app.store != nil && slices.ContainsFunc(list.Entries, func(e recording.Entry) bool {
		return e.Format == "dingrec" && e.Name == "" && !e.Imported
	}) {
		servers, listErr := s.app.store.List()
		if listErr == nil {
			targets := make([]recording.Terminal, 0, len(servers))
			for _, node := range servers {
				resolved, resolveErr := sshx.ResolveJumpChain(node, servers)
				if resolveErr == nil {
					targets = append(targets, sshx.RecordingTarget(resolved))
				}
			}
			r.ApplySavedDisplayNames(&list, targets)
		}
	}
	return list, localizedRecordingError(err)
}

func (s *RecordingService) Import() ([]string, error) {
	r, err := s.service()
	if err != nil {
		return nil, err
	}
	paths, err := s.app.openFiles(application.OpenFileDialogOptions{Title: i18n.T("导入录制"),
		Filters: []application.FileFilter{{DisplayName: i18n.T("终端录制文件"), Pattern: "*.dingrec;*.events;*.txt"}}})
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	ids, err := r.Import(paths)
	return ids, localizedRecordingError(err)
}

func (s *RecordingService) Relocate(oldPath string) error {
	r, err := s.service()
	if err != nil {
		return err
	}
	path, err := s.app.openDirectory(application.OpenFileDialogOptions{Title: i18n.T("重新定位录制目录")})
	if err != nil || path == "" {
		return err
	}
	return localizedRecordingError(r.Relocate(oldPath, path))
}

func (s *RecordingService) Read(token string, reset bool) (recording.Page, error) {
	r, err := s.service()
	if err != nil {
		return recording.Page{}, err
	}
	page, err := r.Read(token, reset)
	return page, localizedRecordingError(err)
}

func (s *RecordingService) ReadInputs(ctx context.Context, token string) (recording.Page, error) {
	r, err := s.service()
	if err != nil {
		return recording.Page{}, err
	}
	page, err := r.ReadInputs(ctx, token)
	return page, localizedRecordingError(err)
}

func (s *RecordingService) Close(token string) {
	if s.app.recordings != nil {
		s.app.recordings.ClosePlayer(token)
	}
}

func (s *RecordingService) Protect(id string, enabled bool) error {
	r, err := s.service()
	if err != nil {
		return err
	}
	return localizedRecordingError(r.Protect(id, enabled))
}

func (s *RecordingService) Preview(filter recording.Filter, days, limitGiB int) (recording.Preview, error) {
	r, err := s.service()
	if err != nil {
		return recording.Preview{}, err
	}
	preview, err := r.Preview(filter, days, limitGiB)
	return preview, localizedRecordingError(err)
}

func (s *RecordingService) Delete(token string) (recording.CleanupResult, error) {
	r, err := s.service()
	if err != nil {
		return recording.CleanupResult{}, err
	}
	result, err := r.Delete(token)
	return result, localizedRecordingError(err)
}

// Close playback tokens when the requesting window's in-flight open is cancelled.
func (s *RecordingService) OpenPlayback(ctx context.Context, id, masterPassword, originalPassword string) (recording.Playback, error) {
	s.app.unlockMu.Lock()
	defer s.app.unlockMu.Unlock()
	r, err := s.service()
	if err != nil {
		return recording.Playback{}, err
	}
	var playback recording.Playback
	if masterPassword == "" && originalPassword == "" {
		// No key or password is supplied on the plaintext playback path.
		playback, err = r.Open(id, "")
	} else {
		if err := s.app.verifyMasterLocked(masterPassword); err != nil {
			return recording.Playback{}, err
		}
		if originalPassword == "" {
			originalPassword = masterPassword
		}
		playback, err = r.OpenWithVault(id, originalPassword, s.app.vault)
	}
	if errors.Is(err, recording.ErrPassword) {
		return recording.Playback{}, errors.New(i18n.T("文件解密失败，请检查文件是否完整，旧文件需提供原文件密码"))
	}
	if err == nil && ctx.Err() != nil {
		s.Close(playback.Token)
		return recording.Playback{}, ctx.Err()
	}
	return playback, localizedRecordingError(err)
}

func (s *RecordingService) Search(ctx context.Context, token, query string, input bool) ([]recording.Match, error) {
	r, err := s.service()
	if err != nil {
		return nil, err
	}
	matches, err := r.Search(ctx, token, query, input)
	return matches, localizedRecordingError(err)
}

func (s *RecordingService) SerialSize(id string, cols, rows int) {
	if s.app.recordings != nil && cols > 0 && cols <= 500 && rows > 0 && rows <= 300 {
		s.app.recordings.Size(id, cols, rows)
	}
}
