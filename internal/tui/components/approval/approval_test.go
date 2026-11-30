package approval

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestShow_BackgroundFollowsSurround pins the modal to the surround the caller
// passed in. Two ambient globals are seeded loud because two wrong answers are
// otherwise indistinguishable from the right one: tview's NewModal pins a
// fresh modal to Styles.ContrastBackgroundColor, and the code this replaces
// punched tcell.ColorDefault (a hole of terminal background) straight through
// the grey. The border and title are what delineate the modal, not a
// contrasting fill.
func TestShow_BackgroundFollowsSurround(t *testing.T) {
	// Loud ambient globals, restored afterwards: tview pins a fresh modal's
	// Box (and frame) to Styles.ContrastBackgroundColor and the picker-era
	// code read the primitive background — either one leaked in here would
	// satisfy nothing, so both are seeded loud.
	savedPrim, savedContrast := tview.Styles.PrimitiveBackgroundColor, tview.Styles.ContrastBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	tview.Styles.ContrastBackgroundColor = tcell.ColorDarkOliveGreen
	t.Cleanup(func() {
		tview.Styles.PrimitiveBackgroundColor = savedPrim
		tview.Styles.ContrastBackgroundColor = savedContrast
	})
	want := tcell.ColorGreen

	app := tview.NewApplication()
	pages := tview.NewPages()
	Show(app, pages, "bash", "git diff", nil, want, tcell.ColorDefault, tcell.ColorDefault)

	page := pages.GetPage(modalPageName)
	if page == nil {
		t.Fatalf("page %q not found", modalPageName)
	}
	modal, ok := page.(*tview.Modal)
	if !ok {
		t.Fatalf("page primitive = %T, want *tview.Modal", page)
	}
	if bg := modal.GetBackgroundColor(); bg != want {
		t.Errorf("modal box background = %v, want the caller's surround %v", bg, want)
	}
}
