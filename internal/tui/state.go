// state.go — focus state and query helpers.
package tui

type focusState int

const (
	focusNormal focusState = iota
	focusCommandPalette
	focusModal
)

// searchMessages finds the first transcript item whose content matches
// the query and reveals it. The search runs over the whole transcript —
// not just the painted window — because items collapsed behind the
// "earlier messages" seam still exist; a hit above the window expands
// it so the match is painted and scrolled to.
func (t *App) searchMessages(query string) {
	if k, ok := t.tr.Search(query); ok {
		t.revealItem(k)
		return
	}
	t.SetEphemeral("No matches found")
}

// revealItem paints a window around item k and scrolls the viewport to
// its first row (transcript.Model.Reveal installs the window; ItemRow
// reports the hit's exact painted row after the repaint). The repaint
// always runs so the row table provably matches the window bookkeeping
// the row math below uses.
func (t *App) revealItem(k int) {
	w := t.pane.ContentWidth()
	t.tr.Reveal(k, w)
	// A Reveal installs the window around the hit but does not repaint; resolve
	// the spools that window now paints (O(window), idempotent) BEFORE the
	// repaint, exactly as backfill does, so the frame that lands already shows
	// the full results for a spilled block the reader searched to.
	t.loadWindowToolSpills()
	t.refreshMessages()
	// The reveal window contains its hit by construction; a miss here
	// means stale window bookkeeping, and not scrolling is better than
	// scrolling to a wrong row.
	if row, ok := t.tr.ItemRow(k); ok {
		t.pane.ScrollTo(row)
	}
	t.SetEphemeral(t.tr.ReportFound(k))
}
