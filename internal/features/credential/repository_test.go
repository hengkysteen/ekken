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
