package tui

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/tui/components/command"
)

// zoom_test.go — the app-level zoom ladder surface: the :zoom command, the
// Ctrl+G/Ctrl+N accelerators, the level indicator (the info pane's "Zoom:"
// key/value row, and nowhere else), scroll anchoring across a level change, and
// the dead-knob guard.
//
// The dead-knob guard is what the retired :verbose knob earned (yaah-ukqp):
// App.verbose was written by a palette command and read by nothing, so ":verbose"
// toggled state that no render path consulted — a command that looks live and
// does nothing. TestZoomCommand_ChangesPaintedOutput pins the replacement to the
// opposite behaviour at the painted-output level: the command must change what
// the user sees, not just what a field holds.

// TestZoomCommand_Ladder pins the argument grammar: in/out step and clamp,
// 0..3 jump, anything else is refused with a usage message and NOT consumed
// (HandleCommand returns false so the typed text stays editable). Rung 4 was
// retired (yaah-fhot), so ":zoom 4" is now one of the refusals.
func TestZoomCommand_Ladder(t *testing.T) {
	ui := gateApp()
	if got := ui.ZoomLevel(); got != colors.DefaultLevel {
		t.Fatalf("a fresh session starts at level %d, want the default %d", got, colors.DefaultLevel)
	}

	t.Run("steps in and out", func(t *testing.T) {
		if !ui.HandleCommand(command.CmdZoom, "in") {
			t.Fatal(":zoom in was not consumed")
		}
		if got, want := ui.ZoomLevel(), colors.LevelDetail; got != want {
			t.Fatalf("after :zoom in level = %d, want %d", got, want)
		}
		if !ui.HandleCommand(command.CmdZoom, "out") {
			t.Fatal(":zoom out was not consumed")
		}
		if got, want := ui.ZoomLevel(), colors.LevelSummary; got != want {
			t.Fatalf("after :zoom out level = %d, want %d", got, want)
		}
	})

	t.Run("jumps to an absolute level", func(t *testing.T) {
		for _, level := range []int{0, 3, 2, 1} {
			if !ui.HandleCommand(command.CmdZoom, string(rune('0'+level))) {
				t.Fatalf(":zoom %d was not consumed", level)
			}
			if got := ui.ZoomLevel(); got != level {
				t.Fatalf(":zoom %d left level %d", level, got)
			}
		}
	})

	t.Run("clamps at the bottom", func(t *testing.T) {
		ui.HandleCommand(command.CmdZoom, "0")
		ui.HandleCommand(command.CmdZoom, "out")
		if got := ui.ZoomLevel(); got != colors.LevelOutput {
			t.Fatalf("zooming out past the bottom left level %d, want %d", got, colors.LevelOutput)
		}
		if !strings.Contains(ui.ephemeralMsg, "already at the least detailed level") {
			t.Errorf("clamped zoom-out said %q, want it to report the bottom rung", ui.ephemeralMsg)
		}
	})

	t.Run("clamps at the top", func(t *testing.T) {
		ui.HandleCommand(command.CmdZoom, "3")
		ui.HandleCommand(command.CmdZoom, "in")
		if got := ui.ZoomLevel(); got != colors.MaxLevel {
			t.Fatalf("zooming in past the top left level %d, want %d", got, colors.MaxLevel)
		}
		if !strings.Contains(ui.ephemeralMsg, "already at the most detailed level") {
			t.Errorf("clamped zoom-in said %q, want it to report the top rung", ui.ephemeralMsg)
		}
	})

	t.Run("bare reports the level", func(t *testing.T) {
		ui.HandleCommand(command.CmdZoom, "0")
		if !ui.HandleCommand(command.CmdZoom, "") {
			t.Fatal("a bare :zoom should be consumed (it reports, it does not fail)")
		}
		if !strings.Contains(ui.ephemeralMsg, "zoom 0 output") {
			t.Errorf("bare :zoom said %q, want the current level", ui.ephemeralMsg)
		}
	})

	t.Run("numeric no-op reports the level", func(t *testing.T) {
		ui.HandleCommand(command.CmdZoom, "1")
		ui.HandleCommand(command.CmdZoom, "1")
		if !strings.Contains(ui.ephemeralMsg, "already at zoom 1 summary") {
			t.Errorf("a numeric no-op said %q, want it to report the level it is already at", ui.ephemeralMsg)
		}
	})

	t.Run("refuses an invalid argument", func(t *testing.T) {
		before := ui.ZoomLevel()
		if ui.HandleCommand(command.CmdZoom, "9") {
			t.Error(":zoom 9 was consumed, want a refusal that keeps the text for editing")
		}
		if got := ui.ZoomLevel(); got != before {
			t.Errorf(":zoom 9 changed the level %d -> %d", before, got)
		}
		if !strings.Contains(ui.ephemeralMsg, "usage: :zoom in|out|0..3") {
			t.Errorf(":zoom 9 said %q, want the usage message", ui.ephemeralMsg)
		}
		if ui.HandleCommand(command.CmdZoom, "lots") {
			t.Error(":zoom lots was consumed, want a refusal")
		}
		// The retired rung is an out-of-range number, not a level: the ladder
		// stops at "full" (yaah-fhot), and reaching it would leave the session
		// on a rung the info pane cannot name.
		if ui.HandleCommand(command.CmdZoom, "4") {
			t.Error(":zoom 4 was consumed; rung 4 is retired")
		}
		if got := ui.ZoomLevel(); got != before {
			t.Errorf(":zoom 4 changed the level %d -> %d", before, got)
		}
	})
}

// TestZoomKeys_StepTheLadder pins the accelerators: Ctrl+G in, Ctrl+N out,
// each consumed by the capture so the composer never sees them.
func TestZoomKeys_StepTheLadder(t *testing.T) {
	ui := gateApp()
	if ev := ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlG, 0, tcell.ModNone)); ev != nil {
		t.Error("Ctrl+G was not consumed by the zoom-in binding")
	}
	if got, want := ui.ZoomLevel(), colors.LevelDetail; got != want {
		t.Fatalf("Ctrl+G left level %d, want %d", got, want)
	}
	if ev := ui.globalInputCapture(tcell.NewEventKey(tcell.KeyCtrlN, 0, tcell.ModNone)); ev != nil {
		t.Error("Ctrl+N was not consumed by the zoom-out binding")
	}
	if got, want := ui.ZoomLevel(), colors.LevelSummary; got != want {
		t.Fatalf("Ctrl+N left level %d, want %d", got, want)
	}
}

// TestZoomKeys_LeaveEditorChordsAlone pins the review-r2 regression: Ctrl+E
// (TextArea end-of-line) and Ctrl+Y (TextArea redo) must NOT be consumed by
// the global capture — the zoom ladder moved to Ctrl+G/Ctrl+N precisely
// because stealing editor chords from the composer is a real editing loss
// (tview's textarea.go binds both). A future binding that takes them again
// fails here.
func TestZoomKeys_LeaveEditorChordsAlone(t *testing.T) {
	ui := gateApp()
	for _, key := range []tcell.Key{tcell.KeyCtrlE, tcell.KeyCtrlY} {
		if ev := ui.globalInputCapture(tcell.NewEventKey(key, 0, tcell.ModNone)); ev == nil {
			t.Errorf("global capture consumed %v — it belongs to the composer's TextArea (end-of-line / redo)", key)
		}
	}
	if got := ui.ZoomLevel(); got != colors.DefaultLevel {
		t.Errorf("editor chords changed the zoom level to %d", got)
	}
}

// TestZoomCommand_ChangesPaintedOutput is the dead-knob guard: the command's
// effect must reach the screen. At the summary level a settled tool block is
// one line and its result body paints nowhere; at the full level the same
// session paints the body. A command that only flipped a field would fail here.
func TestZoomCommand_ChangesPaintedOutput(t *testing.T) {
	ui, paint := newPaintedUI(t)
	ui.appendMessage("run the renderer check")
	ui.addAssistantResponse("The renderer is fine.")
	ui.AddToolStart("z1", "bash", `{"command":"check"}`)
	ui.AddToolEnd("z1", "bash · check", "RESULT-BODY-ONLY-EXPANDED", 0)
	ui.refreshMessages()
	paint()

	summary := strings.Join(paint(), "\n")
	if strings.Contains(summary, "RESULT-BODY-ONLY-EXPANDED") {
		t.Fatalf("the summary level painted the tool result body")
	}
	if !strings.Contains(summary, "bash") {
		t.Fatalf("the summary level dropped the tool block's one-line row")
	}

	ui.HandleCommand(command.CmdZoom, "3")
	full := strings.Join(paint(), "\n")
	if !strings.Contains(full, "RESULT-BODY-ONLY-EXPANDED") {
		t.Fatalf(":zoom 3 did not paint the tool result: the level never reached the renderers (dead knob)")
	}

	ui.HandleCommand(command.CmdZoom, "0")
	output := strings.Join(paint(), "\n")
	if strings.Contains(output, "bash") || strings.Contains(output, "RESULT-BODY-ONLY-EXPANDED") {
		t.Fatalf(":zoom 0 still painted the tool block:\n%s", output)
	}
	if !strings.Contains(output, "The renderer is fine.") {
		t.Fatalf(":zoom 0 dropped the model text it is supposed to keep:\n%s", output)
	}
}

// TestZoomLevel_InfoPaneRowNamesTheLevel is the indicator's dead-knob guard,
// asserted on PAINTED CELLS: the info pane's "Zoom:" row is the ladder's ONLY
// indicator (yaah-p4p5), so every level must reach that row, and no other
// surface may name the level. The retired activity-row tag is the regression
// this shape replaced — a level change that leaves the row alone is a knob that
// does nothing, whichever field still reports it.
//
// The activity line is kept BUSY for the walk, so the "no indicator there"
// assertion lands on a live label with room to append to, not on a blank row
// that would pass for the wrong reason.
func TestZoomLevel_InfoPaneRowNamesTheLevel(t *testing.T) {
	ui, paint := newPaintedUI(t)
	ui.appendMessage("check the indicator")
	ui.addAssistantResponse("The level is a key/value row in the info pane.")
	ui.activityLine.SetState(activity.Tool, "bash")
	ui.refreshMessages()

	// Level 0 first, then up the rungs: every step is a real change, so no step
	// is a no-op that leaves a stale "already at ..." report on the status line.
	for _, tc := range []struct{ arg, want string }{
		{"0", "Zoom: 0 output"},
		{"1", "Zoom: 1 summary"},
		{"2", "Zoom: 2 detail"},
		{"3", "Zoom: 3 full"},
	} {
		if !ui.HandleCommand(command.CmdZoom, tc.arg) {
			t.Fatalf(":zoom %s was not consumed", tc.arg)
		}
		rows := paint()
		painted := strings.Join(rows, "\n")
		if !strings.Contains(painted, tc.want) {
			t.Fatalf(":zoom %s did not paint %q in the info pane (dead knob):\n%s", tc.arg, tc.want, painted)
		}
		if n := strings.Count(painted, "Zoom:"); n != 1 {
			t.Errorf(":zoom %s named the level %d times, want exactly the one info-pane row:\n%s", tc.arg, n, painted)
		}
		if got := activityRowText(t, ui, rows); strings.Contains(strings.ToLower(got), "zoom") {
			t.Errorf(":zoom %s painted the level on the ACTIVITY row, which must carry no indicator: %q", tc.arg, got)
		}
	}
}

// activityRowText reassembles the painted ACTIVITY row alone — the rect the App
// laid out for it — so an assertion about what the line does or does not carry
// cannot be satisfied (or defeated) by text painted elsewhere on the screen.
func activityRowText(t *testing.T, ui *App, rows []string) string {
	t.Helper()
	x, y, w, h := ui.activityLine.GetRect()
	if w <= 0 || h <= 0 {
		t.Fatalf("the activity row was not laid out by the App: rect %dx%d", w, h)
	}
	var b strings.Builder
	for row := y; row < y+h && row < len(rows); row++ {
		line := []rune(rows[row])
		if x >= len(line) {
			continue
		}
		b.WriteString(string(line[x:min(x+w, len(line))]))
	}
	return b.String()
}

// TestZoomScrollAnchoring pins what a level change does to the viewport: in
// follow mode it stays at the live tail, and when the reader has scrolled up
// the ITEM at the top of the view stays at the top (its row number cannot, the
// re-wrap invalidates it).
//
// The fixture is a session-scale log so the painted window is genuinely
// windowed: on a tiny log the rebuild re-windows between levels and the item
// owning a fixed row number changes for reasons that have nothing to do with
// anchoring. The anchor row is likewise taken INSIDE the painted items, not at
// the seam.
func TestZoomScrollAnchoring(t *testing.T) {
	ui := gateApp()
	setupSim(t, ui)
	growSession(t, ui, 60)
	ui.refreshMessages()

	// Each subtest starts from a known state: follow mode at the default
	// level. Without the reset, SetScrolled(true) leaks forward and the
	// subtests silently measure each other's leftovers.
	reset := func() {
		ui.tr.SetScrolled(false)
		ui.setZoomLevel(colors.DefaultLevel)
		ui.refreshMessages()
	}

	// shrinkCandidate finds an item that spans >2 rows at full and collapses
	// to ONE row at summary — a tool block, since markdown/prompt wrapping is
	// level-independent. Leaves the model at FULL. Item indices are stable
	// across levels, so the scan runs at summary and verifies at full.
	shrinkCandidate := func() (int, int) {
		ui.setZoomLevel(colors.LevelSummary)
		var cands []int
		seen := make(map[int]bool)
		for row := 0; row < len(ui.tr.Rows()); row++ {
			i, ok := ui.tr.ItemAtRow(row)
			if !ok || seen[i] {
				continue
			}
			seen[i] = true
			if _, n, _ := ui.tr.ItemSpan(i); n == 1 {
				cands = append(cands, i)
			}
		}
		ui.setZoomLevel(colors.LevelFull)
		for _, i := range cands {
			if r, n, ok := ui.tr.ItemSpan(i); ok && n > 2 {
				return i, r
			}
		}
		t.Fatal("no item shrinks from >2 rows to 1 across full->summary; the fixture must exercise the clamp")
		return -1, -1
	}

	t.Run("follow mode stays at the tail", func(t *testing.T) {
		reset()
		if ui.tr.UserScrolled() {
			t.Fatal("the app should be in follow mode before the zoom")
		}
		if !ui.setZoomLevel(colors.LevelFull) {
			t.Fatalf("setZoomLevel(%d) reported no change from %d", colors.LevelFull, ui.ZoomLevel())
		}
		if !ui.tr.UserScrolled() && !ui.pane.AtBottom() {
			t.Errorf("a level change in follow mode left the viewport off the tail (offset %d)", ui.pane.Offset())
		}
	})

	t.Run("scrolled up keeps the top item", func(t *testing.T) {
		reset()
		// Anchor at full detail, then zoom out: the direction that shrinks
		// every item, which is what makes a stale row offset overshoot.
		ui.setZoomLevel(colors.LevelFull)
		ui.tr.SetScrolled(true)

		rows := len(ui.tr.Rows())
		topRow := -1
		for row := rows / 2; row < rows && row >= 0; row++ {
			if _, ok := ui.tr.ItemAtRow(row); ok {
				topRow = row
				break
			}
		}
		if topRow < 0 {
			t.Fatalf("no item owns any row around %d of %d painted rows", rows/2, rows)
		}
		ui.pane.ScrollTo(topRow)
		topRow = ui.pane.Offset()

		topItem, ok := ui.tr.ItemAtRow(topRow)
		if !ok {
			t.Fatalf("no item owns the top row %d", topRow)
		}
		itemRow, itemRows, _ := ui.tr.ItemSpan(topItem)
		sub := topRow - itemRow
		if sub < 0 || sub >= itemRows {
			t.Fatalf("offset %d is not inside item %d's rows [%d,%d)", topRow, topItem, itemRow, itemRow+itemRows)
		}

		ui.setZoomLevel(colors.LevelSummary)

		gotItem, ok := ui.tr.ItemAtRow(ui.pane.Offset())
		if !ok {
			t.Fatalf("no item owns the top row after the level change (offset %d)", ui.pane.Offset())
		}
		if gotItem != topItem {
			t.Fatalf("level change moved the top of the view from item %d to item %d (offset %d)",
				topItem, gotItem, ui.pane.Offset())
		}
		newRow, newRows, _ := ui.tr.ItemSpan(gotItem)
		if newRows <= 0 {
			t.Fatalf("anchored item %d paints no rows at the new level", gotItem)
		}
		if got, want := ui.pane.Offset()-newRow, min(sub, newRows-1); got != want {
			t.Errorf("anchored offset inside item = %d, want the clamped %d (span %d rows)", got, want, newRows)
		}
	})

	t.Run("anchored row is clamped into a shortened item", func(t *testing.T) {
		reset()
		// Deterministically exercise the clamp: the candidate collapses to
		// one row, so the captured sub-offset 2 MUST be clamped to 0. Without
		// the clamp the anchor lands two rows into the NEXT item.
		cand, itemRow := shrinkCandidate()
		ui.tr.SetScrolled(true)
		ui.pane.ScrollTo(itemRow + 2)

		ui.setZoomLevel(colors.LevelSummary)

		newRow, newRows, ok := ui.tr.ItemSpan(cand)
		if !ok || newRows != 1 {
			t.Fatalf("candidate item %d spans %d rows at summary (ok=%v), want the collapsed single row", cand, newRows, ok)
		}
		gotItem, ok := ui.tr.ItemAtRow(ui.pane.Offset())
		if !ok {
			t.Fatalf("no item owns the top row after the clamp (offset %d)", ui.pane.Offset())
		}
		if gotItem != cand {
			t.Fatalf("unclamped anchor overshot into item %d, want the anchored item %d", gotItem, cand)
		}
		if got := ui.pane.Offset(); got != newRow {
			t.Fatalf("clamped offset = %d, want the item's only row %d (sub-offset 2 into a 1-row span)", got, newRow)
		}
	})

	t.Run("suppressed anchor holds the reader's row", func(t *testing.T) {
		reset()
		// The fallback branch: the anchored tool block paints NOTHING at the
		// output level. The reader's raw row is held rather than yanked to
		// the tail (tview clamps a row past the shrunken buffer).
		cand, itemRow := shrinkCandidate()
		anchorRow := itemRow + 1
		ui.tr.SetScrolled(true)
		ui.pane.ScrollTo(anchorRow)

		ui.setZoomLevel(colors.LevelOutput)

		if _, rows, ok := ui.tr.ItemSpan(cand); ok && rows != 0 {
			t.Fatalf("the anchored tool block still paints %d rows at output; the fixture must hit the suppressed fallback", rows)
		}
		if total := len(ui.tr.Rows()); anchorRow < total {
			if off := ui.pane.Offset(); off != anchorRow {
				t.Fatalf("suppressed-anchor fallback moved the reader: offset %d, want held row %d", off, anchorRow)
			}
		} else if !ui.pane.AtBottom() {
			t.Fatalf("a held row past the shrunken buffer should clamp to the end (offset %d, %d rows)", ui.pane.Offset(), total)
		}
	})
}
