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
