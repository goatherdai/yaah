package transcript

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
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

// TestFillStaysInsideBorder pins the true-black fill to the inner rect:
// the border ring must carry the surrounding chrome's ANSI black, not
// the pane fill, or the black reads as overrunning the frame.
func TestFillStaysInsideBorder(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(20, 8)

	th := colors.NewDarkTheme()
	m := NewModel(&th)
	p := NewPane(m)
	p.SetBorder(true)
	trueBlack := tcell.NewRGBColor(0, 0, 0)
	p.SetBackgroundColor(trueBlack)
	p.SetRect(0, 0, 20, 8)
	p.Draw(sim)
	sim.Show()

	cells, w, _ := sim.GetContents()
	for y := 0; y < 8; y++ {
		for x := 0; x < 20; x++ {
			_, bg, _ := cells[y*w+x].Style.Decompose()
			ring := x == 0 || y == 0 || x == 19 || y == 7
			if ring && bg != tcell.ColorBlack {
				t.Errorf("border cell (%d,%d) background %v, want ANSI black", x, y, bg)
			}
			if !ring && bg != trueBlack {
				t.Errorf("inner cell (%d,%d) background %v, want true black", x, y, bg)
			}
		}
	}
}
