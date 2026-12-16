package services

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

type StoredSession struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Model           string `json:"model"`
	Cwd             string `json:"cwd"`
	StartedAt       int64  `json:"startedAt"`
	UpdatedAt       int64  `json:"updatedAt"`
	TokensIn        int64  `json:"tokensIn"`
	TokensOut       int64  `json:"tokensOut"`
	TokensCached    int64  `json:"tokensCached"`
	TokensReasoning int64  `json:"tokensReasoning"`
	MessageCount    int    `json:"messageCount"`
}

type StoredMessage struct {
	Role       string `json:"role"`
	Content    string `json:"content"`
	ToolName   string `json:"toolName,omitempty"`
	ToolCallID string `json:"toolCallId,omitempty"`
	Timestamp  int64  `json:"timestamp"`
}

// DefaultStateDBPath resolves yaah's session store: $YAAH_HOME/state.db when
// set, otherwise ~/.yaah/state.db.
func DefaultStateDBPath() (string, error) {
	if home := os.Getenv("YAAH_HOME"); home != "" {
		return filepath.Join(home, "state.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".yaah", "state.db"), nil
}

func openStateDBReadOnly(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	dsn := (&url.URL{Scheme: "file", Path: path}).String() + "?mode=ro&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// ListStoredSessions reads persisted sessions from state.db read-only,
// optionally filtered by exact workspace cwd.
func ListStoredSessions(dbPath, cwd string) ([]StoredSession, error) {
	db, err := openStateDBReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return []StoredSession{}, nil
	}
	defer db.Close()
	rows, err := db.Query(`SELECT s.id, COALESCE(s.title, ''), COALESCE(s.model, ''), COALESCE(s.cwd, ''),
		s.started_at, COALESCE(s.updated_at, 0), COALESCE(s.tokens_in, 0), COALESCE(s.tokens_out, 0),
		COALESCE(s.tokens_cached, 0), COALESCE(s.tokens_reasoning, 0),
		(SELECT COUNT(*) FROM messages m WHERE m.session_id = s.id)
		FROM sessions s
		WHERE (? = '' OR s.cwd = ?)
		ORDER BY COALESCE(s.updated_at, s.started_at) DESC
		LIMIT 100`, cwd, cwd)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoredSession{}
	for rows.Next() {
		var s StoredSession
		if err := rows.Scan(&s.ID, &s.Title, &s.Model, &s.Cwd, &s.StartedAt, &s.UpdatedAt,
			&s.TokensIn, &s.TokensOut, &s.TokensCached, &s.TokensReasoning, &s.MessageCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// StoredSessionMessages reads persisted messages for one session read-only.
func StoredSessionMessages(dbPath, sessionID string) ([]StoredMessage, error) {
	db, err := openStateDBReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	if db == nil {
		return []StoredMessage{}, nil
	}
	defer db.Close()
	rows, err := db.Query(`SELECT role, content, COALESCE(tool_name, ''), COALESCE(tool_call_id, ''), ts
		FROM messages WHERE session_id = ? ORDER BY idx LIMIT 500`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoredMessage{}
	for rows.Next() {
		var m StoredMessage
		if err := rows.Scan(&m.Role, &m.Content, &m.ToolName, &m.ToolCallID, &m.Timestamp); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
