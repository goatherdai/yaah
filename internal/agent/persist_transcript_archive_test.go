package agent

import (
	"errors"
	"testing"

	agentcontext "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/types"
)

// rows projects conversation messages through the persister's own row
// projection, so the expected side of a splitDropped case is built the same
// way the real baseline is (synthetic tool carriers included).
func rows(msgs ...types.Message) []memory.Message {
	out := make([]memory.Message, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, projectRow(m))
	}
	return out
}

func contents(msgs []memory.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, m.Content)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestSplitDropped pins the boundary arithmetic that decides what a rollover
// archives: the dropped prefix is everything before the preserved tail, the
// rebase-installed head is not part of that tail, and an unrecognizable
// baseline archives nothing rather than guessing (yaah-mxly).
func TestSplitDropped(t *testing.T) {
	systemPrompt := types.SystemMsg("system prompt")
	notice := func(s string) types.Message { return types.SystemMsg(agentcontext.ContinuationNotice(s)) }
	activeTask := types.SystemMsg("Active task (preserve verbatim):\ndo the thing")

	t.Run("compaction drops everything before the preserved tail", func(t *testing.T) {
		old := rows(systemPrompt,
			types.UserMsg("first prompt"), types.AssistantMsg("first answer", nil),
			types.UserMsg("kept prompt"), types.AssistantMsg("kept answer", nil))
		baseline := rows(systemPrompt, notice("summary"), types.UserMsg("kept prompt"), types.AssistantMsg("kept answer", nil))

		got := splitDropped(old, baseline)
		if want := []string{"first prompt", "first answer"}; !equalStrings(contents(got), want) {
			t.Fatalf("dropped = %v; want %v", contents(got), want)
		}
	})

	t.Run("idx reuse is invisible to the match", func(t *testing.T) {
		// The stored rows carry the positions they held before the rollover;
		// the baseline restarts numbering at 0. Matching on idx would make
		// every rollover a mismatch.
		old := rows(systemPrompt, types.UserMsg("first prompt"), types.UserMsg("kept prompt"))
		for i := range old {
			old[i].Idx = 40 + i
		}
		old = append(old, projectRow(types.AssistantMsg("kept answer", nil)))
		old[len(old)-1].Idx = 43
		baseline := rows(systemPrompt, notice("summary"), types.UserMsg("kept prompt"), types.AssistantMsg("kept answer", nil))
		for i := range baseline {
			baseline[i].Idx = i
		}

		got := splitDropped(old, baseline)
		if want := []string{"first prompt"}; !equalStrings(contents(got), want) {
			t.Fatalf("dropped = %v; want %v", contents(got), want)
		}
	})

	t.Run("reinstalled carriers are not part of the preserved tail", func(t *testing.T) {
		old := rows(systemPrompt, types.UserMsg("dropped"), types.UserMsg("kept"))
		baseline := rows(systemPrompt, notice("summary"), activeTask, types.UserMsg("kept"))

		got := splitDropped(old, baseline)
		if want := []string{"dropped"}; !equalStrings(contents(got), want) {
			t.Fatalf("dropped = %v; want %v", contents(got), want)
		}
	})

	t.Run("a carrier the tail still begins with stays kept", func(t *testing.T) {
		// Sequential rollovers: the previous notice is now part of the
		// preserved tail, so it must not be archived — the same row would
		// then render twice on resume. The notice the tail does NOT begin
		// with is dropped, and its full text is what a card replays.
		old := rows(systemPrompt, notice("one"), types.UserMsg("dropped"), notice("two"), types.UserMsg("kept"))
		baseline := rows(systemPrompt, notice("three"), notice("two"), types.UserMsg("kept"))

		got := splitDropped(old, baseline)
		if len(got) != 2 {
			t.Fatalf("dropped = %d rows; want 2", len(got))
		}
		if summary, ok := agentcontext.SummaryFromContinuation(got[0].Content); !ok || summary != "one" {
			t.Fatalf("first dropped row = %q; want the first rollover's carrier", got[0].Content)
		}
		if got[1].Content != "dropped" {
			t.Fatalf("second dropped row = %q; want %q", got[1].Content, "dropped")
		}
	})

	t.Run("identical carrier across rollovers is not archived twice", func(t *testing.T) {
		// Two consecutive rollovers reuse identical carrier text: the live
		// baseline reinstates the same leading notice the stored prefix still
		// carries, with a dropped conversation row between it and the kept
		// tail. The common leading-system prefix is two rows (identity prompt
		// + identical notice); stripping only the first would leave the notice
		// in both the archive and the baseline, rendering one card twice on
		// resume (yaah-dspn).
		old := rows(systemPrompt, notice("same summary"), types.UserMsg("dropped"), types.UserMsg("kept"))
		baseline := rows(systemPrompt, notice("same summary"), notice("fresh summary"), types.UserMsg("kept"))

		got := splitDropped(old, baseline)
		if want := []string{"dropped"}; !equalStrings(contents(got), want) {
			t.Fatalf("dropped = %v; want %v (the identical carrier must not be archived)", contents(got), want)
		}
	})

	t.Run("trim baseline with no carrier drops the cut prefix", func(t *testing.T) {
		old := rows(systemPrompt, types.UserMsg("cut 1"), types.AssistantMsg("cut 2", nil), types.UserMsg("kept"))
		baseline := rows(systemPrompt, types.UserMsg("kept"))

		got := splitDropped(old, baseline)
		if want := []string{"cut 1", "cut 2"}; !equalStrings(contents(got), want) {
			t.Fatalf("dropped = %v; want %v", contents(got), want)
		}
	})

	t.Run("synthetic tool carriers match their stored rows", func(t *testing.T) {
		calls := []types.ToolCall{{ID: "call_1", Type: "function", Function: types.ToolCallFn{Name: "bash", Arguments: `{"cmd":"ls"}`}}}
		// Persisted: the row carries the synthetic carrier text. In memory the
		// message has empty content.
		old := rows(systemPrompt, types.UserMsg("dropped"))
		old = append(old, projectRow(types.AssistantMsg("", calls)))
		old = append(old, projectRow(types.ToolResultMsg("call_1", "bash", "ok")))
		if old[2].Content == "" {
			t.Fatal("projection did not synthesize the tool carrier")
		}
		baseline := rows(systemPrompt, notice("summary"), types.AssistantMsg("", calls), types.ToolResultMsg("call_1", "bash", "ok"))

		got := splitDropped(old, baseline)
		if want := []string{"dropped"}; !equalStrings(contents(got), want) {
			t.Fatalf("dropped = %v; want %v (carrier-bearing tail must match)", contents(got), want)
		}
	})

	t.Run("nothing but the identity prompt dropped archives nothing", func(t *testing.T) {
		// A rebase that only re-installs a carrier (the active-task note) drops
		// no conversation rows; a spurious generation would make every such
		// pass look like a rollover.
		old := rows(systemPrompt, types.UserMsg("kept"))
		baseline := rows(systemPrompt, activeTask, types.UserMsg("kept"))

		if got := splitDropped(old, baseline); len(got) != 0 {
			t.Fatalf("dropped = %v; want nothing", contents(got))
		}
	})

	t.Run("empty old", func(t *testing.T) {
		if got := splitDropped(nil, rows(systemPrompt, types.UserMsg("kept"))); len(got) != 0 {
			t.Fatalf("dropped = %v; want nothing", contents(got))
		}
	})

	t.Run("baseline longer than what was stored", func(t *testing.T) {
		old := rows(systemPrompt, types.UserMsg("kept"))
		baseline := rows(systemPrompt, notice("summary"),
			types.UserMsg("a"), types.UserMsg("b"), types.UserMsg("kept"))

		if got := splitDropped(old, baseline); len(got) != 0 {
			t.Fatalf("dropped = %v; want nothing (anomaly must not guess)", contents(got))
		}
	})

	t.Run("unrecognizable baseline", func(t *testing.T) {
		old := rows(systemPrompt, types.UserMsg("stored"))
		baseline := rows(systemPrompt, notice("summary"), types.UserMsg("something else"))

		if got := splitDropped(old, baseline); len(got) != 0 {
			t.Fatalf("dropped = %v; want nothing (no overlap, no archive)", contents(got))
		}
	})

	t.Run("all-system baseline", func(t *testing.T) {
		old := rows(systemPrompt, types.UserMsg("stored"))
		if got := splitDropped(old, rows(systemPrompt, notice("summary"))); len(got) != 0 {
			t.Fatalf("dropped = %v; want nothing (no preserved conversation tail)", contents(got))
		}
	})
}

// TestSessionPersister_RebaseArchivesDroppedPrefix pins the archive-on-rebase
// behaviour end to end: the rows a rollover drops land in the archive under a
// fresh generation while the active rows are rebased to the baseline, and a
// second rollover continues the numbering (yaah-mxly).
func TestSessionPersister_RebaseArchivesDroppedPrefix(t *testing.T) {
	db := newPersistTestDB(t, "sess-rb-arch")
	p := NewSessionPersister(db, nil, "sess-rb-arch")

	systemPrompt := types.SystemMsg("system prompt")
	p.Persist(systemPrompt)
	p.Persist(types.UserMsg("first prompt"))
	p.Persist(types.AssistantMsg("first answer", nil))
	p.Persist(types.UserMsg("kept prompt"))
	p.Persist(types.AssistantMsg("kept answer", nil))

	p.Rebase([]types.Message{
		systemPrompt,
		types.SystemMsg(agentcontext.ContinuationNotice("## rollover one")),
		types.UserMsg("kept prompt"),
		types.AssistantMsg("kept answer", nil),
	})

	live, err := db.GetMessages("sess-rb-arch")
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 4 {
		t.Fatalf("live rows after rebase = %d; want 4", len(live))
	}
	arch, err := db.GetTranscriptArchive("sess-rb-arch")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"first prompt", "first answer"}; !equalStrings(contents(arch), want) {
		t.Fatalf("archived = %v; want %v", contents(arch), want)
	}
	if gens, err := db.TranscriptArchiveGenerations("sess-rb-arch"); err != nil || len(gens) != 1 || gens[0] != 0 {
		t.Fatalf("generations = %v, %v; want [0]", gens, err)
	}

	// Second rollover: the previous baseline becomes the archived generation,
	// so a resume can replay both pre-rollover segments in order.
	p.Persist(types.UserMsg("second prompt"))
	p.Persist(types.AssistantMsg("second answer", nil))
	p.Rebase([]types.Message{
		systemPrompt,
		types.SystemMsg(agentcontext.ContinuationNotice("## rollover two")),
		types.UserMsg("second prompt"),
		types.AssistantMsg("second answer", nil),
	})

	arch, err = db.GetTranscriptArchive("sess-rb-arch")
	if err != nil {
		t.Fatal(err)
	}
	// Generation 0 keeps the first turn; generation 1 keeps the whole previous
	// baseline minus the identity prompt and minus the rows the second
	// rollover preserved — including the first rollover's carrier, which is
	// what puts that card at its true position on resume.
	got := contents(arch)
	if len(arch) != 5 {
		t.Fatalf("archived after two rollovers = %v; want 5 rows", contents(arch))
	}
	if !equalStrings(got[:2], []string{"first prompt", "first answer"}) {
		t.Fatalf("generation 0 = %v; want the first turn", got[:2])
	}
	if summary, ok := agentcontext.SummaryFromContinuation(got[2]); !ok || summary != "## rollover one" {
		t.Fatalf("generation 1 row 0 = %q; want the first rollover's carrier", got[2])
	}
	if !equalStrings(got[3:], []string{"kept prompt", "kept answer"}) {
		t.Fatalf("generation 1 tail = %v; want the rows rollover two dropped", got[3:])
	}
	if gens, err := db.TranscriptArchiveGenerations("sess-rb-arch"); err != nil || len(gens) != 2 || gens[1] != 1 {
		t.Fatalf("generations = %v, %v; want [0 1]", gens, err)
	}
}

// TestSessionPersister_RebaseArchivesNothingWhenNothingDropped pins the
// no-op guard: re-persisting the same conversation must not manufacture an
// archived generation.
func TestSessionPersister_RebaseArchivesNothingWhenNothingDropped(t *testing.T) {
	db := newPersistTestDB(t, "sess-rb-noop")
	p := NewSessionPersister(db, nil, "sess-rb-noop")

	systemPrompt := types.SystemMsg("system prompt")
	p.Persist(systemPrompt)
	p.Persist(types.UserMsg("prompt"))
	p.Persist(types.AssistantMsg("answer", nil))

	p.Rebase([]types.Message{systemPrompt, types.UserMsg("prompt"), types.AssistantMsg("answer", nil)})

	if arch, err := db.GetTranscriptArchive("sess-rb-noop"); err != nil {
		t.Fatal(err)
	} else if len(arch) != 0 {
		t.Fatalf("archived = %v; want nothing", contents(arch))
	}
}

// archiveFailure is a transcriptArchiveStore that refuses, so the fail-safe is
// observable: a rollover must never wait on its replay history.
type archiveFailure struct {
	db      *memory.DB
	failMax bool
}

func (a archiveFailure) MaxTranscriptGen(sessionID string) (int, error) {
	if a.failMax {
		return -1, errors.New("archive unavailable")
	}
	return a.db.MaxTranscriptGen(sessionID)
}

func (a archiveFailure) ArchiveMessages(string, int, []memory.Message) error {
	return errors.New("archive unavailable")
}

func (a archiveFailure) PruneTranscriptArchive(string, int) error {
	return errors.New("archive unavailable")
}

// TestSessionPersister_RebaseSurvivesArchiveFailure pins the best-effort
// contract: when the archive cannot be written (or cannot even be read for a
// generation number), compaction still rebases — keeping the conversation
// inside its context window outranks keeping its replay history.
func TestSessionPersister_RebaseSurvivesArchiveFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failMax bool
	}{
		{"generation read fails", true},
		{"archive write fails", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newPersistTestDB(t, "sess-rb-archfail")
			p := NewSessionPersister(db, nil, "sess-rb-archfail")
			p.archive = archiveFailure{db: db, failMax: tc.failMax}

			systemPrompt := types.SystemMsg("system prompt")
			p.Persist(systemPrompt)
			p.Persist(types.UserMsg("dropped prompt"))
			p.Persist(types.UserMsg("kept prompt"))

			p.Rebase([]types.Message{systemPrompt, types.SystemMsg(agentcontext.ContinuationNotice("summary")), types.UserMsg("kept prompt")})

			live, err := db.GetMessages("sess-rb-archfail")
			if err != nil {
				t.Fatal(err)
			}
			if len(live) != 3 {
				t.Fatalf("live rows after failed archive = %d; want 3 (rebase must proceed)", len(live))
			}
			if p.MsgIdx() != 3 {
				t.Fatalf("MsgIdx = %d; want 3", p.MsgIdx())
			}
			if arch, err := db.GetTranscriptArchive("sess-rb-archfail"); err != nil {
				t.Fatal(err)
			} else if len(arch) != 0 {
				t.Fatalf("archived = %v; want nothing written", contents(arch))
			}
		})
	}
}

// TestSessionPersister_RebaseDeleteFailureWritesNoArchive pins the ordering
// fix (Robin round 1, yaah-mxly): the archive generation is written only AFTER
// the rebase delete commits. When the delete fails, the fail-safe keeps the
// existing rows — and must NOT also archive a copy of them, which would render
// the dropped prefix twice on every resume. The delete seam fails while the
// old-row read still succeeds, isolating exactly that ordering.
func TestSessionPersister_RebaseDeleteFailureWritesNoArchive(t *testing.T) {
	db := newPersistTestDB(t, "sess-rb-delfail")
	p := NewSessionPersister(db, nil, "sess-rb-delfail")
	p.deleteMessages = func(string, int) error { return errors.New("delete unavailable") }

	systemPrompt := types.SystemMsg("system prompt")
	p.Persist(systemPrompt)
	p.Persist(types.UserMsg("dropped prompt"))
	p.Persist(types.UserMsg("kept prompt"))

	p.Rebase([]types.Message{
		systemPrompt,
		types.SystemMsg(agentcontext.ContinuationNotice("summary")),
		types.UserMsg("kept prompt"),
	})

	// The fail-safe kept the original rows (delete failed, nothing re-persisted).
	live, err := db.GetMessages("sess-rb-delfail")
	if err != nil {
		t.Fatal(err)
	}
	if len(live) != 3 {
		t.Fatalf("live rows = %d; want the 3 kept rows", len(live))
	}
	// Crucially: no archive generation was written, so the kept rows are not
	// also duplicated into the display transcript.
	if arch, err := db.GetTranscriptArchive("sess-rb-delfail"); err != nil {
		t.Fatal(err)
	} else if len(arch) != 0 {
		t.Fatalf("archived = %v; want nothing written when the delete fails", contents(arch))
	}
	if gens, err := db.TranscriptArchiveGenerations("sess-rb-delfail"); err != nil || len(gens) != 0 {
		t.Fatalf("generations = %v, %v; want none", gens, err)
	}
}
