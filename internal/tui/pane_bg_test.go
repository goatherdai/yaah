package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestConversationRegionIsTrueBlack pins the framed region — pane, echo,
// rule — to true #000000, not ANSI ColorBlack: terminal themes may remap
// ANSI color 0 to a non-black shade, and the capture-at-construction
// idiom alone would pick up that ANSI black (or transparency, since the
// global primitive background is ColorDefault after any buildUI).
func TestConversationRegionIsTrueBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorDefault
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	ui := New("test")
	want := tcell.NewRGBColor(0, 0, 0)
	for name, bg := range map[string]tcell.Color{
		"pane": ui.pane.GetBackgroundColor(),
		"echo": ui.promptEcho.GetBackgroundColor(),
		"rule": ui.promptRule.GetBackgroundColor(),
	} {
		if bg != want {
			t.Errorf("%s background = %v, want true black", name, bg)
		}
	}
}
