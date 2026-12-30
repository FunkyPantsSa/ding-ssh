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
	return store.ReadTransferHistory(s.app.db, since)
}

func (s *SFTPService) UpdateTransferHistory(action, id string, records []store.TransferRecord) error {
	if err := s.checkHistory(); err != nil {
		return err
	}
	return s.app.updateTransferHistory(action, id, records)
}

func (a *App) updateTransferHistory(action, id string, records []store.TransferRecord) error {
	revision, err := store.UpdateTransferHistory(a.db, action, id, records)
	if err == nil && revision > 0 {
		a.emit("sftp:history", revision)
	}
	return err
}
