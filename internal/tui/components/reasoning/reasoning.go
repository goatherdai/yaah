// Package reasoning renders the transcript's reasoning section: one collapsible
// block per thinking phase, drawn as a TOOL-LIKE block rather than as a special
// decoration (yaah-u8pf).
//
// The shape mirrors internal/tui/components/toolblock on purpose, because the
// two now sit in the same stream and must read as siblings: a header line at a
// 2-space indent carrying a state glyph, a themed colour and an icon, then (when
// the reader unfolded it) the body as plain text at the same indent. The header
// is what the transcript paints at the DEFAULT zoom level; the body is detail.
package reasoning

import (
	"fmt"
	"strings"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// Icon is the block's glyph: a brain, in the same emoji register as the tool
// icons (toolblock.Icon) so a reasoning header reads as one more block in the
// stream rather than as chrome. The state is carried by the leading glyph, not
// by the icon, so the icon never changes.
const Icon = "🧠"

// Label is the block's name, painted after the icon exactly where a tool's name
// sits. Lower case like the tool names (bash, read, …) so the header reads as
// one more tool in the stream. There is no ellipsis: the "…" only ever stood in
// for the state (still thinking) that the running chevron now states explicitly.
const Label = "reasoning"

// State is a reasoning block's lifecycle stage. It is a two-state projection of
// the phase lifecycle in internal/tui/reasoning_live.go: a phase OPENS on the
// model's first thinking delta and SEALS on the next non-thinking event, and the
// block paints that distinction the way a tool block does — ⟳ while it runs,
// ✓ once it is done (yaah-u8pf).
type State int

const (
	// Running is a live phase that has not sealed yet: its text may still grow.
	Running State = iota
	// Done is a settled block: the phase sealed, or the block came from a
	// resumed transcript, which only ever holds sealed phases.
	Done
)

type Block struct {
	content  string
	expanded bool
	id       string
	state    State
	theme    *colors.Theme
}

// New builds a block in state: the ONE constructor, with the lifecycle stage
// as an argument rather than behind a second constructor (yaah-u8pf review).
// Two constructors differing only in an enum let a caller reach the wrong one
// silently — the resumed path taking the live one would paint a permanent
// chevron — so the state is spelled at every call site and the compiler asks
// for the choice: the live stream opens a block Running (UpsertReasoning), and
// a resumed or synthesised section is born Done (history.go,
// App.AddReasoningBlock), because a transcript only ever holds phases that
// already finished.
func New(id, content string, state State, th *colors.Theme) *Block {
	return &Block{id: id, content: content, state: state, theme: th}
}

func (b *Block) Toggle()          { b.expanded = !b.expanded }
func (b *Block) IsExpanded() bool { return b.expanded }
func (b *Block) ID() string       { return b.id }
func (b *Block) S() State         { return b.state }

// IsRunning reports whether the block is still waiting for its phase to seal.
func (b *Block) IsRunning() bool { return b.state == Running }

// Finish settles a running block, reporting whether this call changed it. It is
// idempotent: the seal write that calls it is retried, and a phase is sealed by
// whichever non-thinking event arrives first, so "already done" must be a quiet
// no-op rather than a second repaint.
func (b *Block) Finish() bool {
	if b.state == Done {
		return false
	}
	b.state = Done
	return true
}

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

// ShowsBody reports whether the block paints its reasoning text at level: the
// reader unfolded it, or the zoom ladder's detail rung asks for bodies. It is
// the single expansion rule — RenderCtx renders it and UpsertReasoning consults
// it when deciding whether a growth is visible — because two copies of it would
// let the model believe a block paints nothing while the renderer paints it.
func (b *Block) ShowsBody(level int) bool {
	return b.expanded || level >= colors.LevelDetail
}

func (b *Block) Render() string { return b.RenderCtx(colors.RenderCtx{Theme: b.theme}) }

// RenderCtx renders the block in ctx's environment. The level decides whether
// the BODY paints (ShowsBody); it never decides whether the block paints at all
// — whole-item suppression is the transcript's business (Model.suppressed),
// which is what keeps the one-line header on the default rung (yaah-u8pf: no
// zoom level exists solely to reveal the reasoning block). ctx.Width is accepted
// for the shared RenderCtx signature and sizes nothing: the borderless shape has
// no width-filling rule to size.
func (b *Block) RenderCtx(ctx colors.RenderCtx) string {
	if !b.ShowsBody(ctx.Level) {
		return b.header()
	}
	return b.renderExpanded()
}

// glyph is the running indicator the tool blocks use (⟳ while running, ✓ once
// settled). Reasoning has those two states and no third: it cannot fail and it
// has no end event to be late, so there is no error or interrupted glyph. A
// block still Running at turn end is not drawn as interrupted either — the
// turn-end sweep settles it to Done (transcript.Model.SweepRunningReasoning),
// the same boundary that seals a tool whose end never arrived (yaah-u8pf
// review). That sweep, not the renderer, is what makes a stray running block a
// repairable transient rather than a permanent chevron.
func (b *Block) glyph() string {
	if b.state == Done {
		return "✓"
	}
	return "⟳"
}

// header renders the block's one line: state glyph, brain icon, label, all in
// the theme's single reasoning colour. One colour for the whole header is
// deliberate — it is what replaced the per-rune lolcat rainbow, which no theme
// could reach (yaah-u8pf).
func (b *Block) header() string {
	return fmt.Sprintf(`  %s%s %s %s%s`,
		b.theme.ColorTag(b.theme.ReasoningHex()), b.glyph(), Icon, Label, b.theme.ResetTag())
}

// renderExpanded paints the block BORDERLESS, matching the tool block shape from
// yaah-t12a: the header line, then the reasoning text as plain text at the same
// 2-space indent. The header rule, the │ gutters and the ╰──── closing rule this
// used to draw are gone — a closing rule sized to the pane width did not line up
// with content at a deeper indent, and the plain indent carries the nesting
// without that hazard.
//
// The body is untagged, unlike a tool block's detail rows: the reasoning text IS
// the content the reader came for, not a call payload, so painting it in the
// faded tool_detail colour would make the pane's main reading surface the
// dimmest thing on it. tview.Escape keeps a bracket-bearing thought from being
// parsed as a colour tag, the rule toolblock's args and results already follow.
func (b *Block) renderExpanded() string {
	var bld strings.Builder
	bld.WriteString(b.header())
	bld.WriteString("\n")
	for _, line := range strings.Split(b.content, "\n") {
		if line != "" {
			bld.WriteString("  ")
			bld.WriteString(tview.Escape(line))
		}
		bld.WriteString("\n")
	}
	// Drop the trailing newlines WHOLE, not one of them: the caller's emission
	// owns the blank hand-off row after the block (messages.EmitItem writes the
	// render and then "\n\n"), and any newline left here would paint an extra
	// empty row inside the item. TrimRight, not TrimSuffix, because the CONTENT
	// can end in a newline: a trailing newline in the phase text splits into a
	// final empty element that writes a bare "\n" of its own, so the render
	// ends in one newline per trailing content newline — one more than
	// TrimSuffix removes, which is exactly the interior blank row a streamed
	// tail or a resumed phase would otherwise leave behind (yaah-u8pf).
	return strings.TrimRight(bld.String(), "\n")
}
