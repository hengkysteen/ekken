package credential

import (
	"database/sql"
	"errors"
	"testing"

	"ekken/internal/db"
)

func TestLegacyDuplicateCredentialKeys(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	legacy := &Repository{db: database}
	if err := legacy.initEncryptionKey(); err != nil {
		t.Fatal(err)
	}
	for _, item := range []CredentialItem{
		{ID: "one", Name: "One", Key: "cred.shared", Value: "first", Type: "generic"},
		{ID: "two", Name: "Two", Key: "cred.shared", Value: "second", Type: "generic"},
	} {
		if err := legacy.SaveCredential(item); err != nil {
			t.Fatal(err)
		}
	}

	repo, err := NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	if item, err := repo.GetCredential("two"); err != nil || item.Value != "second" {
		t.Fatalf("legacy credential was changed or lost: %v", err)
	}
	if value, err := repo.GetCredentialByKey("cred.shared"); err != nil || value != "first" {
		t.Fatalf("legacy reference did not retain its original value: %v", err)
	}
	if err := repo.SaveCredential(CredentialItem{ID: "three", Name: "Three", Key: "cred.shared", Value: "third"}); err == nil {
		t.Fatal("accepted a new duplicate key")
	}
	if err := repo.UpdateCredential("two", "Two", "cred.second", "second", "generic", "{}", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRepository(database); err != nil {
		t.Fatal(err)
	}
	var indexes int
	if err := database.Conn().QueryRow(`SELECT COUNT(*) FROM pragma_index_list('credentials') WHERE name = 'idx_credentials_key' AND "unique" = 1`).Scan(&indexes); err != nil || indexes != 1 {
		t.Fatalf("unique index not created after resolving duplicates: %v", err)
	}
	if err := repo.UpdateCredential("missing", "Missing", "cred.missing", "secret", "generic", "{}", nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing update returned %v", err)
	}
}

func TestConnectorReferencePreservesFirstCredential(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	legacy := &Repository{db: database}
	if err := legacy.initEncryptionKey(); err != nil {
		t.Fatal(err)
	}
	const first = "conn_11111111111111111111111111111111"
	const second = "conn_22222222222222222222222222222222"
	for _, id := range []string{first, second} {
		if err := legacy.SaveCredential(CredentialItem{ID: id, Name: id, Key: "cred.shared", Value: id,
			Type: "connector", Meta: `{"provider":"telegram","session_id":"` + id + `"}`}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Conn().Exec(`UPDATE credentials SET created_at = '2000-01-01' WHERE id = ?`, first); err != nil {
		t.Fatal(err)
	}
	if got, err := New(legacy).ResolveConnectorReference("telegram", "{{ cred.shared }}"); err != nil || got != first {
		t.Fatalf("expected original session, got %q, %v", got, err)
	}
}
