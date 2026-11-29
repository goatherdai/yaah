package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// TestConversationPaneIsTrueBlack pins the pane to true #000000, not ANSI
// ColorBlack: terminal themes may remap ANSI color 0 to a non-black shade
// (Ubuntu renders it purple-tinted). The global primitive background is
// deliberately set to a loud color first: the pane must read its fill from
// the theme, not from the surround it is built against. The sticky echo is
// chrome and carries the SURROUND instead (owner feedback, yaah-wuny).
func TestConversationPaneIsTrueBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	ui := New("test")
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black", bg)
	}
	if bg := ui.promptEcho.GetBackgroundColor(); bg != ui.Theme.SurroundColor() {
		t.Errorf("echo background = %v, want the surround %v", bg, ui.Theme.SurroundColor())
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
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.NewRGBColor(0, 0, 0) {
		t.Errorf("pane background = %v, want true black: the sentinel must not render the conversation transparent", bg)
	}
	if bg := ui.promptEcho.GetBackgroundColor(); bg != th.SurroundColor() {
		t.Errorf("echo background = %v, want the surround %v (the pin is chrome, unaffected by the conversation sentinel)", bg, th.SurroundColor())
	}
}
