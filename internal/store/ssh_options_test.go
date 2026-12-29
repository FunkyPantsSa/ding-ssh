package store

import (
	"ding-ssh/internal/models"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSSHOptionsSQLiteMigrationRoundTrip(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewSQLiteStore(db)
	old := models.ServerNode{ID: "legacy", Name: "legacy", AuthType: "password", Password: "secret"}
	if err := store.Save(old); err != nil {
		t.Fatal(err)
	}
	options := models.SSHOptions{SudoAutoFill: true, SudoAutoSubmitDelaySeconds: 12, JumpServerMode: true, JumpServerIDs: []string{"jump"}, IdentityFiles: []string{"~/.ssh/key"}, IdentityAgent: "agent-path", IdentitiesOnly: true, HostKeyAlias: "alias", KnownHostsSources: []string{"known"}, ImportAlias: "source", ImportSource: "config"}
	options.CredentialID = "credential-1"
	node := models.ServerNode{ID: "new", Name: "new", AuthType: "privateKey", SSHOptions: options}
	if err := store.SaveBatch([]models.ServerNode{node}); err != nil {
		t.Fatal(err)
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatal(list)
	}
	for _, got := range list {
		if got.ID == "legacy" && (got.Password != "secret" || got.CredentialID != "") {
			t.Fatal("legacy credential changed")
		}
		if got.ID == "new" && !reflect.DeepEqual(got.SSHOptions, options) {
			t.Fatalf("options lost: %+v", got)
		}
	}
}

func TestSudoAutoSubmitDelayJSONRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "servers.json")
	st, err := NewJSONStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range []models.ServerNode{
		{ID: "legacy", SSHOptions: models.SSHOptions{SudoAutoFill: true}},
		{ID: "custom", SSHOptions: models.SSHOptions{SudoAutoFill: true, SudoAutoSubmitDelaySeconds: 12}},
	} {
		if err := st.Save(node); err != nil {
			t.Fatal(err)
		}
	}
	// Reopen the store so the assertion covers persisted JSON rather than memory.
	reopened, err := NewJSONStore(path)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := reopened.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("unexpected server count: %d", len(nodes))
	}
	for _, node := range nodes {
		want := models.DefaultSudoAutoSubmitDelaySeconds
		if node.ID == "custom" {
			want = 12
		}
		if got := models.NormalizeSudoAutoSubmitDelaySeconds(node.SudoAutoSubmitDelaySeconds); got != want {
			t.Fatalf("server %s: sudo delay = %d, want %d", node.ID, got, want)
		}
	}
}
