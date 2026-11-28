package transcript

import (
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// row_lookup_test.go — the row→item inverse of the prefix table and the
// per-item toggling it feeds (Ctrl+O toggles the block at the viewport top).

// newRowLookupModel builds a painted transcript with every shape the lookup
// has to tell apart: text rows above the blocks, two tool blocks in the
// middle, and a text row below them.
func newRowLookupModel(t *testing.T) (*Model, *toolblock.Block, *toolblock.Block) {
	t.Helper()
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	first := toolblock.New("t1", "bash", "{}", &th)
	second := toolblock.New("t2", "read", "{}", &th)
	m.Append(TextItem("a note"))
	m.Append(ToolItem(first))
	m.Append(ToolItem(second))
	m.Append(TextItem("closing note"))
	m.Repaint(80) // the lookup reads the layout, so a layout must exist
	return m, first, second
}

// TestItemAtRow pins the inverse of ItemRow: a painted row names the item that
// painted it, and a row nothing painted names nothing.
func TestItemAtRow(t *testing.T) {
	m, _, _ := newRowLookupModel(t)

	if i, ok := m.ItemAtRow(0); !ok || i != 0 {
		t.Errorf("row 0 = (%d, %v), want item 0", i, ok)
	}

	// A negative row and a row at the buffer's end are outside the paint.
	if _, ok := m.ItemAtRow(-1); ok {
		t.Error("a negative row resolved to an item")
	}
	if _, ok := m.ItemAtRow(len(m.Rows())); ok {
		t.Error("a row at the painted buffer's end resolved to an item")
	}

	// Every item's first row must resolve back to that item, or the table and
	// the lattice disagree about where a block starts.
	for i := 0; i < m.Len(); i++ {
		row, ok := m.ItemRow(i)
		if !ok {
			t.Fatalf("item %d is outside the painted window", i)
		}
		if got, ok := m.ItemAtRow(row); !ok || got != i {
			t.Errorf("item %d's first row %d resolved to (%d, %v)", i, row, got, ok)
		}
	}
}

// TestToggleableItemAtRow pins the fall-forward rule the key depends on: the
// row the viewport's top sits on names a block when it can, and otherwise the
// next block below it — never a block above.
func TestToggleableItemAtRow(t *testing.T) {
	m, _, _ := newRowLookupModel(t)

	// Row 0 is the text item: no block belongs to it, so the answer is the
	// first block below rather than nothing at all.
	if i := m.ToggleableItemAtRow(0); i != 1 {
		t.Errorf("row 0 resolved to item %d, want item 1 (the first tool block)", i)
	}

	// A row inside the second block resolves to that block, not to the first.
	row, ok := m.ItemRow(2)
	if !ok {
		t.Fatal("the second tool item is outside the painted window")
	}
	if i := m.ToggleableItemAtRow(row); i != 2 {
		t.Errorf("the second block's own row resolved to item %d, want item 2", i)
	}

	// Below the last block there is nothing left to fall forward to.
	last, ok := m.ItemRow(3)
	if !ok {
		t.Fatal("the closing text item is outside the painted window")
	}
	if i := m.ToggleableItemAtRow(last); i != -1 {
		t.Errorf("a row below every block resolved to item %d, want -1", i)
	}

	// A row past the painted buffer means the offset outlived its layout:
	// reporting the first item there would toggle a block the reader is not
	// looking at.
	if i := m.ToggleableItemAtRow(len(m.Rows()) + 5); i != -1 {
		t.Errorf("a row past the painted buffer resolved to item %d, want -1", i)
	}
}

// TestToggleableItemAtRow_SeamFallsForwardIntoTheWindow pins the seam branch:
// the top row of a windowed transcript is the "earlier messages" line, which
// belongs to no item, so the answer is the first block inside the window.
func TestToggleableItemAtRow_SeamFallsForwardIntoTheWindow(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	for i := 0; i < 115; i++ {
		m.Append(TextItem("line"))
	}
	m.Append(ToolItem(toolblock.New("t1", "bash", "{}", &th)))
	for i := 0; i < 14; i++ {
		m.Append(TextItem("line"))
	}
	m.Repaint(80)

	// The window trimmed the old items, so row 0 is the seam above them.
	if _, ok := m.ItemAtRow(0); ok {
		t.Fatalf("row 0 belongs to an item; the fixture expected the top seam")
	}
	if i := m.ToggleableItemAtRow(0); i != 115 {
		t.Errorf("the seam row resolved to item %d, want the block at 115", i)
	}
}

// TestToggleItem pins what a toggle changes and what it must invalidate: the
// block flips, its item's row cache is dropped (rows grow on the next
// repaint), and an item with no block reports failure instead of a silent
// no-op.
func TestToggleItem(t *testing.T) {
	m, first, second := newRowLookupModel(t)

	if m.ToggleItem(0) {
		t.Error("toggling a text item reported success")
	}
	if m.ToggleItem(-1) || m.ToggleItem(m.Len()) {
		t.Error("toggling an out-of-range item reported success")
	}

	collapsed := len(m.Rows())
	if !m.ToggleItem(1) {
		t.Fatal("toggling a tool item reported failure")
	}
	if !first.IsExpanded() {
		t.Error("the toggled block is still collapsed")
	}
	if second.IsExpanded() {
		t.Error("a different block was expanded")
	}

	// The expansion has to reach the paint: an item whose cached rows survived
	// would keep rendering its collapsed one-liner.
	m.Repaint(80)
	if grown := len(m.Rows()); grown <= collapsed {
		t.Errorf("expanded block painted %d rows, want more than the %d collapsed ones", grown, collapsed)
	}
}

// A bottom-seam row is inside the painted buffer but belongs to no item; it
// must not resolve to the last item, which would point a toggle above the
// reader (and contradicts the never-above rule).
func TestItemAtRow_BottomSeamIsNobody(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	for i := 0; i < 130; i++ {
		m.Append(ToolItem(toolblock.New("t"+string(rune('a'+i%26)), "bash", "{}", &th)))
	}
	m.Repaint(80)
	// A reveal window installs a bounded end; the trailing window paints to the
	// tail and has no bottom seam to test.
	m.Reveal(1, 80)
	m.Repaint(80)
	if len(m.rows) <= m.itemsEnd {
		t.Fatalf("fixture has no bottom seam (rows %d, itemsEnd %d)", len(m.rows), m.itemsEnd)
	}
	last := len(m.rows) - 1
	if i, ok := m.ItemAtRow(last); ok {
		t.Errorf("bottom-seam row %d resolved to item %d", last, i)
	}
	if i := m.ToggleableItemAtRow(last); i != -1 {
		t.Errorf("bottom-seam row toggled item %d; want -1", i)
	}
}

func TestToggleableItemAtRow_NegativeIsInert(t *testing.T) {
	m, _, _ := newRowLookupModel(t)
	if i := m.ToggleableItemAtRow(-1); i != -1 {
		t.Errorf("negative row toggled item %d; want -1", i)
	}
}
