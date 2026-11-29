package transcript

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// TestContentWidthRespectsBorder pins the wrap width to the inner rect:
// with a border, wrapping at the outer width paints lines wider than the
// content area and the scrollbar edge clips their last characters.
func TestContentWidthRespectsBorder(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	p := NewPane(m)
	p.SetBorder(true)
	p.SetRect(0, 0, 40, 10)
	_, _, iw, _ := p.GetInnerRect()
	if got := p.ContentWidth(); got != iw-1 {
		t.Fatalf("ContentWidth = %d, want inner width %d minus the track column (%d)", got, iw, iw-1)
	}
	// A long line must wrap so every painted row fits the content area.
	m.Append(TextItem(strings.Repeat("word ", 40)))
	m.Repaint(p.ContentWidth())
	for i, r := range m.Rows() {
		if w := tview.TaggedStringWidth(r); w > p.ContentWidth() {
			t.Errorf("row %d width %d exceeds content width %d: %q", i, w, p.ContentWidth(), r)
		}
	}
}
