package memory

import (
	"path/filepath"
	"testing"
)

func openArchiveTestDB(t *testing.T, sessionID string) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if sessionID != "" {
		if err := db.CreateSession(Session{ID: sessionID, StartedAt: 1, CWD: "/tmp", Model: "test"}); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}
	}
	return db
}

// TestTranscriptArchive_RoundTripAndOrdering pins the archive's read shape: a
// generation is replayed in its ORIGINAL row order, generations are replayed
// oldest first, and every persisted field survives (yaah-mxly).
func TestTranscriptArchive_RoundTripAndOrdering(t *testing.T) {
	db := openArchiveTestDB(t, "sess-arch")

	gen0 := []Message{
		{Idx: 1, Role: "user", Content: "first prompt", Timestamp: 10},
		{Idx: 2, Role: "assistant", Content: "first answer", ReasoningContent: "why", ReasoningSignature: "sig", Timestamp: 11},
		{Idx: 3, Role: "tool", Content: "result", ToolName: "bash", ToolCallID: "call_1", ToolCalls: `[{"id":"call_1"}]`, Timestamp: 12, Outcome: "ok", DurationMs: 42},
	}
	gen1 := []Message{
		{Idx: 0, Role: "system", Content: "system prompt", Timestamp: 20},
		{Idx: 1, Role: "assistant", Content: "", Timestamp: 21},
	}
	if err := db.ArchiveMessages("sess-arch", 0, gen0); err != nil {
		t.Fatalf("ArchiveMessages(gen 0): %v", err)
	}
	if err := db.ArchiveMessages("sess-arch", 1, gen1); err != nil {
		t.Fatalf("ArchiveMessages(gen 1): %v", err)
	}
	// Another session's rows must not leak into this one.
	if err := db.ArchiveMessages("sess-other", 0, gen0); err != nil {
		t.Fatalf("ArchiveMessages(other): %v", err)
	}

	rows, err := db.GetTranscriptArchive("sess-arch")
	if err != nil {
		t.Fatalf("GetTranscriptArchive: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("rows = %d; want 5", len(rows))
	}
	wantOrder := []string{"first prompt", "first answer", "result", "system prompt", ""}
	for i, want := range wantOrder {
		if rows[i].Content != want {
			t.Errorf("row %d content = %q; want %q (generation order, then original idx)", i, rows[i].Content, want)
		}
		if rows[i].SessionID != "sess-arch" {
			t.Errorf("row %d session = %q", i, rows[i].SessionID)
		}
	}
	// Field fidelity: an archived tool row must come back renderable.
	if got := rows[2]; got.ToolName != "bash" || got.ToolCallID != "call_1" || got.Outcome != "ok" || got.DurationMs != 42 {
		t.Errorf("tool row = %+v; want tool metadata preserved", got)
	}
	if got := rows[1]; got.ReasoningContent != "why" || got.ReasoningSignature != "sig" {
		t.Errorf("reasoning not preserved: %+v", got)
	}

	gens, err := db.TranscriptArchiveGenerations("sess-arch")
	if err != nil {
		t.Fatalf("TranscriptArchiveGenerations: %v", err)
	}
	if len(gens) != 2 || gens[0] != 0 || gens[1] != 1 {
		t.Fatalf("generations = %v; want [0 1]", gens)
	}
}

// TestTranscriptArchive_MaxGenTracksRollovers pins the generation counter the
// rollover writer numbers from: -1 when empty, then the highest generation.
func TestTranscriptArchive_MaxGenTracksRollovers(t *testing.T) {
	db := openArchiveTestDB(t, "sess-gen")

	if gen, err := db.MaxTranscriptGen("sess-gen"); err != nil || gen != -1 {
		t.Fatalf("MaxTranscriptGen(empty) = %d, %v; want -1, nil", gen, err)
	}
	for _, gen := range []int{0, 1, 2} {
		if err := db.ArchiveMessages("sess-gen", gen, []Message{{Idx: 0, Role: "user", Content: "x"}}); err != nil {
			t.Fatalf("ArchiveMessages(%d): %v", gen, err)
		}
	}
	if gen, err := db.MaxTranscriptGen("sess-gen"); err != nil || gen != 2 {
		t.Fatalf("MaxTranscriptGen() = %d, %v; want 2, nil", gen, err)
	}
	// An unknown session reads as empty rather than erroring: the rollover
	// writer must be able to start a first generation on any session.
	if gen, err := db.MaxTranscriptGen("sess-none"); err != nil || gen != -1 {
		t.Fatalf("MaxTranscriptGen(unknown) = %d, %v; want -1, nil", gen, err)
	}
}

// TestTranscriptArchive_EmptyBatchIsNoOp pins that an empty drop set writes
// nothing: a rollover that dropped no rows must not create a generation.
func TestTranscriptArchive_EmptyBatchIsNoOp(t *testing.T) {
	db := openArchiveTestDB(t, "sess-empty")
	if err := db.ArchiveMessages("sess-empty", 0, nil); err != nil {
		t.Fatalf("ArchiveMessages(nil): %v", err)
	}
	gens, err := db.TranscriptArchiveGenerations("sess-empty")
	if err != nil {
		t.Fatalf("TranscriptArchiveGenerations: %v", err)
	}
	if len(gens) != 0 {
		t.Fatalf("generations = %v; want none", gens)
	}
}

// TestTranscriptArchive_PruneKeepsNewestGenerations pins retention: pruning
// sheds WHOLE oldest generations so the surviving history has no hole in it,
// and it never drops the newest generation — the rollover that just happened
// is the one a resume needs most.
func TestTranscriptArchive_PruneKeepsNewestGenerations(t *testing.T) {
	db := openArchiveTestDB(t, "sess-prune")
	// Three generations of two rows each: 0,1 / 2,3 / 4,5.
	for gen := 0; gen < 3; gen++ {
		msgs := []Message{
			{Idx: gen * 2, Role: "user", Content: "u"},
			{Idx: gen*2 + 1, Role: "assistant", Content: "a"},
		}
		if err := db.ArchiveMessages("sess-prune", gen, msgs); err != nil {
			t.Fatalf("ArchiveMessages(%d): %v", gen, err)
		}
	}

	// A cap that fits two generations drops exactly the oldest one.
	if err := db.PruneTranscriptArchive("sess-prune", 4); err != nil {
		t.Fatalf("PruneTranscriptArchive(4): %v", err)
	}
	gens, err := db.TranscriptArchiveGenerations("sess-prune")
	if err != nil {
		t.Fatalf("TranscriptArchiveGenerations: %v", err)
	}
	if len(gens) != 2 || gens[0] != 1 || gens[1] != 2 {
		t.Fatalf("generations after prune = %v; want [1 2]", gens)
	}

	// A generation larger than the cap alone still survives: the newest one is
	// never pruned, so the archive cannot end up empty while rows exist.
	if err := db.PruneTranscriptArchive("sess-prune", 1); err != nil {
		t.Fatalf("PruneTranscriptArchive(1): %v", err)
	}
	gens, err = db.TranscriptArchiveGenerations("sess-prune")
	if err != nil {
		t.Fatalf("TranscriptArchiveGenerations: %v", err)
	}
	if len(gens) != 1 || gens[0] != 2 {
		t.Fatalf("generations after tight prune = %v; want [2]", gens)
	}

	// A non-positive cap disables pruning instead of emptying the archive.
	if err := db.PruneTranscriptArchive("sess-prune", 0); err != nil {
		t.Fatalf("PruneTranscriptArchive(0): %v", err)
	}
	rows, err := db.GetTranscriptArchive("sess-prune")
	if err != nil {
		t.Fatalf("GetTranscriptArchive: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows after PruneTranscriptArchive(0) = %d; want 2 (pruning disabled)", len(rows))
	}
}

// TestDeleteTranscriptArchive pins the explicit purge used by tests and by
// callers that drop replay history without dropping the session.
func TestDeleteTranscriptArchive(t *testing.T) {
	db := openArchiveTestDB(t, "sess-del-arch")
	if err := db.ArchiveMessages("sess-del-arch", 0, []Message{{Idx: 0, Role: "user", Content: "x"}}); err != nil {
		t.Fatalf("ArchiveMessages: %v", err)
	}
	if err := db.DeleteTranscriptArchive("sess-del-arch"); err != nil {
		t.Fatalf("DeleteTranscriptArchive: %v", err)
	}
	rows, err := db.GetTranscriptArchive("sess-del-arch")
	if err != nil {
		t.Fatalf("GetTranscriptArchive: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows after delete = %d; want 0", len(rows))
	}
}

// TestDeleteSessionRemovesTranscriptArchive pins deletion parity: a deleted
// conversation must not leave its display-only history behind on the pages.
func TestDeleteSessionRemovesTranscriptArchive(t *testing.T) {
	db := openArchiveTestDB(t, "sess-del")
	if err := db.ArchiveMessages("sess-del", 0, []Message{{Idx: 0, Role: "user", Content: "x"}}); err != nil {
		t.Fatalf("ArchiveMessages: %v", err)
	}
	if err := db.DeleteSession("sess-del"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	rows, err := db.GetTranscriptArchive("sess-del")
	if err != nil {
		t.Fatalf("GetTranscriptArchive: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("archived rows after session delete = %d; want 0", len(rows))
	}
}
