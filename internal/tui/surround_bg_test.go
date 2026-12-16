package tui

import (
	"os"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// clearThemeEnv unsets the theme-detection environment for the test's
// duration: DetectTheme uses os.LookupEnv (presence, not value), so an
// ambient NO_COLOR — even set to an empty string — would resolve the
// surround to the terminal default and trip the grey assertions spuriously.
// Mirrors the pattern in colors/theme_test.go.
func clearThemeEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"NO_COLOR", "YAAH_THEME"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Cleanup(func() { os.Setenv(k, v) })
			os.Unsetenv(k)
		}
	}
}

// TestSurroundBgIsThemedGrey pins the surround seam: buildUI publishes the
// theme's surround to tview's primitive background BEFORE the chrome is
// built — tview captures that global at construction, so a later assignment
// would only reach primitives created afterwards — and the activity line,
// which used to paint ANSI black by hand, follows the same color.
func TestSurroundBgIsThemedGrey(t *testing.T) {
	// A loud ambient global, restored afterwards: tview snapshots the
	// primitive background at construction, so anything buildUI builds AFTER
	// its assignment captures this red instead of the surround. Without the
	// seed the assertion below would be satisfied by whatever the previous
	// test left behind (CI runs -shuffle=on), and moving the assignment to the
	// end of buildUI would pass.
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	clearThemeEnv(t)

	ui := New("test")
	want := ui.Theme.SurroundColor()
	if want == tcell.ColorDefault {
		t.Fatalf("default theme surround = %v; the default must be an explicit color", want)
	}
	if got := tview.Styles.PrimitiveBackgroundColor; got != want {
		t.Errorf("PrimitiveBackgroundColor = %v, want the theme surround %v", got, want)
	}
	if got := ui.activityLine.GetBackgroundColor(); got != want {
		t.Errorf("activity line background = %v, want the theme surround %v", got, want)
	}
	// The chrome buildUI built captured the surround, not the loud global
	// that was ambient when New ran: this pins the assignment's ORDER, which
	// the global assertion above cannot do on its own.
	if got := ui.body.GetBackgroundColor(); got != want {
		t.Errorf("body background = %v, want the theme surround %v (the assignment must run before the chrome is built)", got, want)
	}
	// The conversation keeps its own fill: the surround must not leak into
	// the pane (pane_bg_test pins that fill to true black).
	if got := ui.pane.GetBackgroundColor(); got == want {
		t.Errorf("pane background = %v; the surround must not become the conversation fill", got)
	}
}

// TestSurroundBlendsIntoChrome pins the seam at the painted-cell level: the
// pane's half-block padding bands carry the surround as their background (so
// the conversation's fill begins at mid-cell and the frame reads as an edge of
// the grey chrome), the interior stays the conversation fill, and the blank
// seam below the body paints the surround. The bottom band is the mirror
// image BY BACKGROUND, not by block: its fill is the cell background and the
// surround the ▄ block, so a terminal that draws the glyph a pixel short of
// the cell's top edge (Apple Terminal) cannot open a surround hairline
// between the last content row and the fill (owner report: a grey line just
// under the scrollbar). A construction-time capture that ran before
// buildUI's surround assignment would leave these cells black.
func TestSurroundBlendsIntoChrome(t *testing.T) {
	// Seeded loud and restored afterwards: the painted seam must come from
	// buildUI's assignment, not from a global some earlier test left at the
	// surround grey — otherwise moving that assignment to the END of buildUI
	// still paints grey (the chrome captured the leaked value) and the test
	// passes under its own mutant.
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	clearThemeEnv(t)

	ui := New("test")
	sim := newPaneSim(t, 120, 30)
	ui.Root.SetRect(0, 0, 120, 30)
	ui.Root.Draw(sim)
	sim.Show()

	surround := ui.Theme.SurroundColor()
	fill := ui.Theme.ConversationColor()
	cells, w, _ := sim.GetContents()
	cell := func(x, y int) (rune, tcell.Color, tcell.Color) {
		c := cells[y*w+x]
		var r rune
		if len(c.Runes) > 0 {
			r = c.Runes[0]
		}
		fg, bg, _ := c.Style.Decompose()
		return r, fg, bg
	}

	px, py, _, ph := ui.pane.GetRect()
	if r, fg, bg := cell(px+5, py); r != '▄' || fg != fill || bg != surround {
		t.Errorf("top edge cell = %q fg %v bg %v, want ▄ in the fill on the surround", r, fg, bg)
	}
	if r, fg, bg := cell(px+5, py+ph-1); r != '▄' || fg != surround || bg != fill {
		t.Errorf("bottom edge cell = %q fg %v bg %v, want ▄ in the surround on the fill: the fill must be the cell background at the band's top edge", r, fg, bg)
	}
	if _, _, bg := cell(px+5, py+ph/2); bg != fill {
		t.Errorf("conversation interior background = %v, want the conversation fill %v", bg, fill)
	}
	if _, _, bg := cell(px+5, py+ph); bg != surround {
		t.Errorf("seam row below the conversation background = %v, want the surround %v", bg, surround)
	}
}

// TestSurroundColorNoColorLeavesTerminalAlone pins the NO_COLOR opt-out: the
// repo's convention is that NO_COLOR leaves the terminal's own appearance
// alone (see the scrollbar colours in New and the tag helpers in Theme), so
// the surround must resolve to tcell.ColorDefault rather than imposing the
// grey. The conversation keeps its own fill — its colours are picked against
// black, and the pane is a surface, not chrome.
func TestSurroundColorNoColorLeavesTerminalAlone(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

	ui := New("test")
	if !ui.Theme.NoColor {
		t.Fatal("NO_COLOR=1 did not reach the theme")
	}
	if got := tview.Styles.PrimitiveBackgroundColor; got != tcell.ColorDefault {
		t.Errorf("PrimitiveBackgroundColor = %v, want the terminal default under NO_COLOR", got)
	}
	if got := ui.activityLine.GetBackgroundColor(); got != tcell.ColorDefault {
		t.Errorf("activity line background = %v, want the terminal default under NO_COLOR", got)
	}
	if got := ui.pane.GetBackgroundColor(); got != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black: the conversation is not chrome", got)
	}

	// Painted cells: the pane's edge band carries the surround, so it must
	// leave the terminal background alone too.
	sim := newPaneSim(t, 120, 30)
	ui.Root.SetRect(0, 0, 120, 30)
	ui.Root.Draw(sim)
	sim.Show()
	cells, w, _ := sim.GetContents()
	px, py, _, _ := ui.pane.GetRect()
	if _, bg, _ := cells[py*w+px+5].Style.Decompose(); bg != tcell.ColorDefault {
		t.Errorf("pane edge cell background = %v, want the terminal default under NO_COLOR", bg)
	}
}
