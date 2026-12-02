package transcript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/tui/lolcat"
)

// reasoning_live_test.go — the live reasoning seam's model contract (Stage C of
// yaah-74ff, yaah-ztz5): ONE block per thinking phase, grown in place instead of
// appended per delta, repaint-free while folded, and painted exactly like the
// block a resume seeds for the same text.

// TestUpsertReasoning_OneBlockPerPhase pins the identity rule: a phase's
// updates land on the block the phase already owns, and a different phase
// opens a different block. Appending per delta would leave the reader a stack
// of fragments; reusing a block across phases would merge two turns' thinking.
func TestUpsertReasoning_OneBlockPerPhase(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)

	t.Run("creates the block on the first update", func(t *testing.T) {
		if got := m.UpsertReasoning("live-reason-1", "first thought"); got != ReasoningCreated {
			t.Fatalf("first upsert = %v, want ReasoningCreated", got)
		}
		if got := m.Len(); got != 1 {
			t.Fatalf("transcript holds %d items after the first update, want 1", got)
		}
	})

	t.Run("grows the same block in place", func(t *testing.T) {
		if got := m.UpsertReasoning("live-reason-1", "first thought, then more"); got != ReasoningCollapsed {
			t.Fatalf("a collapsed block's growth = %v, want ReasoningCollapsed", got)
		}
		if got := m.Len(); got != 1 {
			t.Fatalf("a second update appended an item: %d items, want 1", got)
		}
		if got := m.ItemAt(0).ReasBlock.Content(); got != "first thought, then more" {
			t.Fatalf("block content = %q, want the accumulated text", got)
		}
	})

	t.Run("identical text writes nothing", func(t *testing.T) {
		if got := m.UpsertReasoning("live-reason-1", "first thought, then more"); got != ReasoningUnchanged {
			t.Fatalf("identical text = %v, want ReasoningUnchanged", got)
		}
	})

	t.Run("a later phase gets its own block", func(t *testing.T) {
		if got := m.UpsertReasoning("live-reason-2", "second phase"); got != ReasoningCreated {
			t.Fatalf("second phase = %v, want ReasoningCreated", got)
		}
		if got := m.Len(); got != 2 {
			t.Fatalf("transcript holds %d items, want 2 phases = 2 blocks", got)
		}
		if got := m.ItemAt(0).ReasBlock.Content(); got != "first thought, then more" {
			t.Fatalf("the first phase's block was disturbed: %q", got)
		}
		if got := m.ItemAt(1).ReasBlock.Content(); got != "second phase" {
			t.Fatalf("the second phase's block content = %q", got)
		}
	})
}

// TestUpsertReasoning_ExpandedGrowthRepaints pins the two growth classes: a
// folded section paints only its label, so growth there schedules no repaint at
// all, while an unfolded one paints its text and must report its rows stale —
// and the repaint that follows grows the SAME item, never the log.
func TestUpsertReasoning_ExpandedGrowthRepaints(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th) // the default (summary) rung: the body needs the toggle
	m.UpsertReasoning("live-reason-1", "one")
	m.ToggleAllReasoning()
	m.Repaint(80)
	if got := m.PaintedText(); !strings.Contains(got, "one") {
		t.Fatalf("the expanded section did not paint its text: %q", got)
	}

	if got := m.UpsertReasoning("live-reason-1", "one two"); got != ReasoningPainted {
		t.Fatalf("an expanded block's growth = %v, want ReasoningPainted", got)
	}
	m.Repaint(80) // the refresh the caller schedules
	if got := m.PaintedText(); !strings.Contains(got, "one two") {
		t.Fatalf("the grown text was not painted in place: %q", got)
	}
	if got := m.Len(); got != 1 {
		t.Fatalf("the growth appended an item: %d items, want 1", got)
	}
}

// TestUpsertReasoning_CollapsedGrowthKeepsThePaintedRows pins the cost
// property that makes live capture affordable: while the section is folded, the
// painted rows do not change with the text, so growing it must not re-wrap
// anything.
//
// The painted rows alone cannot pin that: a growth that bumped the item's
// generation and forced a full rebuild paints EXACTLY the same rows. The cost
// is therefore asserted as work — one tail append after the growth keeps the
// next Repaint's append fast path eligible, so a rebuild shows up as an extra
// full render.
func TestUpsertReasoning_CollapsedGrowthKeepsThePaintedRows(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th) // folded bodies live at the summary rung and below
	m.UpsertReasoning("live-reason-1", "one")
	m.Repaint(80)
	before := m.PaintedText()
	if strings.Contains(before, "one") {
		t.Fatalf("the collapsed section painted its text: %q", before)
	}

	renders := m.FullRenders()
	if got := m.UpsertReasoning("live-reason-1", "one two three"); got != ReasoningCollapsed {
		t.Fatalf("a collapsed growth = %v, want ReasoningCollapsed", got)
	}
	m.Append(PromptItem("next prompt", "next prompt"))
	m.Repaint(80)
	if got := m.FullRenders(); got != renders {
		t.Fatalf("a collapsed growth forced %d full render(s), want none: every delta would re-wrap the window",
			got-renders)
	}
	if got := lolcat.StripTags(m.PaintedText()); strings.Count(got, reasoning.Label) != 1 {
		t.Fatalf("a collapsed growth changed the painted rows, want the single folded label: %q", got)
	}
	if got := m.PaintedText(); strings.Contains(got, "one two three") {
		t.Fatalf("a collapsed growth painted its text: %q", got)
	}
}

// TestUpsertReasoning_SuppressedGrowthDoesNotRepaint pins the same cost
// property for the OTHER way a reasoning block paints nothing: the zoom ladder
// suppresses the item whole at the summary and output levels. A reader who
// unfolds a section at the detail level and then zooms out mid-stream leaves an
// EXPANDED block in a suppressed transcript, and consulting expansion alone
// would re-wrap the window for every chunk while painting nothing.
func TestUpsertReasoning_SuppressedGrowthDoesNotRepaint(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.SetLevel(colors.LevelDetail)
	m.UpsertReasoning("live-reason-1", "one")
	m.ToggleAllReasoning() // the reader unfolds the section mid-stream
	m.Repaint(80)
	if got := m.PaintedText(); !strings.Contains(got, "one") {
		t.Fatalf("the expanded section did not paint its text: %q", got)
	}

	// Only the output rung suppresses a reasoning item whole (the summary rung
	// paints its header, yaah-u8pf), so that is the level this zip-out uses.
	steps := []struct {
		level int
		text  string
	}{
		{colors.LevelOutput, "one two"},
		{colors.LevelOutput, "one two three"},
	}
	for _, step := range steps {
		m.SetLevel(step.level) // zoom out with the block still expanded
		m.Repaint(80)
		if got := lolcat.StripTags(m.PaintedText()); strings.Contains(got, reasoning.Label) {
			t.Fatalf("level %d painted the suppressed reasoning block: %q", step.level, got)
		}

		renders := m.FullRenders()
		if got := m.UpsertReasoning("live-reason-1", step.text); got != ReasoningCollapsed {
			t.Fatalf("growth of a suppressed expanded block at level %d = %v, want ReasoningCollapsed",
				step.level, got)
		}
		m.Append(PromptItem("next prompt", "next prompt"))
		m.Repaint(80)
		if got := m.FullRenders(); got != renders {
			t.Fatalf("suppressed growth at level %d forced %d full render(s), want none",
				step.level, got-renders)
		}
		if got := m.PaintedText(); strings.Contains(got, step.text) {
			t.Fatalf("level %d painted the suppressed block's text: %q", step.level, got)
		}
	}

	// The expansion was never dropped: back at the detail level the grown text
	// paints, so ReasoningCollapsed suppressed the REPAINT, not the write.
	m.SetLevel(colors.LevelDetail)
	m.Repaint(80)
	if got := m.PaintedText(); !strings.Contains(got, "one two three") {
		t.Fatalf("the suppressed growth lost text: %q", got)
	}
}

// TestUpsertReasoning_HeaderPaintsAtTheDefaultLevel pins the ladder's new shape
// (yaah-u8pf): a reasoning block is a TOOL-LIKE item, so its one-line header
// paints at the DEFAULT rung and no level exists solely to reveal it. Only the
// output rung hides it, and what the detail rung adds is its BODY — which the
// reader can also get at any level with the manual toggle.
func TestUpsertReasoning_HeaderPaintsAtTheDefaultLevel(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.UpsertReasoning("live-reason-1", "LIVE-REASONING-BODY")

	// The fixture must be at the default rung, or the first half of this test
	// says nothing about the default rendering.
	if got := m.Level(); got != colors.DefaultLevel {
		t.Fatalf("the fixture starts at level %d, want the default %d", got, colors.DefaultLevel)
	}

	m.SetLevel(colors.LevelOutput)
	m.Repaint(80)
	if got := lolcat.StripTags(m.PaintedText()); strings.Contains(got, reasoning.Label) {
		t.Fatalf("the output level painted the reasoning header: %q", got)
	}

	m.SetLevel(colors.DefaultLevel)
	m.Repaint(80)
	painted := lolcat.StripTags(m.PaintedText())
	if !strings.Contains(painted, reasoning.Label) {
		t.Fatalf("the default level did not paint the reasoning header: %q", painted)
	}
	if !strings.Contains(painted, "⟳") {
		t.Fatalf("the running header lost its chevron: %q", painted)
	}
	if strings.Contains(painted, "LIVE-REASONING-BODY") {
		t.Fatalf("the default level painted the reasoning body: %q", painted)
	}

	// The body is the detail rung's addition — and it needs no toggle there.
	m.SetLevel(colors.LevelDetail)
	m.Repaint(80)
	if got := m.PaintedText(); !strings.Contains(got, "LIVE-REASONING-BODY") {
		t.Fatalf("the detail level did not paint the live text: %q", got)
	}

	// Above it the body stays painted (the ladder is a superset), and the
	// manual toggle still folds it back at the default rung.
	for _, level := range []int{colors.LevelFull, colors.LevelEverything} {
		m.SetLevel(level)
		m.Repaint(80)
		if got := m.PaintedText(); !strings.Contains(got, "LIVE-REASONING-BODY") {
			t.Fatalf("level %d dropped the expanded live text: %q", level, got)
		}
	}
	m.SetLevel(colors.DefaultLevel)
	m.Repaint(80)
	m.ToggleAllReasoning()
	m.Repaint(80)
	if got := m.PaintedText(); !strings.Contains(got, "LIVE-REASONING-BODY") {
		t.Fatalf("Ctrl+R did not expand the body at the default level: %q", got)
	}
	m.ToggleAllReasoning()
	m.Repaint(80)
	if got := m.PaintedText(); strings.Contains(got, "LIVE-REASONING-BODY") {
		t.Fatalf("Ctrl+R did not collapse the body again: %q", got)
	}
}

// TestUpsertReasoning_PaintsLikeAResumedBlock is the convergence pin: the same
// text reached by live streaming and by a resumed message must paint the same
// rows. A live block with a marker, a different seed or a different constructor
// would split the two renderings and fail here.
func TestUpsertReasoning_PaintsLikeAResumedBlock(t *testing.T) {
	th := colors.NewDarkTheme()
	const phaseText = "first delta second delta third delta"

	live := NewModel(&th)
	for _, step := range []string{"first delta", "first delta second delta", phaseText} {
		live.UpsertReasoning("live-reason-1", step)
	}

	// The resumed shape: what history.go seeds for one assistant turn's
	// reasoning. A resumed block is always SETTLED.
	resumed := NewModel(&th)
	resumed.Append(ReasoningItem(reasoning.New("history-reason-0", phaseText, reasoning.Done, &th)))

	// The live block must be sealed too: the seal is the state transition that
	// makes a live block paint what a resumed one paints (⟳ → ✓). Nothing else
	// about the two renderings may differ.
	if !live.FinishReasoning("live-reason-1") {
		t.Fatal("the seal of a live block reported no state change")
	}

	for _, level := range []int{colors.LevelSummary, colors.LevelDetail} {
		for _, m := range []*Model{live, resumed} {
			m.SetLevel(level)
			m.Repaint(80)
		}
		if got, want := live.PaintedText(), resumed.PaintedText(); got != want {
			t.Fatalf("live and resumed blocks painted differently at level %d:\nlive=%q\nresumed=%q",
				level, got, want)
		}
	}

	live.SetLevel(colors.LevelDetail)
	live.Repaint(80)
	if got := live.PaintedText(); !strings.Contains(got, phaseText) {
		t.Fatalf("the fixture must paint the reasoning body; painted %q", got)
	}
	if got := live.PaintedText(); !strings.Contains(got, "✓") {
		t.Fatalf("a sealed live block did not paint the completed check: %q", got)
	}
}

// TestUpsertReasoning_SuppressedGrowthInvalidatesTheCachedRows pins the one
// growth a suppressed level can neither paint NOR leave cached (PR #621 review,
// Stage C). A suppressed EXPANDED block paints nothing, so its growth schedules
// no repaint — but the rows cache may still hold a DETAIL-level entry from
// before the zoom-out, and a full repaint at the suppressed level only re-wraps
// the painted WINDOW. Zooming back in is then a cache hit (same width, same
// gen, same level) and paints the text the block held before it grew.
//
// Two shapes reach it: a level change the reader makes and undoes inside one
// paint cycle, and — the production one — a block that is outside the painted
// window while it grows. Both are pinned here; the second also pins the cost
// invariant, because the fix must invalidate the cache WITHOUT marking the
// model dirty (dirty is what schedules the rebuild, and a rebuild per chunk is
// the cost the collapsed class exists to avoid).
func TestUpsertReasoning_SuppressedGrowthInvalidatesTheCachedRows(t *testing.T) {
	th := colors.NewDarkTheme()

	t.Run("zoom round trip without an intervening repaint", func(t *testing.T) {
		m := NewModel(&th)
		m.SetLevel(colors.LevelDetail)
		m.UpsertReasoning("live-reason-1", "ALPHA-ONLY-TOKEN")
		m.ToggleAllReasoning() // expanded at the detail level: content-dependent rows
		m.Repaint(80)
		if got := m.PaintedText(); !strings.Contains(got, "ALPHA-ONLY-TOKEN") {
			t.Fatalf("the expanded block did not paint its text: %q", got)
		}

		// Zoom out. Nothing has repainted yet, so the detail-level entry is
		// still the block's cached rows — the state a chunk can land in.
		m.SetLevel(colors.LevelOutput)
		if got := m.UpsertReasoning("live-reason-1", "ALPHA-ONLY-TOKEN BRAVO-NEW"); got != ReasoningCollapsed {
			t.Fatalf("a suppressed expanded growth = %v, want ReasoningCollapsed", got)
		}
		if got := m.PaintedText(); strings.Contains(got, "BRAVO-NEW") {
			t.Fatalf("the suppressed growth painted at the output level: %q", got)
		}

		// Back at the detail level the block must paint what it holds NOW.
		m.SetLevel(colors.LevelDetail)
		m.Repaint(80)
		if got := m.PaintedText(); !strings.Contains(got, "BRAVO-NEW") {
			t.Fatalf("zooming back painted the PRE-growth rows the cache still held: %q", got)
		}
	})

	t.Run("off-window block scrolled back into view", func(t *testing.T) {
		m := NewModel(&th)
		m.SetLevel(colors.LevelDetail)
		m.UpsertReasoning("live-reason-1", "ALPHA-ONLY-TOKEN")
		m.ToggleAllReasoning()
		m.Repaint(80)

		// Push the block out of the painted window. A reveal window is used
		// rather than an append because an append extends the painted range
		// instead of recomputing it: the block only leaves the window once the
		// window is bounded away from item 0, which is also how the production
		// case arrives (a scroll position the streaming block is not part of).
		for i := 0; i < WindowItems+10; i++ {
			label := fmt.Sprintf("filler %d", i)
			m.Append(PromptItem(label, label))
		}
		m.Reveal(WindowItems, 80)
		m.Repaint(80)
		if got := m.WindowStart(); got == 0 {
			t.Fatalf("the painted window still starts at item 0, so the block was never pushed out of it")
		}
		if got := m.PaintedText(); strings.Contains(got, "ALPHA-ONLY-TOKEN") {
			t.Fatalf("the block is still inside the painted window: %q", got)
		}

		// Zoom out to the one level that suppresses a reasoning item whole and
		// let the repaint re-wrap the window — which no longer contains the
		// block.
		m.SetLevel(colors.LevelOutput)
		m.Repaint(80)

		// Cost invariant: the growth schedules no rebuild, so the next refresh
		// still takes the append fast path. A fix that set the model dirty to
		// invalidate the cache would show up here as an extra full render.
		renders := m.FullRenders()
		if got := m.UpsertReasoning("live-reason-1", "ALPHA-ONLY-TOKEN BRAVO-NEW"); got != ReasoningCollapsed {
			t.Fatalf("a suppressed expanded growth = %v, want ReasoningCollapsed", got)
		}
		m.Append(PromptItem("tail prompt", "tail prompt"))
		m.Repaint(80)
		if got := m.FullRenders(); got != renders {
			t.Fatalf("the suppressed growth forced %d full render(s), want none: every delta would re-wrap the window",
				got-renders)
		}

		// Scrolled back into view, at the detail level, the block must paint the
		// text it holds now.
		m.SetLevel(colors.LevelDetail)
		m.Repaint(80)
		m.Reveal(0, 80)
		m.Repaint(80)
		if got := m.PaintedText(); !strings.Contains(got, "BRAVO-NEW") {
			t.Fatalf("the off-window block painted its PRE-growth rows when it came back into view: %q", got)
		}
	})
}

// blankRow reports whether a painted row holds nothing a reader can see — the
// separator rows this file asserts on. It strips tags first: a blank row can
// inherit the previous row's carrying colour tag from the wrap.
func blankRow(row string) bool { return strings.TrimSpace(lolcat.StripTags(row)) == "" }

// TestReasoning_SeparatesWithBlankRows pins the separator requirement
// (yaah-u8pf): the reasoning header stands out from the blocks above and below
// it, so one blank row precedes and one follows it. The blank rows belong to the
// reasoning item itself (the prefix table points at them), which is what keeps
// the separation from vanishing when a neighbour is suppressed and wraps to no
// rows at all.
func TestReasoning_SeparatesWithBlankRows(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)

	first := toolblock.New("t1", "bash", `{"command":"ls"}`, &th)
	m.Append(ToolItem(first))
	m.Append(ReasoningItem(reasoning.New("live-reason-1", "a thought", reasoning.Running, &th)))
	second := toolblock.New("t2", "read", `{"path":"/x"}`, &th)
	m.Append(ToolItem(second))
	m.Repaint(80)

	reasonRow, ok := m.ItemRow(1)
	if !ok {
		t.Fatal("the reasoning item is outside the painted window")
	}
	nextRow, ok := m.ItemRow(2)
	if !ok {
		t.Fatal("the trailing tool item is outside the painted window")
	}
	rows := m.Rows()
	if !blankRow(rows[reasonRow]) {
		t.Errorf("the row before the reasoning header is not blank: %q", rows[reasonRow])
	}
	if got := lolcat.StripTags(rows[reasonRow+1]); !strings.Contains(got, reasoning.Label) {
		t.Errorf("the reasoning header is not the row after the separator: %q", got)
	}
	if nextRow-1 <= reasonRow || !blankRow(rows[nextRow-1]) {
		t.Errorf("the row after the reasoning block is not blank: %q", rows[nextRow-1])
	}

	// The separator is the reasoning block's own: two adjacent tool blocks stay
	// tight, or every block in the stream would gain the row.
	t.Run("adjacent tool blocks stay tight", func(t *testing.T) {
		tight := NewModel(&th)
		tight.Append(ToolItem(toolblock.New("t1", "bash", `{"command":"ls"}`, &th)))
		tight.Append(ToolItem(toolblock.New("t2", "read", `{"path":"/x"}`, &th)))
		tight.Repaint(80)
		second, ok := tight.ItemRow(1)
		if !ok {
			t.Fatal("the second tool item is outside the painted window")
		}
		if blankRow(tight.Rows()[second-1]) {
			t.Errorf("two tool blocks were separated by a blank row: %q", tight.Rows()[second-1])
		}
	})

	// A TEXT neighbour also opens with a blank row of its own, so without care the
	// reasoning block's own separator and the text item's would stack into TWO
	// blank rows. The reader asked for a SINGLE line of space around the reasoning
	// block (yaah-u8pf), so itemRowsJoined drops the duplicate at a reasoning
	// boundary: exactly one blank row separates a reasoning header from a text
	// neighbour, on either side, while tool↔tool stays tight and text↔text keeps
	// its own spacing.
	t.Run("a text neighbour shares a single blank row", func(t *testing.T) {
		// text BEFORE reasoning: one blank between the text and the header.
		padded := NewModel(&th)
		padded.Append(TextItem("TEXT-NEIGHBOUR"))
		padded.Append(ReasoningItem(reasoning.New("live-reason-1", "a thought", reasoning.Running, &th)))
		padded.Repaint(80)
		reasonRow, ok := padded.ItemRow(1)
		if !ok {
			t.Fatal("the reasoning item is outside the painted window")
		}
		rows := padded.Rows()
		// The reasoning item's leading blank was dropped (the text item already
		// painted its hand-off blank), so the header is the item's first row.
		if got := lolcat.StripTags(rows[reasonRow]); !strings.Contains(got, reasoning.Label) {
			t.Fatalf("the reasoning header is not the item's first painted row: %q", got)
		}
		if !blankRow(rows[reasonRow-1]) {
			t.Errorf("the single separator above the header is not blank: %q", rows[reasonRow-1])
		}
		if blankRow(rows[reasonRow-2]) {
			t.Errorf("two blank rows stand above the header; want exactly one: %q", rows[reasonRow-2])
		}

		// text AFTER reasoning: one blank between the header and the text.
		after := NewModel(&th)
		after.Append(ReasoningItem(reasoning.New("live-reason-1", "a thought", reasoning.Running, &th)))
		after.Append(TextItem("THE-ANSWER"))
		after.Repaint(80)
		hdr, ok := after.ItemRow(0)
		if !ok {
			t.Fatal("the reasoning item is outside the painted window")
		}
		arows := after.Rows()
		// reasoning rows are [blank, header, blank]; the text's leading blank is
		// dropped, so exactly one blank follows the header before the answer.
		if got := lolcat.StripTags(arows[hdr+1]); !strings.Contains(got, reasoning.Label) {
			t.Fatalf("the reasoning header is not the row after its separator: %q", got)
		}
		if !blankRow(arows[hdr+2]) {
			t.Errorf("the single separator below the header is not blank: %q", arows[hdr+2])
		}
		if blankRow(arows[hdr+3]) {
			t.Errorf("two blank rows stand below the header; want exactly one: %q", arows[hdr+3])
		}
	})
}

// TestFinishReasoning_SettlesTheHeader pins the running→done transition at the
// model seam: a live block paints the running chevron until its phase seals and
// the completed check afterwards, and the transition is a state change on the
// SAME item — never a second block, never a re-keyed one.
func TestFinishReasoning_SettlesTheHeader(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.UpsertReasoning("live-reason-1", "the phase text")
	m.Repaint(80)

	running := m.PaintedText()
	if !strings.Contains(running, "⟳") {
		t.Fatalf("a running block did not paint the chevron: %q", running)
	}
	if strings.Contains(running, "✓") {
		t.Fatalf("a running block painted the completed check: %q", running)
	}

	if !m.FinishReasoning("live-reason-1") {
		t.Fatal("FinishReasoning reported no repaint for a running block")
	}
	m.Repaint(80)
	settled := m.PaintedText()
	if !strings.Contains(settled, "✓") {
		t.Fatalf("the settle did not paint the completed check: %q", settled)
	}
	if strings.Contains(settled, "⟳") {
		t.Fatalf("the settled block still paints the running chevron: %q", settled)
	}
	if got := m.Len(); got != 1 {
		t.Fatalf("the settle changed the item count to %d, want the same single block", got)
	}
	// The seal write is retried, so a second settle must paint nothing new.
	if m.FinishReasoning("live-reason-1") {
		t.Error("a second FinishReasoning reported a repaint")
	}
	if m.FinishReasoning("no-such-block") {
		t.Error("FinishReasoning reported a repaint for an unknown id")
	}

	t.Run("a suppressed block settles without a repaint", func(t *testing.T) {
		m := NewModel(&th)
		m.SetLevel(colors.LevelOutput)
		m.UpsertReasoning("live-reason-1", "hidden phase")
		m.Repaint(80)
		renders := m.FullRenders()
		if m.FinishReasoning("live-reason-1") {
			t.Error("the settle of a suppressed block reported a repaint")
		}
		// Cost: no rebuild is scheduled, so the next refresh keeps the append
		// fast path — the same invariant the suppressed growth holds.
		m.Append(PromptItem("next prompt", "next prompt"))
		m.Repaint(80)
		if got := m.FullRenders(); got != renders {
			t.Errorf("settling a suppressed block forced %d full render(s), want none", got-renders)
		}
	})
}

// TestUpsertReasoning_DetailLevelGrowthRewrapsOnlyTheMutatedItem pins the cost
// of streaming into a block whose BODY paints (yaah-u8pf review). At the detail
// rung ShowsBody is true without any manual toggle, so every delta is visible
// work: it bumps the item's generation and schedules a repaint, and that
// repaint must rebuild the window — the append fast path needs NEW items at the
// tail (canAppend: n > m.end), which an in-place growth never has.
//
// The claim the fix rests on is what the rebuild then costs: itemRows is keyed
// on (gen, width, level), so only the item whose key changed re-wraps and every
// other item in the painted window is a cache HIT. Both halves are asserted as
// WORK rather than as pixels, because a rebuild that re-wrapped the whole log
// would paint exactly the same rows: one rebuild per coalesced delta, and an
// untouched neighbour served straight from its cache.
func TestUpsertReasoning_DetailLevelGrowthRewrapsOnlyTheMutatedItem(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.SetLevel(colors.LevelDetail)
	// A settled neighbour above the live block, so the painted window holds
	// something other than the mutated item to (not) re-wrap.
	m.Append(PromptItem("an earlier prompt", "an earlier prompt"))
	m.Repaint(80)

	// The fixture must actually cache rows for the neighbour, or "served from
	// the cache" would be a vacuous claim.
	if got := m.ItemAt(0).rows; len(got) == 0 {
		t.Fatal("the neighbour item wrapped to no rows, so there is nothing to compare")
	}

	// The first delta CREATES the block, which appends an item and may still be
	// served by the append fast path; start counting once the live shape exists
	// and the window is pinned at this width.
	m.UpsertReasoning("live-reason-1", "thought 1")
	m.Repaint(80)
	// held keeps the neighbour's wrapped slice alive for the whole test: a
	// re-wrap must therefore land at a DIFFERENT address rather than reusing the
	// freed memory, which is what makes the address comparison sound.
	held := m.ItemAt(0).rows
	if len(held) == 0 {
		t.Fatal("the neighbour item has no painted rows after the window was established")
	}

	for i := 2; i <= 6; i++ {
		text := fmt.Sprintf("thought %d", i)
		if got := m.UpsertReasoning("live-reason-1", text); got != ReasoningPainted {
			t.Fatalf("detail-level growth %d = %v, want ReasoningPainted", i, got)
		}
		before := m.FullRenders()
		m.Repaint(80)
		if got := m.FullRenders(); got != before+1 {
			t.Fatalf("growth %d took %d rebuild(s), want exactly 1: one delta is one repaint, which rebuilds the window once",
				i, got-before)
		}
		// Same first-row address = the same wrapped slice = a cache hit. A
		// re-wrap would have allocated a fresh one for this item too.
		if cur := m.ItemAt(0).rows; len(cur) == 0 || &cur[0] != &held[0] {
			t.Fatalf("growth %d re-wrapped the untouched neighbour: only the mutated item's cache key changed, so itemRows must serve the neighbour from its cache", i)
		}
		// ...while the mutated item DID re-wrap: its new text is painted.
		if got := m.PaintedText(); !strings.Contains(got, text) {
			t.Fatalf("growth %d was not painted, so the mutated item never re-wrapped: %q", i, got)
		}
	}

	// The coalescing half: N deltas between two repaints cost ONE rebuild, not
	// N. The dirty bit is a flag, not a queue, which is what keeps a fast
	// provider's burst of deltas off the wrap path.
	before := m.FullRenders()
	for j := 0; j < 8; j++ {
		m.UpsertReasoning("live-reason-1", fmt.Sprintf("coalesced %d", j))
	}
	m.Repaint(80)
	if got := m.FullRenders(); got != before+1 {
		t.Fatalf("8 coalesced deltas took %d rebuild(s), want exactly 1", got-before)
	}
	if got := m.PaintedText(); !strings.Contains(got, "coalesced 7") {
		t.Fatalf("the coalesced stream lost its tail: %q", got)
	}
}
