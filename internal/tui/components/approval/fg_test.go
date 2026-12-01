package approval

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

// TestShow_LabelsAndHeaderUseCallerColors pins the modal's two tag roles at
// the painted-cell level: the "Tool:"/"Args:" labels take the caller's fg
// (Theme.SurroundFgColor) and the header takes the caller's accent (the
// yellow role). Both used to be hardcoded — [white] labels that vanished on a
// light surround and a [yellow] header, which is ANSI yellow on every theme.
func TestShow_LabelsAndHeaderUseCallerColors(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()
	// Hex fixtures: the tag is spelled from the colour's CSS value, so a
	// palette name would compare a palette index against a painted RGB cell.
	fgWant, accentWant := tcell.GetColor("#00ff00"), tcell.GetColor("#808000")
	Show(app, pages, "bash", "git diff", nil, tcell.ColorDefault, fgWant, accentWant)

	page := pages.GetPage(ModalPageName)
	if page == nil {
		t.Fatalf("page %q not found", ModalPageName)
	}
	for _, tc := range []struct {
		name string
		text string
		want tcell.Color
	}{
		{"label", "Tool:", fgWant},
		{"header", "Approve tool call?", accentWant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := paintedFG(t, page, tc.text)
			if !ok {
				t.Fatalf("%q was not painted", tc.text)
			}
			if got != tc.want {
				t.Errorf("%q foreground = %v, want the caller's %v", tc.text, got, tc.want)
			}
		})
	}
}

// TestShow_NoColorRendersPlainText pins the opt-out: with tcell.ColorDefault
// for both colours (what NO_COLOR resolves them to) the label carries no style
// tag at all, so it renders in the modal's own default foreground instead of a
// pinned colour over the terminal's own.
func TestShow_NoColorRendersPlainText(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()
	Show(app, pages, "bash", "git diff", nil, tcell.ColorDefault, tcell.ColorDefault, tcell.ColorDefault)

	got, ok := paintedFG(t, pages.GetPage(ModalPageName), "Tool:")
	if !ok {
		t.Fatalf("the label was not painted")
	}
	// Untagged text takes the widget's default foreground — which is what
	// NO_COLOR leaves alone — rather than a colour of the modal's choosing.
	if got != tview.Styles.PrimaryTextColor {
		t.Errorf("label foreground = %v, want the widget default %v (untagged)", got, tview.Styles.PrimaryTextColor)
	}
}
