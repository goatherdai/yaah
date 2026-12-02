package infopane

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/mcpinfo"
	worldstatus "github.com/goatherdai/yaah/internal/worldinfo"
)

func TestFormat_Basic(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		Provider: "openai",
		Model:    "gpt-4",
		Version:  "1.0.0",
	}
	out := Format(s, &th)
	if out == "" {
		t.Error("Format should not return empty")
	}
	if !strings.Contains(out, "openai") {
		t.Errorf("should contain provider, got %q", out)
	}
	if !strings.Contains(out, "gpt-4") {
		t.Errorf("should contain model, got %q", out)
	}
}

func TestFormat_YaahSection(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		Version: "1.0.0",
		Cwd:     "/home/greg/Code/yaah",
	}
	out := Format(s, &th)
	if !strings.Contains(out, "yaah\n") {
		t.Errorf("should render a yaah section heading, got %q", out)
	}
	if !strings.Contains(out, "Version: "+th.Tag(th.Detail, "1.0.0")) {
		t.Errorf("should render a Version row, got %q", out)
	}
	if !strings.Contains(out, "Cwd: "+th.Tag(th.Detail, "/home/greg/Code/yaah")) {
		t.Errorf("should render a Cwd row, got %q", out)
	}
	if strings.Contains(out, "Yaah v") {
		t.Errorf("should not render the old version title, got %q", out)
	}
}

// TestFormat_ZoomRow pins the zoom row's PLACE and its source: the info pane
// is the zoom ladder's only indicator (yaah-p4p5), so the row must sit under
// the "yaah" heading and track State.Zoom — a constant, or a row that drifted
// down into another section, would both read as an indicator that names the
// wrong thing in the wrong place.
func TestFormat_ZoomRow(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Format(State{Version: "1.0.0", Zoom: colors.LevelDetail}, &th)

	heading := strings.Index(out, "yaah\n")
	row := strings.Index(out, "Zoom: ")
	if row < 0 {
		t.Fatalf("no Zoom row in the pane: %q", out)
	}
	if row < heading {
		t.Errorf("the Zoom row must sit under the yaah heading: %q", out)
	}
	if want := "Zoom: " + th.Tag(th.Detail, "2 detail"); !strings.Contains(out, want) {
		t.Errorf("zoom row missing %q in %q", want, out)
	}

	// Tracking: a different level paints a different row. Asserted on a second
	// call so the first assertion cannot be satisfied by a hardcoded string.
	out = Format(State{Version: "1.0.0", Zoom: colors.LevelEverything}, &th)
	if want := "Zoom: " + th.Tag(th.Detail, "4 everything"); !strings.Contains(out, want) {
		t.Errorf("the row did not track State.Zoom, want %q in %q", want, out)
	}
}

func TestFormat_CwdHiddenWhenEmpty(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Format(State{Version: "1.0.0"}, &th)
	if strings.Contains(out, "Cwd:") {
		t.Errorf("should omit the Cwd row when empty, got %q", out)
	}
}

func TestFormat_AgentActive(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{AgentActive: true}
	out := Format(s, &th)
	if !strings.Contains(out, "active") {
		t.Errorf("should show active when AgentActive=true, got %q", out)
	}
}

func TestFormat_AgentIdle(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{AgentActive: false}
	out := Format(s, &th)
	if !strings.Contains(out, "idle") {
		t.Errorf("should show idle when AgentActive=false, got %q", out)
	}
}

func TestFormat_ContextInfo(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{ContextTokens: 50000, ContextWindow: 128000}
	out := Format(s, &th)
	if !strings.Contains(out, "128000") {
		t.Errorf("should contain context window, got %q", out)
	}
}

func TestFormat_McpServers(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		McpServers: []mcpinfo.Server{
			{Name: "filesystem", Connected: true},
			{Name: "database", Connected: false},
		},
	}
	out := Format(s, &th)
	if !strings.Contains(out, "filesystem") {
		t.Errorf("should contain MCP server name, got %q", out)
	}
}

func TestFormat_SubAgentsEnabled(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		SubAgents: SubAgentInfo{
			Enabled:     true,
			Provider:    "openai",
			Model:       "gpt-4",
			Concurrency: 3,
		},
	}
	out := Format(s, &th)
	if !strings.Contains(out, "openai") {
		t.Errorf("should contain sub-agent provider, got %q", out)
	}
	if strings.Contains(out, "disabled") {
		t.Error("should not say disabled when sub-agents enabled")
	}
}

func TestFormat_SubAgentsDisabledNoWorld(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{SubAgents: SubAgentInfo{Enabled: false}}
	out := Format(s, &th)
	if strings.Contains(out, "disabled") {
		t.Errorf("should hide the sub-agents block when disabled and no posture, got %q", out)
	}
	if strings.Contains(out, "Subagents") {
		t.Errorf("should hide the sub-agents block when disabled and no posture, got %q", out)
	}
}

func TestFormat_SubAgentsDisabledWithWorld(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		SubAgents: SubAgentInfo{Enabled: false},
		World: worldstatus.Status{
			Backend:       "local",
			Mode:          "retained",
			Containment:   "auto",
			Network:       "allow_all",
			WorldReq:      "auto",
			ProposalWorld: "worktree",
			ReportWorld:   "worktree",
		},
	}
	out := Format(s, &th)
	if !strings.Contains(out, "disabled") {
		t.Errorf("should show disabled when posture exists but sub-agents off, got %q", out)
	}
	if !strings.Contains(out, "Containment") {
		t.Errorf("should show the dissolved posture rows, got %q", out)
	}
}

func TestFormat_UsageSplit(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		AgentPromptTokens:     100,
		AgentCompletionTokens: 50,
		AgentTotalTokens:      150,
		AgentCachedTokens:     30,
		SubPromptTokens:       200,
		SubCompletionTokens:   100,
		SubTotalTokens:        300,
		SubCachedTokens:       20,
	}
	out := Format(s, &th)
	if !strings.Contains(out, "Usage") {
		t.Errorf("should render a Usage section, got %q", out)
	}
	if !strings.Contains(out, "Subagents Usage") {
		t.Errorf("should render a Subagents Usage section, got %q", out)
	}
	if strings.Count(out, "Total:") < 2 {
		t.Errorf("should render a Total row in both Usage sections, got %q", out)
	}
	if strings.Count(out, "Cached:") < 2 {
		t.Errorf("should render a Cached row in both Usage sections, got %q", out)
	}
	if strings.Contains(out, "Cost") {
		t.Errorf("should render no cost rows, got %q", out)
	}
}

func TestFormat_UsageCachedHiddenWhenZero(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		AgentPromptTokens:     100,
		AgentCompletionTokens: 50,
		AgentTotalTokens:      150,
		SubPromptTokens:       200,
		SubCompletionTokens:   100,
		SubTotalTokens:        300,
	}
	out := Format(s, &th)
	if strings.Contains(out, "Cached:") {
		t.Errorf("should hide Cached rows when zero, got %q", out)
	}
}

func TestFormat_UsageHiddenWhenZero(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{}
	out := Format(s, &th)
	if strings.Contains(out, "Subagents Usage") {
		t.Errorf("should hide Subagents Usage when zero, got %q", out)
	}
}

func TestFormat_EmbeddingEnabled(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		Embedding: EmbeddingInfo{Enabled: true, Model: "text-embedding-3-small"},
	}
	out := Format(s, &th)
	if !strings.Contains(out, "Embedding: "+th.Tag(th.Detail, "active")) {
		t.Errorf("should show an Embedding: active row, got %q", out)
	}
	if strings.Contains(out, th.TagBold(th.Heading, "Embedding\n")) {
		t.Errorf("should not render a standalone Embedding section, got %q", out)
	}
}

func TestFormat_EmbeddingDisabled(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		Embedding: EmbeddingInfo{Enabled: false},
	}
	out := Format(s, &th)
	if !strings.Contains(out, "Embedding: "+th.Tag(th.Dim, "inactive")) {
		t.Errorf("should show an Embedding: inactive row, got %q", out)
	}
	if strings.Contains(out, th.TagBold(th.Heading, "Embedding\n")) {
		t.Errorf("should not render a standalone Embedding section, got %q", out)
	}
}

func TestFormat_EphemeralMsg(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{EphemeralMsg: "Copied!"}
	out := Format(s, &th)
	if !strings.Contains(out, "Copied!") {
		t.Errorf("should contain ephemeral message, got %q", out)
	}
}

func TestFormat_EphemeralMsgEmpty(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{EphemeralMsg: ""}
	out := Format(s, &th)
	if strings.Contains(out, "Copied!") {
		t.Error("should not show ephemeral message when empty")
	}
}

func TestFormat_TotalFallsBackToPromptPlusCompletion(t *testing.T) {
	th := colors.NewDarkTheme()
	s := State{
		AgentPromptTokens:     100,
		AgentCompletionTokens: 50, // provider omitted total_tokens
		SubPromptTokens:       20,
		SubCompletionTokens:   10,
	}
	out := Format(s, &th)
	if strings.Contains(out, "Total: "+th.Tag(th.Detail, "0")) {
		t.Errorf("should not render Total: 0 when prompt/completion are non-zero, got %q", out)
	}
	if !strings.Contains(out, th.Tag(th.Detail, "150")) {
		t.Errorf("agent Total should fall back to 100+50=150, got %q", out)
	}
	if !strings.Contains(out, th.Tag(th.Detail, "30")) {
		t.Errorf("sub Total should fall back to 20+10=30, got %q", out)
	}
}

func TestUsageTotal(t *testing.T) {
	if got := usageTotal(100, 50, 0); got != 150 {
		t.Errorf("usageTotal(100, 50, 0) = %d, want fallback 150", got)
	}
	if got := usageTotal(100, 50, 999); got != 999 {
		t.Errorf("usageTotal(100, 50, 999) = %d, want reported 999", got)
	}
	if got := usageTotal(0, 0, 0); got != 0 {
		t.Errorf("usageTotal(0, 0, 0) = %d, want 0", got)
	}
}

// TestFormat_EphemeralMsgComesFirst pins the status line's POSITION. The pane's
// sections already fill the interior rows the default 120x40 layout gives it, so
// a message rendered after them is scrolled out of the pane entirely — the
// failure invisible exactly when it matters.
func TestFormat_EphemeralMsgComesFirst(t *testing.T) {
	th := colors.NewDarkTheme()
	th.NoColor = true
	out := Format(State{EphemeralMsg: "zoom 2 detail — not saved: write config: disk full", Version: "test", Width: 22}, &th)

	// Wrapped to the pane's width AT THE CALL SITE, not just by wrapText: the
	// block reads as the status line's own lines, none wider than the pane.
	block, _, _ := strings.Cut(out, "\n\n")
	for _, line := range strings.Split(block, "\n") {
		if n := len([]rune(line)); n > 22 {
			t.Errorf("status line %q is %d cells, want <= 22 (the pane's text width)", line, n)
		}
	}

	block2, rest, ok := strings.Cut(out, "\n\n")
	if !ok || !strings.Contains(block2, "zoom 2 detail") {
		t.Fatalf("the status line is not the pane's first block:\n%s", out)
	}
	if !strings.Contains(rest, "yaah") {
		t.Errorf("the pane's sections do not follow the status line:\n%s", out)
	}
	if strings.Contains(rest, "not saved") {
		t.Errorf("the status line is rendered twice (once below the sections, where the default layout clips it):\n%s", out)
	}
}

// TestWrapText pins the wrapping that makes the status line readable in the real
// pane. The load-bearing property is that nothing is LOST: the cause of a failed
// config write is usually its tail (a path, a permission), and a wrap that drops
// it re-creates the blind status line this replaced.
func TestWrapText(t *testing.T) {
	const msg = "zoom 2 detail — not saved: write config: open /home/u/.yaah/config.yaml: permission denied"

	t.Run("every line fits the width", func(t *testing.T) {
		out := wrapText(msg, 22)
		lines := strings.Split(out, "\n")
		if len(lines) < 2 {
			t.Fatalf("a %d-cell message was not wrapped at width 22: %q", len([]rune(msg)), out)
		}
		for _, line := range lines {
			if n := len([]rune(line)); n > 22 {
				t.Errorf("line %q is %d cells, want <= 22", line, n)
			}
		}
		// Nothing dropped: a split word keeps every character.
		squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
		if got, want := squash(out), squash(msg); got != want {
			t.Errorf("the wrap lost characters:\ngot  %q\nwant %q", got, want)
		}
	})

	t.Run("a word wider than the line is split, not dropped", func(t *testing.T) {
		const long = "open /home/u/.yaah/config.yaml ok"
		out := wrapText(long, 10)
		for _, line := range strings.Split(out, "\n") {
			if n := len([]rune(line)); n > 10 {
				t.Fatalf("line %q is %d cells, want <= 10", line, n)
			}
		}
		// Every character of the path survives, across the split.
		squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
		if got, want := squash(out), squash(long); got != want {
			t.Errorf("the split lost characters:\ngot  %q\nwant %q", got, want)
		}
		if !strings.HasSuffix(out, "ok") {
			t.Errorf("the wrap lost the message's tail:\n%s", out)
		}
	})

	t.Run("an unknown width leaves the message alone", func(t *testing.T) {
		if got := wrapText(msg, 0); got != msg {
			t.Errorf("wrapText(width 0) = %q, want the message unchanged", got)
		}
	})
}

// cwdValueIndent is where a wrapped cwd's continuation rows must align inside
// the rendered pane: the cell width of the sessioninfo "  Cwd: " label, i.e. the
// column the value starts at.
const cwdValueIndent = len("  Cwd: ")

// TestFormat_LongCwdWrapsUnderItsValue is the info pane's regression for the
// reported soft-wrap defect (yaah-t12a): with a working directory longer than
// the pane's text width, every continuation row of the cwd starts at the value's
// column rather than at column 0. The wrap happens at the call site — the pane
// threads State.Width down — so it is asserted through Format's output, which is
// exactly what the TextView is handed.
func TestFormat_LongCwdWrapsUnderItsValue(t *testing.T) {
	th := colors.NewDarkTheme()
	th.NoColor = true // plain rows: this pins the indent, not the colour
	const width = 26
	const cwd = "/home/greg/Code/Agentic/Frameworks/goatherdai/yaah"
	out := Format(State{Version: "1.0.0", Cwd: cwd, Width: width}, &th)

	rows := strings.Split(out, "\n")
	start := -1
	for i, r := range rows {
		if strings.HasPrefix(r, "  Cwd: ") {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("no cwd row in the pane text:\n%s", out)
	}
	value := strings.TrimPrefix(rows[start], "  Cwd: ")
	cont := 0
	for _, r := range rows[start+1:] {
		// The cwd is the yaah section's last row; the block ends at the
		// blank separator before "Agent".
		if r == "" || !strings.HasPrefix(r, strings.Repeat(" ", cwdValueIndent)) {
			break
		}
		if strings.HasPrefix(r[cwdValueIndent:], " ") {
			t.Errorf("continuation row opens with a space past the indent: %q", r)
		}
		value += r[cwdValueIndent:]
		cont++
	}
	if cont == 0 {
		t.Fatalf("a %d-cell cwd did not wrap at the %d-cell pane width:\n%s", len(cwd), width, out)
	}
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if got, want := squash(value), squash(cwd); got != want {
		t.Errorf("the wrap lost part of the cwd:\ngot  %q\nwant %q", got, want)
	}
	// Nothing anywhere in the cwd block overruns the pane's text width.
	for _, r := range rows[start : start+1+cont] {
		if n := len([]rune(r)); n > width {
			t.Errorf("cwd row %q is %d cells, want <= %d", r, n, width)
		}
	}
}
