package transcript

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// TestSweepRunningTools pins the turn-end seal: every still-Running tool
// block becomes Interrupted, completed and failed blocks keep their
// states, and the sweep reports how many it sealed.
func TestSweepRunningTools(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	running := toolblock.New("r1", "bash", "{}", &th)
	done := toolblock.New("d1", "read", "{}", &th)
	failed := toolblock.New("f1", "grep", "{}", &th)
	m.Append(ToolItem(running))
	m.Append(ToolItem(done))
	m.Append(ToolItem(failed))
	m.SettleTool("d1", ToolEnd{Summary: "ok", Result: "result"})
	m.SettleTool("f1", ToolEnd{Summary: "boom", Result: "error", Error: true})

	m.Repaint(80) // establish the painted row table
	if n := len(m.SweepRunningTools()); n != 1 {
		t.Fatalf("sweep sealed %d blocks, want 1", n)
	}
	if running.S() != toolblock.Interrupted {
		t.Errorf("running block state = %d, want Interrupted", running.S())
	}
	if done.S() != toolblock.Done {
		t.Errorf("done block was disturbed by the sweep")
	}
	if failed.S() != toolblock.Error {
		t.Errorf("failed block was disturbed by the sweep")
	}

	// A second sweep is a no-op: the sealed blocks are terminal now.
	if n := len(m.SweepRunningTools()); n != 0 {
		t.Fatalf("second sweep sealed %d blocks, want 0", n)
	}
}

// TestSweepRunningTools_ReportsTheSealedKeys pins that the sweep names what it
// sealed, so a caller can attribute each block to its own cause instead of
// treating every sweep as one undifferentiated loss.
func TestSweepRunningTools_ReportsTheSealedKeys(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.Append(ToolItem(toolblock.New("run1.1", "bash", "{}", &th)))
	m.Append(ToolItem(toolblock.New("run1.2", "read", "{}", &th)))
	m.SettleTool("run1.2", ToolEnd{Summary: "ok", Result: "result"})

	sealed := m.SweepRunningTools()
	if len(sealed) != 1 || sealed[0] != "run1.1" {
		t.Fatalf("sweep sealed %v, want exactly [run1.1]", sealed)
	}
}

// TestSweepRunningTools_MarksDirty pins that sealing invalidates the
// swept block's painted rows: the next repaint renders it terminal with
// the interrupted marker instead of the Running chevron.
func TestSweepRunningTools_MarksDirty(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.Append(ToolItem(toolblock.New("r1", "bash", "{}", &th)))
	m.Repaint(80)
	m.SweepRunningTools()
	m.Repaint(80) // the refresh the dirty flag schedules in production
	if !strings.Contains(m.PaintedText(), "◌") {
		t.Fatalf("swept block not repainted terminal: %q", m.PaintedText())
	}
	if strings.Contains(m.PaintedText(), "▶") {
		t.Fatalf("swept block still painted with the running chevron: %q", m.PaintedText())
	}
}

// TestStopEchoSettlesInPlace pins the stop line's single-row transition
// (yaah-e4j8): the row renders pending until the interrupt lands, then takes
// its terminal text on the SAME item, so the log never grows a second marker.
// A second demand while the row is still pending reuses it, and the stop row
// never enters the prompt index (it is chrome, not input).
func TestStopEchoSettlesInPlace(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.Append(TextItem("before"))
	m.Repaint(80)

	if !m.BeginStopEcho("◌ interrupting", "⏹ interrupted") {
		t.Fatal("BeginStopEcho wrote no row")
	}
	m.Repaint(80)
	if got := m.PaintedText(); !strings.Contains(got, "◌ interrupting") || strings.Contains(got, "⏹ interrupted") {
		t.Fatalf("pending stop row not painted pending: %q", got)
	}
	if m.Len() != 2 {
		t.Fatalf("Len = %d, want 2", m.Len())
	}
	if got := m.PromptIndices(); len(got) != 0 {
		t.Fatalf("the stop row entered the prompt index (sticky-header anchors): %v", got)
	}

	// One stop, one row: a second demand on a row that is still pending reuses
	// it instead of stacking another line.
	if m.BeginStopEcho("◌ interrupting", "⏹ interrupted") {
		t.Fatal("a second BeginStopEcho stacked another stop row")
	}
	if m.Len() != 2 {
		t.Fatalf("a second demand grew the log: Len = %d, want 2", m.Len())
	}

	if n := m.SealStopEcho(); n != 1 {
		t.Fatalf("SealStopEcho settled %d rows, want 1", n)
	}
	m.Repaint(80)
	got := m.PaintedText()
	if strings.Contains(got, "◌ interrupting") {
		t.Fatalf("the pending rendering survived the settle: %q", got)
	}
	if n := strings.Count(got, "⏹ interrupted"); n != 1 {
		t.Fatalf("terminal stop row painted %d times, want exactly 1: %q", n, got)
	}
	if m.Len() != 2 {
		t.Fatalf("settling appended an item: Len = %d, want 2", m.Len())
	}
	if n := m.SealStopEcho(); n != 0 {
		t.Fatalf("second SealStopEcho settled %d rows, want 0", n)
	}
}

// TestTrimRetained pins the bounded-retention rewrite (yaah-i19k, Robin
// round 2): the newest keep items survive, the oldest are dropped, the
// prompt index list is rebuilt for the shifted indices, and a keep at or
// above the log length (or non-positive) is a no-op.
func TestTrimRetained(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	for i := 0; i < 6; i++ {
		m.Append(PromptItem("q"+strconv.Itoa(i), "q"+strconv.Itoa(i)))
		m.Append(TextItem("a" + strconv.Itoa(i)))
	}
	// 12 items; keep the newest 5: a3, q4, a4, q5, a5.
	m.TrimRetained(5)
	if m.Len() != 5 {
		t.Fatalf("Len = %d, want 5", m.Len())
	}
	if m.ItemAt(0).Text != "a3" {
		t.Fatalf("oldest retained item = %q, want a3", m.ItemAt(0).Text)
	}
	if m.ItemAt(4).Text != "a5" {
		t.Fatalf("newest retained item = %q, want a5", m.ItemAt(4).Text)
	}
	if got, want := m.PromptIndices(), []int{1, 3}; !slices.Equal(got, want) {
		t.Fatalf("promptIndices = %v, want %v", got, want)
	}
	if m.WindowStart() != -1 {
		t.Fatalf("window must recompute after the rewrite, windowStart=%d", m.WindowStart())
	}

	// No-ops: keep >= len and keep <= 0 leave the log untouched.
	m.TrimRetained(5)
	m.TrimRetained(99)
	m.TrimRetained(0)
	if m.Len() != 5 {
		t.Fatalf("no-op trim changed the log: Len = %d", m.Len())
	}
}
