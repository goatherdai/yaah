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

// The transcript zoom ladder: each level is a superset of the one below, and
// the ladder a reader can walk stops at LevelFull (yaah-fhot retired the fifth
// rung).
//
//	0 Output  prompts and model markdown text only
//	1 Summary + one-line tool blocks, the reasoning block's one-line HEADER, and turn markers (the default)
//	2 Detail  + reasoning BODIES (a phase's full text) and dispatch markers
//	3 Full    + expanded tool arguments and folded (truncated) tool results
//
// Reasoning is gated in TWO steps on purpose (yaah-u8pf): the header is a STUB
// — it says the model reasoned, as one more line in the stream beside the tool
// rows — and the body is what the detail rung is for. A reader who never zooms
// therefore sees that thinking happened without reading it, which is the point
// of a stream that stays scannable; ctrl+r unfolds one block at any rung.
//
// The retired rung's constant is kept DEFINED — see LevelEverything.
const (
	LevelOutput  = 0
	LevelSummary = 1
	LevelDetail  = 2
	LevelFull    = 3

	// LevelEverything is the RETIRED fifth rung (yaah-fhot): it repainted a
	// truncated tool result from its spill file, and the owner dropped it from
	// the user-facing ladder rather than ship a rung whose only content was a
	// detail most readers never want.
	//
	// The constant survives because the D1 full-result reader it gates is
	// DORMANT, not deleted (internal/tui/spool.go's ingestion seam and
	// toolblock's spilled-body branch both compare against it). With MaxLevel
	// at LevelFull nothing a reader can do reaches this level, so those paths
	// never fire; deleting the constant would mean deleting working engine code
	// to prove a point about a menu. See MaxRenderLevel for the one seam that
	// can still hold a renderer here.
	LevelEverything = 4
)

// DefaultLevel is the rung a fresh session paints: the conversation, one-line
// tool blocks, and a one-line header per reasoning phase.
//
// A reasoning block is a TOOL-LIKE item, so its one-line header is SUMMARY
// content (yaah-u8pf) — the ladder does not exist to reveal reasoning, and no
// rung's job is "show the reasoning block". What the detail rung adds is the
// phase's BODY, which Ctrl+R also unfolds at any level; a reader who never zooms
// therefore sees that the model reasoned (⟳/✓ header, sitting in the stream
// beside the tool rows) without the text of it. The output rung is still the one
// control that removes the item whole.
const DefaultLevel = LevelSummary

// MaxLevel is the top rung of the LADDER: the highest level a reader can ask
// for, and the bound every user-facing surface applies — the step paths (ctrl+g
// / ctrl+n, :zoom in|out), a numeric :zoom N, the persisted ui.zoom read, the
// info pane's Zoom row, and config's own read-side clamp.
const MaxLevel = LevelFull

// MaxRenderLevel is the highest level the RENDER model accepts: the ladder's
// top plus the retired LevelEverything rung, because the dormant full-result
// reader is still keyed on it.
//
// ClampLevel and ClampRenderLevel are deliberately apart rather than equal. The
// ladder is what a reader can ASK FOR; the render model is what a renderer can
// be ASKED TO PAINT. Collapsing the two would either re-open the retired rung
// to ctrl+g (one step past "full" would land on a level the UI does not name)
// or force the D1 spool tests to stop exercising the code they exist to guard.
// transcript.Model.SetLevel is the render-side seam, and no production caller
// hands it a level above MaxLevel: every user-facing path clamps to the ladder
// first.
const MaxRenderLevel = LevelEverything

// ClampLevel folds n into the LADDER's bounds (0..MaxLevel). The in/out step
// paths clamp, so "one step past the top" is a no-op instead of an error; a
// numeric :zoom N argument is validated against the same bounds and refused
// with a usage message instead of clamped.
func ClampLevel(n int) int { return clampTo(n, MaxLevel) }

// ClampRenderLevel folds n into the RENDER model's bounds (0..MaxRenderLevel).
// transcript.Model.SetLevel applies it — that method is the render seam, not a
// user-facing surface, so it also accepts the retired rung the dormant spool
// reader is keyed on.
func ClampRenderLevel(n int) int { return clampTo(n, MaxRenderLevel) }

func clampTo(n, top int) int {
	switch {
	case n < LevelOutput:
		return LevelOutput
	case n > top:
		return top
	}
	return n
}

// LevelName returns the short human name of a zoom level, for the info pane's
// "Zoom:" indicator row (the ladder's only surface) and the :zoom command's
// own feedback.
//
// It folds through the RENDER bound, not the ladder's, so the retired
// LevelEverything rung still names itself "everything" instead of being
// relabelled "full" — the dormant spool reader and its tests can report the
// level they are actually painting at (yaah-fhot). No ladder surface can reach
// that name: the info pane clamps with ClampLevel before calling here.
func LevelName(n int) string {
	switch ClampRenderLevel(n) {
	case LevelOutput:
		return "output"
	case LevelSummary:
		return "summary"
	case LevelDetail:
		return "detail"
	case LevelFull:
		return "full"
	default:
		// The retired rung. Its content — the bounded full tool result read
		// from the spill file — is still what the renderer does at level 4, so
		// the name stays about what the level DOES rather than about the menu
		// entry that no longer offers it (yaah-fhot).
		return "everything"
	}
}
