package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// TestConversationPaneIsTrueBlack pins the pane AND the sticky echo to true
// #000000, not ANSI ColorBlack: terminal themes may remap ANSI color 0 to a
// non-black shade (Ubuntu renders it purple-tinted), which clashed with the
// explicit grey surround. The global primitive background is deliberately set
// to a loud color first: both must read their fill from the theme, not from
// the surround they are built against.
func TestConversationPaneIsTrueBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	ui := New("test")
	for name, bg := range map[string]tcell.Color{
		"pane": ui.pane.GetBackgroundColor(),
		"echo": ui.promptEcho.GetBackgroundColor(),
	} {
		if bg != tcell.NewRGBColor(0, 0, 0) {
			t.Errorf("%s background = %v, want true black", name, bg)
		}
	}
}

// TestEmptyConversationBgStillPaintsBlack pins the consumer-side guard on the
// empty ConversationBg sentinel: an empty value resolves to tcell.ColorDefault,
// i.e. a transparent conversation pane — the 0.223.0 regression class. The
// sentinel stays legal to configure (an opt-out of the fill) but buildUI must
// never render it, so the pane falls back to true black.
func TestEmptyConversationBgStillPaintsBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })

	th := colors.NewDarkTheme()
	th.ConversationBg = ""
	if got := th.ConversationColor(); got != tcell.ColorDefault {
		t.Fatalf("fixture: empty ConversationBg resolved to %v, want tcell.ColorDefault", got)
	}

	ui := newApp("test", th)
	for name, bg := range map[string]tcell.Color{
		"pane": ui.pane.GetBackgroundColor(),
		"echo": ui.promptEcho.GetBackgroundColor(),
	} {
		if bg != tcell.NewRGBColor(0, 0, 0) {
			t.Errorf("%s background = %v, want true black: the sentinel must not render the conversation transparent", name, bg)
		}
	}
}
