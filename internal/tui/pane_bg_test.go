package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestConversationPaneIsTrueBlack pins the pane to true #000000, not
// ANSI ColorBlack: terminal themes may remap ANSI color 0 to a non-black
// shade, and the capture-at-construction idiom alone would pick up that
// ANSI black (or transparency, since the global primitive background is
// ColorDefault after any buildUI). The echo and rule deliberately keep
// ANSI ColorBlack — the owner prefers their terminal-rendered shade.
func TestConversationPaneIsTrueBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorDefault
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	ui := New("test")
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black", bg)
	}
	for name, bg := range map[string]tcell.Color{
		"echo": ui.promptEcho.GetBackgroundColor(),
		"rule": ui.promptRule.GetBackgroundColor(),
	} {
		if bg != tcell.ColorBlack {
			t.Errorf("%s background = %v, want ANSI ColorBlack", name, bg)
		}
	}
}
