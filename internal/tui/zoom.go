package tui

// zoom.go — the transcript zoom ladder's app-level surface: the level state
// (the render truth lives on transcript.Model), the level change with its
// repaint and scroll anchoring, the :zoom command, the Ctrl+G/Ctrl+N
// accelerators, and the persistence of a change (DriverHooks.OnZoom).
//
// The ladder a reader can walk is 0 output / 1 summary / 2 detail / 3 full
// (colors.MaxLevel). Rung 4 "everything" was retired by yaah-fhot; its
// full-result spool reader is still in the tree, dormant, keystoned on a level
// no user action reaches. This file is therefore the boundary that matters: the
// user-facing paths below clamp to colors.MaxLevel, so the retired rung cannot
// be reached by ctrl+g, :zoom in, or a persisted ui.zoom, while
// App.setZoomLevel — the internal change path — hands the model whatever it
// was given and lets transcript.Model.SetLevel apply the render bound.
//
// The level survives a restart: every successful change is handed to the driver
// to write back as ui.zoom, and App.SeedZoomLevel seeds the next session with
// the value read at startup.
//
// The level is a DEFAULT for how much of each item renders; the per-block
// toggles (Ctrl+T, Ctrl+R, Ctrl+O) stay manual overrides layered on top of it,
// with two deliberate limits: a manual EXPAND wins at any level that paints
// the block, but LevelFull forces every tool block expanded (Ctrl+T cannot
// collapse one there), and the output level suppresses tool and reasoning items
// outright — no toggle reveals what the output level hides. Reasoning is gated
// in two steps as it always was (yaah-u8pf): the summary rung paints each
// phase's one-line header, the detail rung its body, and Ctrl+R unfolds a single
// block at any rung. A tri-state override that wins in both directions is a
// follow-up bead under yaah-74ff.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/goatherdai/yaah/internal/tui/colors"
)

// ZoomLevel reports the transcript's current zoom level (see the
// colors.Level* ladder).
func (t *App) ZoomLevel() int { return t.tr.Level() }

// SeedZoomLevel seeds the level the session STARTS at — the persisted ui.zoom,
// resolved by the driver. Must be called before Run().
//
// It is the READ side of persistence, deliberately named apart from
// setZoomLevel (the full change path): the two differ by more than a case, and a
// one-character case difference hid that for a review round — this one
// persists nothing, repaints nothing and re-anchors nothing, because nothing is
// on screen yet.
//
// It writes the transcript model and REBUILDS the info pane's text, exactly as
// the history seed does, so the first frame names the level the user left the
// session at instead of the default. The rebuild is text, not a draw: nothing
// is laid out yet, and SetLevel's full-dirty flag makes the first Repaint build
// the window at this level.
//
// It deliberately does NOT persist — this is the startup READ side, and writing
// back the value that was just read would turn every launch into a config
// write. Persistence belongs to setZoomLevel, i.e. to changes the user makes.
func (t *App) SeedZoomLevel(level int) {
	// The ladder's bound, not the render model's: this is a user-facing read of
	// a persisted preference, so a ui.zoom of 4 written by an older build (or
	// hand-edited) opens at the top NAMED rung instead of the retired one.
	if !t.tr.SetLevel(colors.ClampLevel(level)) {
		return
	}
	t.renderInfoPane()
}

// setZoomLevel applies level n, reporting whether it changed. It must run on
// the UI goroutine.
//
// n is NOT clamped to the ladder here: transcript.Model.SetLevel applies the
// render bound (0..MaxRenderLevel), which includes the retired everything rung
// so the dormant spool reader and its tests stay exercisable (yaah-fhot). The
// clamp a reader feels lives one level up, in the entry points — zoomBy,
// zoomCommand and SeedZoomLevel all fold through colors.ClampLevel first — so
// every path the user drives stops at "full" while this internal setter can
// still be handed the dormant rung by a test.
//
// The repaint is scheduled here rather than by the caller because only the app
// owns the two things a level change must not lose: the follow mode, and — when
// the reader has scrolled up — the item at the top of the viewport. The
// re-wrap moves every row below it, so the viewport is re-anchored on that
// ITEM's identity (not its row number, which the re-wrap invalidates), and the
// reader lands on the same content they were reading. In follow mode the
// repaint re-snaps to the live tail as usual.
func (t *App) setZoomLevel(n int) bool {
	if !t.tr.SetLevel(n) {
		return false
	}
	level := t.tr.Level()
	// Resolve the spooled full results the new level paints BEFORE the repaint,
	// so the frame that lands is already complete rather than showing truncated
	// bodies for one refresh. Window-scoped (transcript.PendingToolSpills), so a
	// level change stays O(window); a block outside the window is resolved when
	// it is painted again.
	if level >= colors.LevelEverything {
		t.loadWindowToolSpills()
	}
	// Capture the anchor before the repaint rewrites the row table.
	anchorRow := t.pane.Offset()
	anchorItem, anchorSub, anchored := -1, 0, false
	if t.tr.UserScrolled() {
		if i, ok := t.tr.ItemAtRow(anchorRow); ok {
			if row, ok := t.tr.ItemRow(i); ok {
				anchorItem, anchorSub, anchored = i, anchorRow-row, true
			}
		}
	}

	// The level's only indicator is the info pane's "Zoom:" row, so the pane
	// is rebuilt with the transcript: it is the surface that has to agree with
	// what the next frame paints, and renderInfoPane reads the level straight
	// from the model rather than a copy. The rebuild is one string; the draw is
	// still the caller's (persistZoom blits it before the write).
	t.renderInfoPane()
	t.refreshMessages()

	if anchored {
		// The anchored item is re-entered at the same line of itself, but the
		// re-wrap changes how tall it is: zooming out can shorten it below the
		// captured offset, and an unclamped offset would land inside the NEXT
		// item — the reader would be shown different content while the anchor
		// claimed to hold. Clamp into the span the item has now.
		if row, rows, ok := t.tr.ItemSpan(anchorItem); ok && rows > 0 {
			t.pane.ScrollTo(row + min(anchorSub, rows-1))
		} else {
			// The anchored item no longer paints at this level (output and
			// summary hide tool and reasoning rows). Hold the reader's row
			// instead of yanking them to the tail: the content around it still
			// changed less than a jump would.
			t.pane.ScrollTo(anchorRow)
		}
	}

	// Persistence runs AFTER the repaint, and the repaint is blitted before the
	// write is attempted (see persistZoom). The write is synchronous and reaches
	// the disk (temp file, fsync, rename), so doing it first put the filesystem
	// between the keypress and the paint — on a slow disk every zoom step waited
	// on an fsync before the transcript moved. The reporting order is unchanged:
	// a failed save still lands on this change's status line.
	t.persistZoom(level)
	return true
}

// zoomBy steps the ladder by delta, discarding the "did it change" report (the
// key accelerators have nowhere to put it).
func (t *App) zoomBy(delta int) { t.zoomStep(delta) }

// zoomStep is the ONE step path: delta applied to the current level, clamped to
// the LADDER's bounds. Both the key accelerators and :zoom in|out go through it,
// which is what keeps the clamp from being re-derived (and forgotten) at each
// call site — the retired rung must be unreachable by every user step, not just
// by the one that happens to be tested. Stepping up from "full" is a no-op that
// reports false, so the caller can say "already at the most detailed level".
func (t *App) zoomStep(delta int) bool {
	return t.setZoomLevel(colors.ClampLevel(t.tr.Level() + delta))
}

// persistZoom hands a successful level change to the driver's OnZoom sink,
// which writes ui.zoom into the config file.
//
// The write is synchronous on the UI goroutine on purpose. It happens at most
// once per user keypress, it is a few kilobytes, and doing it inline is what
// keeps the level, the report of a failed write, and the next launch in one
// order. A failure never undoes the level — the session keeps what the user
// asked for — and lands on the status line rather than in an error the TUI has
// nowhere to put.
//
// The frame carrying the new level is BLITTED before the write, by ForceDraw.
// refreshMessages (setZoomLevel) has rebuilt the model's rows by now, but tview
// paints only once per handled event and that draw runs AFTER this callback
// returns, so "repaint first" was not yet "painted first": the temp file, its
// fsync and the rename still sat between the keypress and the visible change.
// ForceDraw moves that frame earlier rather than adding a frame class — it is
// the draw the loop was going to perform anyway, pulled forward on a rare,
// user-initiated keypress (the AC2 throttle governs render storms, not this).
// tview documents it safe during direct event handling and queued updates, the
// two ways a level change arrives (the global input capture, and a queued
// :zoom), and before Run it is a no-op because there is no screen to blit.
func (t *App) persistZoom(level int) {
	if t.Hooks.OnZoom == nil {
		return
	}
	t.App.ForceDraw()
	if err := t.Hooks.OnZoom(level); err != nil {
		t.SetEphemeral(zoomStatus(level) + " — not saved: " + err.Error())
	}
}

// zoomCommand implements :zoom. It reports whether it consumed the input, the
// HandleCommand convention: a refusal (unparseable level) returns false so the
// typed text stays in the composer for editing.
func (t *App) zoomCommand(arg string) bool {
	switch arg = strings.ToLower(strings.TrimSpace(arg)); arg {
	case "":
		t.SetEphemeral(zoomStatus(t.tr.Level()) + " — usage: " + ":zoom in|out|0..3")
		return true
	case "in":
		if !t.zoomStep(1) {
			t.SetEphemeral("already at the most detailed level — " + zoomStatus(t.tr.Level()))
		}
		return true
	case "out":
		if !t.zoomStep(-1) {
			t.SetEphemeral("already at the least detailed level — " + zoomStatus(t.tr.Level()))
		}
		return true
	}
	n, err := strconv.Atoi(arg)
	// MaxLevel, not MaxRenderLevel: the numeric form takes what the ladder
	// names, so ":zoom 4" is refused (leaving the typed text editable) rather
	// than landing the session on a rung the UI does not offer. The refusal
	// shape matches the pre-yaah-fhot one for any other out-of-range number.
	if err != nil || n < colors.LevelOutput || n > colors.MaxLevel {
		t.SetEphemeral("usage: :zoom in|out|0..3")
		return false
	}
	if !t.setZoomLevel(n) {
		t.SetEphemeral("already at " + zoomStatus(n))
	}
	return true
}

// zoomStatus renders the level for the :zoom command's own feedback (the
// refusals and the failed-save report), without the dim tag (SetEphemeral
// supplies it): "zoom 2 detail". It is command echo, not the ladder's
// indicator — that is the info pane's "Zoom:" key/value row, which is the only
// surface that always names the current level.
func zoomStatus(level int) string {
	return fmt.Sprintf("zoom %d %s", level, colors.LevelName(level))
}
