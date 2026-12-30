package cryptox

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"ding-ssh/internal/appdir"
	"ding-ssh/internal/i18n"
)

// KeyMigration must commit the new MigrationID and all re-encrypted fields
// in the same transaction, leaving the previous contents intact on error.
type KeyMigration func(oldKey, newKey []byte) error

// MigrationID is a non-secret identifier for a newly generated random data
// key. It is used only to resolve an interrupted SQLite transaction at startup.
func MigrationID(newKey []byte) string {
	digest := sha256.New()
	digest.Write([]byte("ding-ssh/field-key-generation/v1"))
	digest.Write(newKey)
	return hex.EncodeToString(digest.Sum(nil))
}

const journalFile = "security.migration.json"

type migrationJournal struct {
	Target   string `json:"target"`
	Previous Meta   `json:"previous"`
	Next     Meta   `json:"next"`
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, data)
}

func syncDirectory(path string) {
	if runtime.GOOS == "windows" {
		return
	}
	if dir, err := os.Open(path); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
}

// Keep a complete previous file until the private replacement has been synced.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".security-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	syncDirectory(dir)
	return nil
}

func (v *Vault) checkPendingMigration() error {
	_, err := os.Lstat(filepath.Join(v.dir, journalFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New(i18n.T("上次修改没有完成，请重启应用后再试。"))
}

// ResolveMigration must run after SQLite has finished recovery, before opening
// the vault. The journal itself contains only encrypted metadata. The database
// transaction is the source of truth for whether the key switch committed.
func ResolveMigration(dir string, committedID func() (string, error)) error {
	if dir == "" {
		dir = appdir.ConfigDir()
	}
	if committedID == nil {
		return errDamaged
	}
	committed, err := committedID()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, journalFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// A missing or unrelated profile must never initialize new keys over
		// a populated database. Legacy profiles have no generation yet.
		v := Vault{dir: dir}
		if err := v.loadMeta(); err != nil {
			return err
		}
		if v.meta.Generation != committed {
			return errDamaged
		}
		return nil
	}
	if err != nil {
		return err
	}
	var journal migrationJournal
	if err := json.Unmarshal(data, &journal); err != nil || journal.Previous.validate() != nil ||
		journal.Next.validate() != nil || !journal.Next.MasterPasswordEnabled && !journal.Previous.MasterPasswordEnabled {
		return errDamaged
	}
	if journal.Target == "" || journal.Next.Generation != journal.Target {
		return errDamaged
	}
	meta := journal.Previous
	if committed == journal.Target {
		meta = journal.Next
	} else if committed != journal.Previous.Generation {
		return errDamaged
	}
	if err := writeJSON(filepath.Join(dir, metaFileName), meta); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	syncDirectory(dir)
	return nil
}

// Caller holds operations.Lock and mu.Lock. Record both versions before
// replacing security.json, then commit the SQL transaction. A crash anywhere
// between those steps can be resolved using only the transaction's key ID.
func (v *Vault) commitKeyChange(next Meta, oldKey, newKey []byte, migrate KeyMigration) error {
	if err := v.checkPendingMigration(); err != nil {
		return err
	}
	previous := v.meta
	if previous.RecordingKeys != "" {
		sealed, err := Reencrypt(oldKey, newKey, previous.RecordingKeys)
		if err != nil {
			return err
		}
		next.RecordingKeys = sealed
	}
	if migrate != nil {
		next.Generation = MigrationID(newKey)
	}
	if err := next.validate(); err != nil {
		return err
	}
	journalPath := filepath.Join(v.dir, journalFile)
	if migrate != nil {
		journal := migrationJournal{Target: next.Generation, Previous: previous, Next: next}
		if err := writeJSON(journalPath, journal); err != nil {
			return err
		}
	}
	if err := v.persist(next); err != nil {
		if migrate != nil {
			return errors.Join(err, v.retireJournal(journalPath))
		}
		return err
	}
	if migrate != nil {
		if err := migrate(oldKey, newKey); err != nil {
			if undoErr := v.persist(previous); undoErr != nil {
				v.locked = true
				return errors.Join(err, undoErr)
			}
			return errors.Join(err, v.retireJournal(journalPath))
		}
		if err := v.retireJournal(journalPath); err != nil {
			return err
		}
	}
	clear(v.key)
	v.key = bytes.Clone(newKey)
	v.locked = false
	return nil
}

// If cleanup fails, block subsequent writes until startup recovery has
// reconciled the journal with the transaction, regardless of its outcome.
func (v *Vault) retireJournal(path string) error {
	if err := os.Remove(path); err != nil {
		v.locked = true
		return err
	}
	syncDirectory(v.dir)
	return nil
}
