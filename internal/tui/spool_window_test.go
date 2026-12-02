package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/types"
)

// spool_window_test.go pins the round-1 review fixes for Stage D1 (yaah-zstk):
//
//   - FIX 1 (window correctness): a spilled block that scrolls OUT of the
//     painted window must still paint its full result when backfill or a
//     search-reveal brings it back into the window. Before the fix the load ran
//     over the STALE painted range (backfill) or did not run at all (reveal).
//
//   - FIX 2 (settlement gate): while the reader is on a BOUNDED window, a burst
//     of tools settling at the tail must NOT read every off-screen spill; they
//     stay pending until the window paints them. A settlement at the live tail
//     must still read.
//
// Every visible assertion is on PAINTED CELLS; the pending assertions query the
// block's spill state, which is the exact acceptance condition "not loaded".

// spilledWithHeadMarker writes the pair the engine produces for an over-cap
// result: a short published head, and the FULL output in a spill file whose
// FIRST line is a marker that exists nowhere in the published text — so seeing
// it painted is proof the file was read.
func spilledWithHeadMarker(t *testing.T, root, name, marker string) (published, spillPath string) {
	t.Helper()
	var full strings.Builder
	full.WriteString(marker + " begins the untruncated output\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&full, "spool body line %03d %s\n", i, strings.Repeat("d", 120))
	}
	published = "the published head kept under the cap\n" +
		"...[output truncated — full output at the spill. To read portions, use the read tool]..."
	spillPath = writeSpoolFile(t, root, name, full.String())
	return published, spillPath
}

// fillTranscript appends n multi-row plain messages so the transcript's item
// count drives the window well past WindowItems. Runs on the UI loop and
// repaints once.
func fillTranscript(t *testing.T, ui *App, n int) {
	t.Helper()
	onUI(t, ui, func() {
		for i := 0; i < n; i++ {
			ui.appendMessage(strings.Repeat("filler line for the window budget\n", 3) +
				fmt.Sprintf("filler %03d", i))
		}
		ui.refreshMessages()
	})
}

// windowStartOf reads the model's window start on the UI loop.
func windowStartOf(t *testing.T, ui *App) int {
	t.Helper()
	var ws int
	onUI(t, ui, func() { ws = ui.tr.WindowStart() })
	return ws
}

// blockPending reports whether the block carrying key still has an unread
// spill, read on the UI loop.
func blockPending(t *testing.T, ui *App, key string) bool {
	t.Helper()
	var pending bool
	onUI(t, ui, func() {
		if _, ok := ui.tr.PendingToolSpill(key); ok {
			pending = true
		}
	})
	return pending
}

// backfillToWindowStart backfills at the seam until the painted window starts
// at want (or the seam is exhausted), leaving the viewport at the top so the
// oldest loaded row is painted.
func backfillToWindowStart(t *testing.T, ui *App, want int) {
	t.Helper()
	onUI(t, ui, func() {
		ui.tr.SetScrolled(true)
		for i := 0; i < 128 && ui.tr.WindowStart() > want; i++ {
			ui.pane.ScrollToBeginning()
			ui.maybeBackfillAtSeam()
		}
		ui.pane.ScrollToBeginning()
	})
}

// endToolKey is endTool with an explicit key/ordinal, so a test can settle more
// than one spilled block (endTool is fixed to run1.1/1).
func endToolKey(t *testing.T, ui *App, key string, id int64, name, result, spillPath string) {
	t.Helper()
	args := fmt.Sprintf(`{"command":%q}`, name)
	ui.HandleEvent(&agent.ToolStartEvent{Key: key, ID: id, Name: name, Args: args})
	ui.HandleEvent(&agent.ToolEndEvent{
		Key: key, ID: id, Name: name, Args: args,
		Result: result, Outcome: types.ToolOutcomeOK,
		Truncated: spillPath != "", ResultBytes: len(result),
		SpillPath: spillPath,
	})
	onUI(t, ui, func() {})
}

// TestLevelFour_BackfillLoadsASpilledBlockEnteringTheWindow is FIX 1(a): a
// spilled block settled BELOW the top level, then scrolled out of the window,
// stays pending through the zoom; backfilling up to it must load and paint its
// full result. Before the fix the backfill load read the stale painted range
// and missed the very block the backfill just restored.
func TestLevelFour_BackfillLoadsASpilledBlockEnteringTheWindow(t *testing.T) {
	root := t.TempDir()
	published, spillPath := spilledWithHeadMarker(t, root, "1-tool.txt", "SPOOL-HEAD-MARKER-ONE")

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	// Settle below the top rung so the spill is left unread.
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelFull) })
	endTool(t, ui, "bash", published, spillPath)
	// Push the spilled block (item 0) out of the trailing window.
	fillTranscript(t, ui, 200)
	// Zoom to the top rung: window-scoped, so the out-of-window spill stays
	// pending.
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	if ws := windowStartOf(t, ui); ws == 0 {
		t.Fatalf("the spilled block was not pushed out of the window (windowStart=%d)", ws)
	}
	if !blockPending(t, ui, "run1.1") {
		t.Fatal("an out-of-window spill was read at the zoom (the window gate leaked)")
	}

	// Backfill to the seam above the spilled block.
	backfillToWindowStart(t, ui, 0)

	if pending := blockPending(t, ui, "run1.1"); pending {
		t.Fatal("the spilled block is still pending after backfill painted it")
	}
	painted := spoolPaint(t, ui, sim, 40)
	if !strings.Contains(painted, "SPOOL-HEAD-MARKER-ONE") {
		t.Fatalf("backfill to the spilled block did not paint its full result:\n%s", painted)
	}
}

// TestLevelFour_SearchRevealLoadsASpilledBlock is FIX 1(b): a search-reveal of
// an out-of-window spilled block must load and paint its full result. Before the
// fix revealItem had no load hook, so a searched-to spill stayed truncated.
func TestLevelFour_SearchRevealLoadsASpilledBlock(t *testing.T) {
	root := t.TempDir()
	published, spillPath := spilledWithHeadMarker(t, root, "1-tool.txt", "SPOOL-HEAD-MARKER-TWO")
	// A unique needle in the published body so search finds this block.
	published = "NEEDLE-IN-THE-PUBLISHED-HEAD\n" + published

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelFull) })
	endTool(t, ui, "bash", published, spillPath)
	fillTranscript(t, ui, 200)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	if ws := windowStartOf(t, ui); ws == 0 {
		t.Fatalf("the spilled block was not pushed out of the window (windowStart=%d)", ws)
	}
	if !blockPending(t, ui, "run1.1") {
		t.Fatal("an out-of-window spill was read at the zoom (the window gate leaked)")
	}

	onUI(t, ui, func() { ui.searchMessages("NEEDLE-IN-THE-PUBLISHED-HEAD") })

	if blockPending(t, ui, "run1.1") {
		t.Fatal("the searched-to spilled block is still pending (reveal has no load hook)")
	}
	painted := spoolPaint(t, ui, sim, 40)
	if !strings.Contains(painted, "SPOOL-HEAD-MARKER-TWO") {
		t.Fatalf("search-reveal did not paint the full spool:\n%s", painted)
	}
}

// TestLevelFour_ScrolledSettlementDefersTheRead is FIX 2: while the reader is on
// a bounded window (a reveal that does not reach the tail), tools settling at
// the tail are off-screen and must stay pending instead of reading their spills
// on the UI goroutine. Revealing one resolves it. Before the fix every
// settlement read regardless of window membership.
func TestLevelFour_ScrolledSettlementDefersTheRead(t *testing.T) {
	root := t.TempDir()
	pubA, spillA := spilledWithHeadMarker(t, root, "a-tool.txt", "SPOOL-A-HEAD")
	pubB, spillB := spilledWithHeadMarker(t, root, "b-tool.txt", "SPOOL-B-HEAD")
	// Give A a unique needle so a later reveal can target it.
	pubA = "NEEDLE-FOR-TOOL-A\n" + pubA

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	fillTranscript(t, ui, 200)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })

	// Reveal an EARLY item so the window is BOUNDED and excludes the tail: this
	// is the "reader scrolled up" state whose settlements must not be read.
	onUI(t, ui, func() { ui.revealItem(0) })
	if we := windowEndOf(t, ui); we < 0 {
		t.Fatalf("the reveal window is unbounded (windowEnd=%d); it must exclude the tail for this test", we)
	}

	// A burst of two spilled tools settles at the tail while the bounded window
	// stays.
	endToolKey(t, ui, "tail.a", 1, "bash", pubA, spillA)
	endToolKey(t, ui, "tail.b", 2, "bash", pubB, spillB)

	for _, k := range []string{"tail.a", "tail.b"} {
		if !blockPending(t, ui, k) {
			t.Fatalf("a settlement off the bounded window was read (%s is not pending)", k)
		}
	}

	// Revealing one reaches it and resolves its spill.
	onUI(t, ui, func() { ui.searchMessages("NEEDLE-FOR-TOOL-A") })
	if blockPending(t, ui, "tail.a") {
		t.Fatal("the revealed deferred block is still pending")
	}
	painted := spoolPaint(t, ui, sim, 40)
	if !strings.Contains(painted, "SPOOL-A-HEAD") {
		t.Fatalf("reveal did not paint the deferred full result:\n%s", painted)
	}
}

// TestLevelFour_LiveTailSettlementStillLoads guards the other side of FIX 2: a
// settlement at the live tail must still read its spill — the gate must never
// defer the content the reader is actually looking at.
func TestLevelFour_LiveTailSettlementStillLoads(t *testing.T) {
	root := t.TempDir()
	published, spillPath := spilledWithHeadMarker(t, root, "1-tool.txt", "SPOOL-LIVE-HEAD")

	ui, _ := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	endTool(t, ui, "bash", published, spillPath)

	if blockPending(t, ui, "run1.1") {
		t.Fatal("a live-tail settlement left its spill unread (the window gate over-deferred)")
	}
}

// windowEndOf reads the model's window end on the UI loop (-1 means "to the
// tail").
func windowEndOf(t *testing.T, ui *App) int {
	t.Helper()
	var we int
	onUI(t, ui, func() { we = ui.tr.WindowEnd() })
	return we
}
