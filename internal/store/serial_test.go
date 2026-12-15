package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"ding-ssh/internal/models"
)

func serialFixture(group string) models.SerialProfile {
	return models.SerialProfile{Name: "Console", Group: group, Options: models.SerialOptions{
		PortName: "COM10", BaudRate: 115200, DataBits: 8, StopBits: 1, Parity: "none", EnterMode: "cr",
	}}
}

func TestSerialProfilesDoNotOverwriteOrReviveRecent(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenSQLite(filepath.Join(dir, "ding-ssh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sqlite, err := NewSQLiteSerialProfiles(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, storage := range []SerialProfileStore{sqlite, NewJSONSerialProfiles(filepath.Join(dir, "serial_profiles.json"))} {
		p, err := storage.Save(serialFixture("Lab/Console"))
		if err != nil || p.ID == "" || p.CreatedAt == 0 {
			t.Fatalf("save: %+v %v", p, err)
		}
		var updates sync.WaitGroup
		updates.Go(func() {
			for i := int64(1); i <= 32; i++ {
				if err := storage.TouchLastOpened(p.ID, i); err != nil {
					t.Error(err)
				}
			}
		})
		updates.Go(func() {
			edited := p
			edited.LastOpenedAt = 999999
			for range 32 {
				edited.Options.EnterMode = "lf"
				if _, err := storage.Save(edited); err != nil {
					t.Error(err)
				}
			}
		})
		updates.Wait()
		result, err := storage.Get(p.ID)
		if err != nil || result.LastOpenedAt != 32 || result.Options.EnterMode != "lf" {
			t.Fatalf("after simultaneous writes: %+v %v", result, err)
		}
		if _, err := storage.Delete(p.ID); err != nil {
			t.Fatal(err)
		}
		if err := storage.TouchLastOpened(p.ID, 33); err != nil {
			t.Fatal(err)
		}
		if _, err := storage.Save(p); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("removed profile save: %v", err)
		}
		if _, err := storage.Get(p.ID); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("removed profile lookup: %v", err)
		}
	}
}

func TestSerialProfilesSharedGroupCascade(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "ding-ssh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	groups := NewSQLiteGroupTreeStore(db)
	servers := NewSQLiteStore(db)
	if err := servers.Save(models.ServerNode{ID: "ssh-a", Name: "ssh-a", Host: "localhost", Group: "Lab/SSH"}); err != nil {
		t.Fatal(err)
	}
	if err := groups.Rename("Lab", "East"); err != nil {
		t.Fatal(err)
	}
	profiles, err := NewSQLiteSerialProfiles(db)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := profiles.Save(serialFixture("East/Rack/Console"))
	if err != nil {
		t.Fatal(err)
	}
	peer, err := profiles.Save(serialFixture("East2"))
	if err != nil {
		t.Fatal(err)
	}
	check := func(id, want string) {
		t.Helper()
		p, err := profiles.Get(id)
		if err != nil || p.Group != want {
			t.Fatalf("serial group = %q, %v, want %q", p.Group, err, want)
		}
	}
	if err := groups.Rename("East/Rack", "Hardware"); err != nil {
		t.Fatal(err)
	}
	check(serial.ID, "East/Hardware/Console")
	collision, err := profiles.Save(serialFixture("Hardware/Other"))
	if err != nil {
		t.Fatal(err)
	}
	if err := groups.Remove("East", true); err == nil {
		t.Fatal("accepted a collision with an implicit serial group")
	}
	check(serial.ID, "East/Hardware/Console")
	if _, err := profiles.Delete(collision.ID); err != nil {
		t.Fatal(err)
	}
	if err := groups.Remove("East", true); err != nil {
		t.Fatal(err)
	}
	check(serial.ID, "Hardware/Console")
	check(peer.ID, "East2")
	if err := groups.Remove("Hardware", false); err != nil {
		t.Fatal(err)
	}
	check(serial.ID, "")
	nodes, err := servers.List()
	if err != nil || len(nodes) != 1 || nodes[0].Group != "SSH" {
		t.Fatalf("SSH group mismatch: %+v %v", nodes, err)
	}
}

func TestSerialJSONMigrationKeepsSQLiteVersionAndBadFile(t *testing.T) {
	dir := t.TempDir()
	db, err := OpenSQLite(filepath.Join(dir, "ding-ssh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	profiles, err := NewSQLiteSerialProfiles(db)
	if err != nil {
		t.Fatal(err)
	}
	jsonPath := filepath.Join(dir, "serial_profiles.json")
	fallback := NewJSONSerialProfiles(jsonPath)
	first, err := fallback.Save(serialFixture("Lab"))
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	n, err := profiles.MigrateJSON(jsonPath)
	if err != nil || n != 0 {
		t.Fatalf("initial migration: %d, %v", n, err)
	}
	first.Name = "Database version"
	if _, err := profiles.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonPath, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	n, err = profiles.MigrateJSON(jsonPath)
	if err != nil || n != 1 {
		t.Fatalf("repeat migration: %d, %v", n, err)
	}
	saved, err := profiles.Get(first.ID)
	if err != nil || saved.Name != first.Name {
		t.Fatalf("database version changed: %+v, %v", saved, err)
	}
	if err := os.WriteFile(jsonPath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := profiles.MigrateJSON(jsonPath); err == nil {
		t.Fatal("corrupt file was accepted")
	}
	if body, err := os.ReadFile(jsonPath); err != nil || string(body) != "corrupt" {
		t.Fatalf("source was changed: %v", err)
	}
}
