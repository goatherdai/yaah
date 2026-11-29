package tui

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// TestConversationPaneBackgroundIsBlack pins the pane's explicit black
// background. The global primitive background is ColorDefault after any
// buildUI, so a pane constructed against that global (a second App in
// the same process, as in this suite) would capture transparency and
// show the terminal through the framed conversation.
func TestConversationPaneBackgroundIsBlack(t *testing.T) {
	saved := tview.Styles.PrimitiveBackgroundColor
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorDefault
	t.Cleanup(func() { tview.Styles.PrimitiveBackgroundColor = saved })
	ui := New("test")
	if bg := ui.pane.GetBackgroundColor(); bg != tcell.ColorBlack {
		t.Errorf("conversation pane background = %v, want black", bg)
	}
}
