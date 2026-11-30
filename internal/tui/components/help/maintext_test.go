package help

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/components/command"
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

// TestShow_LabelsUseCallerForeground pins both label families — the keybinding
// labels and the derived command lines — to the foreground the caller passed
// (Theme.SurroundFgColor). They were [white] tags before, invisible on a light
// surround; the [yellow] headers and [dim] descriptions are deliberately
// unchanged.
func TestShow_LabelsUseCallerForeground(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()
	want := tcell.GetColor("#00ff00")
	Show(app, pages,
		[]Binding{{Label: "Ctrl+Q", HelpText: "quit the app"}},
		command.DefaultEntries(), want, nil)

	page := pages.GetPage(modalPageName)
	if page == nil {
		t.Fatalf("page %q not found", modalPageName)
	}
	for _, text := range []string{"Ctrl+Q", ":help"} {
		t.Run(text, func(t *testing.T) {
			got, ok := paintedFG(t, page, text)
			if !ok {
				t.Fatalf("%q was not painted", text)
			}
			if got != want {
				t.Errorf("%q foreground = %v, want the caller's %v", text, got, want)
			}
		})
	}
}
