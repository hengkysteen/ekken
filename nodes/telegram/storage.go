package telegram

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"ekken/internal/db"

	"github.com/gotd/td/session"
)

func init() {
	db.RegisterMigration(`CREATE TABLE IF NOT EXISTS telegram_sessions (
		id TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL UNIQUE,
		data BLOB NOT NULL,
		created_at INTEGER NOT NULL DEFAULT (unixepoch())
	)`)
}

type sessionStore struct {
	db   *sql.DB
	aead cipher.AEAD
}

func newSessionStore(database *db.DB, dataDir string) (*sessionStore, error) {
	dir := filepath.Join(dataDir, "nodes", "telegram")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	key, err := loadSessionKey(filepath.Join(dir, "session.key"))
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid Telegram session key")
	}
	block, err := aes.NewCipher(key)
	clear(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &sessionStore{db: database.Conn(), aead: aead}, nil
}

func loadSessionKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}

	key = make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".session-key-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(key)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return nil, err
	}
	// Publish the complete key without overwriting one created by another process.
	if err := os.Link(file.Name(), path); errors.Is(err, os.ErrExist) {
		return os.ReadFile(path)
	} else if err != nil {
		return nil, err
	}
	return key, nil
}

func (s *sessionStore) create(ctx context.Context, id string, userID int64, data []byte) (bool, error) {
	encrypted := s.aead.Seal(nil, nil, data, []byte(id))
	result, err := s.db.ExecContext(ctx, `INSERT INTO telegram_sessions (id, user_id, data)
		VALUES (?, ?, ?) ON CONFLICT(user_id) DO NOTHING`, id, userID, encrypted)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

const unclaimedSession = `NOT EXISTS (
	SELECT 1 FROM credentials WHERE type = 'connector'
	AND json_extract(CASE WHEN json_valid(meta) THEN meta END, '$.provider') = 'telegram'
	AND json_extract(CASE WHEN json_valid(meta) THEN meta END, '$.session_id') = telegram_sessions.id
)`

func (s *sessionStore) remove(ctx context.Context, id string, unclaimedOnly bool) (bool, error) {
	query := "DELETE FROM telegram_sessions WHERE id = ?"
	if unclaimedOnly {
		query += " AND " + unclaimedSession
	}
	result, err := s.db.ExecContext(ctx, query, id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

func (s *sessionStore) userID(ctx context.Context, id string) (int64, error) {
	var userID int64
	err := s.db.QueryRowContext(ctx, "SELECT user_id FROM telegram_sessions WHERE id = ?", id).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, session.ErrNotFound
	}
	return userID, err
}

func (s *sessionStore) discardUnclaimed(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM telegram_sessions WHERE created_at < unixepoch() - 86400 AND "+unclaimedSession)
	return err
}

type accountStorage struct {
	*sessionStore
	id string
}

var _ session.Storage = accountStorage{}

func (s accountStorage) LoadSession(ctx context.Context) ([]byte, error) {
	var encrypted []byte
	err := s.db.QueryRowContext(ctx, "SELECT data FROM telegram_sessions WHERE id = ?", s.id).Scan(&encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, session.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	data, err := s.aead.Open(nil, nil, encrypted, []byte(s.id))
	if err != nil {
		return nil, fmt.Errorf("decrypt Telegram session: %w", err)
	}
	return data, nil
}

func (s accountStorage) StoreSession(ctx context.Context, data []byte) error {
	encrypted := s.aead.Seal(nil, nil, data, []byte(s.id))
	result, err := s.db.ExecContext(ctx, "UPDATE telegram_sessions SET data = ? WHERE id = ?", encrypted, s.id)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err == nil && rows == 0 {
		return session.ErrNotFound
	}
	return err
}
