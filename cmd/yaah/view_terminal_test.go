package yaah

import (
	"io"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/types"
)

// TestFirstLineKeepsValidUTF8 pins the status-row truncation: cutting a
// multi-byte rune at the byte bound must not emit invalid UTF-8.
func TestFirstLineKeepsValidUTF8(t *testing.T) {
	line := strings.Repeat("é", 120) // 240 bytes, 2 bytes per rune
	got := firstLine(line)
	if !utf8.ValidString(got) {
		t.Fatalf("firstLine produced invalid UTF-8: %q", got)
	}
	if !strings.HasSuffix(got, "...") {
		t.Fatalf("firstLine did not mark the truncation: %q", got)
	}
}

// TestTerminalView_CancelledCallIsNotAnError pins the REPL line for a call
// the engine cancelled before it ran: it says cancelled, and never prints the
// "error: " line that a queue-cancel's Error would otherwise produce
// (yaah-77f1.3).
func TestTerminalView_CancelledCallIsNotAnError(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	old := os.Stderr
	os.Stderr = w
	out := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		out <- string(b)
	}()

	v := newTerminalView(nil)
	v.HandleEvent(&agent.ToolEndEvent{
		Name:    "bash",
		Args:    `{"command":"ls"}`,
		Error:   "context canceled",
		Outcome: types.ToolOutcomeCancelled,
	})

	w.Close()
	os.Stderr = old
	got := <-out
	if !strings.Contains(got, "cancelled") {
		t.Errorf("output = %q, want a cancelled line", got)
	}
	if strings.Contains(got, "error:") {
		t.Errorf("output = %q, a cancelled call is not an error", got)
	}
}

// renderTerminalEvent swaps os.Stderr for a pipe, renders evt through a
// terminalView, and returns what was written. The sibling
// TestTerminalView_CancelledCallIsNotAnError established the pattern.
func renderTerminalEvent(t *testing.T, evt agent.Event) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error: %v", err)
	}
	old := os.Stderr
	os.Stderr = w
	// Registered at swap time, not just restored below: if HandleEvent
	// panics or a later edit fails the test mid-render, the process's
	// stderr must still come back.
	t.Cleanup(func() { os.Stderr = old })
	out := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		out <- string(b)
	}()

	newTerminalView(nil).HandleEvent(evt)

	w.Close()
	os.Stderr = old
	return <-out
}

// assertNoCompactionStats pins yaah-28md on the REPL surface: no percentage,
// no before/after token arithmetic, no savings/elapsed wording anywhere in
// the render.
func assertNoCompactionStats(t *testing.T, out string) {
	t.Helper()
	for _, unwanted := range []string{"%", "→", "10.0K", "3.0K", "1.5s", "compacted 70"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("bogus compaction stat %q still rendered: %q", unwanted, out)
		}
	}
}

// TestTerminalView_CompactionDoneSummary pins the REPL rendering after
// yaah-28md: an effective pass prints one honest line (which path ran — no
// token arithmetic, no percentages) and the produced summary as normal
// output; a trim fallback with no summary carries the ineffective note as
// the line; a skipped pass (OldMsgCount == 0) claims nothing and prints no
// summary section.
func TestTerminalView_CompactionDoneSummary(t *testing.T) {
	t.Run("summary produced", func(t *testing.T) {
		got := renderTerminalEvent(t, &agent.CompactionDoneEvent{
			BeforeTokens: 10000, AfterTokens: 3000, SavingsPct: 0.7,
			Method: "single", OldMsgCount: 12, Summary: "the fix landed",
		})
		if !strings.Contains(got, "context compacted (single)") {
			t.Errorf("output = %q, want the honest one-line signal", got)
		}
		if !strings.Contains(got, "summary:\nthe fix landed") {
			t.Errorf("output = %q, want the produced summary", got)
		}
		assertNoCompactionStats(t, got)
	})
	t.Run("trim fallback carries the note", func(t *testing.T) {
		got := renderTerminalEvent(t, &agent.CompactionDoneEvent{
			BeforeTokens: 10000, AfterTokens: 3000, SavingsPct: 0.7,
			Method: "trim", OldMsgCount: 12,
			IneffectiveNote: "summarization failed (timeout); old messages trimmed",
		})
		if !strings.Contains(got, "summarization failed (timeout); old messages trimmed") {
			t.Errorf("output = %q, want the honest note line", got)
		}
		if strings.Contains(got, "summary") {
			t.Errorf("output = %q, a no-summary pass must not open a summary section", got)
		}
		assertNoCompactionStats(t, got)
	})
	t.Run("skipped pass stays honest", func(t *testing.T) {
		got := renderTerminalEvent(t, &agent.CompactionDoneEvent{
			BeforeTokens: 3000, AfterTokens: 3000, SavingsPct: 0,
			Method: "skipped", OldMsgCount: 0,
		})
		if !strings.Contains(got, "context unchanged") {
			t.Errorf("output = %q, want the context-unchanged line", got)
		}
		if strings.Contains(got, "summary") {
			t.Errorf("output = %q, a skipped pass must not claim or erase anything", got)
		}
		assertNoCompactionStats(t, got)
	})
}

// TestTerminalView_CompactionLineMatchesSharedLadder pins yaah-2q0c: the
// REPL done line is the shared event ladder (agent.CompactionDoneEvent.
// HonestDoneLine) rendered dim, not a local re-spelling — for every ladder
// case the printed line is exactly what the event itself computes.
func TestTerminalView_CompactionLineMatchesSharedLadder(t *testing.T) {
	events := []*agent.CompactionDoneEvent{
		{Method: "skipped", BeforeTokens: 1000, AfterTokens: 1000},
		{Method: "skipped", IneffectiveNote: "nothing to summarize — conversation fits the preserve budget"},
		{Method: "trim", OldMsgCount: 4, IneffectiveNote: "summarization failed (timeout); old messages trimmed"},
		{Method: "trim", OldMsgCount: 4},
		{Method: "single", OldMsgCount: 3, Summary: "the fix landed"},
		{Method: "chunked", OldMsgCount: 9, Summary: "body", IneffectiveNote: "provider cooling down"},
		{OldMsgCount: 3},
	}
	for _, ev := range events {
		got := renderTerminalEvent(t, ev)
		if !strings.Contains(got, ev.HonestDoneLine()) {
			t.Errorf("event %+v: output = %q, want the shared ladder line %q", ev, got, ev.HonestDoneLine())
		}
	}
}
