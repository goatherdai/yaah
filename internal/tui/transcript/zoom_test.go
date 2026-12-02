package transcript

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// This file is the zoom ladder's model-level gate (yaah-k4y9, Stage A of
// yaah-74ff). Three properties, each of which a plausible implementation bug
// would break:
//
//   - superset: every rung paints everything the rung below it painted, so
//     zooming in never loses a row the reader was looking at;
//   - inert-cache: two different levels must paint DIFFERENT output. The
//     transcript's caches were already keyed on level before the level reached
//     the renderers, so a setter that never threads Level into RenderCtx
//     re-keys the caches and renders byte-identical output — a silent no-op
//     that only a painted-output comparison catches;
//   - streaming: a mid-stream level change rebuilds coherently and the append
//     fast path inherits the level, so no row is painted twice or left behind.

// zoomFixture builds a transcript carrying one of each content class the
// ladder gates: a chrome marker, a user prompt, two model responses, a settled
// tool block with full args and a result, and a reasoning section. Everything
// is deliberately below the window budgets, so all of it paints.
func zoomFixture(t *testing.T) (*Model, *Pane) {
	t.Helper()
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	m.Append(TextItem("mark: session restored"))
	m.Append(PromptItem("explain the renderer", "explain the renderer"))
	m.Append(MarkdownItem("The renderer wraps items into rows."))
	tb := toolblock.New("t1", "mytool", "mytool --inline-args", &th)
	tb.SetRawArgs(`{"command":"mytool --raw-args"}`)
	tb.Seal(toolblock.Done, "mytool \u00b7 done", "MYTOOL-RESULT-BODY", time.Second)
	m.Append(ToolItem(tb))
	m.Append(ReasoningItem(reasoning.New("r1", "MYTOOL-REASONING-BODY", reasoning.Done, &th)))
	m.Append(MarkdownItem("Wrapping is bounded by the window."))

	p := NewPane(m)
	p.SetBorder(false)
	p.SetRect(0, 0, 90, 40)
	m.Repaint(p.ContentWidth())
	return m, p
}

// paintAt repaints the model at level and returns the screen's painted rows,
// right-trimmed. The level is applied through the model's public setter, the
// same path the app takes.
func paintAt(t *testing.T, m *Model, p *Pane, sim tcell.SimulationScreen, level int) []string {
	t.Helper()
	m.SetLevel(level)
	m.Repaint(p.ContentWidth())
	// Clear before painting: absence assertions must not read a stale cell
	// from the previous level's paint (the loop order would otherwise be
	// load-bearing).
	sim.Clear()
	p.Draw(sim)
	sim.Show()
	return simRows(sim)
}

// simRows reads the simulated screen back as text rows.
func simRows(sim tcell.SimulationScreen) []string {
	cells, w, h := sim.GetContents()
	rows := make([]string, 0, h)
	for y := 0; y < h; y++ {
		var b strings.Builder
		for x := 0; x < w; x++ {
			i := y*w + x
			if i >= len(cells) || len(cells[i].Runes) == 0 {
				b.WriteRune(' ')
				continue
			}
			b.WriteRune(cells[i].Runes[0])
		}
		rows = append(rows, strings.TrimRight(b.String(), " "))
	}
	return rows
}

func newSim(t *testing.T, w, h int) tcell.SimulationScreen {
	t.Helper()
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	t.Cleanup(sim.Fini)
	sim.SetSize(w, h)
	return sim
}

func containsRow(rows []string, want string) bool {
	for _, r := range rows {
		if strings.Contains(r, want) {
			return true
		}
	}
	return false
}

// countRows counts the rows naming want — a row count, not an occurrence
// count, because a collapsed tool row can name the tool twice (name and tag).
func countRows(rows []string, want string) int {
	n := 0
	for _, r := range rows {
		if strings.Contains(r, want) {
			n++
		}
	}
	return n
}

func nonEmpty(rows []string) int {
	n := 0
	for _, r := range rows {
		if strings.TrimSpace(r) != "" {
			n++
		}
	}
	return n
}

// TestZoomLevel_Superset pins the ladder's defining property: content that
// appears at one rung appears at every rung above it, and content absent below
// its rung is genuinely absent (not merely hidden behind a tag).
func TestZoomLevel_Superset(t *testing.T) {
	m, p := zoomFixture(t)
	sim := newSim(t, 90, 40)

	// marker -> the lowest level that paints it.
	markers := []struct {
		name string
		text string
		min  int
	}{
		{"prompt", "explain the renderer", colors.LevelOutput},
		{"model text", "The renderer wraps items into rows.", colors.LevelOutput},
		{"later model text", "Wrapping is bounded by the window.", colors.LevelOutput},
		{"chrome marker", "mark: session restored", colors.LevelSummary},
		{"tool block", "mytool", colors.LevelSummary},
		// The reasoning HEADER is a tool-like line, so it paints at the default
		// rung (yaah-u8pf); the detail rung adds its BODY. No rung exists solely
		// to reveal the block.
		{"reasoning header", reasoning.Label, colors.LevelSummary},
		{"reasoning body", "MYTOOL-REASONING-BODY", colors.LevelDetail},
		{"tool args", `"command"`, colors.LevelFull},
		{"tool result", "MYTOOL-RESULT-BODY", colors.LevelFull},
	}

	painted := make(map[int][]string, colors.MaxLevel+1)
	for level := colors.LevelOutput; level <= colors.MaxLevel; level++ {
		painted[level] = paintAt(t, m, p, sim, level)
	}

	for level := colors.LevelOutput; level <= colors.MaxLevel; level++ {
		for _, mk := range markers {
			got := containsRow(painted[level], mk.text)
			if level >= mk.min && !got {
				t.Errorf("level %d (%s) is missing %s (%q): the ladder must not drop content going up",
					level, colors.LevelName(level), mk.name, mk.text)
			}
			if level < mk.min && got {
				t.Errorf("level %d (%s) paints %s (%q), which belongs to level %d",
					level, colors.LevelName(level), mk.name, mk.text, mk.min)
			}
		}
	}

	// Rows only accumulate as the level rises: no rung repaints content away.
	prev := -1
	for level := colors.LevelOutput; level <= colors.MaxLevel; level++ {
		n := nonEmpty(painted[level])
		if prev >= 0 && n < prev {
			t.Errorf("level %d painted %d rows, fewer than level %d's %d", level, n, level-1, prev)
		}
		prev = n
	}
}

// TestZoomLevel_OutputPaintsConversationOnly is the acceptance criterion's
// L0 reading: a prompt and the model's own markdown, and nothing else — no
// tool rows, no reasoning, no chrome markers.
func TestZoomLevel_OutputPaintsConversationOnly(t *testing.T) {
	m, p := zoomFixture(t)
	sim := newSim(t, 90, 40)
	rows := paintAt(t, m, p, sim, colors.LevelOutput)

	for _, want := range []string{"explain the renderer", "The renderer wraps items into rows."} {
		if !containsRow(rows, want) {
			t.Errorf("output level dropped conversation text %q", want)
		}
	}
	for _, unwanted := range []string{"mytool", "MYTOOL-RESULT-BODY", "MYTOOL-REASONING-BODY", "mark: session restored"} {
		if containsRow(rows, unwanted) {
			t.Errorf("output level painted %q; level 0 is prompts and model text only", unwanted)
		}
	}
}

// TestZoomLevel_LevelChangesPaintDifferently is the inert-cache guard. The
// render caches key on the level whether or not the level reaches the
// renderers, so an implementation that sets Model.level without threading it
// into colors.RenderCtx renders identical output at every level. Comparing
// painted output — not cache keys, not item rows — is what catches that.
func TestZoomLevel_LevelChangesPaintDifferently(t *testing.T) {
	m, p := zoomFixture(t)
	sim := newSim(t, 90, 40)

	// Every adjacent pair must paint differently: a pair that paints the same
	// rows is the inert-cache class this test exists for (the level never
	// reached the renderers). The retired level 4 is outside the sweep — it is
	// dormant, and with no loaded spool it paints exactly what level 3 paints
	// (yaah-fhot).
	for level := colors.LevelOutput; level < colors.LevelFull; level++ {
		lower := strings.Join(paintAt(t, m, p, sim, level), "\n")
		upper := strings.Join(paintAt(t, m, p, sim, level+1), "\n")
		if lower == upper {
			t.Errorf("levels %d and %d painted identical output: the level never reached the renderers (inert cache key)",
				level, level+1)
		}
	}
}

// TestZoomLevel_StreamingConsistency pins the two streaming paths: the append
// fast path inherits the level (a suppressed item appends no rows), and a
// level change mid-stream rebuilds the window so every item appears exactly
// once.
func TestZoomLevel_StreamingConsistency(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	p := NewPane(m)
	p.SetBorder(false)
	p.SetRect(0, 0, 90, 40)
	w := p.ContentWidth()

	m.SetLevel(colors.LevelOutput)
	m.Append(PromptItem("stream a tool call", "stream a tool call"))
	m.Append(MarkdownItem("Streaming the first chunk."))
	m.Repaint(w)
	painted := m.PaintedText()
	if !strings.Contains(painted, "Streaming the first chunk.") {
		t.Fatalf("output level dropped the streamed text: %q", painted)
	}

	// A tool call arrives mid-stream on the append fast path: it must paint
	// nothing at the output level, and its end must not resurrect it.
	renders := m.FullRenders()
	tb := toolblock.New("k1", "mytool", "mytool --inline-args", &th)
	tb.SetRawArgs(`{"command":"mytool --raw-args"}`)
	m.Append(ToolItem(tb))
	m.Repaint(w)
	if m.FullRenders() != renders {
		t.Fatalf("tool start took the full-render path (%d -> %d)", renders, m.FullRenders())
	}
	if strings.Contains(m.PaintedText(), "mytool") {
		t.Fatalf("a tool row painted at the output level: %q", m.PaintedText())
	}
	m.SettleTool("k1", ToolEnd{Summary: "mytool \u00b7 done", Result: "MYTOOL-RESULT-BODY", Duration: time.Second})
	m.Repaint(w)
	if strings.Contains(m.PaintedText(), "mytool") {
		t.Fatalf("the settled tool row painted at the output level: %q", m.PaintedText())
	}

	// More streaming after the level change: no duplicate or stale rows.
	// Streaming granularity: the app appends one markdown item per token
	// flush (there is no in-place markdown mutation), so "mid-stream" is a
	// level flip BETWEEN flushes — the sequence pinned here. The flip must
	// cost exactly ONE full render (SetLevel dirties the whole window), and
	// the next flush must ride the append fast path again.
	renders = m.FullRenders()
	if !m.SetLevel(colors.LevelSummary) {
		t.Fatal("SetLevel to the summary level reported no change")
	}
	m.Append(MarkdownItem("Streaming the second chunk."))
	m.Repaint(w)
	if got := m.FullRenders(); got != renders+1 {
		t.Fatalf("the level change + append took %d full renders, want exactly 1 (SetLevel must dirtyFull)", got-renders)
	}
	renders = m.FullRenders()
	m.Append(MarkdownItem("Streaming the third chunk."))
	m.Repaint(w)
	if got := m.FullRenders(); got != renders {
		t.Fatalf("the post-rebuild flush took the full-render path (%d -> %d)", renders, got)
	}
	rows := strings.Split(m.PaintedText(), "\n")
	if got := countRows(rows, "mytool"); got != 1 {
		t.Fatalf("the tool block painted %d rows after the level change, want exactly 1:\n%s", got, m.PaintedText())
	}
	for _, want := range []string{"Streaming the first chunk.", "Streaming the second chunk.", "Streaming the third chunk."} {
		if got := countRows(rows, want); got > 1 {
			t.Errorf("%q painted %d times (duplicate rows)", want, got)
		}
	}

	// And a level change back down removes it again, leaving the stream intact.
	if !m.SetLevel(colors.LevelOutput) {
		t.Fatal("SetLevel back to the output level reported no change")
	}
	m.Repaint(w)
	if strings.Contains(m.PaintedText(), "mytool") {
		t.Fatalf("the tool row survived a zoom-out: %q", m.PaintedText())
	}
	if !strings.Contains(m.PaintedText(), "Streaming the second chunk.") {
		t.Fatalf("zooming out lost streamed text: %q", m.PaintedText())
	}
}

// TestSetLevel_ClampsAndReports pins the setter's contract: the ladder is
// clamped at both ends, and a no-op change reports false so the app can say
// "already at the top" instead of repainting for nothing.
func TestSetLevel_ClampsAndReports(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	if got := m.Level(); got != colors.DefaultLevel {
		t.Fatalf("fresh model level = %d, want the default %d", got, colors.DefaultLevel)
	}
	if m.SetLevel(colors.DefaultLevel) {
		t.Error("SetLevel to the current level reported a change")
	}
	t.Run("clamps low", func(t *testing.T) {
		if !m.SetLevel(-5) {
			t.Fatal("SetLevel below the ladder reported no change")
		}
		if got := m.Level(); got != colors.LevelOutput {
			t.Errorf("level = %d, want the bottom rung %d", got, colors.LevelOutput)
		}
	})
	t.Run("clamps high", func(t *testing.T) {
		// The RENDER bound, one rung above the ladder's top: the model keeps
		// accepting the retired everything rung so the dormant spool reader stays
		// exercisable (yaah-fhot), and colors.ClampLevel is what a reader's step
		// stops at.
		if !m.SetLevel(99) {
			t.Fatal("SetLevel above the ladder reported no change")
		}
		if got := m.Level(); got != colors.MaxRenderLevel {
			t.Errorf("level = %d, want the render bound %d", got, colors.MaxRenderLevel)
		}
		if got := colors.ClampLevel(99); got != colors.MaxLevel {
			t.Errorf("ClampLevel(99) = %d, want the ladder's top %d", got, colors.MaxLevel)
		}
	})
}
