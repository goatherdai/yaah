// Package colors provides shared tview color tokens and helpers used by all
// TUI component packages.
package colors

import "github.com/rivo/tview"

// TaggedStringWidth is an alias for tview.TaggedStringWidth, used when
// computing column widths for tag-stripped strings.
var TaggedStringWidth = tview.TaggedStringWidth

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
//	1 Summary    + one-line tool blocks (the default; pre-ladder rendering minus reasoning)
//	2 Detail     + reasoning blocks and dispatch markers
//	3 Full       + expanded tool arguments and folded (truncated) tool results
//	4 Everything + full reasoning and full results — reserved, Stage D
const (
	LevelOutput     = 0
	LevelSummary    = 1
	LevelDetail     = 2
	LevelFull       = 3
	LevelEverything = 4
)

// DefaultLevel is the rung a fresh session paints: the pre-ladder rendering
// with ONE deliberate exception — reasoning sections are detail content now
// (LevelDetail and up), where before the ladder a resumed session painted
// them collapsed. A user who never zooms sees the conversation and tool rows
// as before, and reaches reasoning at level 2 (:zoom 2 or the zoom-in key).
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

// LevelName returns the short human name of a zoom level, for the activity
// row's indicator and the :zoom refusals.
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
		// Stage A: rung 4 paints what rung 3 paints (its full-fidelity content
		// is Stage D). The name carries the reservation so the indicator and
		// the :zoom report cannot advertise content that has not landed;
		// Stage D drops the suffix.
		return "everything (reserved)"
	}
}
