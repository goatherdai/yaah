package services

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestStoredSessionsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  started_at INTEGER NOT NULL,
  ended_at INTEGER,
  cwd TEXT,
  model TEXT,
  tokens_in INTEGER DEFAULT 0,
  tokens_out INTEGER DEFAULT 0,
  tokens_cached INTEGER DEFAULT 0,
  tokens_reasoning INTEGER DEFAULT 0,
  sub_tokens_in INTEGER DEFAULT 0,
  sub_tokens_out INTEGER DEFAULT 0,
  title TEXT DEFAULT '',
  updated_at INTEGER DEFAULT 0,
  mode TEXT DEFAULT ''
);
CREATE TABLE messages (
  session_id TEXT NOT NULL,
  idx INTEGER NOT NULL,
  role TEXT NOT NULL,
  content TEXT NOT NULL,
  reasoning_content TEXT DEFAULT '',
  reasoning_signature TEXT DEFAULT '',
  tool_name TEXT,
  tool_call_id TEXT,
  tool_calls TEXT,
  ts INTEGER NOT NULL,
  PRIMARY KEY (session_id, idx)
);
INSERT INTO sessions (id, started_at, updated_at, cwd, model, title, tokens_in, tokens_out)
VALUES ('sess-a', 100, 200, '/repo/a', 'provider/model-a', 'Session A', 120, 45),
       ('sess-b', 150, 300, '/repo/b', 'provider/model-b', 'Session B', 10, 5);
INSERT INTO messages (session_id, idx, role, content, ts)
VALUES ('sess-a', 1, 'user', 'hello there', 101),
       ('sess-a', 2, 'assistant', 'hi back', 102);
`)
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	sessions, err := ListStoredSessions(path, "/repo/a")
	if err != nil {
		t.Fatalf("ListStoredSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != "sess-a" || sessions[0].Title != "Session A" || sessions[0].MessageCount != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}
	if sessions[0].TokensIn != 120 || sessions[0].TokensOut != 45 || sessions[0].Model != "provider/model-a" {
		t.Fatalf("session fields = %+v", sessions[0])
	}

	all, err := ListStoredSessions(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].ID != "sess-b" {
		t.Fatalf("all sessions = %+v", all)
	}

	msgs, err := StoredSessionMessages(path, "sess-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Role != "user" || msgs[0].Content != "hello there" || msgs[1].Role != "assistant" {
		t.Fatalf("messages = %+v", msgs)
	}

	missing, err := ListStoredSessions(filepath.Join(t.TempDir(), "missing.db"), "")
	if err != nil {
		t.Fatalf("missing db: %v", err)
	}
	if len(missing) != 0 {
		t.Fatalf("missing db sessions = %+v, want empty", missing)
	}
}
