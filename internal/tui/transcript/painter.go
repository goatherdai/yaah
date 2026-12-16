package transcript

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Pane is the transcript's tview Primitive: it paints the model's rows
// inside its rect and owns the viewport (the scroll offset). It owns
// nothing else — which rows exist, and where items sit inside them, is
// the Model's truth, read fresh on every frame.
//
// Drawing is viewport-bounded: each frame fills its rect and prints only
// the visible rows via tview.Print, the same tag-aware printer
// tview.TextView uses per line, so painted styles match the previous
// TextView by construction. Cell-level diffing is tcell's job — its
// screen is double-buffered, and Show emits only changed cells to the
// terminal.
//
// One constraint inherited from the Print seam: style-tag backgrounds are
// ignored (Print maintains the screen background). No transcript
// emission uses background tags today; the tool-block and markdown
// renderers emit foreground and attribute tags only.
type Pane struct {
	*tview.Box

	model *Model

	// offset is the viewport's top row within the model's row table.
	// height is the last drawn viewport height, for page scrolling and
	// bottom detection before the first draw.
	offset int
	height int

	// Scrollbar foreground colors (scrollbar.go); the defaults are
	// terminal gray and white, overridden by SetScrollbarColors.
	trackColor tcell.Color
	thumbColor tcell.Color

	// textColor is the default foreground for untagged rows — plain
	// assistant markdown, which carries no colour tag of its own. It is
	// captured from the model's theme at construction (NewPane), for the
	// same reason surroundBg is: the pane must not read the live
	// tview.Styles.PrimaryTextColor at paint time, which is the CHROME's
	// default and would paint a light conversation pane white-on-white.
	textColor tcell.Color

	// surroundBg backs the cells outside the inner rect — the border
	// ring and the half-block padding bands. It is set explicitly by the
	// app (SetSurroundBg) rather than read from the live
	// tview.Styles.PrimitiveBackgroundColor at paint time: the pane
	// captures every other color it paints at construction (the fill, the
	// scrollbar, textColor), and a paint that consults a mutable global
	// would be the one exception, decided by whatever the last buildUI
	// left behind. The zero value is tcell.ColorDefault — the same
	// "implicit terminal background" sentinel an empty Theme.SurroundBg
	// resolves to.
	surroundBg tcell.Color
}

// NewPane returns a pane painting m. The rect is seeded at the
// ContentWidth fallback size: tview's zero-layout Box default is an
// arbitrary 15x10 stub, and a repaint before the first layout would
// wrap the model's rows at that stub width.
func NewPane(m *Model) *Pane {
	p := &Pane{Box: tview.NewBox(), model: m}
	p.trackColor = tcell.ColorGray
	p.thumbColor = tcell.ColorWhite
	p.textColor = m.theme.ConversationFgColor()
	p.SetRect(0, 0, 80, 24)
	return p
}

// Model returns the painted transcript.
func (p *Pane) Model() *Model { return p.model }

// SetSurroundBg sets the color painted outside the inner rect — the
// border ring and the padding bands — so the pane's fill blends into
// the surrounding chrome instead of overrunning it.
func (p *Pane) SetSurroundBg(c tcell.Color) { p.surroundBg = c }

// ContentWidth returns the pane's inner width minus the scrollbar's
// reserved column, defaulting to 79 before the first layout — the
// width items are wrapped at. The column is reserved unconditionally
// so the wrap width never changes when content becomes scrollable.
func (p *Pane) ContentWidth() int {
	// The inner rect, not the outer: with a border the outer width
	// includes the border columns, and wrapping there paints lines
	// wider than the content area — their ends clipped at the track.
	_, _, w, _ := p.GetInnerRect()
	if w <= 0 {
		return 79
	}
	if w >= 2 {
		w--
	}
	return w
}

// Draw paints the visible viewport. While the model follows its live
// tail (UserScrolled false) the viewport re-snaps to the row table's
// end here rather than at repaint time: the pane's height is only
// final once the flex lays it out, and a mid-frame chrome change (the
// sticky pin's rows appearing or clearing) would otherwise leave the
// tail cut off by the stale-height offset until the next repaint. The
// offset is clamped otherwise, so a shrunken row table (clear,
// compaction) can never leave the viewport past the end.
func (p *Pane) Draw(screen tcell.Screen) {
	p.Box.DrawForSubclass(screen, p)
	p.keepFillInsideBorder(screen)
	x, y, w, h := p.GetInnerRect()
	if w <= 0 || h <= 0 {
		return
	}
	p.height = h
	rows := p.model.Rows()
	if !p.model.UserScrolled() {
		if p.offset = len(rows) - h; p.offset < 0 {
			p.offset = 0
		}
	} else {
		p.ClampOffset()
	}

	// The scrollbar reserves the rightmost inner column (scrollbar.go):
	// content never prints under the track.
	geom, hasTrack := p.ScrollbarGeom()
	cw := w
	if hasTrack {
		cw = w - 1
	}

	// The pane paints its Box's background — the color captured at
	// construction, like every other primitive — not the live global:
	// buildUI assigns PrimitiveBackgroundColor to the surround, so the
	// global reads "chrome" while the conversation is a surface of its
	// own, and taking the global here would paint the conversation as
	// surround like the one region it is not.
	blank := tcell.StyleDefault.
		Foreground(p.textColor).
		Background(p.GetBackgroundColor())
	for r := 0; r < h; r++ {
		sy := y + r
		for c := 0; c < cw; c++ {
			screen.SetContent(x+c, sy, ' ', nil, blank)
		}
		if idx := p.offset + r; idx < len(rows) {
			// textColor is the default for rows carrying no tag of their
			// own: the theme's conversation_fg, not the chrome global.
			tview.Print(screen, rows[idx], x, sy, cw, tview.AlignLeft, p.textColor)
		}
	}
	if hasTrack {
		p.drawScrollbar(screen, geom)
	}
}

// keepFillInsideBorder repaints everything outside the inner rect with
// the surrounding chrome's background (surroundBg): Box.Draw paints the
// pane's background under border glyphs and padding too, so a fill
// reads as overrunning the frame unless those cells are restored. The
// surround is a grey, not black, so the ring reads as the boundary
// between the pane and the chrome around it. Border-ring cells keep
// their glyphs and title foreground.
//
// The top/bottom padding bands become half-block edges so the fill
// starts and ends at mid-cell — level with neighboring panes' border
// glyphs, which sit at the cell center rather than its edge. Which half
// is the block and which the cell background is deliberately NOT
// symmetric. A terminal may draw a block glyph a pixel short of the
// cell's edge, and that gap shows the cell's BACKGROUND: Apple Terminal
// leaves such a hairline above ▀, so a bottom band of "▀ in the fill on
// the surround" opened a surround-coloured line through the fill just
// under the scrollbar, with the fill's block below it. Each band
// therefore takes its fill from the background at the edge that meets
// the fill. The top band is ▄ in the fill on the surround — the fill
// block sits at the bottom, meeting the inner rect, and a gap at the top
// only widens the surround half. The bottom band is ▄ in the surround on
// the fill — the fill is the background at the top, meeting the last
// content row whatever the glyph's metrics, and the surround's block
// sits below. On a terminal that draws the blocks exactly, both forms
// render the same mid-cell edge.
//
// A transparent surround (tcell.ColorDefault — the NO_COLOR and
// empty-sentinel resolution) cannot be the block's foreground: the
// default foreground is the terminal's TEXT colour, not its background.
// The bottom band then keeps the ▀ form, whose surround half is the
// background; a hairline there shows the terminal's own background,
// which under NO_COLOR is the surround.
//
// A framed pane keeps the ▀ form too: its row below the inner rect is
// the border line itself, the frame, whose cells carry the surround as
// their background (TestFillStaysInsideBorder). A border insets the
// inner rect horizontally; the frameless padding band never does.
func (p *Pane) keepFillInsideBorder(screen tcell.Screen) {
	ox, oy, ow, oh := p.GetRect()
	ix, iy, iw, ih := p.GetInnerRect()
	if ow <= 0 || oh <= 0 {
		return
	}
	if ix == ox && iy == oy && iw == ow && ih == oh {
		return // no border or padding: the fill is the whole rect
	}
	fill, surround := p.GetBackgroundColor(), p.surroundBg
	topEdge := tcell.StyleDefault.Foreground(fill).Background(surround)
	bottomRune, bottomEdge := '▄', tcell.StyleDefault.Foreground(surround).Background(fill)
	framed := ix > ox || ix+iw < ox+ow
	if framed || surround == tcell.ColorDefault {
		bottomRune, bottomEdge = '▀', topEdge
	}
	for sy := oy; sy < oy+oh; sy++ {
		for sx := ox; sx < ox+ow; sx++ {
			if sx >= ix && sx < ix+iw && sy >= iy && sy < iy+ih {
				continue
			}
			if sy < iy {
				screen.SetContent(sx, sy, '▄', nil, topEdge)
				continue
			}
			if sy >= iy+ih {
				screen.SetContent(sx, sy, bottomRune, nil, bottomEdge)
				continue
			}
			str, st, _ := screen.Get(sx, sy)
			rs := []rune(str)
			if len(rs) == 0 {
				continue
			}
			screen.SetContent(sx, sy, rs[0], rs[1:], st.Background(p.surroundBg))
		}
	}
}

// Offset returns the viewport's top row.
func (p *Pane) Offset() int { return p.offset }

// ClampOffset keeps the viewport inside the row table.
func (p *Pane) ClampOffset() {
	max := len(p.model.Rows()) - p.height
	if max < 0 {
		max = 0
	}
	if p.offset > max {
		p.offset = max
	}
	if p.offset < 0 {
		p.offset = 0
	}
}

// ScrollTo moves the viewport's top row.
func (p *Pane) ScrollTo(row int) {
	p.offset = row
	p.ClampOffset()
}

// ScrollToBeginning moves the viewport to the first row.
func (p *Pane) ScrollToBeginning() { p.ScrollTo(0) }

// ScrollToEnd moves the viewport to the last full page.
func (p *Pane) ScrollToEnd() {
	p.offset = len(p.model.Rows())
	p.ClampOffset()
}

// ScrollBy moves the viewport by n rows (negative scrolls up).
func (p *Pane) ScrollBy(n int) {
	p.ScrollTo(p.offset + n)
}

// PageUp and PageDown scroll by the last drawn viewport height.
func (p *Pane) PageUp()   { p.ScrollBy(-max(1, p.height)) }
func (p *Pane) PageDown() { p.ScrollBy(max(1, p.height)) }

// Shift moves the viewport by n rows without clamping to the old row
// table first — backfill uses it after a repaint added rows above the
// viewport, so the content the user was looking at stays put.
func (p *Pane) Shift(n int) {
	p.offset += n
	p.ClampOffset()
}

// AtTop reports whether the viewport sits at the first painted row — the
// seam, where backfill triggers.
func (p *Pane) AtTop() bool { return p.offset <= 0 }

// AtBottom reports whether the viewport sits at the last row of the
// painted window: mouse-scroll-down there returns the view to the live
// tail.
func (p *Pane) AtBottom() bool {
	rows := len(p.model.Rows())
	_, _, _, h := p.GetInnerRect()
	if h <= 0 {
		h = p.height
	}
	return p.offset+max(1, h) >= rows
}
