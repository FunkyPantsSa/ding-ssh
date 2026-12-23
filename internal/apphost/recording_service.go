package apphost

import (
	"context"
	"errors"
	"slices"
	"time"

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
	settings.MasterPassword = s.app.vault != nil && s.app.vault.Status().MasterPasswordEnabled
	settings.SystemAuth = !settings.MasterPassword && recordingSystemAuthenticationAvailable()
	s.app.traceMu.RLock()
	settings.Traced = len(s.app.traceTabs)
	s.app.traceMu.RUnlock()
	return settings, nil
}

func (s *RecordingService) Configure(change recording.Change) error {
	r, err := s.service()
	if err != nil {
		return err
	}
	return localizedRecordingError(r.Change(change))
}

func (s *RecordingService) AuthorizePlain(config recording.Config, acknowledged bool, password string) (string, error) {
	r, err := s.service()
	if err != nil {
		return "", err
	}
	token, err := r.AuthorizePlain(config, acknowledged, func() error { return s.app.verifyRecordingPlaintext(password) })
	return token, localizedRecordingError(err)
}

// Verification is bound to the current change and shares the main password
// attempt limiter. The settings and debug configuration facades cannot issue it.
func (a *App) verifyRecordingPlaintext(password string) error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	if a.idleLocked() || time.Now().Before(a.unlockLockedUntil) {
		return errors.New(i18n.T("录制已锁定"))
	}
	if a.vault == nil || !a.vault.Status().MasterPasswordEnabled {
		return authenticateRecordingSystem()
	}
	if err := a.vault.Unlock(password); err != nil {
		a.unlockFails++
		if a.unlockFails >= 3 {
			a.unlockLockedUntil = time.Now().Add(30 * time.Second)
			a.unlockFails = 0
		}
		return err
	}
	a.unlockFails = 0
	return nil
}

func (s *RecordingService) Unlock(password string) error {
	r, err := s.service()
	if err != nil {
		return err
	}
	return localizedRecordingError(r.Unlock(password))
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
func (s *RecordingService) OpenPlayback(ctx context.Context, id, password string) (recording.Playback, error) {
	r, err := s.service()
	if err != nil {
		return recording.Playback{}, err
	}
	playback, err := r.Open(id, password)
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
