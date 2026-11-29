package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestSurroundBgIsThemedGrey pins the surround seam: buildUI publishes the
// theme's surround to tview's primitive background BEFORE the chrome is
// built — tview captures that global at construction, so a later assignment
// would only reach primitives created afterwards — and the activity line,
// which used to paint ANSI black by hand, follows the same color.
func TestSurroundBgIsThemedGrey(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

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
// seam below the body paints the surround. A construction-time capture that
// ran before buildUI's surround assignment would leave these cells black.
func TestSurroundBlendsIntoChrome(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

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
	if r, _, bg := cell(px+5, py+ph-1); r != '▀' || bg != surround {
		t.Errorf("bottom edge cell = %q bg %v, want ▀ on the surround", r, bg)
	}
	if _, _, bg := cell(px+5, py+ph/2); bg != fill {
		t.Errorf("conversation interior background = %v, want the conversation fill %v", bg, fill)
	}
	if _, _, bg := cell(px+5, py+ph); bg != surround {
		t.Errorf("seam row below the conversation background = %v, want the surround %v", bg, surround)
	}
}
