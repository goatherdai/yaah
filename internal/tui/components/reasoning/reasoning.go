package reasoning

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/lolcat"
)

type Block struct {
	content  string
	expanded bool
	id       string
	seed     float64
	theme    *colors.Theme
}

func New(id, content string, seed float64, th *colors.Theme) *Block {
	return &Block{id: id, content: content, seed: seed, theme: th}
}

func (b *Block) Toggle()              { b.expanded = !b.expanded }
func (b *Block) IsExpanded() bool     { return b.expanded }
func (b *Block) ID() string           { return b.id }
func (b *Block) SetSeed(seed float64) { b.seed = seed }

// SearchText returns the block's searchable content: the raw reasoning
// text, independent of the rendered/collapsed form and paint width.
func (b *Block) SearchText() string { return b.content }

// Content returns the block's raw reasoning text.
func (b *Block) Content() string { return b.content }

// SetContent replaces the block's reasoning text. A resumed block takes its
// whole text at construction; a LIVE block grows through this setter as the
// model thinks, which is what makes one thinking phase one block instead of
// one block per delta (yaah-ztz5). The expanded state is untouched: a reader
// who unfolded the section mid-stream keeps reading it unfolded.
func (b *Block) SetContent(content string) { b.content = content }

func (b *Block) Render() string { return b.RenderCtx(colors.RenderCtx{Theme: b.theme}) }

// RenderCtx renders the block. ctx.Level is deliberately IGNORED at Stage A
// of the zoom ladder: reasoning visibility is whole-item suppression in the
// transcript, and expansion stays the manual toggle. Stage D (full reasoning
// at level 4) is the work that wires the level here — do not read the silence
// as support.
func (b *Block) RenderCtx(ctx colors.RenderCtx) string {
	if !b.expanded {
		return b.renderCollapsed()
	}
	return b.renderExpanded(ctx.Width)
}

func (b *Block) renderCollapsed() string {
	label := b.reasoningLabel()
	return fmt.Sprintf(`  %s▶ %s%s`, b.theme.DimTag(), label, b.theme.ResetTag())
}

func (b *Block) renderExpanded(width int) string {
	if width <= 0 {
		width = 60
	}
	label := b.reasoningLabel()
	labelLen := len(lolcat.StripTags(label))
	dashLen := max(4, width-labelLen-4)
	header := fmt.Sprintf(`  %s▼ %s %s%s%s`, b.theme.DimTag(), label, b.theme.DimTag(),
		strings.Repeat("─", dashLen), b.theme.ResetTag())
	var bld strings.Builder
	bld.WriteString(header)
	bld.WriteString("\n")
	for _, line := range strings.Split(b.content, "\n") {
		bld.WriteString(fmt.Sprintf(`  %s│%s %s`, b.theme.DimTag(), b.theme.ResetTag(), line))
		bld.WriteString("\n")
	}
	bld.WriteString(fmt.Sprintf(`  %s╰%s%s`, b.theme.DimTag(), strings.Repeat("─", width), b.theme.ResetTag()))
	return bld.String()
}

func (b *Block) reasoningLabel() string {
	if b.theme != nil && b.theme.NoColor {
		return "Reasoning..."
	}
	return lolcat.Rainbow("Reasoning...", b.seed)
}
