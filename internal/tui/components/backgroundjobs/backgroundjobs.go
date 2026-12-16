// Package backgroundjobs renders running background sub-agents in a
// compact side-pane format.
package backgroundjobs

import (
	"fmt"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/subagent"
)

// modelPlaceholder is shown until a direct-runner dispatch reports the model
// it resolved to (its start event predates provisioning).
const modelPlaceholder = "…"

// oneLine keeps a model name from introducing a physical row: even with the
// pane's wrap disabled, an embedded newline would make the row count lie.
func oneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

// Format returns a compact listing of running background sub-agents.
// Every entry is exactly two rows: a title (spinner, role, world) and a
// structured second row with the model and the elapsed seconds. The task is
// deliberately not rendered here — a review_panel prompt is a multi-line
// sealed diff, and a pane row is a label, not a payload.
// Returns an empty string when there are no active jobs.
func Format(blocks []*subagent.Block, th *colors.Theme) string {
	var running []*subagent.Block
	for _, b := range blocks {
		if b.S() == subagent.Active {
			running = append(running, b)
		}
	}
	if len(running) == 0 {
		return ""
	}

	var sb strings.Builder
	for _, b := range running {
		hex := th.RoleHex(b.Role())
		world := ""
		if w := b.World(); w != "" {
			world = th.Tag(th.Dim, " · "+w)
		}
		model := oneLine(b.Model())
		if model == "" {
			model = modelPlaceholder
		}
		sb.WriteString(fmt.Sprintf("  %s%s %s%s%s",
			th.ColorTag(hex), b.SpinnerFrame(), b.DisplayName(), world, th.ResetTag()))
		sb.WriteString("\n")
		sb.WriteString(fmt.Sprintf("    %s· model: %s · %s%s",
			th.SecondaryTag(), model, b.Elapsed().Truncate(time.Second).String(), th.ResetTag()))
		sb.WriteString("\n")
	}
	return sb.String()
}
