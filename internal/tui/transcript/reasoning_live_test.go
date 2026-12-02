package transcript

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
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
	m := NewModel(&th)
	m.SetLevel(colors.LevelDetail)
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
	m := NewModel(&th)
	m.SetLevel(colors.LevelDetail)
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
	if got := lolcat.StripTags(m.PaintedText()); strings.Count(got, "Reasoning") != 1 {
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

	steps := []struct {
		level int
		text  string
	}{
		{colors.LevelSummary, "one two"},
		{colors.LevelOutput, "one two three"},
	}
	for _, step := range steps {
		m.SetLevel(step.level) // zoom out with the block still expanded
		m.Repaint(80)
		if got := lolcat.StripTags(m.PaintedText()); strings.Contains(got, "Reasoning") {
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

// TestUpsertReasoning_FollowsTheZoomLadder pins that a live block is gated by
// the zoom level exactly as a resumed one is: the level decides whether the
// item paints at all, expansion decides whether its text does.
func TestUpsertReasoning_FollowsTheZoomLadder(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.UpsertReasoning("live-reason-1", "LIVE-REASONING-BODY")

	for _, level := range []int{colors.LevelOutput, colors.LevelSummary} {
		m.SetLevel(level)
		m.Repaint(80)
		if got := lolcat.StripTags(m.PaintedText()); strings.Contains(got, "Reasoning") {
			t.Fatalf("level %d painted the live reasoning block: %q", level, got)
		}
	}

	m.SetLevel(colors.LevelDetail)
	m.Repaint(80)
	// The label is a rainbow, one tag per rune, so the PaintedText assertion
	// strips tags: the reader sees the word, the row table holds the colouring.
	if got := lolcat.StripTags(m.PaintedText()); !strings.Contains(got, "Reasoning") {
		t.Fatalf("the detail level did not paint the live reasoning label: %q", got)
	}
	for _, level := range []int{colors.LevelDetail, colors.LevelFull, colors.LevelEverything} {
		m.SetLevel(level)
		m.ToggleAllReasoning()
		m.Repaint(80)
		if got := m.PaintedText(); !strings.Contains(got, "LIVE-REASONING-BODY") {
			t.Fatalf("level %d did not paint the expanded live text: %q", level, got)
		}
		m.ToggleAllReasoning() // collapse again for the next rung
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
	// reasoning.
	resumed := NewModel(&th)
	resumed.Append(ReasoningItem(reasoning.New("history-reason-0", phaseText, 0, &th)))

	for _, m := range []*Model{live, resumed} {
		m.SetLevel(colors.LevelDetail)
		m.ToggleAllReasoning() // compare the expanded section: all of the content
		m.Repaint(80)
	}
	if got := live.PaintedText(); !strings.Contains(got, phaseText) {
		t.Fatalf("the fixture must paint the reasoning body; painted %q", got)
	}
	if got, want := live.PaintedText(), resumed.PaintedText(); got != want {
		t.Fatalf("live and resumed blocks painted differently:\nlive=%q\nresumed=%q", got, want)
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

		// Zoom out and let the repaint re-wrap the window — which no longer
		// contains the block.
		m.SetLevel(colors.LevelSummary)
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
