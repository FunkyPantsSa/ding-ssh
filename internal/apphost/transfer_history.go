package apphost

import (
	"errors"

	"ding-ssh/internal/store"
)

func (s *SFTPService) checkHistory() error {
	if s.app.web != nil || s.app.db == nil {
		return errors.New("本地传输历史不可用")
	}
	return s.app.ensureUnlocked()
}

func (s *SFTPService) TransferHistory(since int64) (store.TransferHistory, error) {
	if err := s.checkHistory(); err != nil {
		return store.TransferHistory{}, err
	}
	if err := s.app.recoverTransferHistory(); err != nil {
		return store.TransferHistory{}, err
	}
	return store.ReadTransferHistory(s.app.db, since)
}

func (s *SFTPService) UpdateTransferHistory(action, id string, records []store.TransferRecord) error {
	if err := s.checkHistory(); err != nil {
		return err
	}
	return s.app.updateTransferHistory(action, id, records)
}

func (a *App) recoverTransferHistory() error {
	q := &a.fileQueue
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := q.load(a.db); err != nil {
		return err
	}
	return a.flushPendingHistoryLocked()
}

func (a *App) updateTransferHistory(action, id string, records []store.TransferRecord) error {
	// A pending record must not reappear after a user clears history.
	if action == "clear" || action == "remove" {
		if err := a.recoverTransferHistory(); err != nil {
			return err
		}
	}
	revision, err := store.UpdateTransferHistory(a.db, action, id, records)
	if err == nil && revision > 0 {
		a.emit("sftp:history", revision)
	}
	return err
}
