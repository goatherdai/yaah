package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestConversationPaneIsTrueBlack pins the pane to true #000000, not
// ANSI ColorBlack: terminal themes may remap ANSI color 0 to a non-black
// shade, and the capture-at-construction idiom alone would pick up that
// ANSI black instead. The global primitive background is deliberately set
// to a loud color first: the pane must read its fill from the theme, not
// from the surround it is built against. The echo deliberately keeps ANSI
// ColorBlack — the owner prefers its terminal-rendered shade.
func TestConversationPaneIsTrueBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	ui := New("test")
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black", bg)
	}
	for name, bg := range map[string]tcell.Color{
		"echo": ui.promptEcho.GetBackgroundColor(),
	} {
		if bg != tcell.ColorBlack {
			t.Errorf("%s background = %v, want ANSI ColorBlack", name, bg)
		}
	}
}
