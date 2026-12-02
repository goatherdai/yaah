package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/goatherdai/yaah/internal/types"
)

// spool_l4_test.go is the top zoom level's end-to-end gate (yaah-zstk, Stage D1
// of yaah-74ff): a tool result the engine cut must paint IN FULL at level 4,
// read from the spill file the end event named.
//
// Level 4 is DORMANT since yaah-fhot: the retired rung is gone from the ladder,
// so no user action reaches it, but the reader it drives is still in the tree
// and still has to work when something asks for it. These tests drive it through
// the model seam — App.setZoomLevel, which hands the level to
// transcript.Model.SetLevel and lets the RENDER bound
// (colors.ClampRenderLevel) accept the retired rung — rather than through any
// user-facing path, where colors.ClampLevel would fold 4 down to 3. That seam
// is deliberate: it keeps the dormant code covered instead of letting it rot
// behind an unreachable clamp.
//
// The events exhaustive gate cannot cover this: it is per event TYPE, so adding
// a field to ToolEndEvent trips nothing and a published-but-never-honoured
// SpillPath would sail through every existing test — the dead-knob class this
// package has been bitten by twice. So the assertions here are PAINTED CELLS on
// a simulated screen, never the block's fields.

// newSpoolUI builds a queued app on a 120x40 simulated screen. Every model
// write and every paint runs on the UI loop through onUI, so the assertions do
// not race the drain consumer (yaah-aamw).
func newSpoolUI(t *testing.T) (*App, tcell.SimulationScreen) {
	t.Helper()
	ui := newQueuedApp(t)
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(120, 40)
	// Lay the root out and paint once BEFORE any assertion: the pane takes its
	// content width from the last draw, so a first paint after a level change
	// would otherwise wrap at a stale (zero) width and every painted comparison
	// would be measuring the layout settling rather than the level.
	onUI(t, ui, func() {
		ui.Root.SetRect(0, 0, 120, 40)
		ui.Root.Draw(sim)
		ui.refreshMessages()
		ui.Root.Draw(sim)
	})
	return ui, sim
}

// spoolPaint repaints and reads back the painted cells, all on the UI loop.
func spoolPaint(t *testing.T, ui *App, sim tcell.SimulationScreen, h int) string {
	t.Helper()
	var painted string
	onUI(t, ui, func() {
		ui.refreshMessages()
		ui.Root.Draw(sim)
		sim.Show()
		cells, w, _ := sim.GetContents()
		var b strings.Builder
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := y*w + x
				if i >= len(cells) || len(cells[i].Runes) == 0 {
					b.WriteRune(' ')
					continue
				}
				b.WriteRune(cells[i].Runes[0])
			}
			b.WriteByte('\n')
		}
		painted = b.String()
	})
	return painted
}

// spilledResult builds the pair the engine produces for an over-cap result: the
// published text (a head with the truncation notice) and the FULL output the
// spill file holds. The full text is >20 KiB, so it genuinely exceeds the
// loop's byte cap, and its last line carries a marker that exists NOWHERE in the
// published text — so painting it is proof the spool was read.
func spilledResult(t *testing.T, root string) (published, spillPath, tailMarker string) {
	t.Helper()
	const lines = 180
	tailMarker = "TAIL-ONLY-IN-THE-SPILL"
	var full strings.Builder
	for i := 0; i < lines; i++ {
		// The marker leads the LAST line: a row that is already full of filler
		// wraps the marker across two painted rows, and a substring assertion on
		// painted cells would then fail for a rendering that is entirely correct.
		text := fmt.Sprintf("line %03d of the output: %s", i, strings.Repeat("d", 140))
		if i == lines-1 {
			text = tailMarker + " " + text
		}
		full.WriteString(text)
		full.WriteByte('\n')
	}
	fullText := full.String()
	if len(fullText) <= 20*1024 {
		t.Fatalf("fixture is %d bytes, must exceed the loop's 20 KiB result cap", len(fullText))
	}
	head := fullText[:strings.LastIndex(fullText[:20*1024], "\n")]
	published = head + "\n...[output truncated at 180 lines / 26000 bytes" +
		" — full output at the spill file. To read portions, use the read tool]"
	spillPath = writeSpoolFile(t, root, "1-tool.txt", fullText)
	return published, spillPath, tailMarker
}

// endTool feeds one settled tool call through the real event path (proxy →
// transcript → render), which is what makes the assertion end-to-end rather
// than a direct model poke.
func endTool(t *testing.T, ui *App, name, result string, spillPath string) {
	t.Helper()
	args := fmt.Sprintf(`{"command":%q}`, name)
	ui.HandleEvent(&agent.ToolStartEvent{Key: "run1.1", ID: 1, Name: name, Args: args})
	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: name, Args: args,
		Result: result, Outcome: types.ToolOutcomeOK,
		Truncated: spillPath != "", ResultBytes: len(result),
		SpillPath: spillPath,
	})
	// The end's queued update is critical, so it is in the queue before this
	// barrier and the drain consumer runs it first.
	onUI(t, ui, func() {})
}

// TestLevelFour_PaintsTheSpilledFullResult is the primary dead-knob guard: the
// event carries the spill path, the proxy forwards it, the settlement stores it,
// and the top level READS it and paints the output the cap dropped.
func TestLevelFour_PaintsTheSpilledFullResult(t *testing.T) {
	root := t.TempDir()
	published, spillPath, tailMarker := spilledResult(t, root)

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	endTool(t, ui, "bash", published, spillPath)

	painted := spoolPaint(t, ui, sim, 40)
	if !strings.Contains(painted, tailMarker) {
		t.Fatalf("level 4 did not paint the spilled full result (%q absent):\n%s", tailMarker, painted)
	}
	if strings.Contains(painted, "output truncated") {
		t.Fatalf("level 4 painted the truncation notice alongside full content:\n%s", painted)
	}
}

// TestLevelFour_ZoomLoadsThePaintedWindow pins the second trigger: a block that
// settled below the top level carries its spill path unread, and the zoom to
// level 4 resolves it before the repaint, so the frame that lands is complete.
func TestLevelFour_ZoomLoadsThePaintedWindow(t *testing.T) {
	root := t.TempDir()
	published, spillPath, tailMarker := spilledResult(t, root)

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelFull) })
	endTool(t, ui, "bash", published, spillPath)

	l3 := spoolPaint(t, ui, sim, 40)
	if strings.Contains(l3, tailMarker) {
		t.Fatalf("level 3 painted the spilled tail — the spill was read below the top level:\n%s", l3)
	}
	if !strings.Contains(l3, "output truncated") {
		t.Fatalf("level 3 did not paint the published truncated result:\n%s", l3)
	}

	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	l4 := spoolPaint(t, ui, sim, 40)
	if !strings.Contains(l4, tailMarker) {
		t.Fatalf("zooming to level 4 did not load the window's spills (%q absent):\n%s", tailMarker, l4)
	}

	// And zooming back out restores the published result exactly: the loaded
	// content is level-gated, not a mutation of the block's result.
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelFull) })
	back := spoolPaint(t, ui, sim, 40)
	if strings.Contains(back, tailMarker) || !strings.Contains(back, "output truncated") {
		t.Fatalf("zooming out did not restore the published truncated result:\n%s", back)
	}
}

// TestLevelFour_NoSpoolPaintsLikeFull pins the degenerate case: without a spill
// there is nothing more to show, so the top rung must paint exactly what the
// full rung paints — a difference here would be invented content.
func TestLevelFour_NoSpoolPaintsLikeFull(t *testing.T) {
	ui, sim := newSpoolUI(t)
	const body = "a result that fit under the cap"
	endTool(t, ui, "read", body, "")

	// The whole screen cannot be compared: the activity row names the level, so
	// the two rungs differ there by design. What must not differ is the
	// CONVERSATION, so the transcript's painted rows are captured on the UI loop
	// next to the cells, and the cells still prove the body reached the screen.
	conversation := func(level int) (rows, screen string) {
		onUI(t, ui, func() { ui.setZoomLevel(level) })
		screen = spoolPaint(t, ui, sim, 40)
		onUI(t, ui, func() { rows = ui.tr.PaintedText() })
		return rows, screen
	}
	l3, l3Screen := conversation(colors.LevelFull)
	l4, l4Screen := conversation(colors.LevelEverything)

	if l3 != l4 {
		t.Fatalf("level 4 painted a different conversation from level 3 with no spill present:\nL3:\n%s\nL4:\n%s", l3, l4)
	}
	for name, screen := range map[string]string{"level 3": l3Screen, "level 4": l4Screen} {
		if !strings.Contains(screen, body) {
			t.Fatalf("%s did not paint the result body:\n%s", name, screen)
		}
	}
}

// TestLevelFour_MissingSpoolDegradesToTruncated pins the honest failure: the
// file is gone (cleaned up, another machine, a wiped cache), so the block keeps
// painting the published result and its notice. It must not paint an empty body
// and it must not retry per repaint.
func TestLevelFour_MissingSpoolDegradesToTruncated(t *testing.T) {
	root := t.TempDir()
	published, spillPath, tailMarker := spilledResult(t, root)
	if err := os.Remove(spillPath); err != nil {
		t.Fatalf("remove the spill fixture: %v", err)
	}

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	endTool(t, ui, "bash", published, spillPath)

	painted := spoolPaint(t, ui, sim, 40)
	if strings.Contains(painted, tailMarker) {
		t.Fatalf("a missing spill painted content that does not exist:\n%s", painted)
	}
	if !strings.Contains(painted, "output truncated") {
		t.Fatalf("a missing spill dropped the published result and its notice:\n%s", painted)
	}
	// A second repaint must not change the answer, and must not go looking
	// again: the block recorded the attempt.
	if again := spoolPaint(t, ui, sim, 40); again != painted {
		t.Fatalf("a repeat repaint changed a degraded block:\nfirst:\n%s\nsecond:\n%s", painted, again)
	}
}

// TestLevelFour_ForeignSpillPathRefused is the containment guard at the App
// level: the path on the event is untrusted, so a file outside the spill root
// is never opened. A leak here is an arbitrary file read driven by a tool
// result.
func TestLevelFour_ForeignSpillPathRefused(t *testing.T) {
	root := t.TempDir()
	published, _, _ := spilledResult(t, root)
	elsewhere := t.TempDir()
	secret := writeSpoolFile(t, elsewhere, "secret.txt", "SECRET-NOT-FOR-PAINTING")

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	endTool(t, ui, "bash", published, secret)

	painted := spoolPaint(t, ui, sim, 40)
	if strings.Contains(painted, "SECRET-NOT-FOR-PAINTING") {
		t.Fatalf("a spill path outside the spill root was read:\n%s", painted)
	}
	if !strings.Contains(painted, "output truncated") {
		t.Fatalf("after refusing a foreign path the block lost its published result:\n%s", painted)
	}
}

// TestLevelFour_ShowMoreMarkerStatesTheDrop pins the bounded view: a spool
// larger than the line budget paints a head and a marker naming what is left,
// in the same "… +N more" shape the args section uses. The marker is painted,
// not merely stored.
func TestLevelFour_ShowMoreMarkerStatesTheDrop(t *testing.T) {
	root := t.TempDir()
	var full strings.Builder
	const total = SpoolMaxLines + 60
	for i := 0; i < total; i++ {
		fmt.Fprintf(&full, "spooled line %03d of the oversized result\n", i)
	}
	spillPath := writeSpoolFile(t, root, "1-tool.txt", full.String())
	published := "spooled line 000 of the oversized result\n...[output truncated]..."

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	endTool(t, ui, "bash", published, spillPath)

	painted := spoolPaint(t, ui, sim, 40)
	if !strings.Contains(painted, "+60 more lines") {
		t.Fatalf("the line cap did not paint its show-more marker:\n%s", painted)
	}
	// The marker must NAME the spill file: renderExpanded REPLACES the published
	// result (whose notice named the path) with the spool lines, so without the
	// path here no painted row names the file the reader is told to read
	// (Robin round-1 Low on toolblock.go). A Windows temp path is long enough to
	// soft-wrap across several painted rows at the pane width, and the painted
	// screen interleaves pane-border glyphs between the wrapped fragments. Strip
	// whitespace and box-drawing runes so the path text is recovered contiguously:
	// a wrap inserts only layout artifacts (spaces, newlines, borders), never path
	// characters, and must not defeat the assertion.
	var clean strings.Builder
	for _, r := range painted {
		if unicode.IsSpace(r) || (r >= 0x2500 && r <= 0x257F) {
			continue
		}
		clean.WriteRune(r)
	}
	if !strings.Contains(painted, "full output at") || !strings.Contains(clean.String(), "1-tool.txt") {
		t.Fatalf("the show-more marker did not name the spill path:\n%s", painted)
	}
	// The block's rows stay inside the window budget: an item taller than the
	// window cannot be split, so an unbounded spool would defeat it.
	rows := 0
	onUI(t, ui, func() {
		if _, n, ok := ui.tr.ItemSpan(ui.tr.Len() - 1); ok {
			rows = n
		}
	})
	if rows <= 0 || rows >= transcript.WindowRows {
		t.Fatalf("the spooled item paints %d rows, want a bounded count under the %d-row window", rows, transcript.WindowRows)
	}
}

// TestLevelFour_RepaintDoesNoFileIO proves the read happens at INGESTION, not
// per frame: once the spool has been loaded the file is DELETED, and every
// later repaint still paints the full content. A render path that read the file
// would lose it (and pay disk latency in the measured span the render gate
// budgets).
func TestLevelFour_RepaintDoesNoFileIO(t *testing.T) {
	root := t.TempDir()
	published, spillPath, tailMarker := spilledResult(t, root)

	ui, sim := newSpoolUI(t)
	ui.SetSpillRoot(root)
	onUI(t, ui, func() { ui.setZoomLevel(colors.LevelEverything) })
	endTool(t, ui, "bash", published, spillPath)
	if painted := spoolPaint(t, ui, sim, 40); !strings.Contains(painted, tailMarker) {
		t.Fatalf("the spool was not loaded at settlement:\n%s", painted)
	}

	if err := os.Remove(spillPath); err != nil {
		t.Fatalf("remove the spill fixture: %v", err)
	}
	for i := 0; i < 3; i++ {
		painted := spoolPaint(t, ui, sim, 40)
		if !strings.Contains(painted, tailMarker) {
			t.Fatalf("repaint %d after deleting the spill lost the loaded content: the render path reads the file:\n%s", i, painted)
		}
		if strings.Contains(painted, "output truncated") {
			t.Fatalf("repaint %d reverted to the truncated result:\n%s", i, painted)
		}
	}
}
