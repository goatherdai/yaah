package infopane

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/contextinfo"
	"github.com/goatherdai/yaah/internal/tui/components/mcpinfo"
	"github.com/goatherdai/yaah/internal/tui/components/sessioninfo"
	worldsection "github.com/goatherdai/yaah/internal/tui/components/worldinfo"
	"github.com/goatherdai/yaah/internal/worldinfo"
	"github.com/rivo/tview"
)

// State carries live data for the info pane.
type State struct {
	Provider      string
	Model         string
	SessionMode   string
	Version       string
	Cwd           string
	ContextTokens int
	ContextWindow int
	McpServers    []mcpinfo.Server
	EphemeralMsg  string
	// Width is the pane's usable TEXT width in cells — its rect minus the two
	// border columns — so the ephemeral status line can be wrapped to what the
	// pane can actually show. Zero means "not laid out yet", and the status
	// line is then left on one line.
	Width                 int
	SubAgents             SubAgentInfo
	Embedding             EmbeddingInfo
	World                 worldinfo.Status
	AgentActive           bool
	AgentPromptTokens     int
	AgentCompletionTokens int
	AgentTotalTokens      int
	AgentCachedTokens     int
	SubPromptTokens       int
	SubCompletionTokens   int
	SubTotalTokens        int
	SubCachedTokens       int
	// Zoom is the transcript's current zoom level (colors.Level* ladder). It
	// is read from the model at render time — never cached on the App — so the
	// pane's row cannot name a level the renderers are not honouring.
	Zoom int
}

// SubAgentInfo holds sub-agent configuration for display.
type SubAgentInfo struct {
	Enabled     bool
	Provider    string
	Concurrency int
	Model       string
}

// EmbeddingInfo holds embedding configuration for display.
type EmbeddingInfo struct {
	Enabled bool
	Model   string
}

// Build creates the bordered TextView for the info pane with the given
// border color hex (e.g. "#ff00ff").
func Build(borderColor string) *tview.TextView {
	tv := tview.NewTextView().
		SetTextAlign(tview.AlignLeft).
		SetDynamicColors(true).
		SetWordWrap(true)
	tv.SetBorder(true)
	tv.SetTitle(" Info ")
	if borderColor != "" {
		tv.SetBorderColor(tcell.GetColor(borderColor))
		tv.SetTitleColor(tcell.GetColor(borderColor))
	}
	return tv
}

// usageTotal is the number the Total row reports: the provider-reported total
// when present, prompt+completion otherwise. Some providers omit total_tokens,
// and a literal "Total: 0" next to non-zero prompt/completion rows reads like
// broken accounting — the sum is the same number when the total is reported
// consistently.
func usageTotal(promptTokens, completionTokens, totalTokens int) int {
	if totalTokens == 0 {
		return promptTokens + completionTokens
	}
	return totalTokens
}

// Format assembles the full info pane content. Pane order: the ephemeral
// status line (when there is one), the yaah section (version, embedding status,
// zoom level, working directory), Agent (with the dissolved workspace/scope
// posture), Context, Usage, the Subagents posture (with the dissolved
// containment/dispatch/network rows), Subagents Usage, then MCP.
//
// The ephemeral line goes FIRST and not last, and it is wrapped here rather than
// left to the TextView's own word wrap. The pane's sections already fill the
// ~15 interior rows the default 120x40 layout gives it, so a message appended at
// the bottom was clipped away entirely — the failure AND its cause both
// invisible, which is precisely when the message matters (a refused config write
// on a zoom keypress, PR #622 review). At the top it is always on screen, and
// wrapping it to Width makes the row count explicit instead of leaving the tail
// to be cut at the pane edge.
func Format(s State, th *colors.Theme) string {
	var b strings.Builder

	if s.EphemeralMsg != "" {
		b.WriteString(th.Tag(th.Heading, wrapText(s.EphemeralMsg, s.Width)))
		b.WriteString("\n\n")
	}

	// yaah: version, embedding status, zoom level, and working directory. The
	// width is threaded so a working directory longer than the pane wraps with a
	// hanging indent instead of restarting at column 0.
	b.WriteString(sessioninfo.Header(sessioninfo.Yaah{
		Version:          s.Version,
		EmbeddingEnabled: s.Embedding.Enabled,
		Zoom:             s.Zoom,
		Cwd:              s.Cwd,
		Width:            s.Width,
	}, th))
	b.WriteString("\n")

	// Agent: provider/model/status/mode + workspace/scope posture.
	status := "idle"
	if s.AgentActive {
		status = "active"
	}
	b.WriteString(th.TagBold(th.Heading, "Agent\n"))
	b.WriteString(sessioninfo.Format(sessioninfo.Info{
		Provider: s.Provider,
		Model:    s.Model,
		Status:   status,
	}, th))
	if s.SessionMode != "" {
		b.WriteString(fmt.Sprintf("  Mode: %s\n", th.Tag(th.Detail, s.SessionMode)))
	}
	b.WriteString(worldsection.AgentRows(s.World, th))
	b.WriteString("\n")

	b.WriteString(contextinfo.Format(s.ContextTokens, s.ContextWindow, th))
	b.WriteString("\n")

	// Usage: the orchestrator's own spend (session total minus sub-agents).
	if s.AgentPromptTokens > 0 || s.AgentCompletionTokens > 0 {
		b.WriteString(th.TagBold(th.Heading, "Usage\n"))
		b.WriteString(fmt.Sprintf("  Prompt: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", s.AgentPromptTokens))))
		b.WriteString(fmt.Sprintf("  Completion: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", s.AgentCompletionTokens))))
		b.WriteString(fmt.Sprintf("  Total: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", usageTotal(s.AgentPromptTokens, s.AgentCompletionTokens, s.AgentTotalTokens)))))
		if s.AgentCachedTokens > 0 {
			b.WriteString(fmt.Sprintf("  Cached: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", s.AgentCachedTokens))))
		}
		b.WriteString("\n")
	}

	// Subagents: provider/model/concurrency + containment/dispatch/network.
	if s.SubAgents.Enabled || !s.World.IsZero() {
		b.WriteString(th.TagBold(th.Heading, "Subagents\n"))
		if s.SubAgents.Enabled {
			b.WriteString(fmt.Sprintf("  Provider: %s\n", th.Tag(th.Detail, s.SubAgents.Provider)))
			b.WriteString(fmt.Sprintf("  Model: %s\n", th.Tag(th.Detail, s.SubAgents.Model)))
			b.WriteString(fmt.Sprintf("  Concurrency: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", s.SubAgents.Concurrency))))
		} else {
			b.WriteString(th.Tag(th.Dim, "  (disabled)\n"))
		}
		b.WriteString(worldsection.SubAgentRows(s.World, th))
		b.WriteString("\n")
	}

	// Subagents Usage: sub-agent spend, split from the orchestrator Usage.
	if s.SubPromptTokens > 0 || s.SubCompletionTokens > 0 {
		b.WriteString(th.TagBold(th.Heading, "Subagents Usage\n"))
		b.WriteString(fmt.Sprintf("  Prompt: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", s.SubPromptTokens))))
		b.WriteString(fmt.Sprintf("  Completion: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", s.SubCompletionTokens))))
		b.WriteString(fmt.Sprintf("  Total: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", usageTotal(s.SubPromptTokens, s.SubCompletionTokens, s.SubTotalTokens)))))
		if s.SubCachedTokens > 0 {
			b.WriteString(fmt.Sprintf("  Cached: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d", s.SubCachedTokens))))
		}
		b.WriteString("\n")
	}

	b.WriteString(th.TagBold(th.Heading, "MCP\n"))
	b.WriteString(mcpinfo.Format(s.McpServers, th))
	b.WriteString("\n")

	return b.String()
}

// wrapText hard-wraps msg to at most width CELLS per line, breaking on spaces
// first and on the cell boundary when a single word is longer than the line.
//
// width <= 0 means the pane has not been laid out yet, so there is nothing to
// wrap to and the message is returned as it came.
//
// A word longer than the width is SPLIT rather than dropped: a path or an error
// code is usually the one part of a message worth reading, and this exists
// because a clipped cause is a message that says nothing. The split can land
// mid-word, which is the price of never losing the tail.
//
// The wrap itself is sessioninfo.WrapIndented — the same routine, and the same
// word-boundary rules, that wraps an over-long working directory under its
// label. This call is the no-indent case: the status line starts at column 0
// and needs no hanging indent.
func wrapText(msg string, width int) string {
	return sessioninfo.WrapIndented(msg, "", width)
}
