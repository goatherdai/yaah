package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// TestPromptInputContentRowFollowsTheme pins the prompt input's content row
// to the theme's surround at the RENDER level: the placeholder and text
// styles used to carry a StyleDefault background (tcell.ColorDefault), which
// punched the terminal's own background — black on most terminals — straight
// through the input's single content row regardless of the theme. The
// placeholder foreground follows the theme's Dim, not the hardcoded
// ColorGray (ANSI 8, bright black). Both the empty (placeholder) and typed
// (text style) rows must paint the surround everywhere.
func TestPromptInputContentRowFollowsTheme(t *testing.T) {
	// buildUI assigns tview.Styles.PrimitiveBackgroundColor at construction;
	// restore it so that mutation cannot leak into other tests.
	saved := tview.Styles.PrimitiveBackgroundColor
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

	th := colors.NewDarkTheme()
	th.SurroundBg = "#404050"
	th.SurroundFg = "#ffffff"
	th.ConversationBg = "#000000"
	th.InputBorder = "#ff00ff"
	th.Dim = "#8080ff"

	ui := newApp("test", th)

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	screen.SetSize(120, 40)

	surround := th.SurroundColor()
	if surround == tcell.ColorDefault {
		t.Fatal("fixture: surround resolved to the terminal default; the theme is not distinctive")
	}

	draw := func() {
		screen.Clear()
		ui.Root.Draw(screen)
	}

	assertRow := func(wantBg tcell.Color) {
		t.Helper()
		x, y, w, h := ui.prompt.GetInnerRect()
		for row := y; row < y+h; row++ {
			for col := x; col < x+w; col++ {
				_, style, _ := screen.Get(col, row)
				_, bg, _ := style.Decompose()
				if bg != wantBg {
					t.Fatalf("input cell (%d,%d) background = %v, want the surround %v: the row must follow the theme, not the terminal default", col, row, bg, wantBg)
				}
			}
		}
	}

	t.Run("placeholder row sits on the surround", func(t *testing.T) {
		draw()
		assertRow(surround)
		x, y, _, _ := ui.prompt.GetInnerRect()
		str, style, _ := screen.Get(x, y)
		fg, _, _ := style.Decompose()
		if str != "❯" {
			t.Fatalf("placeholder first cell = %q, want the ❯ glyph", str)
		}
		if fg != tcell.GetColor(th.Dim) {
			t.Errorf("placeholder foreground = %v, want the theme's Dim %v", fg, tcell.GetColor(th.Dim))
		}
	})

	t.Run("typed text row sits on the surround", func(t *testing.T) {
		ui.Input.SetText("hello", true)
		draw()
		assertRow(surround)
		x, y, _, _ := ui.prompt.GetInnerRect()
		str, style, _ := screen.Get(x, y)
		fg, _, _ := style.Decompose()
		if str != "h" {
			t.Fatalf("typed text first cell = %q, want 'h'", str)
		}
		if fg != th.SurroundFgColor() {
			t.Errorf("typed text foreground = %v, want the surround_fg %v", fg, th.SurroundFgColor())
		}
	})
}
