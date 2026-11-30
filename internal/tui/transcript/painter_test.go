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

// TestFillStaysInsideBorder pins the fill to the inner rect: the border
// ring must carry the surrounding chrome's background, not the pane
// fill, or the fill reads as overrunning the frame. The ring follows
// SetSurroundBg (the theme's grey), not a hardcoded ANSI black.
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
	surround := th.SurroundColor()
	p.SetSurroundBg(surround)
	p.SetRect(0, 0, 20, 8)
	p.Draw(sim)
	sim.Show()

	cells, w, _ := sim.GetContents()
	for y := 0; y < 8; y++ {
		for x := 0; x < 20; x++ {
			_, bg, _ := cells[y*w+x].Style.Decompose()
			ring := x == 0 || y == 0 || x == 19 || y == 7
			if ring && bg != surround {
				t.Errorf("border cell (%d,%d) background %v, want the surround %v", x, y, bg, surround)
			}
			if !ring && bg != trueBlack {
				t.Errorf("inner cell (%d,%d) background %v, want true black", x, y, bg)
			}
		}
	}
}

// TestHalfBlockEdgesAlignFill pins the padding-band treatment: the top
// row is ▄ and the bottom row ▀ in the fill color on the surround, so the
// black starts and ends at mid-cell — level with neighboring border
// glyphs — while the inner rows carry the full fill.
func TestHalfBlockEdgesAlignFill(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(20, 8)

	th := colors.NewDarkTheme()
	m := NewModel(&th)
	p := NewPane(m)
	trueBlack := tcell.NewRGBColor(0, 0, 0)
	p.SetBackgroundColor(trueBlack)
	surround := th.SurroundColor()
	p.SetSurroundBg(surround)
	p.SetBorderPadding(1, 1, 0, 0)
	p.SetRect(0, 0, 20, 8)
	p.Draw(sim)
	sim.Show()

	cells, w, _ := sim.GetContents()
	for x := 0; x < 20; x++ {
		top := cells[x]
		if len(top.Runes) == 0 || top.Runes[0] != '▄' {
			t.Fatalf("top edge col %d = %q, want ▄", x, top.Runes)
		}
		fg, bg, _ := top.Style.Decompose()
		if fg != trueBlack || bg != surround {
			t.Errorf("top edge col %d fg/bg %v/%v, want true black on the surround %v", x, fg, bg, surround)
		}
		bot := cells[7*w+x]
		if len(bot.Runes) == 0 || bot.Runes[0] != '▀' {
			t.Fatalf("bottom edge col %d = %q, want ▀", x, bot.Runes)
		}
		for y := 1; y < 7; y++ {
			_, bg, _ := cells[y*w+x].Style.Decompose()
			if bg != trueBlack {
				t.Errorf("inner cell (%d,%d) background %v, want true black", x, y, bg)
			}
		}
	}
}

// TestRingKeepsTerminalDefaultWithoutSurround pins the sentinel: a pane
// whose surround was never set blends into the terminal's own background
// (tcell.ColorDefault, the field's zero value), which is what an empty
// Theme.SurroundBg resolves to — the implicit look survives as an
// opt-out rather than becoming a hardcoded black.
func TestRingKeepsTerminalDefaultWithoutSurround(t *testing.T) {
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
	p.SetBackgroundColor(tcell.NewRGBColor(0, 0, 0))
	p.SetRect(0, 0, 20, 8)
	p.Draw(sim)
	sim.Show()

	cells, w, _ := sim.GetContents()
	for y := 0; y < 8; y++ {
		for x := 0; x < 20; x++ {
			_, bg, _ := cells[y*w+x].Style.Decompose()
			if x != 0 && y != 0 && x != 19 && y != 7 {
				continue
			}
			if bg != tcell.ColorDefault {
				t.Errorf("border cell (%d,%d) background %v, want the terminal default", x, y, bg)
			}
		}
	}
}

// TestPanePaintsConversationFg pins the pane's default foreground to the
// THEME's conversation_fg, at the painted-cell level. An untagged row (plain
// assistant text carries no colour tag) used to be printed with
// tview.Styles.PrimaryTextColor — the CHROME default, white — so a theme with
// a light conversation pane rendered white-on-white. The global is seeded loud
// (red) and restored afterwards: a paint that reads it at paint time would
// paint red, which is exactly what the construction-time capture exists to
// stop (and under -shuffle=on the seed keeps a leaked value from satisfying
// the assertion).
func TestPanePaintsConversationFg(t *testing.T) {
	saved := tview.Styles.PrimaryTextColor
	tview.Styles.PrimaryTextColor = tcell.ColorRed
	t.Cleanup(func() { tview.Styles.PrimaryTextColor = saved })

	cases := []struct {
		name        string
		bg, fg      string
		wantPainted tcell.Color
	}{
		{"light pane takes its dark foreground", "#ffffff", "#333333", tcell.GetColor("#333333")},
		{"dark pane stays white", "#000000", "#ffffff", tcell.GetColor("#ffffff")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sim := tcell.NewSimulationScreen("UTF-8")
			if err := sim.Init(); err != nil {
				t.Fatalf("init simulation screen: %v", err)
			}
			t.Cleanup(sim.Fini)
			sim.SetSize(20, 4)

			th := colors.NewDarkTheme()
			th.ConversationBg = tc.bg
			th.ConversationFg = tc.fg
			m := NewModel(&th)
			m.Append(TextItem("hello"))
			p := NewPane(m)
			p.SetBackgroundColor(th.ConversationColor())
			p.SetSurroundBg(th.SurroundColor())
			p.SetRect(0, 0, 20, 4)
			m.Repaint(p.ContentWidth())
			p.Draw(sim)
			sim.Show()

			// The item's row sits below the seam row the transcript puts above
			// a block, so locate it instead of assuming row 0.
			cells, w, h := sim.GetContents()
			textRow := -1
			for y := 0; y < h && textRow < 0; y++ {
				if runes := cells[y*w].Runes; len(runes) > 0 && runes[0] == 'h' {
					textRow = y
				}
			}
			if textRow < 0 {
				t.Fatalf("the untagged row %q was not painted", "hello")
			}
			if fg, _, _ := cells[textRow*w].Style.Decompose(); fg != tc.wantPainted {
				t.Errorf("painted foreground = %v, want the theme's conversation_fg %v (the chrome global was %v)",
					fg, tc.wantPainted, tview.Styles.PrimaryTextColor)
			}
			// The blank fill carries the same foreground, so the two uses
			// cannot drift apart.
			blankRow := (textRow + 1) % h
			if fg, _, _ := cells[blankRow*w+1].Style.Decompose(); fg != tc.wantPainted {
				t.Errorf("blank fill foreground = %v, want %v", fg, tc.wantPainted)
			}
		})
	}
}
