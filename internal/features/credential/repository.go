package credential

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"ekken/internal/db"
)

func init() {
	db.RegisterMigration(`CREATE TABLE IF NOT EXISTS credentials (
			id         TEXT PRIMARY KEY,
			name       TEXT NOT NULL UNIQUE,
			key        TEXT NOT NULL,
			value      TEXT NOT NULL,
			type       TEXT NOT NULL DEFAULT 'generic',
			meta       TEXT NOT NULL DEFAULT '{}',
			tags       TEXT NOT NULL DEFAULT '[]',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`)
	db.RegisterMigration(`CREATE INDEX IF NOT EXISTS idx_credentials_name ON credentials(name)`)
}

// Repository handles database interactions and encryption for credentials.
type Repository struct {
	db     *db.DB
	encKey []byte
}

func NewRepository(database *db.DB) (*Repository, error) {
	r := &Repository{db: database}
	if err := r.initEncryptionKey(); err != nil {
		return nil, err
	}
	if err := r.enforceUniqueKeys(); err != nil {
		return nil, fmt.Errorf("enforce unique credential keys: %w", err)
	}
	return r, nil
}

func (r *Repository) enforceUniqueKeys() error {
	tx, err := r.db.Conn().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var duplicates bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM credentials GROUP BY key HAVING COUNT(*) > 1)`).Scan(&duplicates); err != nil {
		return err
	}
	if !duplicates {
		if _, err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_credentials_key ON credentials(key)`); err != nil {
			return err
		}
		return tx.Commit()
	}

	// Keep legacy credentials and references intact while blocking new duplicates.
	if _, err := tx.Exec(`CREATE TRIGGER IF NOT EXISTS credential_key_insert
		BEFORE INSERT ON credentials
		WHEN EXISTS(SELECT 1 FROM credentials WHERE key = NEW.key)
		BEGIN SELECT RAISE(ABORT, 'credential key already exists'); END`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE TRIGGER IF NOT EXISTS credential_key_update
		BEFORE UPDATE OF key ON credentials
		WHEN NEW.key <> OLD.key AND EXISTS(SELECT 1 FROM credentials WHERE key = NEW.key)
		BEGIN SELECT RAISE(ABORT, 'credential key already exists'); END`); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) initEncryptionKey() error {
	var hexKey string
	err := r.db.Conn().QueryRow(`SELECT value FROM app_secrets WHERE key = 'encryption_key'`).Scan(&hexKey)
	if err == sql.ErrNoRows {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return fmt.Errorf("generate encryption key: %w", err)
		}
		hexKey = hex.EncodeToString(raw)
		if _, err := r.db.Conn().Exec(`INSERT INTO app_secrets (key, value) VALUES ('encryption_key', ?)`, hexKey); err != nil {
			return fmt.Errorf("store encryption key: %w", err)
		}
		r.encKey = raw
		return nil
	}
	if err != nil {
		return fmt.Errorf("load encryption key: %w", err)
	}
	key, err := hex.DecodeString(hexKey)
	if err != nil {
		return fmt.Errorf("decode encryption key: %w", err)
	}
	if len(key) != 32 {
		return fmt.Errorf("invalid credential encryption key length: got %d bytes, want 32", len(key))
	}
	r.encKey = key
	return nil
}

func (r *Repository) encrypt(plaintext string) (string, error) {
	block, err := aes.NewCipher(r.encKey)
	if err != nil {
		return "", fmt.Errorf("new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("new gcm: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (r *Repository) decrypt(encoded string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("base64 decode: %w", err)
	}
	block, err := aes.NewCipher(r.encKey)
	if err != nil {
		return "", fmt.Errorf("new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("new gcm: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", fmt.Errorf("ciphertext too short")
	}
	plaintext, err := gcm.Open(nil, data[:nonceSize], data[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plaintext), nil
}

// CredentialItem is the DB-level representation.
type CredentialItem struct {
	ID        string
	Name      string
	Key       string
	Value     string
	Type      string
	Meta      string
	Tags      []string
	CreatedAt string
	UpdatedAt string
}

func (r *Repository) SaveCredential(item CredentialItem) error {
	encrypted, err := r.encrypt(item.Value)
	if err != nil {
		return err
	}
	tagsJSON, _ := json.Marshal(item.Tags)
	now := time.Now().Format(time.RFC3339)
	_, err = r.db.Conn().Exec(
		`INSERT INTO credentials (id, name, key, value, type, meta, tags, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.Name, item.Key, encrypted, item.Type, item.Meta, string(tagsJSON), now, now,
	)
	return err
}

func (r *Repository) GetCredential(id string) (CredentialItem, error) {
	var item CredentialItem
	var encValue, tagsJSON string
	err := r.db.Conn().QueryRow(
		`SELECT id, name, key, value, type, meta, tags, created_at, updated_at FROM credentials WHERE id = ?`, id,
	).Scan(&item.ID, &item.Name, &item.Key, &encValue, &item.Type, &item.Meta, &tagsJSON, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return item, err
	}
	decrypted, err := r.decrypt(encValue)
	if err != nil {
		return item, err
	}
	item.Value = decrypted
	json.Unmarshal([]byte(tagsJSON), &item.Tags)
	return item, nil
}

func (r *Repository) ListCredentials() ([]CredentialItem, error) {
	rows, err := r.db.Conn().Query(`SELECT id, name, key, type, meta, tags, created_at, updated_at FROM credentials ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []CredentialItem
	for rows.Next() {
		var item CredentialItem
		var tagsJSON string
		if err := rows.Scan(&item.ID, &item.Name, &item.Key, &item.Type, &item.Meta, &tagsJSON, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(tagsJSON), &item.Tags); err != nil {
			return nil, fmt.Errorf("decode tags for credential %q: %w", item.ID, err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) UpdateCredential(id, name, key, value, credType, meta string, tags []string) error {
	encrypted, err := r.encrypt(value)
	if err != nil {
		return err
	}
	tagsJSON, _ := json.Marshal(tags)
	result, err := r.db.Conn().Exec(
		`UPDATE credentials SET name = ?, key = ?, value = ?, type = ?, meta = ?, tags = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		name, key, encrypted, credType, meta, string(tagsJSON), id,
	)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return sql.ErrNoRows
	}
	return err
}

func (r *Repository) DeleteCredential(id string) error {
	_, err := r.db.Conn().Exec(`DELETE FROM credentials WHERE id = ?`, id)
	return err
}

func (r *Repository) DeleteConnectorSession(provider, sessionID string) error {
	_, err := r.db.Conn().Exec(`DELETE FROM credentials
		WHERE type = 'connector' AND CASE WHEN json_valid(meta) THEN
			json_extract(meta, '$.provider') = ? AND json_extract(meta, '$.session_id') = ?
		END`, provider, sessionID)
	return err
}

const firstCredentialByKey = ` FROM credentials WHERE key = ? ORDER BY rowid LIMIT 1`

func (r *Repository) GetCredentialIdentityByKey(key string) (CredentialItem, error) {
	var item CredentialItem
	err := r.db.Conn().QueryRow(`SELECT type, meta`+firstCredentialByKey, key).Scan(&item.Type, &item.Meta)
	return item, err
}

func (r *Repository) GetCredentialByKey(key string) (string, error) {
	var encValue string
	err := r.db.Conn().QueryRow(`SELECT value`+firstCredentialByKey, key).Scan(&encValue)
	if err != nil {
		return "", err
	}
	return r.decrypt(encValue)
}
