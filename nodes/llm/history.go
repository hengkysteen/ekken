package llm

import (
	"context"
	"database/sql"
	"fmt"
	"sync"

	"ekken/internal/db"
)

const (
	defaultHistoryWindow = 5
)

func init() {
	db.RegisterMigration(`CREATE TABLE IF NOT EXISTS node_llm (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		workflow_id TEXT NOT NULL,
		session_key TEXT NOT NULL,
		role        TEXT NOT NULL,
		content     TEXT NOT NULL,
		created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	db.RegisterMigration(`CREATE INDEX IF NOT EXISTS idx_node_llm_scope ON node_llm (workflow_id, session_key, id)`)
}

type historyStore struct {
	conn   *sql.DB
	active sync.Map // [workflow ID, conversation ID] -> completion channel
}

var (
	historyStoreMu     sync.RWMutex
	globalHistoryStore *historyStore
)

func setHistoryStore(database *db.DB) {
	historyStoreMu.Lock()
	defer historyStoreMu.Unlock()
	if database == nil || database.Conn() == nil {
		globalHistoryStore = nil
		return
	}
	globalHistoryStore = &historyStore{conn: database.Conn()}
}

func getHistoryStore() *historyStore {
	historyStoreMu.RLock()
	defer historyStoreMu.RUnlock()
	return globalHistoryStore
}

// Serialize the full read, completion and write cycle for one conversation.
// Different conversations never wait for each other's provider requests.
func (s *historyStore) lockTurn(ctx context.Context, workflowID, conversationID string) (func(), error) {
	key := [2]string{workflowID, conversationID}
	done := make(chan struct{})
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		prev, busy := s.active.LoadOrStore(key, done)
		if !busy {
			return func() { s.active.Delete(key); close(done) }, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-prev.(chan struct{}):
		}
	}
}

func (s *historyStore) LoadWindow(ctx context.Context, workflowID, sessionKey string, maxTurns int) ([]chatMessage, error) {
	if s == nil || s.conn == nil {
		return nil, fmt.Errorf("LLM history store is not initialized")
	}
	if maxTurns <= 0 {
		return nil, nil
	}

	limit := maxTurns * 2
	rows, err := s.conn.QueryContext(ctx, `
		SELECT role, content
		FROM (
			SELECT id, role, content
			FROM node_llm
			WHERE workflow_id = ? AND session_key = ?
			ORDER BY id DESC
			LIMIT ?
		)
		ORDER BY id ASC
	`, workflowID, sessionKey, limit)
	if err != nil {
		return nil, fmt.Errorf("load LLM history: %w", err)
	}
	defer rows.Close()

	var messages []chatMessage
	for rows.Next() {
		var msg chatMessage
		if err := rows.Scan(&msg.Role, &msg.Content); err != nil {
			return nil, fmt.Errorf("scan LLM history: %w", err)
		}
		messages = append(messages, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate LLM history: %w", err)
	}

	return messages, nil
}

func (s *historyStore) AppendTurn(ctx context.Context, workflowID, sessionKey, userPrompt, assistantReply string, maxTurns int) (int, error) {
	if s == nil || s.conn == nil {
		return 0, fmt.Errorf("LLM history store is not initialized")
	}
	if maxTurns <= 0 {
		maxTurns = defaultHistoryWindow
	}

	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin history tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO node_llm (workflow_id, session_key, role, content)
		VALUES (?, ?, 'user', ?), (?, ?, 'assistant', ?)
	`, workflowID, sessionKey, userPrompt, workflowID, sessionKey, assistantReply); err != nil {
		return 0, fmt.Errorf("insert LLM history: %w", err)
	}

	keepMessages := maxTurns * 2
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM node_llm
		WHERE workflow_id = ? AND session_key = ?
		  AND id NOT IN (
			SELECT id FROM node_llm
			WHERE workflow_id = ? AND session_key = ?
			ORDER BY id DESC
			LIMIT ?
		  )
	`, workflowID, sessionKey, workflowID, sessionKey, keepMessages); err != nil {
		return 0, fmt.Errorf("prune LLM history: %w", err)
	}

	var count int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM node_llm
		WHERE workflow_id = ? AND session_key = ?
	`, workflowID, sessionKey).Scan(&count); err != nil {
		return 0, fmt.Errorf("count LLM history: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit LLM history: %w", err)
	}

	return count / 2, nil
}

func (s *historyStore) Clear(ctx context.Context, workflowID, sessionKey string) (int64, error) {
	if s == nil || s.conn == nil {
		return 0, fmt.Errorf("LLM history store is not initialized")
	}

	res, err := s.conn.ExecContext(ctx, `DELETE FROM node_llm WHERE workflow_id = ? AND session_key = ?`, workflowID, sessionKey)
	if err != nil {
		return 0, fmt.Errorf("clear LLM history: %w", err)
	}

	deleted, _ := res.RowsAffected()
	return deleted, nil
}
