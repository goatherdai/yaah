package yaah

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/spinner"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/toolfmt"
	"github.com/goatherdai/yaah/internal/types"
)

// terminalView implements agent.View for REPL terminal output.
// It owns the spinner lifecycle and records whether streaming occurred.
type terminalView struct {
	spin     *spinner.Spinner
	stopOnce sync.Once
	streamed bool
	// reg is the session's role registry (yaah-nkdc): sub-agent labels
	// resolve display names against it (nil = role identifier fallback).
	reg *subagent.RoleRegistry
}

func newTerminalView(reg *subagent.RoleRegistry) *terminalView {
	return &terminalView{spin: spinner.New(nil, "Thinking..."), reg: reg}
}

// Streamed reports whether any token delta streamed to the terminal.
func (v *terminalView) Streamed() bool { return v.streamed }

// start begins the thinking indicator. Must be called before RunPrompt.
func (v *terminalView) start() {
	fmt.Fprintln(os.Stderr)
	v.spin.Start()
}

func (v *terminalView) HandleEvent(evt agent.Event) {
	switch e := evt.(type) {
	case *agent.TokenDeltaEvent:
		v.stopOnce.Do(func() {
			v.spin.Stop()
			fmt.Fprintln(os.Stderr)
			v.streamed = true
		})
		fmt.Fprint(os.Stderr, e.Text)
	case *agent.ThinkingEvent:
		// Intentionally ignored: terminal mode does not render
		// reasoning streams; tokens carry the visible output.
	case *agent.FlushEvent:
		// Intentionally ignored: TokenDeltaEvent already streams
		// content directly to stderr; no buffered flush needed.
	case *agent.ToolStartEvent:
		// handled on ToolEndEvent
	case *agent.ToolEndEvent:
		if e.Name == "delegate" {
			return
		}
		fmt.Fprintf(os.Stderr, "\n  tool: %s", BoldErr(e.Name))
		if e.Args != "" {
			args := e.Args
			if len(args) > 60 {
				args = args[:57] + "..."
			}
			fmt.Fprintf(os.Stderr, "(%s)", DimErr(args))
		}
		fmt.Fprintf(os.Stderr, " (%s)\n", DimErr(formatDuration(e.Duration)))
		if e.Outcome == types.ToolOutcomeCancelled {
			// The call never ran: neither an error nor a silent success.
			fmt.Fprintf(os.Stderr, "    %s\n", DimErr("cancelled"))
		} else if e.Error != "" {
			fmt.Fprintf(os.Stderr, "    %s\n", replYellow("error: "+e.Error))
		}

	case *agent.CompactionStartedEvent:
		// No-op in terminal mode — spinner already implies activity.

	case *agent.CompactionDoneEvent:
		// One honest line (the shared event ladder, yaah-2q0c), then the
		// compacted context as normal output — no token arithmetic, no
		// percentages (yaah-28md, the REPL side of the TUI's yaah-auc6
		// contract). A skipped pass claims nothing.
		fmt.Fprintf(os.Stderr, "\n  %s\n", DimErr(e.HonestDoneLine()))
		if e.Summary != "" {
			fmt.Fprintf(os.Stderr, "  summary:\n%s\n", e.Summary)
		}
	case *agent.SubAgentStartEvent:
		label := toolfmt.SubagentRoleLabel(v.reg, e.Role)
		world := worldSuffix(e.World, e.WorldDegraded, e.WorldReason)
		fmt.Fprintf(os.Stderr, "\n╭─ sub-agent: %s · %s%s\n", BoldErr(label), e.Prompt, world)
	case *agent.SubAgentModelEvent:
		// Intentionally ignored: the REPL prints the resolved model on the
		// end line; an in-progress late correction would duplicate it.
	case *agent.SubAgentEndEvent:
		label := toolfmt.SubagentRoleLabel(v.reg, e.Role)
		status := "completed"
		if e.Error != "" {
			status = replYellow(e.Error)
		}
		modelStr := ""
		if e.Model != "" {
			modelStr = " [" + DimErr(e.Model) + "]"
		}
		world := worldSuffix(e.World, e.WorldDegraded, e.WorldReason)
		fmt.Fprintf(os.Stderr, "╰─ sub-agent: %s%s · %s%s (%s)\n", BoldErr(label), modelStr, status, world, DimErr(formatDuration(e.Duration)))
	case *agent.TitleSetEvent:
		// Intentionally ignored: the terminal view has no session-title
		// line; pickers read titles from the store.
	case *agent.AgentChangedEvent:
		// In-band persona marker (session start and mid-session switches,
		// including the deprecated mode aliases), drained like the compaction
		// notes on the next run for buffered views: the transcript records
		// which persona the session runs as and which regime it enforces.
		fmt.Fprintf(os.Stderr, "\n  %s\n", DimErr(e.Notice()))
	case *agent.ModeChangedEvent:
		// In-band mode marker, drained like the persona notices: a
		// mid-session regime switch (TUI/REPL :mode) is recorded in the
		// transcript, not only in the next prompt's directive.
		fmt.Fprintf(os.Stderr, "\n  %s\n", DimErr(e.Notice()))
	case *agent.EscalationEvent:
		severity := e.Severity
		color := replYellow
		switch severity {
		case "blocker", "critical":
			color = replRed
		case "info":
			color = DimErr
		}
		fmt.Fprintf(os.Stderr, "\n  %s ESCALATION [%s] %s: %s\n", color("⚠"), severity, BoldErr(e.SubAgentRole), e.Summary)
		if e.Detail != "" {
			fmt.Fprintf(os.Stderr, "  %s\n", DimErr(e.Detail))
		}
		if e.Suggestion != "" {
			fmt.Fprintf(os.Stderr, "  %s %s\n", DimErr("→"), e.Suggestion)
		}
		fmt.Fprintln(os.Stderr)
	case *agent.WakeEvent:
		// A watch woke the session between prompts: show the digest's first
		// line so the output that follows has a visible trigger.
		fmt.Fprintf(os.Stderr, "\n  %s %s\n", DimErr("watch:"), firstLine(e.Text))
	case *agent.SteerIngestedEvent:
		// Intentionally ignored: the REPL prints the prompt the operator typed
		// and has no pending-input row to settle (yaah-1616.7).
	case *agent.FollowUpIngestedEvent:
		// Intentionally ignored: same as SteerIngestedEvent.
	case *agent.DoneEvent:
		v.stopOnce.Do(v.spin.Stop)
		if v.streamed {
			fmt.Fprintln(os.Stderr)
			fmt.Fprintln(os.Stderr)
		}
	}
}

// firstLine returns s's first non-empty line, bounded for a status row. It
// is the UI's one-line projection of a possibly multi-line wake digest.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 160 {
			line = strings.ToValidUTF8(line[:157], "") + "..."
		}
		return line
	}
	return ""
}

// worldSuffix renders the per-dispatch world for a sub-agent border: empty
// when unresolved, otherwise " · worktree" (dim), with the degradation
// reason inline when present.
func worldSuffix(world string, degraded bool, reason string) string {
	label := toolfmt.SubagentWorldLabel(world, degraded, reason)
	if label == "" {
		return ""
	}
	return " · " + DimErr(label)
}
