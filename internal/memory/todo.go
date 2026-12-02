package memory

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/goatherdai/yaah/internal/todo"
)

// SessionTodos persists one session's todo list (yaah-dax8). The session
// scope is the type: a persister bound to one session's id, so no session
// can read or overwrite another's list and a fresh session starts empty by
// construction. It replaces the pre-session-scope global row (id = 1),
// which leaked every session's list into the next one. That row is not
// migrated (yaah-dax8's accepted decision): pre-1.0 state can be discarded,
// and the global row could not be attributed to any one session anyway —
// migrating it would be an arbitrary assignment. The old table is left in
// place, no longer created or read; rolling back restores it untouched.
type SessionTodos struct {
	db        *DB
	sessionID string
}

// NewSessionTodos returns the todo persister for one session.
func NewSessionTodos(db *DB, sessionID string) *SessionTodos {
	return &SessionTodos{db: db, sessionID: sessionID}
}

// SaveTodos persists the session's todo list as a JSON blob.
func (s *SessionTodos) SaveTodos(items []todo.Item) error {
	data, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("marshal todos: %w", err)
	}
	_, err = s.db.sql.Exec(
		"INSERT OR REPLACE INTO session_todos (session_id, data, updated_at) VALUES (?, ?, unixepoch())",
		s.sessionID, string(data),
	)
	return err
}

// LoadTodos retrieves the session's persisted todo list. A session with no
// row — every fresh session — returns nil, which is the empty list, not an
// error. Any other read failure is returned: swallowing it would present a
// resume as an empty list, and the first subsequent write would persist
// that emptiness over the session's real list (yaah-dax8 review F2).
func (s *SessionTodos) LoadTodos() ([]todo.Item, error) {
	var data string
	err := s.db.sql.QueryRow("SELECT data FROM session_todos WHERE session_id = ?", s.sessionID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load todos: %w", err)
	}
	var items []todo.Item
	if err := json.Unmarshal([]byte(data), &items); err != nil {
		return nil, fmt.Errorf("unmarshal todos: %w", err)
	}
	return items, nil
}
