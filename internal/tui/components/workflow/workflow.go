// Package workflow renders live workflow-run progress in the dedicated
// Workflow side pane.
//
// It is a pure view model: Apply folds one control-plane progress fact into an
// ordered set of node rows, and Format paints them. Like components/todo it
// carries no dependency on the control package — the caller passes the fact's
// fields (path, state, attempt, reason), so the vocabulary lives in one place
// (internal/control) and this package only knows the states it renders.
package workflow

import (
	"fmt"
	"strings"

	"github.com/rivo/tview"

	"github.com/goatherdai/yaah/internal/tui/colors"
)

// spinnerFrames is the same braille vocabulary the Subagents pane uses. It is
// duplicated rather than imported because the subagent package keeps it
// unexported; a shared leaf would be the place to unify them if it ever grows
// a second consumer.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// nodeRow is one workflow step's live display state.
type nodeRow struct {
	path         string
	state        string // queued, running, succeeded, failed, skipped, cancelled
	attempt      int    // 1-based when running; 0 otherwise
	reason       string // terminal cause (failed/skipped/cancelled)
	spinnerFrame int
}

// Run is the live progress model for one workflow run. A single-flight gate in
// every driver guarantees at most one run at a time, so one Run holds one
// run's rows; a run-level "started" resets them for the next run, and a
// "finished" leaves them on screen until that next "started" arrives.
type Run struct {
	started  bool
	finished bool
	// verdict is the run-level terminal cause (empty for a clean finish). A
	// failed run is one with a non-empty verdict OR any failed node.
	verdict string
	nodes   []*nodeRow
	index   map[string]int
}

// New returns an empty run model.
func New() *Run { return &Run{index: make(map[string]int)} }

// Apply folds one progress fact into the model.
//
// A run-level "started" resets the rows (a new run) and a "finished" marks the
// run terminal while keeping the rows visible. Any other fact is a node fact
// keyed by path, created on first arrival so rows appear in run order.
func (r *Run) Apply(nodePath, state string, attempt int, reason string) {
	switch state {
	case "started":
		r.nodes = nil
		r.index = make(map[string]int)
		r.started = true
		r.finished = false
		r.verdict = ""
		return
	case "finished":
		r.started = true
		r.finished = true
		// A reason-less terminal fact must not wipe a verdict already
		// recorded: a budget breach projects "finished: budget exceeded",
		// and the engine's subsequent run_finished projects an EMPTY reason
		// (projectProgress does not carry RunFinishedEvent.Reason), so an
		// unconditional store would repaint the failure as a clean finish.
		if reason != "" {
			r.verdict = reason
		}
		return
	}
	if nodePath == "" {
		// A run-level state this view does not model; ignore rather than
		// invent a node row for it.
		return
	}
	r.started = true
	i, ok := r.index[nodePath]
	if !ok {
		r.nodes = append(r.nodes, &nodeRow{path: nodePath})
		i = len(r.nodes) - 1
		r.index[nodePath] = i
	}
	n := r.nodes[i]
	n.state = state
	if attempt > 0 {
		n.attempt = attempt
	}
	n.reason = reason
}

// Started reports whether any fact has been applied.
func (r *Run) Started() bool { return r.started }

// Finished reports whether the run reached its terminal fact.
func (r *Run) Finished() bool { return r.finished }

// Running reports whether a node is currently executing and the run has not
// finished. It gates the animation ticker that advances the spinner.
func (r *Run) Running() bool {
	if !r.started || r.finished {
		return false
	}
	for _, n := range r.nodes {
		if n.state == "running" {
			return true
		}
	}
	return false
}

// LineCount is the rendered content height: one header line plus one line per
// node. The pane adds its border when it sizes itself.
func (r *Run) LineCount() int {
	if !r.started {
		return 0
	}
	return 1 + len(r.nodes)
}

// failed reports a failed run: an explicit terminal verdict, or any node that
// failed. A clean finish with only successes is not a failure.
func (r *Run) failed() bool {
	if r.verdict != "" {
		return true
	}
	for _, n := range r.nodes {
		if n.state == "failed" {
			return true
		}
	}
	return false
}

// AdvanceSpinner advances every running node's spinner frame, reporting
// whether anything moved so the caller repaints only when needed. Terminal
// nodes — and a finished run — keep their last frame, matching the Subagents
// pane.
func (r *Run) AdvanceSpinner() bool {
	if !r.Running() {
		return false
	}
	advanced := false
	for _, n := range r.nodes {
		if n.state == "running" {
			n.spinnerFrame = (n.spinnerFrame + 1) % len(spinnerFrames)
			advanced = true
		}
	}
	return advanced
}

// Format renders the run as a tview-tagged block: a run-state header and one
// row per node. An unstarted run renders empty so the caller hides the pane.
// Node paths and reasons are escaped, since either can carry bracket runs.
func (r *Run) Format(th *colors.Theme) string {
	if !r.started {
		return ""
	}
	var b strings.Builder
	b.WriteString(r.formatHeader(th))
	for _, n := range r.nodes {
		b.WriteString("\n")
		b.WriteString(formatNode(n, th))
	}
	return b.String()
}

func (r *Run) formatHeader(th *colors.Theme) string {
	switch {
	case !r.finished:
		return fmt.Sprintf("  %sworkflow running%s", th.ColorTag(th.Heading), th.ResetTag())
	case r.failed():
		label := "✗ workflow failed"
		if r.verdict != "" {
			label += ": " + tview.Escape(r.verdict)
		}
		return fmt.Sprintf("  %s%s%s", th.ColorTag(th.Error), label, th.ResetTag())
	default:
		return fmt.Sprintf("  %s✓ workflow finished%s", th.ColorTag(th.Connected), th.ResetTag())
	}
}

func formatNode(n *nodeRow, th *colors.Theme) string {
	var glyph, hex string
	switch n.state {
	case "running":
		glyph, hex = spinnerFrames[n.spinnerFrame], th.Heading
	case "succeeded":
		glyph, hex = "✓", th.Connected
	case "failed":
		glyph, hex = "✗", th.Error
	case "skipped", "cancelled":
		glyph, hex = "⊘", th.Dim
	default: // queued or unknown
		glyph, hex = "…", th.Dim
	}
	line := fmt.Sprintf("  %s%s %s%s", th.ColorTag(hex), glyph, tview.Escape(n.path), th.ResetTag())
	if n.state == "running" && n.attempt > 1 {
		line += fmt.Sprintf(" %s(attempt %d)%s", th.DimTag(), n.attempt, th.ResetTag())
	}
	if n.reason != "" && (n.state == "failed" || n.state == "skipped" || n.state == "cancelled") {
		reasonHex := th.Dim
		if n.state == "failed" {
			reasonHex = th.Error
		}
		line += " " + th.Tag(reasonHex, "— "+tview.Escape(n.reason))
	}
	return line
}
