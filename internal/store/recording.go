package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
)

type RecordingStore struct {
	db   *sql.DB
	path string
}

func NewRecordingStore(db *sql.DB, directory string) (*RecordingStore, error) {
	s := &RecordingStore{db: db, path: filepath.Join(directory, "recording-settings.json")}
	if db != nil {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS recording_settings (id INTEGER PRIMARY KEY CHECK(id = 1), value BLOB NOT NULL)`)
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *RecordingStore) LoadRecording() ([]byte, error) {
	if s.db != nil {
		var value []byte
		err := s.db.QueryRow("SELECT value FROM recording_settings WHERE id = 1").Scan(&value)
		if !errors.Is(err, sql.ErrNoRows) {
			return value, err
		}
	}
	value, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return value, err
}

const saveRecordingSQL = "INSERT INTO recording_settings (id,value) VALUES (1,?) ON CONFLICT(id) DO UPDATE SET value=excluded.value"

func (s *RecordingStore) SaveRecording(value []byte) error {
	if s.db != nil {
		_, err := s.db.Exec(saveRecordingSQL, value)
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(s.path), ".recording-settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(value)
	if err = errors.Join(err, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), s.path)
}
