package toolblock

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

func Icon(name string) string {
	switch name {
	case "read":
		return "📖"
	case "write", "edit", "append":
		return "📝"
	case "delete", "rmdir":
		return "🧹"
	case "patch", "replace":
		return "🩹"
	case "apply_out":
		return "📤"
	case "grep", "glob":
		return "🔍"
	case "find":
		return "🧭"
	case "ls", "file_info":
		return "📂"
	case "mkdir":
		return "📁"
	case "tail":
		return "🪶"
	case "checksum":
		return "🔑"
	case "copy":
		return "👯"
	case "copy_tree":
		return "🌳"
	case "move":
		return "🚚"
	case "move_tree":
		return "🌲"
	case "bulk_files":
		return "📚"
	case "http", "webfetch":
		return "🌐"
	case "mcp":
		return "🔌"
	case "bash":
		return "💻"
	case "powershell":
		return "🪟"
	case "git", "diff", "bisect":
		return "📦"
	case "go_test", "go_outline", "go_refactor", "staticcheck", "go_mod":
		return "🧪"
	case "json_query":
		return "📄"
	case "calculate":
		return "🧮"
	case "review_panel":
		return "🧐"
	case "compact":
		// Compaction is a normal tool event in the transcript (yaah-auc6):
		// same block, same theme, same icon table as every other call.
		return "🗜️"
	case "todowrite":
		return "✅"
	case "question":
		return "❓"
	case "plan", "list_subagents":
		return "📋"
	case "skill":
		return "🎯"
	case "role":
		return "🎭"
	case "memory_search", "memory_add", "memory_update", "memory_delete", "memory_promote", "memory_search_sessions":
		return "🧠"
	case "background_process":
		return "🌀"
	case "task":
		return "🔗"
	case "subagent_jobs":
		return "📇"
	case "delegate":
		// The dispatched sub-agent itself (a background job is managed
		// through subagent_jobs above).
		return "🤖"
	case "supervise":
		return "📡"
	case "scope_ops":
		return "👑"
	case "proposal":
		return "🤝"
	case "relay":
		// The mailbox: the coop relay is addressed mailboxes (yaah-cny5).
		return "📬"
	case "toolbelt":
		return "🧰"
	case "wait_for":
		return "⌛"
	case "watch":
		// The watchface: this is the ARM invocation. A fired watch renders a
		// separate 👀 fire row (internal/tui), not this block icon.
		return "⌚"
	case "workflow_run":
		return "🚀"
	case "workflow_list":
		return "📃"
	default:
		return "🔧"
	}
}

type State int

const (
	Running State = iota
	Done
	Error
	// Interrupted is terminal without a result: the turn ended before the
	// call's end event arrived (the DoneEvent sweep), so the block is
	// sealed with an explicit marker instead of a permanent chevron.
	Interrupted
)

type Block struct {
	name string
	icon string
	// args is the abbreviated call arguments, the one-line summary the
	// collapsed row shows. rawArgs is the call's full argument text when the
	// caller has it; the expanded view shows that instead, so a reader can
	// inspect the whole call without leaving the transcript.
	args      string
	rawArgs   string
	result    string
	tag       string
	state     State
	expanded  bool
	id        string
	startTime time.Time
	endTime   time.Time
	// durationLabel overrides the computed duration for restored rows,
	// whose timing data was not persisted.
	durationLabel string
	theme         *colors.Theme

	// spill is the block's full-result spool state (yaah-zstk). spillPath is
	// the ABSOLUTE path the end event reported, empty when the call's result
	// was published whole (under the cap, cancelled, or the spill write
	// failed). spillTried records that a load was attempted — success or
	// failure — so the block is never read twice; spill carries the bounded
	// content once it landed. It is populated at an INGESTION boundary
	// (settlement or a zoom to the top level), never while rendering: see
	// transcript.Model.SetToolSpillContent and App.loadToolSpill.
	spillPath   string
	spillTried  bool
	spill       SpoolContent
	spillLoaded bool
}

// SpoolContent is the bounded slice of a tool result's spilled full output that
// a block renders at the top zoom level. It is bounded on purpose: the file may
// be megabytes, and every painted row is a row the transcript wraps and draws,
// so the reader caps lines, width and bytes and states what it dropped rather
// than letting one spool dominate the pane (the maxArgsLines rule, applied to
// results).
//
// Dropped* count what the caps removed from the file; Clipped counts the lines
// that were shortened to fit SpoolLineRunes.
type SpoolContent struct {
	Lines        []string
	DroppedLines int
	DroppedBytes int
	ClippedLines int
}

// Empty reports whether there is nothing to paint. An empty payload keeps the
// block on its published result instead of painting an empty body.
func (c SpoolContent) Empty() bool { return len(c.Lines) == 0 }

// New builds a Running block. It stamps startTime here, at construction, and
// Seal derives the end from it when a duration is known: a block built by New
// always has a usable start, while a restored row (whose timing data was not
// persisted) carries a durationLabel instead.
func New(id, name, args string, th *colors.Theme) *Block {
	icon := Icon(name)
	return &Block{
		id:        id,
		name:      name,
		icon:      icon,
		args:      args,
		state:     Running,
		startTime: time.Now(),
		theme:     th,
	}
}

func (b *Block) ID() string       { return b.id }
func (b *Block) Name() string     { return b.name }
func (b *Block) S() State         { return b.state }
func (b *Block) IsExpanded() bool { return b.expanded }
func (b *Block) Toggle()          { b.expanded = !b.expanded }

// SetRawArgs records the call's full arguments. Both paths that build a block
// have them — the live start event and the stored call a resumed transcript
// reads back — and both outlive the abbreviated string, which exists only for
// the collapsed row.
func (b *Block) SetRawArgs(raw string) { b.rawArgs = raw }

// RawArgs returns the full argument text, empty when the caller supplied none.
func (b *Block) RawArgs() string { return b.rawArgs }

// SetSpillPath records where the call's untruncated result was spilled. An
// empty path means there is nothing more to show, and clears any content a
// previous seal of this block loaded.
func (b *Block) SetSpillPath(path string) {
	if b.spillPath == path {
		return
	}
	b.spillPath = path
	b.spillTried = false
	b.spillLoaded = false
	b.spill = SpoolContent{}
}

// SpillPath returns the spill path the end event reported, empty when none.
func (b *Block) SpillPath() string { return b.spillPath }

// SpillPending reports whether the block carries a spill nobody has read yet.
// The caller resolves it with SetSpillContent or MarkSpillUnavailable; either
// clears this state, so a spool is read at most once per block.
func (b *Block) SpillPending() bool { return b.spillPath != "" && !b.spillTried }

// SetSpillContent stores the bounded spool content the block paints at the top
// zoom level. It marks the load attempted, so a failed-then-retried read cannot
// double-apply.
func (b *Block) SetSpillContent(c SpoolContent) {
	b.spillTried = true
	b.spill = c
	b.spillLoaded = !c.Empty()
}

// MarkSpillUnavailable records that the block's spill could not be read
// (missing, unreadable, or refused by the containment check). The block keeps
// rendering its published truncated result and its notice, which is the
// honest degradation: the full text is unreachable, not absent.
func (b *Block) MarkSpillUnavailable() {
	b.spillTried = true
	b.spillLoaded = false
	b.spill = SpoolContent{}
}

// SpillLoaded reports whether bounded full-result content is painted at the top
// level.
func (b *Block) SpillLoaded() bool { return b.spillLoaded }

// IsRunning reports whether the block is still waiting for its end
// event; the turn-end sweep uses it so callers do not need this
// package's constants.
func (b *Block) IsRunning() bool { return b.state == Running }

// SearchText returns the block's searchable content: the tool name, its
// args, and its result. The full arguments are included too, so a path or
// pattern the abbreviation cut can still be found. Search runs over this
// instead of the rendered form so it stays cheap and independent of the paint
// width.
func (b *Block) SearchText() string {
	s := b.name + " " + b.args + "\n" + b.result
	// A restored row passes the same string as both args and rawArgs; only add
	// the full text when it differs, so :search does not lowercase it twice.
	if b.rawArgs != b.args {
		s += " " + b.rawArgs
	}
	return s
}

// SetDurationLabel replaces the computed duration with a fixed label.
// Restored transcript rows use it because their timing was not persisted;
// showing "0ms" would imply a real measurement.
func (b *Block) SetDurationLabel(label string) { b.durationLabel = label }

func (b *Block) Complete(summary, result string) { b.Seal(Done, summary, result, 0) }

func (b *Block) Fail(summary, err string) { b.Seal(Error, summary, err, 0) }

// Seal moves the block into a terminal state, stamping its end from the
// call's own measured duration when the caller has one: an end that arrives
// late (after the turn-end sweep sealed the block as Interrupted) reports how
// long the call ran rather than how long its event took to arrive. A zero
// duration means the caller has no measurement and the clock is used.
// Seal settles the block. A positive dur is measured from startTime, so the
// label reports how long the call ran rather than how late its event arrived
// (a healed late end); with dur 0, or a zero startTime, the end is stamped now.
func (b *Block) Seal(state State, tag, result string, dur time.Duration) {
	b.endTime = time.Now()
	if dur > 0 && !b.startTime.IsZero() {
		b.endTime = b.startTime.Add(dur)
	}
	b.state = state
	b.tag = tag
	b.result = result
}

// Interrupt seals a still-Running block whose end event never arrived:
// the turn is over, so no result exists to show — only the fact that the
// call was cut short.
func (b *Block) Interrupt() {
	b.endTime = time.Now()
	b.state = Interrupted
	b.tag = "interrupted"
}

// SealState applies a terminal state to the block. Interrupted means the call
// produced no result, so tag and result have nothing to show: the block takes
// the same shape Interrupt produces, which is what the turn-end sweep and the
// restored transcript render for their interrupted blocks. Every other state
// goes through Seal.
func (b *Block) SealState(state State, tag, result string, dur time.Duration) {
	if state == Interrupted {
		b.Interrupt()
		return
	}
	b.Seal(state, tag, result, dur)
}

func (b *Block) Render() string { return b.RenderCtx(colors.RenderCtx{Theme: b.theme}) }

// RenderCtx renders the block in ctx's environment. The block renders
// expanded when it is manually expanded or the zoom level's default asks for
// it, so the two controls layer: Ctrl+T (Toggle) still overrides one block at
// any level, while LevelFull expands every block the level paints. What
// "expanded" shows is the full arguments (bounded, see maxArgsLines) and the
// result as published, which is already truncated at publish.
//
// LevelEverything (the retired level-4 render rung, DORMANT under the 0-3
// ladder — yaah-fhot) is a second gate on ONE section: the result body. When
// the block has loaded the bounded content of its spilled full output, that
// body replaces the published truncated one, so that rung shows what the caps
// dropped. Without a spool — an under-cap result, a cancelled call, a failed
// spill write, an unreadable file — it paints exactly what the full rung
// paints. No user action reaches it today; it is kept for a future design. Reading the spool is never done here: rendering runs per
// repaint, and a file read inside it would put disk latency in the measured
// frame (see the transcript's ingestion seam).
func (b *Block) RenderCtx(ctx colors.RenderCtx) string {
	if !b.expanded && ctx.Level < colors.LevelFull {
		return b.renderCollapsed()
	}
	return b.renderExpanded(ctx)
}

// DurationLabel formats a measured duration the way a live block does
// ("350ms", "1.4s"), so a restored row's label is indistinguishable from a
// live one. Callers with no measurement pass their own label instead of
// calling this — a zero duration here would claim "0ms".
func DurationLabel(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func (b *Block) durationStr() string {
	if b.durationLabel != "" {
		return b.durationLabel
	}
	return DurationLabel(b.endTime.Sub(b.startTime))
}

// renderCollapsed paints the one-line rows. The args and tag text are
// arbitrary model- or runner-authored strings — a delegate's role,
// description, and prompt; an envelope's warnings — so brackets in them are
// escaped exactly the way the expanded view escapes its argument lines: an
// unescaped `[name]` run would be read as a tag and paint the row wrong.
func (b *Block) renderCollapsed() string {
	hex := b.theme.ToolHex(b.name)
	switch b.state {
	case Running:
		return fmt.Sprintf(`  %s⟳ %s %s%s %s· %s%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag(),
			b.theme.ToolDetailTag(), tview.Escape(b.args), b.theme.ResetTag())
	case Done:
		return fmt.Sprintf(`  %s✓ %s %s%s %s· %s (%s)%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag(),
			b.theme.ToolDetailTag(), tview.Escape(b.tag), b.durationStr(), b.theme.ResetTag())
	case Error:
		// Tag(Error) closes itself with a short [-] reset that would drop
		// the detail tag mid-row: re-open it so the duration and closing
		// paren render in tool_detail like the other collapsed states.
		return fmt.Sprintf(`  %s✗ %s %s%s %s· %s%s (%s)%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag(),
			b.theme.ToolDetailTag(), b.theme.Tag(b.theme.Error, tview.Escape(b.tag)),
			b.theme.ToolDetailTag(), b.durationStr(), b.theme.ResetTag())
	case Interrupted:
		return fmt.Sprintf(`  %s⊘ %s %s%s %s· %s (%s, %s)%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag(),
			b.theme.ToolDetailTag(), tview.Escape(b.args), tview.Escape(b.tag), b.durationStr(), b.theme.ResetTag())
	default:
		return ""
	}
}

// maxArgsLines caps how many lines the expanded Args section emits. A
// pretty-printed call can run to hundreds of lines — a patch carries its old and
// new strings, a write its whole file — and every row the block emits is a row
// the transcript paints and wraps, so one long call could otherwise dominate the
// pane. The line count is only half the budget: json.Indent keeps a string value
// on one line, so argsLines also clips each line's width (maxArgLineRunes). The
// dropped count is stated rather than the tail disappearing silently.
const maxArgsLines = 40

// maxArgLineRunes bounds one argument line's width. Without it the line cap
// would pass a single 200 KB string value through untouched, and WordWrap would
// turn it into thousands of painted rows — the exact write/edit payload the
// expanded view exists to inspect.
const maxArgLineRunes = 400

// argsLines turns full argument text into display lines, reporting how many the
// cap dropped. Valid JSON is pretty-printed so a long call stays readable; text
// that is not JSON (a restored row's odd payload) is shown as it arrived. Two
// budgets apply: maxArgsLines bounds how many lines render, maxArgLineRunes
// bounds any one line's width.
func argsLines(raw string) (lines []string, dropped int) {
	text := raw
	if json.Valid([]byte(raw)) {
		var buf bytes.Buffer
		// json.Indent cannot fail on input Valid just approved, and a
		// bytes.Buffer write cannot error; the check stays because ignoring an
		// error silently is the habit this package avoids.
		if err := json.Indent(&buf, []byte(raw), "", "  "); err == nil {
			text = buf.String()
		}
	}
	lines = strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = textclip.HeadRunesWithin(line, maxArgLineRunes, "…")
	}
	if len(lines) > maxArgsLines {
		dropped = len(lines) - maxArgsLines
		lines = lines[:maxArgsLines]
	}
	return lines, dropped
}

// SpoolLineRunes bounds how wide one spooled result line paints. A spilled
// result is arbitrary text — a minified JSON blob is ONE line of megabytes —
// so the line budget alone would not bound the rows the block emits: without a
// width cap, WordWrap turns such a line into thousands of painted rows, which
// is the freeze the window budget exists to prevent (an item taller than
// WindowRows loads wholesale, so the cap cannot save the frame).
const SpoolLineRunes = 400

// spillMoreMarker states, in one row, what the reader's bounded spool view
// left out. It follows the args section's "… +N more" convention so a dropped
// line reads the same wherever it happens, and it appears ONLY when something
// was dropped: a spool that fits the budgets paints without a marker, so the
// marker is a statement about this rendering rather than a permanent footer.
func (b *Block) spillMoreMarker() string {
	var parts []string
	if n := b.spill.DroppedLines; n > 0 {
		noun := "lines"
		if n == 1 {
			noun = "line"
		}
		parts = append(parts, fmt.Sprintf("+%d more %s", n, noun))
	}
	if n := b.spill.DroppedBytes; n > 0 {
		parts = append(parts, fmt.Sprintf("+%d more bytes", n))
	}
	if n := b.spill.ClippedLines; n > 0 {
		parts = append(parts, fmt.Sprintf("%d clipped at %d chars", n, SpoolLineRunes))
	}
	if len(parts) == 0 {
		return ""
	}
	// Name the PATH here: renderExpanded REPLACES the published result (whose
	// truncation notice named the spill) with the spool lines, so at the top
	// level no row above this one names the file. Without the path the marker
	// tells the reader to read "the spool named above" when nothing above names
	// it.
	suffix := "show more with the read tool against the spool named above"
	if b.spillPath != "" {
		suffix = "full output at " + b.spillPath
	}
	return "\u2026 " + strings.Join(parts, " \u00b7 ") + " \u2014 " + suffix
}

// renderExpanded paints the full block borderless: a header line (icon + name)
// followed by the args, duration and result as plain text at a 2-space indent.
// The box-drawing border this used to draw — a ─ fill rule after the header, │
// prefixes on every body line, a │──── result separator and a ╰──── closing
// rule sized to the pane width — was removed (yaah-t12a): the closing rule ran
// to the full width while the content sat at a deeper indent, so the border
// looked misshapen against wrapped rows. Plain indentation carries the same
// nesting without the alignment hazard. ctx.Width is retained for the callers'
// signature but no longer sizes anything; ctx.Level gates the full spool view.
func (b *Block) renderExpanded(ctx colors.RenderCtx) string {
	hex := b.theme.ToolHex(b.name)
	var bld strings.Builder

	var header string
	switch b.state {
	case Running:
		header = fmt.Sprintf(`  %s⟳ %s %s%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag())
	case Done:
		header = fmt.Sprintf(`  %s✓ %s %s%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag())
	case Error:
		header = fmt.Sprintf(`  %s✗ %s %s%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag())
	case Interrupted:
		header = fmt.Sprintf(`  %s⊘ %s %s%s`,
			b.theme.ColorTag(hex), b.icon, b.name, b.theme.ResetTag())
	}
	bld.WriteString(header)
	bld.WriteString("\n")

	if raw := strings.TrimSpace(b.rawArgs); raw != "" {
		lines, dropped := argsLines(raw)
		for _, line := range lines {
			// Full arguments are arbitrary JSON, so brackets in them must be
			// escaped: tview would read a `[name]` run as a tag and paint the
			// row wrong. tview.Escape rewrites only
			// [a-zA-Z0-9_,;: -."#] runs — which is every valid tag shape
			// (named and hex colours, styles, regions) — so a bracket-bearing
			// arg is pinned by a test rather than trusted.
			if line != "" {
				bld.WriteString(fmt.Sprintf(`  %s%s%s`, b.theme.ToolDetailTag(), tview.Escape(line), b.theme.ResetTag()))
			}
			bld.WriteString("\n")
		}
		if dropped > 0 {
			noun := "lines"
			if dropped == 1 {
				noun = "line"
			}
			bld.WriteString(fmt.Sprintf(`  %s… +%d more %s%s`, b.theme.ToolDetailTag(), dropped, noun, b.theme.ResetTag()))
			bld.WriteString("\n")
		}
	} else if b.args != "" {
		bld.WriteString(fmt.Sprintf(`  %sArgs: %s%s`, b.theme.ToolDetailTag(), tview.Escape(b.args), b.theme.ResetTag()))
		bld.WriteString("\n")
	}

	if b.state != Running {
		bld.WriteString(fmt.Sprintf(`  %sDuration: %s%s`, b.theme.ToolDetailTag(), b.durationStr(), b.theme.ResetTag()))
		bld.WriteString("\n")
	}

	if b.state == Done && b.result != "" {
		full := ctx.Level >= colors.LevelEverything && b.spillLoaded
		lines := strings.Split(b.result, "\n")
		if full {
			// The loaded spool is the untruncated output, so the published
			// notice that accompanies a truncated result is not painted here:
			// it describes a cut that this rendering does not show.
			lines = b.spill.Lines
		}
		for _, line := range lines {
			if line != "" {
				bld.WriteString(fmt.Sprintf(`  %s%s%s`, b.theme.ToolDetailTag(), tview.Escape(line), b.theme.ResetTag()))
			}
			bld.WriteString("\n")
		}
		if full {
			if marker := b.spillMoreMarker(); marker != "" {
				bld.WriteString(fmt.Sprintf(`  %s%s%s`, b.theme.ToolDetailTag(), marker, b.theme.ResetTag()))
				bld.WriteString("\n")
			}
		}
	}

	if b.state == Error && b.result != "" {
		bld.WriteString(fmt.Sprintf(`  %s%s%s`, b.theme.ToolDetailTag(), b.theme.Tag(b.theme.Error, tview.Escape(b.result)), b.theme.ResetTag()))
		bld.WriteString("\n")
	}

	if b.state == Interrupted {
		bld.WriteString(fmt.Sprintf(`  %sInterrupted: no result was delivered%s`, b.theme.ToolDetailTag(), b.theme.ResetTag()))
		bld.WriteString("\n")
	}

	return bld.String()
}
