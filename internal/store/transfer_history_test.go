package store

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestTransferHistoryWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	update := func(action, id string, records ...TransferRecord) {
		if _, err := UpdateTransferHistory(db, action, id, records); err != nil {
			t.Error(err)
		}
	}
	read := func(n int) TransferHistory {
		h, err := ReadTransferHistory(db, -1)
		if err != nil || len(h.Records) != n {
			t.Fatalf("got %d records, want %d: %v", len(h.Records), n, err)
		}
		return h
	}
	old := TransferRecord{ID: "old", Name: "old"}
	var windows sync.WaitGroup
	for i := range 2 {
		windows.Go(func() {
			update("import", "", old)
			for j := 0; j < 100; j += 2 {
				r := TransferRecord{ID: fmt.Sprint(j + i), Name: "data", FinishedAt: int64(j + i + 1)}
				update("add", "", r)
				update("add", "", r)
			}
		})
	}
	windows.Wait()
	h := read(101)
	for i, r := range h.Records[:100] {
		if r.ID != fmt.Sprint(99-i) {
			t.Fatalf("%d got %s", i, r.ID)
		}
	}
	if same, err := ReadTransferHistory(db, h.Revision); err != nil || len(same.Records) != 0 || same.Revision != h.Revision {
		t.Fatal("unchanged revision should not send rows", err)
	}
	update("remove", "old")
	read(100)
	for i := 100; i < 205; i++ {
		update("add", "", TransferRecord{ID: fmt.Sprint(i), Name: "data", FinishedAt: int64(i + 1)})
	}
	if read(200).Records[199].ID != "5" {
		t.Fatal("oldest tasks not pruned")
	}
	update("clear", "")
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	update("import", "", old)
	read(0)
}

func TestTransferHistoryMigrationRollback(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	good := TransferRecord{ID: "one", Name: "data"}
	if _, err = UpdateTransferHistory(db, "import", "", []TransferRecord{{}, good}); err == nil {
		t.Fatal("expected validation error")
	}
	if h, err := ReadTransferHistory(db, -1); err != nil || h.Revision != 0 || len(h.Records) != 0 {
		t.Fatal("partial import", err)
	}
	if rev, err := UpdateTransferHistory(db, "import", "", []TransferRecord{good}); err != nil || rev != 1 {
		t.Fatal("retry failed", err)
	}
}
