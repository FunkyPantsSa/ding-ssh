package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"ding-ssh/internal/models"
	"github.com/google/uuid"
)

type SerialProfileStore interface {
	List() ([]models.SerialProfile, error)
	Get(id string) (models.SerialProfile, error)
	Save(profile models.SerialProfile) (models.SerialProfile, error)
	Delete(id string) (bool, error)
	TouchLastOpened(id string, timestamp int64) error
}

const serialSchema = `
CREATE TABLE IF NOT EXISTS serial_profiles (
 id TEXT PRIMARY KEY,
 name TEXT NOT NULL,
 grp TEXT NOT NULL DEFAULT '',
 port_name TEXT NOT NULL,
 baud_rate INTEGER NOT NULL CHECK (baud_rate BETWEEN 300 AND 4000000),
 data_bits INTEGER NOT NULL CHECK (data_bits IN (7, 8)),
 parity TEXT NOT NULL CHECK (parity IN ('none', 'even', 'odd')),
 stop_bits INTEGER NOT NULL CHECK (stop_bits IN (1, 2)),
 enter_mode TEXT NOT NULL CHECK (enter_mode IN ('cr', 'lf', 'crlf')),
 device_hint TEXT NOT NULL DEFAULT '{}',
 created_at INTEGER NOT NULL,
 updated_at INTEGER NOT NULL,
 last_opened_at INTEGER
);
CREATE INDEX IF NOT EXISTS serial_profiles_group ON serial_profiles(grp);
CREATE INDEX IF NOT EXISTS serial_profiles_recent ON serial_profiles(last_opened_at DESC, name, id);
`
const serialColumns = `id,name,grp,port_name,baud_rate,data_bits,parity,stop_bits,enter_mode,device_hint,created_at,updated_at,last_opened_at`
const insertSerial = `INSERT INTO serial_profiles (` + serialColumns + `) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`

type SQLiteSerialProfiles struct{ db *sql.DB }

func NewSQLiteSerialProfiles(db *sql.DB) (*SQLiteSerialProfiles, error) {
	if _, err := db.Exec(serialSchema); err != nil {
		return nil, err
	}
	return &SQLiteSerialProfiles{db: db}, nil
}

func scanSerial(row interface{ Scan(...any) error }) (models.SerialProfile, error) {
	var p models.SerialProfile
	var hint string
	var last sql.NullInt64
	o := &p.Options
	err := row.Scan(&p.ID, &p.Name, &p.Group, &o.PortName, &o.BaudRate, &o.DataBits, &o.Parity, &o.StopBits, &o.EnterMode, &hint, &p.CreatedAt, &p.UpdatedAt, &last)
	if err != nil {
		return p, err
	}
	p.LastOpenedAt = last.Int64
	return p, json.Unmarshal([]byte(hint), &o.DeviceHint)
}

func serialValues(p models.SerialProfile) []any {
	o := p.Options
	hint, _ := json.Marshal(o.DeviceHint)
	return []any{p.ID, p.Name, p.Group, o.PortName, o.BaudRate, o.DataBits, o.Parity, o.StopBits, o.EnterMode, string(hint),
		p.CreatedAt, p.UpdatedAt, sql.NullInt64{Int64: p.LastOpenedAt, Valid: p.LastOpenedAt > 0}}
}

func newSerialProfile(p models.SerialProfile) models.SerialProfile {
	p.ID = uuid.NewString()
	p.CreatedAt = time.Now().UnixMilli()
	p.UpdatedAt = p.CreatedAt
	p.LastOpenedAt = 0
	return p
}

func (s *SQLiteSerialProfiles) List() ([]models.SerialProfile, error) {
	rows, err := s.db.Query(`SELECT ` + serialColumns + ` FROM serial_profiles ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.SerialProfile{}
	for rows.Next() {
		p, err := scanSerial(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func (s *SQLiteSerialProfiles) Get(id string) (models.SerialProfile, error) {
	return scanSerial(s.db.QueryRow(`SELECT `+serialColumns+` FROM serial_profiles WHERE id=?`, id))
}

func (s *SQLiteSerialProfiles) Save(p models.SerialProfile) (models.SerialProfile, error) {
	if p.ID == "" {
		p = newSerialProfile(p)
		_, err := s.db.Exec(insertSerial, serialValues(p)...)
		return p, err
	}
	p.UpdatedAt = time.Now().UnixMilli()
	values := serialValues(p)
	fields := append(values[1:10:10], p.UpdatedAt, p.ID)
	return scanSerial(s.db.QueryRow(`UPDATE serial_profiles SET name=?,grp=?,port_name=?,baud_rate=?,data_bits=?,
 parity=?,stop_bits=?,enter_mode=?,device_hint=?,updated_at=? WHERE id=? RETURNING `+serialColumns, fields...))
}

func (s *SQLiteSerialProfiles) Delete(id string) (bool, error) {
	result, err := s.db.Exec(`DELETE FROM serial_profiles WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func (s *SQLiteSerialProfiles) TouchLastOpened(id string, timestamp int64) error {
	_, err := s.db.Exec(`UPDATE serial_profiles SET last_opened_at=? WHERE id=? AND coalesce(last_opened_at,0) < ?`, timestamp, id, timestamp)
	return err
}

type JSONSerialProfiles struct {
	path string
	mu   sync.Mutex
}

func NewJSONSerialProfiles(path string) *JSONSerialProfiles { return &JSONSerialProfiles{path: path} }

func (s *JSONSerialProfiles) read() ([]models.SerialProfile, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return []models.SerialProfile{}, nil
	}
	if err != nil {
		return nil, err
	}
	profiles := []models.SerialProfile{}
	if err := json.Unmarshal(data, &profiles); err != nil {
		return nil, err
	}
	if profiles == nil {
		return nil, errors.New("serial profiles must be a JSON array")
	}
	return profiles, nil
}

func (s *JSONSerialProfiles) write(profiles []models.SerialProfile) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".serial-profiles-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(profiles)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}

func (s *JSONSerialProfiles) List() ([]models.SerialProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *JSONSerialProfiles) Get(id string) (models.SerialProfile, error) {
	rows, err := s.List()
	if err != nil {
		return models.SerialProfile{}, err
	}
	for _, p := range rows {
		if p.ID == id {
			return p, nil
		}
	}
	return models.SerialProfile{}, sql.ErrNoRows
}

func (s *JSONSerialProfiles) Save(p models.SerialProfile) (models.SerialProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.read()
	if err != nil {
		return p, err
	}
	if p.ID == "" {
		p = newSerialProfile(p)
		return p, s.write(append(rows, p))
	}
	for i, old := range rows {
		if old.ID == p.ID {
			p.CreatedAt, p.LastOpenedAt, p.UpdatedAt = old.CreatedAt, old.LastOpenedAt, time.Now().UnixMilli()
			rows[i] = p
			return p, s.write(rows)
		}
	}
	return p, sql.ErrNoRows
}

func (s *JSONSerialProfiles) Delete(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.read()
	if err != nil {
		return false, err
	}
	index := slices.IndexFunc(rows, func(p models.SerialProfile) bool { return p.ID == id })
	if index < 0 {
		return false, nil
	}
	err = s.write(slices.Delete(rows, index, index+1))
	return err == nil, err
}

func (s *JSONSerialProfiles) TouchLastOpened(id string, timestamp int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.read()
	if err != nil {
		return err
	}
	for i, p := range rows {
		if p.ID == id && p.LastOpenedAt < timestamp {
			rows[i].LastOpenedAt = timestamp
			return s.write(rows)
		}
	}
	return nil
}

// ChangeGroups commits the prepared serial group paths as a single JSON replace.
func (s *JSONSerialProfiles) ChangeGroups(change func(string) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.read()
	if err != nil {
		return err
	}
	dirty := false
	for i, p := range rows {
		if target := change(p.Group); target != p.Group {
			rows[i].Group = target
			dirty = true
		}
	}
	if dirty {
		return s.write(rows)
	}
	return nil
}

func (s *SQLiteSerialProfiles) MigrateJSON(path string) (int64, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	profiles, err := NewJSONSerialProfiles(path).List()
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var conflicts int64
	for _, p := range profiles {
		id, err := uuid.Parse(p.ID)
		if err != nil || id == uuid.Nil || strings.TrimSpace(p.Name) == "" {
			return 0, fmt.Errorf("invalid saved serial profile")
		}
		result, err := tx.Exec(insertSerial+` ON CONFLICT(id) DO NOTHING`, serialValues(p)...)
		if err != nil {
			return 0, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		conflicts += 1 - n
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return conflicts, os.Rename(path, path+".migrated-"+uuid.NewString())
}

// BackupJSONConnectionFiles keeps the original on-disk representation for
// recovery if a shared group edit cannot be fully rolled back.
func BackupJSONConnectionFiles(dir string, groups *JSONGroupStore, servers *JSONStore, serial *JSONSerialProfiles) (string, error) {
	backup, err := os.MkdirTemp(dir, ".group-recovery-")
	if err != nil {
		return "", err
	}
	for name, path := range map[string]string{
		"groups.json": groups.path, "servers.json": servers.path, "serial_profiles.json": serial.path,
	} {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(backup, name), data, 0600)
		}
		if err != nil {
			_ = os.RemoveAll(backup)
			return "", err
		}
	}
	return backup, nil
}
