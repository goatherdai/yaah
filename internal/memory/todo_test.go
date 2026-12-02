package memory

import (
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/todo"
)

// openTodoDB opens a throwaway state DB with the session_todos schema
// applied, the way every real session opens it.
func openTodoDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "todos.db"))
	if err != nil {
		t.Fatalf("memory.Open() error: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// TestSessionTodosRoundTrip pins the persister's basic contract: a saved
// list loads back for the same session, and a fresh session — a session id
// with no row — loads nothing, which is the empty list, not an error
// (yaah-dax8 AC1).
func TestSessionTodosRoundTrip(t *testing.T) {
	db := openTodoDB(t)
	items := []todo.Item{
		{ID: "td-1", Content: "wire the hook", Status: "completed", Priority: "high"},
		{ID: "td-2", Content: "write the test", Status: "in_progress", Priority: "medium"},
	}

	s := NewSessionTodos(db, "sess-a")
	if err := s.SaveTodos(items); err != nil {
		t.Fatalf("SaveTodos() error: %v", err)
	}
	got, err := s.LoadTodos()
	if err != nil {
		t.Fatalf("LoadTodos() error: %v", err)
	}
	if len(got) != 2 || got[0].Content != "wire the hook" || got[1].Status != "in_progress" {
		t.Fatalf("round trip = %+v, want the saved list", got)
	}

	fresh := NewSessionTodos(db, "sess-b")
	freshItems, err := fresh.LoadTodos()
	if err != nil {
		t.Fatalf("fresh LoadTodos() error: %v", err)
	}
	if len(freshItems) != 0 {
		t.Fatalf("a fresh session loaded another session's list: %+v", freshItems)
	}
}

// TestSessionTodosSessionsDoNotLeak pins the session scope: a save through
// one session's persister is invisible to another's, so no session can
// read or overwrite another's list (yaah-dax8 AC1).
func TestSessionTodosSessionsDoNotLeak(t *testing.T) {
	db := openTodoDB(t)
	a := NewSessionTodos(db, "sess-a")
	b := NewSessionTodos(db, "sess-b")

	if err := a.SaveTodos([]todo.Item{{ID: "td-1", Content: "session a's work", Status: "pending"}}); err != nil {
		t.Fatalf("SaveTodos() error: %v", err)
	}
	if err := b.SaveTodos([]todo.Item{{ID: "td-1", Content: "session b's work", Status: "completed"}}); err != nil {
		t.Fatalf("SaveTodos() error: %v", err)
	}

	gotA, err := a.LoadTodos()
	if err != nil {
		t.Fatalf("LoadTodos() error: %v", err)
	}
	gotB, err := b.LoadTodos()
	if err != nil {
		t.Fatalf("LoadTodos() error: %v", err)
	}
	if len(gotA) != 1 || gotA[0].Content != "session a's work" {
		t.Fatalf("session a = %+v, want only its own list", gotA)
	}
	if len(gotB) != 1 || gotB[0].Content != "session b's work" {
		t.Fatalf("session b = %+v, want only its own list", gotB)
	}
}

// TestDeleteSessionRemovesSessionTodos pins deletion parity: a session's
// todo rows go with the session, so a reused id — or a resumed stranger —
// cannot inherit them (yaah-dax8 review F1).
func TestDeleteSessionRemovesSessionTodos(t *testing.T) {
	db := openTodoDB(t)
	if err := db.CreateSession(Session{ID: "sess-del", StartedAt: 1, CWD: "/tmp", Model: "m"}); err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	s := NewSessionTodos(db, "sess-del")
	if err := s.SaveTodos([]todo.Item{{ID: "td-1", Content: "gone with the session", Status: "pending"}}); err != nil {
		t.Fatalf("SaveTodos() error: %v", err)
	}
	if err := db.DeleteSession("sess-del"); err != nil {
		t.Fatalf("DeleteSession() error: %v", err)
	}
	got, err := s.LoadTodos()
	if err != nil {
		t.Fatalf("LoadTodos() after delete: %v", err)
	}
	if got != nil {
		t.Fatalf("todo rows after session delete = %v; want nil", got)
	}
}

// TestSessionTodosLoadCorruptRowErrors pins the read's failure contract
// (yaah-dax8 review F2, Robin r1): a corrupt row surfaces as an error, not
// as an empty list — an empty read would let the session's next write
// persist emptiness over the corrupt-but-real row. The row is corrupted
// in-package because the public API can only write valid JSON.
func TestSessionTodosLoadCorruptRowErrors(t *testing.T) {
	db := openTodoDB(t)
	if _, err := db.sql.Exec(
		`INSERT INTO session_todos (session_id, data, updated_at) VALUES (?, ?, unixepoch())`,
		"sess-bad", "{not json",
	); err != nil {
		t.Fatalf("seed corrupt row: %v", err)
	}
	if _, err := NewSessionTodos(db, "sess-bad").LoadTodos(); err == nil {
		t.Fatal("LoadTodos() on a corrupt row = nil error, want the unmarshal failure surfaced")
	}
}
