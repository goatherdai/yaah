// Package colors provides shared tview color tokens and helpers used by all
// TUI component packages.
package colors

// RenderCtx carries the rendering environment to content components.
type RenderCtx struct {
	Width    int
	Theme    *Theme
	Expanded bool

	// Level is the transcript zoom level (see the Level* constants): the
	// verbosity ladder a renderer consults for content the level gates, so
	// one block can render collapsed at one level and expanded at the next.
	//
	// The zero value is LevelOutput, the least verbose rung, so a caller
	// that renders a block must pass the level it means. transcript.Model
	// owns the live value (it seeds LevelSummary and exposes SetLevel) and
	// threads it here; the ladder lives in this package because RenderCtx
	// is the only thing every renderer already receives.
	Level int
}

// The transcript zoom ladder: each level is a superset of the one below.
//
//	0 Output     prompts and model markdown text only
//	1 Summary    + one-line tool blocks, the reasoning HEADER, and turn markers (the default)
//	2 Detail     + reasoning BODIES and dispatch markers
//	3 Full       + expanded tool arguments and folded (truncated) tool results
//	4 Everything + the full tool result, read from the result's spill file
const (
	LevelOutput     = 0
	LevelSummary    = 1
	LevelDetail     = 2
	LevelFull       = 3
	LevelEverything = 4
)

// DefaultLevel is the rung a fresh session paints: the conversation, one-line
// tool blocks, and a line per reasoning phase.
//
// A reasoning block is a TOOL-LIKE item, so its one-line header is SUMMARY
// content (yaah-u8pf) — the ladder does not exist to reveal reasoning, and no
// rung's job is "show the reasoning block". What the detail rung adds is the
// phase's BODY, which Ctrl+R also unfolds at any level; a reader who never zooms
// therefore sees that the model reasoned (⟳/✓ header, sitting in the stream
// beside the tool rows) without the text of it.
const DefaultLevel = LevelSummary

// MaxLevel is the top rung of the ladder.
const MaxLevel = LevelEverything

// ClampLevel folds n into the ladder's bounds. Model.SetLevel and the
// in/out step paths (the key accelerators and :zoom in|out) clamp, so "one
// step past the top" is a no-op instead of an error; a numeric :zoom N
// argument is validated against 0..4 and refused with a usage message
// instead of clamped.
func ClampLevel(n int) int {
	switch {
	case n < LevelOutput:
		return LevelOutput
	case n > MaxLevel:
		return MaxLevel
	}
	return n
}

// LevelName returns the short human name of a zoom level, for the info pane's
// "Zoom:" indicator row (the ladder's only surface) and the :zoom command's
// own feedback.
func LevelName(n int) string {
	switch ClampLevel(n) {
	case LevelOutput:
		return "output"
	case LevelSummary:
		return "summary"
	case LevelDetail:
		return "detail"
	case LevelFull:
		return "full"
	default:
		// Rung 4 names its full-result content without a reservation suffix: the
		// top rung now paints the tool result from its spill file (yaah-zstk),
		// so a named rung that painted nothing new — the dead-knob class — is
		// gone. Full REASONING is still a later stage, so the name stays about
		// what the rung does rather than claiming every rung above is complete.
		return "everything"
	}
}
