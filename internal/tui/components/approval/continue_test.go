package approval

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// paintedText draws p onto a simulation screen and returns the whole painted
// text, so a test can assert on the modal's rendered wording (yaah-ob9p).
func paintedText(t *testing.T, p tview.Primitive) string {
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
	var b strings.Builder
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			if runes := cells[y*cw+x].Runes; len(runes) > 0 {
				b.WriteRune(runes[0])
			} else {
				b.WriteRune(' ')
			}
		}
		b.WriteRune('\n')
	}
	return b.String()
}

// TestShowContinue_ContinueWording pins the continue prompt's wording: it is
// not a tool call, so it must read "Continue run?" with Continue/Stop buttons
// and a Continue/Stop instruction — never the approval tool-call language
// ("Approve tool call?", "Tool:/Args:", "Enter: Approve Esc: Deny") that
// ShowContinue used to inherit from the approval component (yaah-ob9p).
func TestShowContinue_ContinueWording(t *testing.T) {
	app := tview.NewApplication()
	pages := tview.NewPages()
	ShowContinue(app, pages, "The agent reached the iteration limit (5). Continue?",
		nil, tcell.ColorDefault, tcell.ColorDefault)

	page := pages.GetPage(ModalPageName)
	if page == nil {
		t.Fatalf("page %q not found", ModalPageName)
	}
	text := paintedText(t, page)
	for _, want := range []string{"Continue run?", "iteration limit (5)", "Enter: Continue", "Esc: Stop", "Continue", "Stop"} {
		if !strings.Contains(text, want) {
			t.Errorf("continue modal missing %q\npainted:\n%s", want, text)
		}
	}
	// "Yes"/"No"/"Approve" must be absent too: "Continue"/"Stop" also occur
	// in the instruction line, so their presence alone would not catch a
	// regression that kept the old Yes/No buttons or the " Approve " title
	// (Robin round 1, yaah-ob9p).
	for _, absent := range []string{"Approve tool call?", "Tool:", "Args:", "Enter: Approve", "Esc: Deny", "Yes", "No", "Approve"} {
		if strings.Contains(text, absent) {
			t.Errorf("continue modal still shows approval wording %q\npainted:\n%s", absent, text)
		}
	}
}

// TestShowContinue_DecisionMapping pins Continue→true and Stop→false: the
// shared core decides on the positive button label, so the continue buttons
// must map exactly as the approval Yes/No do (yaah-ob9p).
func TestShowContinue_DecisionMapping(t *testing.T) {
	for _, tc := range []struct {
		name   string
		button int
		want   bool
	}{
		{"continue is yes", 0, true},
		{"stop is no", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := tview.NewApplication()
			pages := tview.NewPages()
			got := make(chan bool, 1)
			ShowContinue(app, pages, "keep going?", func(yes bool) { got <- yes },
				tcell.ColorDefault, tcell.ColorDefault)
			page := pages.GetPage(ModalPageName)
			modal := page.(*tview.Modal)
			// Focus the target button and activate it with Enter, as a user
			// tabbing to it and pressing Enter would.
			modal.SetFocus(tc.button)
			modal.Focus(func(tview.Primitive) {})
			modal.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
			select {
			case yes := <-got:
				if yes != tc.want {
					t.Fatalf("button %d answered %v, want %v", tc.button, yes, tc.want)
				}
			default:
				t.Fatalf("button %d did not answer", tc.button)
			}
			if pages.HasPage(ModalPageName) {
				t.Fatalf("modal not dismissed after answering")
			}
		})
	}
}
