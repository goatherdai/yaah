package tui

import (
	"time"

	"github.com/rivo/tview"
)

// Panes — right-pane update methods.

// infoPaneTextWidth is the info pane's usable text width in cells: its rect
// minus the two border columns. Zero means the pane has not been laid out yet —
// tview sizes children inside Draw, so the rect is empty until the first frame
// — and the status line is then left unwrapped rather than wrapped to a guess.
func infoPaneTextWidth(tv *tview.TextView) int {
	if _, _, w, _ := tv.GetRect(); w > 2 {
		return w - 2
	}
	return 0
}

// ephemeralTTL is how long an ephemeral message stays visible. A var so
// tests can shrink it.
var ephemeralTTL = 3 * time.Second

// SetEphemeral shows a transient status message in the info pane, then
// clears it after ephemeralTTL. A generation counter ensures a stale
// timer never clears a newer message: only the most recent call's
// goroutine performs the clear.
func (t *App) SetEphemeral(msg string) {
	t.ephemeralMsg = msg
	t.renderInfoPane()

	gen := t.ephemeralGen.Add(1)
	ttl := ephemeralTTL // capture before the goroutine starts
	go func() {
		time.Sleep(ttl)
		t.queueUpdateDraw(func() {
			if t.ephemeralGen.Load() != gen {
				return // superseded by a newer SetEphemeral
			}
			t.ephemeralMsg = ""
			t.renderInfoPane()
		})
	}()
}
