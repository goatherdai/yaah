package engine

import (
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/types"
)

// TestEndSessionRowIsIdempotent pins the one write a session makes on its way
// out (yaah-cqxg). The seam that failed is process exit, which no test can
// shell out to, so the write is a function of its own and this drives it twice:
// the row must record the exit once, never shrink its usage, and never reopen
// itself — a second close arrives whenever a signal funnel races the driver's
// deferred close.
func TestEndSessionRowIsIdempotent(t *testing.T) {
	db, path := openStateDB(t)
	if err := db.CreateSession(memory.Session{ID: "sess-exit", StartedAt: 1000}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	total := types.Usage{
		PromptTokens: 500, CompletionTokens: 300, CachedPromptTokens: 120,
		CompletionTokensDetails: &types.CompletionTokensDetails{ReasoningTokens: 50},
	}
	sub := types.Usage{PromptTokens: 200, CompletionTokens: 100}

	if err := EndSessionRow(db, "sess-exit", 2000, total, sub); err != nil {
		t.Fatalf("EndSessionRow: %v", err)
	}
	// The second close carries a later clock and a stale, smaller snapshot.
	stale := types.Usage{PromptTokens: 10, CompletionTokens: 5}
	if err := EndSessionRow(db, "sess-exit", 3000, stale, types.Usage{}); err != nil {
		t.Fatalf("second EndSessionRow: %v", err)
	}
	// A third with a zero clock and no usage: the row must not reopen.
	if err := EndSessionRow(db, "sess-exit", 0, types.Usage{}, types.Usage{}); err != nil {
		t.Fatalf("third EndSessionRow: %v", err)
	}

	row := readSession(t, path, "sess-exit")
	if row.EndedAt != 3000 {
		t.Errorf("ended_at = %d; want 3000 (a close advances it, a zero clock must not reopen it)", row.EndedAt)
	}
	if row.TokensIn != 500 || row.TokensOut != 300 || row.TokensCached != 120 {
		t.Errorf("tokens = %d/%d/%d; want 500/300/120 (a stale close must not shrink usage)",
			row.TokensIn, row.TokensOut, row.TokensCached)
	}
	if row.TokensReasoning != 50 {
		t.Errorf("tokens_reasoning = %d; want 50 (a stale close must not shrink usage)", row.TokensReasoning)
	}
	if row.SubTokensIn != 200 || row.SubTokensOut != 100 {
		t.Errorf("sub tokens = %d/%d; want 200/100", row.SubTokensIn, row.SubTokensOut)
	}
}

// TestEndSessionRowReportsAnUnknownSession pins the silent-no-op guard: a close
// whose UPDATE matches no row is the exact shape of the reported bug (a
// finished session still listed as open), so it must be an error, not success.
func TestEndSessionRowReportsAnUnknownSession(t *testing.T) {
	db, _ := openStateDB(t)
	if err := EndSessionRow(db, "sess-nonesuch", 2000, types.Usage{}, types.Usage{}); err == nil {
		t.Error("EndSessionRow for an unknown session returned nil; the caller cannot tell the row was never written")
	}
}

// TestSessionCloseWritesTheRowOnce pins close() as the single idempotent exit:
// the first call makes the session's end durable, and a second call — the
// signal funnel arriving after the deferred close, or the reverse — tears
// nothing down twice and writes nothing to the (now closed) store, so it warns
// about nothing.
func TestSessionCloseWritesTheRowOnce(t *testing.T) {
	db, path := openStateDB(t)
	if err := db.CreateSession(memory.Session{ID: "sess-twice", StartedAt: 1000}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	sess := &AgentSession{db: db, sessionID: "sess-twice"}
	sess.totalUsage = types.Usage{PromptTokens: 40, CompletionTokens: 2}
	sess.subUsage = types.Usage{PromptTokens: 1, CompletionTokens: 1}

	// Capture the log: a re-run close reaches a closed store and would warn.
	warnings := captureSlogWarnings(t)
	sess.close()
	sess.close()
	if got := warnings(); got != "" {
		t.Errorf("the second close tore down again: %s", got)
	}

	row := readSession(t, path, "sess-twice")
	if row.EndedAt == 0 {
		t.Fatal("ended_at = 0 after close; the exit write never landed")
	}
	if row.TokensIn != 40 || row.TokensOut != 2 || row.SubTokensIn != 1 {
		t.Errorf("usage = %d/%d sub %d; want 40/2 sub 1", row.TokensIn, row.TokensOut, row.SubTokensIn)
	}
}

// openStateDB opens a private session store and returns it with its path, so a
// test can read a row back after the session closed the handle.
func openStateDB(t *testing.T) (*memory.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := memory.Open(path)
	if err != nil {
		t.Fatalf("open state db: %v", err)
	}
	// An open handle blocks the TempDir cleanup on Windows; the session under
	// test closes its own store, so a second Close here is a plain no-op.
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

// readSession reads one session row through a fresh handle: the session under
// test owns (and closes) the store it wrote through.
func readSession(t *testing.T, path, id string) memory.Session {
	t.Helper()
	db, err := memory.Open(path)
	if err != nil {
		t.Fatalf("reopen state db: %v", err)
	}
	defer db.Close()
	row, err := db.GetSession(id)
	if err != nil {
		t.Fatalf("GetSession(%s): %v", id, err)
	}
	return row
}
