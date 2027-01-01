package yaah

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/todo"
)

// wiring_todo_persist_test.go — the assembly pin for session-scoped todo
// persistence (yaah-dax8 AC1): the pieces are pinned in their own packages
// (SessionTodos roundtrip, SetPersister late attach, publish-on-attach),
// but only this test pins that restoreTranscript actually wires them —
// the persister bound to the resolved session id and the list loaded from
// it, so a fresh session starts empty, a resume restores its own items,
// and another fresh session inherits none.

// restoreTodoSession runs restoreTranscript the way the real build does,
// with the buildMCPSkills half of the wiring already in place (the store
// built unpersisted on the tool registry stage). It returns the transcript
// result restoreTranscript produced.
func restoreTodoSession(t *testing.T, db *memory.DB, opts SessionOptions) (transcriptResult, *toolRegistryStage) {
	t.Helper()
	tr := &toolRegistryStage{db: db, todoStore: todo.NewStore()}
	cfg := &config.Config{}
	lc := &sessionConfig{modelName: "test-model"}
	mcps := &mcpSkillsStage{systemPrompt: "ASSEMBLED PROMPT", identityEnd: 3}
	out, err := restoreTranscript(cfg, opts, lc, &workspaceStage{cwd: t.TempDir()}, tr, mcps)
	if err != nil {
		t.Fatalf("restoreTranscript() error: %v", err)
	}
	return out, tr
}

func TestRestoreTranscriptWiresSessionTodoStore(t *testing.T) {
	db, err := memory.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("memory.Open() error: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	// A fresh session starts empty: the persister's scope is a new id.
	firstSt, first := restoreTodoSession(t, db, SessionOptions{})
	if got := first.todoStore.List(); len(got) != 0 {
		t.Fatalf("fresh session todo list = %v, want empty", got)
	}

	// Work written in the first session persists under its id. One stored
	// message too: a resume of a session with no messages is refused
	// upstream, before any todo wiring runs.
	first.todoStore.Replace([]todo.Item{
		{ID: "td-1", Content: "session one work", Status: "in_progress"},
	})
	if err := db.AddMessage(memory.Message{
		ID: firstSt.sessionID + "-m0", SessionID: firstSt.sessionID,
		Idx: 0, Role: "user", Content: "work", Timestamp: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("AddMessage() error: %v", err)
	}

	// A resume restores its own list — and only its own.
	_, resumed := restoreTodoSession(t, db, SessionOptions{ResumeSessionID: firstSt.sessionID})
	items := resumed.todoStore.List()
	if len(items) != 1 || items[0].ID != "td-1" || items[0].Status != "in_progress" {
		t.Fatalf("resumed session todo list = %v, want td-1 in_progress", items)
	}

	// Another fresh session inherits nothing from either.
	_, second := restoreTodoSession(t, db, SessionOptions{})
	if got := second.todoStore.List(); len(got) != 0 {
		t.Fatalf("a fresh session inherited todos: %v", got)
	}
	// Belt-and-braces: the persisted rows are still scoped to the first
	// session only.
	p := memory.NewSessionTodos(db, "sess-never-created")
	if got, err := p.LoadTodos(); err != nil || got != nil {
		t.Fatalf("LoadTodos() for an unknown session = %v, %v; want nil, nil", got, err)
	}
}
