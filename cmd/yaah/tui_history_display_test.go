package yaah

import (
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
	agentcontext "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/tui"
	"github.com/goatherdai/yaah/internal/types"
)

func newDisplayHistoryDB(t *testing.T, sessionID string) *memory.DB {
	t.Helper()
	db, err := memory.Open(filepath.Join(t.TempDir(), "display.db"))
	if err != nil {
		t.Fatalf("memory.Open() error: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CreateSession(memory.Session{ID: sessionID, StartedAt: 1, CWD: "/tmp", Model: "test"}); err != nil {
		t.Fatalf("CreateSession() error: %v", err)
	}
	return db
}

// twoRolloverSession drives a real session through two compactions: persist a
// turn, rebase to a summary head plus a preserved tail, persist another turn,
// rebase again. It returns the database, the restored transcript (the process
// boundary a resume crosses), and the two summaries.
func twoRolloverSession(t *testing.T) (*memory.DB, []types.Message, string, string) {
	t.Helper()
	const sessionID = "sess-display"
	db := newDisplayHistoryDB(t, sessionID)
	p := agent.NewSessionPersister(db, nil, sessionID)

	sys := types.SystemMsg("system prompt")
	p.Persist(sys)
	p.Persist(types.UserMsg("first prompt"))
	p.Persist(types.AssistantMsg("first answer", nil))
	// A real rollover keeps a TAIL of what was stored: these two rows exist in
	// the conversation before the first compaction preserves them.
	p.Persist(types.UserMsg("kept prompt"))
	p.Persist(types.AssistantMsg("kept answer", nil))

	summaryOne := "## rollover one"
	p.Rebase([]types.Message{
		sys,
		types.SystemMsg(agentcontext.ContinuationNotice(summaryOne)),
		types.UserMsg("kept prompt"),
		types.AssistantMsg("kept answer", nil),
	})

	p.Persist(types.UserMsg("second prompt"))
	p.Persist(types.AssistantMsg("second answer", nil))

	summaryTwo := "## rollover two"
	p.Rebase([]types.Message{
		sys,
		types.SystemMsg(agentcontext.ContinuationNotice(summaryTwo)),
		types.UserMsg("second prompt"),
		types.AssistantMsg("second answer", nil),
	})

	// The session row carries the newest summary, exactly as a real accepted
	// compaction records it (persistAcceptedCompaction).
	if err := db.UpdateSessionSummary(sessionID, summaryTwo); err != nil {
		t.Fatalf("UpdateSessionSummary() error: %v", err)
	}
	restored, err := restoreSession(db, sessionID, "system prompt")
	if err != nil {
		t.Fatalf("restoreSession() error: %v", err)
	}
	return db, restored.Messages, summaryOne, summaryTwo
}

// TestDisplayHistory_ResumeShowsPreCompactionScrollback pins yaah-mxly: a
// resumed TUI renders the scrollback the live session kept, with each
// rollover card at its true position rather than only the newest card at the
// head. It exercises the whole seam — the persister's archive-on-rebase, the
// resume load, DisplayHistory, and the unchanged TUI projection.
func TestDisplayHistory_ResumeShowsPreCompactionScrollback(t *testing.T) {
	db, messages, summaryOne, summaryTwo := twoRolloverSession(t)
	sess := engine.NewAgentSession(engine.Init{DB: db, SessionID: "sess-display", Messages: messages})

	items := tuiHistoryFromMessages(sess.DisplayHistory())
	type want struct {
		kind tui.HistoryKind
		text string
	}
	wants := []want{
		{tui.HistoryUser, "first prompt"},
		{tui.HistoryAssistant, "first answer"},
		{tui.HistoryCompaction, summaryOne},
		{tui.HistoryUser, "kept prompt"},
		{tui.HistoryAssistant, "kept answer"},
		{tui.HistoryCompaction, summaryTwo},
		{tui.HistoryUser, "second prompt"},
		{tui.HistoryAssistant, "second answer"},
	}
	if len(items) != len(wants) {
		t.Fatalf("resume projected %d items; want %d: %+v", len(items), len(wants), items)
	}
	for i, w := range wants {
		if items[i].Kind != w.kind || items[i].Text != w.text {
			t.Errorf("item %d = (%v, %q); want (%v, %q)", i, items[i].Kind, items[i].Text, w.kind, w.text)
		}
	}

	// Exactly one card per rollover: the newest card is the live baseline's own
	// carrier row (restore injects it when it is only in the session row), so a
	// loader that also prepended a boundary carrier would render it twice.
	cards := 0
	for _, item := range items {
		if item.Kind == tui.HistoryCompaction {
			cards++
		}
	}
	if cards != 2 {
		t.Fatalf("compaction cards = %d; want 2 (one per rollover, no duplicate at the seam)", cards)
	}

	// History() stays the model's context: the pre-rollover rows must NOT leak
	// back into the prompt-driving transcript.
	live := sess.History()
	if len(live) != len(messages) {
		t.Fatalf("History() = %d messages; want the %d live rows", len(live), len(messages))
	}
	for _, m := range live {
		if m.Content == "first prompt" || m.Content == "first answer" {
			t.Fatalf("History() still carries the pre-rollover row %q; compaction evicted it from the model's context", m.Content)
		}
	}
}

// TestDisplayHistory_EmptyArchiveFallsBackToHistory pins the no-migration
// path: a session that never rolled over (or compacted before the archive
// existed) resumes exactly as before.
func TestDisplayHistory_EmptyArchiveFallsBackToHistory(t *testing.T) {
	const sessionID = "sess-noarchive"
	db := newDisplayHistoryDB(t, sessionID)
	p := agent.NewSessionPersister(db, nil, sessionID)
	p.Persist(types.SystemMsg("system prompt"))
	p.Persist(types.UserMsg("only prompt"))
	p.Persist(types.AssistantMsg("only answer", nil))

	restored, err := restoreSession(db, sessionID, "system prompt")
	if err != nil {
		t.Fatalf("restoreSession() error: %v", err)
	}
	sess := engine.NewAgentSession(engine.Init{DB: db, SessionID: sessionID, Messages: restored.Messages})

	got := sess.DisplayHistory()
	want := sess.History()
	if len(got) != len(want) {
		t.Fatalf("DisplayHistory() = %d messages; want History()'s %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Role != want[i].Role || got[i].Content != want[i].Content {
			t.Errorf("message %d = (%s, %q); want (%s, %q)", i, got[i].Role, got[i].Content, want[i].Role, want[i].Content)
		}
	}

	// A session with no store at all (persistence disabled, hand-built test
	// session) is the same story.
	bare := engine.NewAgentSession(engine.Init{Messages: want})
	if got := bare.DisplayHistory(); len(got) != len(want) {
		t.Fatalf("DisplayHistory() without a store = %d messages; want %d", len(got), len(want))
	}
}
