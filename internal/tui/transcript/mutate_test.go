package transcript

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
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
	if strings.Contains(m.PaintedText(), "⟳") {
		t.Fatalf("swept block still painted with the running chevron: %q", m.PaintedText())
	}
}

// TestSweepRunningReasoning pins the reasoning half of the turn-end seal
// (yaah-u8pf review). A phase's seal is the only thing that turns its running
// chevron into the completed check, and it is a QUEUED write a saturated queue
// can drop past both fallbacks — so a block still Running when the turn ends has
// no later event that could ever settle it. The sweep is the recovery seam, and
// the assertion is on the PAINTED glyph, not the state field: a sweep that
// flipped the enum without invalidating the rows would leave the chevron on
// screen, which is the whole defect.
func TestSweepRunningReasoning(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	stray := reasoning.New("live-reason-1", "STRAY-PHASE-TEXT", reasoning.Running, &th)
	sealed := reasoning.New("live-reason-0", "already sealed", reasoning.Done, &th)
	m.Append(ReasoningItem(sealed))
	m.Append(ReasoningItem(stray))
	m.Repaint(80)
	if got := m.PaintedText(); !strings.Contains(got, "⟳") {
		t.Fatalf("the fixture did not paint a running reasoning block: %q", got)
	}

	if got := m.SweepRunningReasoning(); got != 1 {
		t.Fatalf("the sweep settled %d reasoning block(s), want 1", got)
	}
	if stray.IsRunning() {
		t.Error("the stray block is still running after the sweep")
	}
	m.Repaint(80) // the refresh a dirty flag schedules in production
	if got := m.PaintedText(); strings.Contains(got, "⟳") {
		t.Fatalf("the swept block still paints the running chevron: %q", got)
	}
	if got := m.PaintedText(); !strings.Contains(got, "✓") {
		t.Fatalf("the swept block did not paint the completed check: %q", got)
	}

	// Idempotent: the turn-end path can reach the sweep more than once (the
	// DoneEvent's own, and the saturation fallback's direct call).
	if got := m.SweepRunningReasoning(); got != 0 {
		t.Fatalf("a second sweep settled %d block(s), want 0", got)
	}

	// At the output level the block is suppressed, so the sweep must settle the
	// STATE without claiming a repaint — and the repair must still be visible
	// once the reader zooms back in.
	t.Run("settles a suppressed block without painting it", func(t *testing.T) {
		suppressed := NewModel(&th)
		suppressed.SetLevel(colors.LevelOutput)
		stray := reasoning.New("live-reason-2", "SUPPRESSED-PHASE", reasoning.Running, &th)
		suppressed.Append(ReasoningItem(stray))
		suppressed.Repaint(80)
		if got := suppressed.PaintedText(); strings.Contains(got, reasoning.Label) {
			t.Fatalf("the fixture painted a suppressed reasoning block: %q", got)
		}
		if got := suppressed.SweepRunningReasoning(); got != 1 {
			t.Fatalf("the sweep settled %d suppressed block(s), want 1", got)
		}
		suppressed.SetLevel(colors.LevelDetail)
		suppressed.Repaint(80)
		if got := suppressed.PaintedText(); !strings.Contains(got, "✓") || strings.Contains(got, "⟳") {
			t.Fatalf("the zoomed-in block did not paint the recovered check: %q", got)
		}
	})
}

// stopEchoTest is one stop line the way the App builds it: the pending
// rendering, both honest terminals, and the turn that demanded the stop.
func stopEchoTest(gen uint64) StopEcho {
	return StopEcho{
		Pending:     "◌ interrupting",
		Interrupted: "⏹ interrupted",
		Ended:       "⏹ turn ended",
		Gen:         gen,
	}
}

// TestStopEchoSettlesInPlace pins the stop line's single-row transition
// (yaah-e4j8): the row renders pending until the interrupt lands, then takes
// its terminal text on the SAME item, so the log never grows a second marker.
// A second demand of the same turn while the row is still pending reuses it, and
// the stop row never enters the prompt index (it is chrome, not input).
func TestStopEchoSettlesInPlace(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.Append(TextItem("before"))
	m.Repaint(80)

	if !m.BeginStopEcho(stopEchoTest(1)) {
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
	if m.BeginStopEcho(stopEchoTest(1)) {
		t.Fatal("a second BeginStopEcho stacked another stop row")
	}
	if m.Len() != 2 {
		t.Fatalf("a second demand grew the log: Len = %d, want 2", m.Len())
	}

	settled, own := m.SealStopEcho(1, true)
	if settled != 1 || own != 1 {
		t.Fatalf("SealStopEcho settled %d rows (%d own), want 1 (1 own)", settled, own)
	}
	m.Repaint(80)
	got := m.PaintedText()
	if strings.Contains(got, "◌ interrupting") {
		t.Fatalf("the pending rendering survived the settle: %q", got)
	}
	if n := strings.Count(got, "⏹ interrupted"); n != 1 {
		t.Fatalf("terminal stop row painted %d times, want exactly 1: %q", n, got)
	}
	if strings.Contains(got, "⏹ turn ended") {
		t.Fatalf("a landed interrupt settled to the neutral terminal: %q", got)
	}
	if m.Len() != 2 {
		t.Fatalf("settling appended an item: Len = %d, want 2", m.Len())
	}
	if settled, own := m.SealStopEcho(1, true); settled != 0 || own != 0 {
		t.Fatalf("second SealStopEcho settled %d rows (%d own), want 0 (0 own)", settled, own)
	}
}

// TestStopEchoSettlesNeutrallyWhenTheInterruptDidNotLand pins the honesty rule
// (yaah-e4j8, internal review F1): a stop request whose interrupt never landed —
// the turn finished on its own, or the hook found nothing to stop — settles to a
// DISTINCT neutral terminal on the same row. Writing "interrupted" there would
// record a halted turn that was not halted.
func TestStopEchoSettlesNeutrallyWhenTheInterruptDidNotLand(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.BeginStopEcho(stopEchoTest(1))

	settled, own := m.SealStopEcho(1, false)
	if settled != 1 || own != 0 {
		t.Fatalf("SealStopEcho settled %d rows (%d own), want 1 (0 own)", settled, own)
	}
	m.Repaint(80)
	got := m.PaintedText()
	if strings.Contains(got, "⏹ interrupted") {
		t.Fatalf("an interrupt that never landed was recorded as one: %q", got)
	}
	if n := strings.Count(got, "⏹ turn ended"); n != 1 {
		t.Fatalf("neutral terminal painted %d times, want exactly 1: %q", n, got)
	}
	if strings.Contains(got, "◌ interrupting") {
		t.Fatalf("the pending rendering survived the settle: %q", got)
	}
	if m.Len() != 1 {
		t.Fatalf("settling appended an item: Len = %d, want 1", m.Len())
	}
}

// TestStopEchoStaleGenerationIsNeverReused pins the turn-generation guard
// (yaah-e4j8, internal review F2): a row whose turn-end reconcile was dropped
// stays pending past its turn, and it must not swallow a later stop's feedback.
// The generation advances only at a turn end, so a differing generation proves
// that row's turn is over: it settles neutrally in place and the live demand
// gets a row of its own.
func TestStopEchoStaleGenerationIsNeverReused(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.BeginStopEcho(stopEchoTest(1)) // turn 1: its settle never ran

	if !m.BeginStopEcho(stopEchoTest(2)) {
		t.Fatal("a later turn's demand reused the stale pending row instead of writing its own")
	}
	m.Repaint(80)
	got := m.PaintedText()
	if n := strings.Count(got, "◌ interrupting"); n != 1 {
		t.Fatalf("pending stop rows = %d, want exactly 1 (the live demand's): %q", n, got)
	}
	if n := strings.Count(got, "⏹ turn ended"); n != 1 {
		t.Fatalf("the stale row was not settled neutrally: %q", got)
	}
	if m.Len() != 2 {
		t.Fatalf("Len = %d, want 2 (stale row settled in place + one new row)", m.Len())
	}

	// And the new turn's own interrupt settles only its own row.
	settled, own := m.SealStopEcho(2, true)
	if settled != 1 || own != 1 {
		t.Fatalf("SealStopEcho settled %d rows (%d own), want 1 (1 own)", settled, own)
	}
	m.Repaint(80)
	got = m.PaintedText()
	if strings.Contains(got, "◌ interrupting") {
		t.Fatalf("the pending rendering survived the settle: %q", got)
	}
	if n := strings.Count(got, "⏹ interrupted"); n != 1 {
		t.Fatalf("interrupted terminal painted %d times, want exactly 1: %q", n, got)
	}
	if n := strings.Count(got, "⏹ turn ended"); n != 1 {
		t.Fatalf("the stale row was rewritten by the later turn's settle: %q", got)
	}
}

// TestStopEchoReanchorsToTheTailOnASecondDemand pins the re-anchor rule
// (yaah-e4j8, internal review F3): the echo flushes the streamed partial ahead of
// BeginStopEcho, so a second demand of the same turn must move its marker to the
// tail — a marker left where it was would sit above text it did not stop — while
// staying one row.
func TestStopEchoReanchorsToTheTailOnASecondDemand(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.Append(TextItem("before"))
	m.BeginStopEcho(stopEchoTest(1))
	// Text streamed in after the first demand, flushed by the second one.
	m.Append(TextItem("streamed after"))
	m.Append(PromptItem("next question", "next question"))

	if m.BeginStopEcho(stopEchoTest(1)) {
		t.Fatal("a second demand of the same turn stacked another stop row")
	}
	if m.Len() != 4 {
		t.Fatalf("Len = %d, want 4 (re-anchor, not append)", m.Len())
	}
	if got := m.ItemAt(m.Len() - 1).Text; !strings.Contains(got, "◌ interrupting") {
		t.Fatalf("the re-anchored stop row is not the last item: %q", got)
	}
	m.Repaint(80)
	painted := m.PaintedText()
	marker, streamed := strings.Index(painted, "◌ interrupting"), strings.Index(painted, "streamed after")
	if marker < 0 || streamed < 0 || marker < streamed {
		t.Fatalf("the stop marker did not move below the text it stops: %q", painted)
	}
	// The re-anchor shifted the prompt index of the row that followed it.
	if got := m.PromptIndices(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("prompt indices = %v, want [2] after the re-anchor", got)
	}

	// The pending state survived the move: the row still settles in place.
	if settled, own := m.SealStopEcho(1, true); settled != 1 || own != 1 {
		t.Fatalf("SealStopEcho settled %d rows (%d own), want 1 (1 own)", settled, own)
	}
}

// TestSealStopEchoNeverClaimsAnotherTurnsInterrupt pins the other half of the
// generation guard (yaah-e4j8, internal review F2): a boundary may not write an
// interrupt over a row whose turn it did not observe.
func TestSealStopEchoNeverClaimsAnotherTurnsInterrupt(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.BeginStopEcho(stopEchoTest(1))

	settled, own := m.SealStopEcho(2, true)
	if settled != 1 || own != 0 {
		t.Fatalf("SealStopEcho settled %d rows (%d own), want 1 (0 own)", settled, own)
	}
	m.Repaint(80)
	got := m.PaintedText()
	if strings.Contains(got, "⏹ interrupted") {
		t.Fatalf("a later turn's boundary claimed an interrupt it never saw: %q", got)
	}
	if !strings.Contains(got, "⏹ turn ended") {
		t.Fatalf("the other turn's row was not settled neutrally: %q", got)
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
