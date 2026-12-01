package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/workflowpicker"
	"github.com/rivo/tview"
)

// The overlays take their colours from the caller (yaah-mug9): modals.go
// resolves them from the theme and passes them POSITIONALLY to the component
// Show calls, and they are all tcell.Color — so a transposition at a call site
// compiles, and every component unit test stays green, because those tests
// pass their colours explicitly and never see modals.go. These tests close
// that gap at the assembly level: each surface is opened through the App
// method the production code calls, drawn onto a simulation screen, and its
// painted cells checked against the role the argument was meant to carry.
// Opening a component's Show with hand-passed colours would re-create the gap
// rather than test it.

// callerColorTheme is the hostile fixture: the surround background, the
// surround foreground and the tasks-pane accent are pairwise distinct, so a
// call site that swaps any two of them cannot leave a painted cell looking
// right. Hex values, not palette names: the accent has to belong to no other
// role, and a palette index would compare against whatever the terminal maps
// it to.
func callerColorTheme() colors.Theme {
	th := colors.NewDarkTheme()
	th.SurroundBg = "#101010"
	th.SurroundFg = "#00ff00"
	th.TasksPaneBorder = "#ff0000"
	return th
}

const (
	overlayWidth  = 100
	overlayHeight = 30
)

// paintedGrid is a simulation-screen snapshot: the cells an overlay actually
// put on the screen, which is the only place these colour roles exist (tview
// v0.42.0 exposes no getter for a List's main text colour or a Modal's frame
// colour).
type paintedGrid struct {
	cells []tcell.SimCell
	w, h  int
}

// paintOverlay draws the App's whole page stack — the chrome and whatever
// overlay is on top of it — and returns the painted grid. The App's own Pages
// are drawn, so the overlay is exercised in place rather than in isolation.
func paintOverlay(t *testing.T, ui *App) paintedGrid {
	t.Helper()
	sim := newPaneSim(t, overlayWidth, overlayHeight)
	ui.Pages.SetRect(0, 0, overlayWidth, overlayHeight)
	ui.Pages.Draw(sim)
	sim.Show()
	cells, w, h := sim.GetContents()
	return paintedGrid{cells: cells, w: w, h: h}
}

// at returns the rune and the decomposed colours of one cell.
func (g paintedGrid) at(x, y int) (rune, tcell.Color, tcell.Color) {
	c := g.cells[y*g.w+x]
	var r rune
	if len(c.Runes) > 0 {
		r = c.Runes[0]
	}
	fg, bg, _ := c.Style.Decompose()
	return r, fg, bg
}

// find locates the first cell of the first row spelling text.
func (g paintedGrid) find(text string) (x, y int, ok bool) {
	want := []rune(text)
	for row := 0; row < g.h; row++ {
		for col := 0; col+len(want) <= g.w; col++ {
			matched := true
			for i, r := range want {
				if got, _, _ := g.at(col+i, row); got != r {
					matched = false
					break
				}
			}
			if matched {
				return col, row, true
			}
		}
	}
	return 0, 0, false
}

// wantFG asserts that the first cell of text carries want as its foreground.
func (g paintedGrid) wantFG(t *testing.T, text string, want tcell.Color, role string) {
	t.Helper()
	x, y, ok := g.find(text)
	if !ok {
		t.Fatalf("%q was not painted", text)
	}
	if _, fg, _ := g.at(x, y); fg != want {
		t.Errorf("%q foreground = %v, want the %s %v", text, fg, role, want)
	}
}

// wantBG asserts that the first cell of text carries want as its background.
func (g paintedGrid) wantBG(t *testing.T, text string, want tcell.Color, role string) {
	t.Helper()
	x, y, ok := g.find(text)
	if !ok {
		t.Fatalf("%q was not painted", text)
	}
	if _, _, bg := g.at(x, y); bg != want {
		t.Errorf("%q background = %v, want the %s %v", text, bg, role, want)
	}
}

// frontInputField returns the filter field of the overlay on top of the page
// stack. It is found by walking the layout the App's call path built, not by
// constructing one: typing into it is what a user does, and it is the only
// surface the pickers' bg argument reaches.
func frontInputField(t *testing.T, pages *tview.Pages) *tview.InputField {
	t.Helper()
	_, front := pages.GetFrontPage()
	if front == nil {
		t.Fatalf("no overlay page on top of the stack")
	}
	if field := findInputField(front); field != nil {
		return field
	}
	t.Fatalf("no input field in the overlay (%T)", front)
	return nil
}

func findInputField(p tview.Primitive) *tview.InputField {
	switch v := p.(type) {
	case *tview.InputField:
		return v
	case *tview.Flex:
		for i := 0; i < v.GetItemCount(); i++ {
			if field := findInputField(v.GetItem(i)); field != nil {
				return field
			}
		}
	}
	return nil
}

// TestModalOverlaysUseCallerResolvedColors opens every overlay modals.go
// resolves colours for and pins the painted role each argument carries:
// surround foreground for untagged text, surround background for the chrome
// fill, and the tasks-pane accent for the approval header. A transposition at
// any one of those call sites fails at least one assertion here.
func TestModalOverlaysUseCallerResolvedColors(t *testing.T) {
	clearThemeEnv(t)
	// newApp is the production constructor: buildUI writes the process-wide
	// tview.Styles globals to this test's hostile theme. Restore them so a
	// later test under -shuffle=on cannot inherit the fixture (PR #586
	// review, LOW; the same convention as fg_test.go).
	savedStyles := tview.Styles
	t.Cleanup(func() { tview.Styles = savedStyles })

	t.Run("model picker", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		// Two entries: the first is selected, and the selected colours are
		// deliberately fixed (a dark-cyan bar readable in both variants), so
		// the unselected second one is the assertion.
		ui.ShowModelPicker([]string{"alpha/one", "beta/two"}, nil, nil)
		paintOverlay(t, ui).wantFG(t, "beta/two", ui.Theme.SurroundFgColor(), "surround fg")

		// The filter field is the only surface the caller's bg reaches. An
		// EMPTY field is masked: tview draws the placeholder with a text view
		// whose own background (ContrastBackgroundColor) covers the whole
		// field row, so the field background is only observable once the
		// field has text.
		field := frontInputField(t, ui.Pages)
		field.SetText("xyz") // matches no model, so "xyz" appears only here
		grid := paintOverlay(t, ui)
		grid.wantBG(t, "xyz", ui.Theme.SurroundColor(), "surround bg")
		grid.wantFG(t, "xyz", ui.Theme.SurroundFgColor(), "surround fg")
	})

	t.Run("workflow picker", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		ui.ShowWorkflowPicker([]workflowpicker.Entry{
			{Name: "wf-alpha", Path: "/p/wf-alpha.yaml"},
			{Name: "wf-beta", Path: "/p/wf-beta.yaml"},
		}, nil)
		paintOverlay(t, ui).wantFG(t, "wf-beta", ui.Theme.SurroundFgColor(), "surround fg")

		field := frontInputField(t, ui.Pages)
		field.SetText("xyz")
		grid := paintOverlay(t, ui)
		grid.wantBG(t, "xyz", ui.Theme.SurroundColor(), "surround bg")
		grid.wantFG(t, "xyz", ui.Theme.SurroundFgColor(), "surround fg")
	})

	t.Run("agent picker", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		ui.ShowAgentPicker(
			[]string{"alpha", "beta"},
			map[string]string{"alpha": "first", "beta": "second"},
			nil)
		paintOverlay(t, ui).wantFG(t, "beta", ui.Theme.SurroundFgColor(), "surround fg")
	})

	t.Run("command palette", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		ui.showCommandList() // the Ctrl+P path
		// The first entry ("help"/"quit") is selected; assert a later one.
		paintOverlay(t, ui).wantFG(t, "compact", ui.Theme.SurroundFgColor(), "surround fg")
	})

	t.Run("question", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		ui.ShowQuestion("Pick one", "Which?", []struct{ Label, Description string }{
			{"alpha", "first"},
			{"beta", "second"},
		}, false, nil)
		paintOverlay(t, ui).wantFG(t, "beta", ui.Theme.SurroundFgColor(), "surround fg")
	})

	t.Run("help", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		ui.ShowHelp()
		// The keybinding labels share the caller-resolved foreground. The
		// derived command lines take the same argument but sit below the
		// overlay's 3/5-height viewport, so they are pinned at the component
		// level instead (components/help/maintext_test.go).
		grid := paintOverlay(t, ui)
		grid.wantFG(t, "Ctrl+C", ui.Theme.SurroundFgColor(), "surround fg")
		grid.wantFG(t, "Ctrl+P", ui.Theme.SurroundFgColor(), "surround fg")
	})

	t.Run("approval", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		// ShowApprovalFn stays nil so the real modal is built, not the
		// driver override.
		ui.ShowApproval("bash", "git diff", nil)
		grid := paintOverlay(t, ui)
		grid.wantFG(t, "Tool:", ui.Theme.SurroundFgColor(), "surround fg")
		grid.wantFG(t, "Args:", ui.Theme.SurroundFgColor(), "surround fg")
		// The literal fixture accent, not ui.accentColor(): comparing the
		// header against the function under test would follow a change to the
		// accent's source instead of pinning it.
		grid.wantFG(t, "Approve tool call?", tcell.GetColor("#ff0000"), "tasks-pane accent")

		// The modal's own fill is the caller's bg: the blank padding row
		// above the header is drawn by the frame the bg argument sets.
		x, y, ok := grid.find("Approve tool call?")
		if !ok {
			t.Fatalf("the approval header was not painted")
		}
		if y == 0 {
			t.Fatalf("the approval header is on the first row: no padding row above it to probe")
		}
		if r, _, _ := grid.at(x, y-1); r != ' ' {
			t.Fatalf("cell above the header = %q, want blank padding", string(r))
		}
		if _, _, bg := grid.at(x, y-1); bg != ui.Theme.SurroundColor() {
			t.Errorf("approval fill = %v, want the surround bg %v", bg, ui.Theme.SurroundColor())
		}
	})
}

// TestAccentColorFollowsTasksPaneBorder pins the accent the modals take
// directly, not only through a painted cell: the tasks-pane border normally,
// and the terminal default under NO_COLOR, which the modals render untagged
// rather than pinning a colour over the terminal's own.
func TestAccentColorFollowsTasksPaneBorder(t *testing.T) {
	t.Run("tasks pane border", func(t *testing.T) {
		ui := newApp("test", callerColorTheme())
		if got, want := ui.accentColor(), tcell.GetColor("#ff0000"); got != want {
			t.Errorf("accentColor() = %v, want the tasks-pane border %v", got, want)
		}
	})

	t.Run("no color leaves the terminal alone", func(t *testing.T) {
		th := callerColorTheme()
		th.NoColor = true
		ui := newApp("test", th)
		if got := ui.accentColor(); got != tcell.ColorDefault {
			t.Errorf("accentColor() = %v, want the terminal default under NO_COLOR", got)
		}
	})
}

// TestShowContinue_AppRendersContinueWording pins the App-level isContinue
// dispatch (yaah-ob9p, Robin round 2): the component test calls
// approval.ShowContinue directly and the expiry test only checks the shared
// page opens/closes, so neither would catch a regression that made
// App.ShowContinue call approval.Show again. This opens the prompt through the
// production App method (ShowApprovalFn nil, so the real modal is built) and
// asserts the painted wording is continue-specific, not the approval tool-call
// language. Distinctive phrases only — the whole chrome is painted too, so
// short substrings like "Yes"/"No" are pinned at the component level instead.
func TestShowContinue_AppRendersContinueWording(t *testing.T) {
	clearThemeEnv(t)
	savedStyles := tview.Styles
	t.Cleanup(func() { tview.Styles = savedStyles })

	ui := newApp("test", callerColorTheme())
	ui.ShowContinue(5, nil)
	grid := paintOverlay(t, ui)

	// "reached" stands in for the message body: the full phrase wraps across
	// modal rows, so a single-row find would miss it.
	for _, want := range []string{"Continue run?", "Enter: Continue", "Esc: Stop", "reached"} {
		if _, _, ok := grid.find(want); !ok {
			t.Errorf("continue prompt missing %q", want)
		}
	}
	for _, absent := range []string{"Approve tool call?", "Tool:", "Args:", "Enter: Approve", "Esc: Deny"} {
		if _, _, ok := grid.find(absent); ok {
			t.Errorf("continue prompt still renders approval wording %q", absent)
		}
	}
	// The header takes the tasks-pane accent through the assembly, as the
	// approval header does — a literal fixture, not ui.accentColor().
	grid.wantFG(t, "Continue run?", tcell.GetColor("#ff0000"), "tasks-pane accent")
}
