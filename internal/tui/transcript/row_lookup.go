package transcript

import "sort"

// row_lookup.go — the inverse of the prefix table: which item painted the row
// the viewport's top sits on. Everything here reads the layout the last
// Repaint produced. The guards answer nothing for a row no item paints (a seam
// row above or below the window's items, an offset past the buffer); an offset
// that is stale but still inside the items resolves to the item that paints it
// now, which is the best a pre-Draw caller can know.

// ItemAtRow returns the item whose painted rows contain row, reporting false
// when no item owns it: a negative row, a seam row painted above the window's
// first item, or a row at or after the painted buffer's end.
func (m *Model) ItemAtRow(row int) (int, bool) {
	if row < 0 || row >= m.itemsEnd || len(m.prefix) == 0 {
		return 0, false
	}
	// The prefix table is strictly the first row of each painted item in
	// order, so the owning item is the last entry at or above the row. An item
	// that wrapped to no rows shares its first row with its successor and is
	// never the answer, which is right: it painted nothing to point at.
	j := sort.Search(len(m.prefix), func(j int) bool { return m.prefix[j] > row }) - 1
	if j < 0 {
		return 0, false
	}
	return m.start + j, true
}

// ItemSpan reports item i's first painted row and how many rows it paints,
// reporting false when the item sits outside the painted window. The row count
// is what a caller re-anchoring across a re-wrap needs: a level change changes
// how tall an item is, so an offset INTO the item (captured before the change)
// must be clamped to the span it has afterwards, or it overshoots into the
// following item. A suppressed item legitimately paints no rows (span 0);
// when rows == 0 the returned row is the slot the item WOULD occupy (its
// successor's first row), not a row it owns — callers must require rows > 0
// before scrolling to it.
func (m *Model) ItemSpan(i int) (row, rows int, ok bool) {
	if i < m.start || i >= m.end || i < 0 || i >= len(m.items) {
		return 0, 0, false
	}
	row = m.prefix[i-m.start]
	if i+1 < m.end {
		rows = m.prefix[i+1-m.start] - row
	} else {
		rows = m.itemsEnd - row
	}
	if rows < 0 {
		rows = 0
	}
	return row, rows, true
}

// ToggleableItemAtRow returns the block-bearing item (tool or reasoning) at
// row, else the next one at or after it inside the painted window, else -1.
// Falling forward is the useful reading of "the block I am looking at": the top
// row is as often a heading or a scrolled-past block's tail as it is a block's
// own first row.
func (m *Model) ToggleableItemAtRow(row int) int {
	if row < 0 || row >= m.itemsEnd {
		// Negative, or past the painted items (including the bottom seam): the
		// offset outlived the layout it was measured against, so nothing is
		// toggled rather than the wrong block (symmetric with ItemAtRow).
		return -1
	}
	i, ok := m.ItemAtRow(row)
	if !ok {
		i = m.start
	}
	for ; i < m.end; i++ {
		if m.items[i].ToolBlock != nil || m.items[i].ReasBlock != nil {
			return i
		}
	}
	return -1
}

// ToggleItem expands or collapses item i's block, reporting whether it had one.
// The gen bump invalidates the item's wrapped rows and dirtyFull forces a
// window rebuild rather than a tail append: an expansion changes rows above
// the tail, so nothing already painted can be reused.
func (m *Model) ToggleItem(i int) bool {
	if i < 0 || i >= len(m.items) {
		return false
	}
	it := &m.items[i]
	switch {
	case it.ToolBlock != nil:
		it.ToolBlock.Toggle()
	case it.ReasBlock != nil:
		it.ReasBlock.Toggle()
	default:
		return false
	}
	it.gen++
	m.dirty = dirtyFull
	return true
}
