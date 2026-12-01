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

	v := newTerminalView()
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

	newTerminalView().HandleEvent(evt)

	w.Close()
	os.Stderr = old
	return <-out
}

// TestTerminalView_CompactionDoneSummary pins yaah-1061's REPL rendering:
// a pass that compacted messages prints the produced summary, a trim
// fallback prints a plain no-summary line, and a skipped pass
// (OldMsgCount == 0, the TUI's rule) prints neither.
func TestTerminalView_CompactionDoneSummary(t *testing.T) {
	t.Run("summary produced", func(t *testing.T) {
		got := renderTerminalEvent(t, &agent.CompactionDoneEvent{
			BeforeTokens: 10000, AfterTokens: 3000, SavingsPct: 0.7,
			Method: "single", OldMsgCount: 12, Summary: "the fix landed",
		})
		if !strings.Contains(got, "compacted 70%") {
			t.Errorf("output = %q, want the stats line", got)
		}
		if !strings.Contains(got, "summary:\nthe fix landed") {
			t.Errorf("output = %q, want the produced summary", got)
		}
	})
	t.Run("trim fallback is honest", func(t *testing.T) {
		got := renderTerminalEvent(t, &agent.CompactionDoneEvent{
			BeforeTokens: 10000, AfterTokens: 3000, SavingsPct: 0.7,
			Method: "trim", OldMsgCount: 12,
		})
		if !strings.Contains(got, "summary: no summary produced") {
			t.Errorf("output = %q, want the plain no-summary line", got)
		}
		if strings.Contains(got, "— no summary") {
			t.Errorf("output = %q, the card-header note form does not belong on a terminal line", got)
		}
	})
	t.Run("skipped pass stays stats-only", func(t *testing.T) {
		got := renderTerminalEvent(t, &agent.CompactionDoneEvent{
			BeforeTokens: 3000, AfterTokens: 3000, SavingsPct: 0,
			Method: "skipped", OldMsgCount: 0,
		})
		if strings.Contains(got, "summary") {
			t.Errorf("output = %q, a skipped pass must not claim or erase anything", got)
		}
	})
}
