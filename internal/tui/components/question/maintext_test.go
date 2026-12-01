package question

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// paintedFG draws p onto a simulation screen and returns the foreground of the
// first cell of the row spelling text. Cell-level on purpose: tview v0.42.0
// exposes no getter for a List's main text colour, and the defect (labels
// invisible on a light surround) only exists in painted cells.
func paintedFG(t *testing.T, p tview.Primitive, text string) (tcell.Color, bool) {
	t.Helper()
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	const w, h = 80, 24
	sim.SetSize(w, h)
	p.SetRect(0, 0, w, h)
	p.Draw(sim)
	sim.Show()
	cells, cw, ch := sim.GetContents()
	for y := 0; y < ch; y++ {
		row := make([]rune, 0, cw)
		for x := 0; x < cw; x++ {
			if runes := cells[y*cw+x].Runes; len(runes) > 0 {
				row = append(row, runes[0])
			} else {
				row = append(row, ' ')
			}
		}
		if col := strings.Index(string(row), text); col >= 0 {
			fg, _, _ := cells[y*cw+col].Style.Decompose()
			return fg, true
		}
	}
	return tcell.ColorDefault, false
}

// TestShow_MainTextComesFromTheCaller pins the option labels to the foreground
// the caller resolved (Theme.SurroundFgColor) rather than the hardcoded white
// that vanished on a light surround. The second option is asserted: the first
// is selected, and the selected colours are deliberately fixed.
func TestShow_MainTextComesFromTheCaller(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()
	want := tcell.GetColor("#00ff00")
	opts := []struct{ Label, Description string }{
		{Label: "Alpha", Description: "first"},
		{Label: "Beta", Description: "second"},
	}
	Show(app, pages, "Header", "Which one?", opts, false, nil, want)

	fg, ok := paintedFG(t, pages.GetPage(ModalPageName), "Beta")
	if !ok {
		t.Fatalf("the second option was not painted")
	}
	if fg != want {
		t.Errorf("option foreground = %v, want the caller's %v", fg, want)
	}
}
