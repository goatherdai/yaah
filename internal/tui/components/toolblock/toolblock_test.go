package toolblock

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/tui/colors"
)

func TestIcon_Known(t *testing.T) {
	tests := []struct{ name, want string }{
		{"read", "📖"},
		{"write", "📝"},
		{"edit", "📝"},
		{"delete", "🧹"},
		{"background_process", "🌀"},
		{"bash", "💻"},
		{"grep", "🔍"},
		{"watch", "⌚"},
		{"todowrite", "✅"},
		{"task", "🔗"},
	}
	for _, tc := range tests {
		if got := Icon(tc.name); got != tc.want {
			t.Errorf("Icon(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestIcon_SingleRuneAndDoubleWidth pins the icon invariant: every icon is
// exactly one rune with no U+FE0F, and tcell reserves two cells for it.
//
// The single-rune and no-U+FE0F checks are the cross-terminal guards:
// emoji-presentation-default glyphs are wide both in tcell's tables and in
// terminals. The width check is narrower in scope: it pins tcell's own cell
// accounting -- the model the real layout/renderer uses -- so it catches a
// regression that swaps in a rune tcell considers narrow. By itself it says
// nothing about how a real terminal paints the glyph.
//
// The failure this guards against is subtle. Text-presentation codepoints such
// as U+270D (writing hand), U+2699 (gear) and U+1F5D1 (wastebasket) are one
// cell wide on their own, so they were written as "codepoint + U+FE0F"
// (variation selector-16) to request emoji presentation. tcell measures that
// composed sequence as two cells, but a terminal that renders the glyph in text
// presentation paints one -- so the layout reserves a cell the screen never
// draws. The row then shifts left by one, the ghost cell is never repainted, and
// the damage shows up as stray or duplicated characters that can bleed into the
// adjacent pane. The icons were also visibly narrower than their neighbours.
//
// A single rune from the emoji-presentation ranges (U+1F300+, or default-emoji
// dingbats such as ✅ U+2705) is measured the same way by tcell and drawn the
// same way by every terminal.
func TestIcon_SingleRuneAndDoubleWidth(t *testing.T) {
	names := []string{
		"read", "write", "edit", "delete", "rmdir", "patch", "sed", "replace",
		"append", "apply_out", "bulk_files", "checksum", "copy", "copy_tree",
		"find", "grep", "glob", "ls", "file_info", "http", "webfetch", "bash",
		"powershell", "git", "diff", "bisect", "go_test", "go_outline",
		"go_refactor", "staticcheck", "go_mod", "json_query", "calculate",
		"todowrite", "question", "plan", "list_subagents", "skill", "role",
		"memory_search", "memory_add", "memory_update", "memory_delete",
		"memory_search_sessions", "background_process", "task", "",
		"mkdir", "move", "move_tree", "tail", "mcp", "subagent_jobs",
		"supervise", "scope_ops", "proposal", "relay", "toolbelt", "wait_for",
		"watch", "workflow_run", "workflow_list", "nonexistent_tool",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			icon := Icon(name)
			if runes := []rune(icon); len(runes) != 1 {
				t.Fatalf("Icon(%q) = %q has %d runes, want 1 (no variation selectors or ZWJ sequences)", name, icon, len(runes))
			}
			if strings.ContainsRune(icon, '\uFE0F') {
				t.Fatalf("Icon(%q) = %q contains U+FE0F; terminals disagree on its width", name, icon)
			}
			if got := renderedWidth(t, icon); got != 2 {
				t.Errorf("Icon(%q) = %q reserves %d cells in tcell's model (SimulationScreen), want 2", name, icon, got)
			}
		})
	}
}

// renderedWidth returns how many cells tview's layout reserves for icon,
// measured in tcell's SimulationScreen model, by rendering icon+"X" and
// locating X.
func renderedWidth(t *testing.T, icon string) int {
	t.Helper()
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	defer sim.Fini()
	sim.SetSize(8, 1)

	tv := tview.NewTextView().SetDynamicColors(false)
	tv.SetText(icon + "X")
	root := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(tv, 0, 1, false)
	root.SetRect(0, 0, 8, 1)
	root.Draw(sim)
	sim.Show()

	cells, width, _ := sim.GetContents()
	for x := 0; x < width; x++ {
		if len(cells[x].Runes) > 0 && cells[x].Runes[0] == 'X' {
			return x
		}
	}
	t.Fatalf("could not locate marker while measuring %q", icon)
	return 0
}

func TestIcon_Unknown(t *testing.T) {
	if got := Icon("nonexistent_tool"); got != "🔧" {
		t.Errorf("Icon(unknown) = %q, want 🔧", got)
	}
}

func TestIcon_EmptyString(t *testing.T) {
	if got := Icon(""); got != "🔧" {
		t.Errorf("Icon(\"\") = %q, want 🔧", got)
	}
}

func TestNew_RunningState(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "read", `{"path":"/foo"}`, &th)
	if b.ID() != "t1" {
		t.Errorf("ID = %q, want t1", b.ID())
	}
	if b.Name() != "read" {
		t.Errorf("Name = %q, want read", b.Name())
	}
	if b.S() != Running {
		t.Errorf("new block should be Running, got %v", b.S())
	}
	if b.IsExpanded() {
		t.Error("new block should be collapsed")
	}
}

func TestComplete(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Complete("ls completed", "file1\nfile2")
	if b.S() != Done {
		t.Errorf("state should be Done, got %v", b.S())
	}
}

func TestFail(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"rm -rf /"}`, &th)
	b.Fail("permission denied", "access denied")
	if b.S() != Error {
		t.Errorf("state should be Error, got %v", b.S())
	}
}

func TestToggle(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "read", `{"path":"/foo"}`, &th)
	if b.IsExpanded() {
		t.Error("should start collapsed")
	}
	b.Toggle()
	if !b.IsExpanded() {
		t.Error("should be expanded after toggle")
	}
	b.Toggle()
	if b.IsExpanded() {
		t.Error("should be collapsed after second toggle")
	}
}

func TestRender_RunningCollapsed(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "read", `{"path":"/foo"}`, &th)
	out := b.Render()
	if !strings.Contains(out, "⟳") {
		t.Errorf("running collapsed should contain ⟳, got %q", out)
	}
	if !strings.Contains(out, "read") {
		t.Errorf("should contain tool name, got %q", out)
	}
	if !strings.Contains(out, `{"path":"/foo"}`) {
		t.Errorf("should contain args, got %q", out)
	}
}

func TestRender_DoneCollapsed(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Complete("ls completed", "file1")
	out := b.Render()
	if !strings.Contains(out, "✓") {
		t.Errorf("done collapsed should contain ✓, got %q", out)
	}
	if strings.Contains(out, "⟳") {
		t.Error("done collapsed should not contain ⟳")
	}
}

func TestRender_ErrorCollapsed(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"bad"}`, &th)
	b.Fail("failed", "error message")
	out := b.Render()
	if !strings.Contains(out, "✗") {
		t.Errorf("error collapsed should contain ✗, got %q", out)
	}
}

func TestRender_Expanded(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Complete("done", "output_line")
	b.Toggle()
	out := b.Render()
	if !strings.Contains(out, "output_line") {
		t.Errorf("expanded should contain result, got %q", out)
	}
	if !strings.Contains(out, "Args:") {
		t.Errorf("expanded should show args section, got %q", out)
	}
	if !strings.Contains(out, "Duration:") {
		t.Errorf("expanded should show duration, got %q", out)
	}
}

func TestRender_ExpandedRunning(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"sleep 10"}`, &th)
	b.Toggle()
	out := b.Render()
	if strings.Contains(out, "Duration:") {
		t.Error("running expanded should not show Duration")
	}
}

func TestRender_ExpandedError(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"bad"}`, &th)
	b.Fail("failed", "the error text")
	b.Toggle()
	out := b.Render()
	if !strings.Contains(out, "the error text") {
		t.Errorf("expanded error should contain error text, got %q", out)
	}
}

func TestDurationStr_SubSecond(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{}`, &th)
	time.Sleep(10 * time.Millisecond)
	b.Complete("done", "")
	if !strings.Contains(b.durationStr(), "ms") {
		t.Errorf("sub-second duration should show ms, got %q", b.durationStr())
	}
}

func TestDurationStr_Second(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{}`, &th)
	b.startTime = time.Now().Add(-2 * time.Second)
	b.Complete("done", "")
	if !strings.Contains(b.durationStr(), "s") {
		t.Errorf("second duration should show s, got %q", b.durationStr())
	}
}

// Restored transcript rows have no persisted timing. SetDurationLabel
// keeps them honest in both the collapsed and expanded views, and an empty
// label restores the measured duration for live blocks.
func TestSetDurationLabel(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Complete("ls completed", "file1")

	collapsed := b.Render()
	if strings.Contains(collapsed, "—") {
		t.Fatalf("default collapsed render should show a measured duration, got %q", collapsed)
	}

	b.SetDurationLabel("—")
	collapsed = b.Render()
	if !strings.Contains(collapsed, "—") || strings.Contains(collapsed, "0ms") {
		t.Errorf("collapsed render ignored the duration label: %q", collapsed)
	}

	b.Toggle()
	expanded := b.Render()
	if !strings.Contains(expanded, "Duration: —") {
		t.Errorf("expanded render ignored the duration label: %q", expanded)
	}

	b.SetDurationLabel("")
	if got := b.Render(); strings.Contains(got, "Duration: —") {
		t.Errorf("empty label should restore the measured duration: %q", got)
	}
}

func TestRenderCtx_Width(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Complete("done", "output")
	b.Toggle()
	wide := b.RenderCtx(colors.RenderCtx{Width: 120, Theme: &th})
	narrow := b.RenderCtx(colors.RenderCtx{Width: 40, Theme: &th})
	// Borderless (yaah-t12a): the expanded block draws no width-sized rule,
	// so the pane width no longer changes the output. A future width-sized
	// border would make these differ and fail here.
	if wide != narrow {
		t.Errorf("borderless output must not depend on width:\nwide=%q\nnarrow=%q", wide, narrow)
	}
}

func TestRender_EmptyArgs(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", "", &th)
	b.Complete("done", "result")
	b.Toggle()
	out := b.Render()
	if strings.Contains(out, "Args:") {
		t.Error("expanded should not show Args section when args empty")
	}
}

// TestRender_EndsWithFullReset pins the tag-leak fix: the collapsed line
// opens color and attribute tags and must close with the full reset
// [-:-:-]. The short form [-] resets only the foreground color in tview,
// leaving attributes active for all following text in the buffer. The rows
// open ToolDetailTag (no ::d since yaah-1616.8), but a full reset stays the
// contract for anything the render appends afterwards.
func TestRender_EndsWithFullReset(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Block)
	}{
		{"running", func(b *Block) {}},
		{"done", func(b *Block) { b.Complete("ok", "") }},
		{"error", func(b *Block) { b.Fail("fail", "boom") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			th := colors.NewDarkTheme()
			b := New("t1", "bash", `{"command":"ls"}`, &th)
			tc.mutate(b)
			out := b.Render()
			if !strings.HasSuffix(out, "[-:-:-]") {
				t.Errorf("collapsed render should end with full reset, got %q", out)
			}
		})
	}
}

// TestIconAndColor_CoverEveryBuiltIn is the drift guard (yaah-ubkc): the
// icon table, the color table, and the capability policy table are three
// hand-maintained lists with no shared source of truth, so a new tool
// silently rendered the generic fallback icon and the dim color — the
// exact drift the bead was filed over. The policy table is the
// authoritative built-in inventory; every name in it must have a real
// icon and color unless it is exempt. Exemptions are explicit and
// explained here, not silent fallbacks.
//
// workflow_run and workflow_list are cmd-level tools (cmd/yaah) registered
// outside internal/tools' leaf registry; their names live in
// toolcontract.CmdLevelToolNames — the registry cmd/yaah's Name(), Admit, and
// belt entries read — and they also carry policy rows in the capability
// table, so the policies loop above covers them too. A new cmd-level tool
// joins the inventory by being registered there, and this test fails its
// coverage until the icon and color entries exist.
func TestIconAndColor_CoverEveryBuiltIn(t *testing.T) {
	th := colors.NewDarkTheme()
	for name := range tools.Policies() {
		t.Run(name, func(t *testing.T) {
			if got := Icon(name); got == "🔧" {
				t.Errorf("built-in %q renders the fallback icon; add a distinct entry to Icon()", name)
			}
			if _, ok := th.ToolColors[name]; !ok {
				t.Errorf("built-in %q renders the MCP fallback color; add an entry to newToolColors()", name)
			}
		})
	}
	for _, name := range toolcontract.CmdLevelToolNames() {
		if got := Icon(name); got == "🔧" {
			t.Errorf("cmd-level tool %q renders the fallback icon; add a distinct entry to Icon()", name)
		}
		if _, ok := th.ToolColors[name]; !ok {
			t.Errorf("cmd-level tool %q renders the MCP fallback color; add an entry to newToolColors()", name)
		}
	}
}

func TestRender_InterruptedCollapsed(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Interrupt()
	out := b.Render()
	if !strings.Contains(out, "⊘") {
		t.Errorf("interrupted collapsed should contain ⊘, got %q", out)
	}
	if !strings.Contains(out, "interrupted") {
		t.Errorf("interrupted collapsed should carry the marker, got %q", out)
	}
	if strings.Contains(out, "⟳") {
		t.Error("interrupted collapsed must not contain the running chevron")
	}
	if b.S() != Interrupted {
		t.Errorf("state = %d, want Interrupted", b.S())
	}
}

func TestRender_InterruptedExpanded(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Toggle()
	b.Interrupt()
	out := b.Render()
	if !strings.Contains(out, "⊘") {
		t.Errorf("interrupted expanded should contain ⊘, got %q", out)
	}
	if !strings.Contains(out, "Interrupted: no result was delivered") {
		t.Errorf("interrupted expanded should explain the marker, got %q", out)
	}
	if strings.Contains(out, "⟳") {
		t.Error("interrupted expanded must not contain the running chevron")
	}
}

func TestIsRunning(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "read", "", &th)
	if !b.IsRunning() {
		t.Error("a fresh block is running")
	}
	b.Interrupt()
	if b.IsRunning() {
		t.Error("an interrupted block is not running")
	}
}

// TestRenderExpanded_ShowsTheFullRawArgs pins why the block keeps the full
// arguments at all: the collapsed row's abbreviation cannot name the file, so
// the expanded view has to.
func TestRenderExpanded_ShowsTheFullRawArgs(t *testing.T) {
	th := colors.NewDarkTheme()
	longPath := "/repo/" + strings.Repeat("nested-", 28) + "target.go"
	b := New("t1", "read", `{"path":"/repo/nested-…`, &th)
	b.SetRawArgs(`{"path":"` + longPath + `"}`)
	b.Toggle()

	out := b.Render()
	if !strings.Contains(out, longPath) {
		t.Errorf("expanded render lost the full path: %q", out)
	}
	if b.RawArgs() != `{"path":"`+longPath+`"}` {
		t.Errorf("RawArgs = %q, want the text SetRawArgs recorded", b.RawArgs())
	}
}

// TestRenderExpanded_CapsTheArgsLines pins the cap and its honesty: a
// pretty-printed call paints at most maxArgsLines argument rows and says how
// many it dropped, so one long call cannot flood the transcript and nothing
// disappears without a trace.
func TestRenderExpanded_CapsTheArgsLines(t *testing.T) {
	th := colors.NewDarkTheme()
	var raw strings.Builder
	raw.WriteString("{")
	for i := 0; i < 60; i++ {
		if i > 0 {
			raw.WriteString(",")
		}
		fmt.Fprintf(&raw, "%q:%d", fmt.Sprintf("k%02d", i), i)
	}
	raw.WriteString("}")
	b := New("t1", "write", `{}`, &th)
	b.SetRawArgs(raw.String())
	b.Toggle()

	out := b.Render()
	// 60 keys plus the two braces pretty-print to 62 lines; the cap keeps the
	// first 40 and states the remaining 22.
	if !strings.Contains(out, "… +22 more lines") {
		t.Errorf("truncation marker missing or miscounted: %q", out)
	}
	content := 0
	for _, line := range strings.Split(out, "\n") {
		// Borderless (yaah-t12a): every argument row opens the detail tag at
		// a 2-space indent; the truncation notice carries it too, so it is
		// counted out by its own text.
		if strings.Contains(line, th.ToolDetailTag()) && !strings.Contains(line, "more lines") {
			content++
		}
	}
	if content != maxArgsLines {
		t.Errorf("painted %d argument lines, want the %d-line cap: %q", content, maxArgsLines, out)
	}
}

// TestRenderExpanded_NonJSONRawArgsPrintsAsIs pins the fallback for arguments
// that are not JSON: they are shown as they arrived, still under the cap.
func TestRenderExpanded_NonJSONRawArgsPrintsAsIs(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `abbrev`, &th)
	b.SetRawArgs("first line\nsecond line")
	b.Toggle()

	out := b.Render()
	for _, want := range []string{"first line", "second line"} {
		if !strings.Contains(out, want) {
			t.Errorf("expanded render lost %q: %q", want, out)
		}
	}
}

// TestSearchText_IncludesTheFullRawArgs pins that a path or pattern the
// abbreviation cut is still findable by search.
func TestSearchText_IncludesTheFullRawArgs(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "read", `{"path":"internal/t…`, &th)
	b.SetRawArgs(`{"path":"internal/tui/components/toolblock/toolblock.go"}`)

	if !strings.Contains(b.SearchText(), "internal/tui/components/toolblock/toolblock.go") {
		t.Errorf("search text lost the full arguments: %q", b.SearchText())
	}
}

// TestRenderExpanded_EmptyRawArgsKeepsTheAbbreviatedLine pins the fallback for
// a block nobody supplied full arguments to: it renders the single Args line
// it always did, not an empty section.
func TestRenderExpanded_EmptyRawArgsKeepsTheAbbreviatedLine(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", `{"command":"ls"}`, &th)
	b.Toggle()

	out := b.Render()
	if n := strings.Count(out, "Args:"); n != 1 {
		t.Fatalf("Args section count = %d, want 1: %q", n, out)
	}
	if !strings.Contains(out, `Args: {"command":"ls"}`) {
		t.Errorf("expanded render lost the abbreviated arguments: %q", out)
	}
}

// The line cap alone cannot bound the paint: json.Indent keeps a string value
// on one line, so a write's whole file arrives as one very long line and
// WordWrap would turn it into thousands of painted rows. The width clip is what
// keeps that call from flooding the pane.
func TestRenderExpanded_ClipsALongArgLine(t *testing.T) {
	th := colors.NewDarkTheme()
	payload := `{"path":"a.go","content":"` + strings.Repeat("x", 100_000) + `"}`
	b := New("t1", "write", `{"path":"a.go"}`, &th)
	b.SetRawArgs(payload)
	b.Toggle()
	out := b.Render()
	if !strings.Contains(out, "…") {
		t.Error("a 100 KB line was not clipped (no ellipsis)")
	}
	for _, line := range strings.Split(out, "\n") {
		if n := len([]rune(line)); n > 600 {
			t.Fatalf("rendered line is %d runes; the width clip did not bound it", n)
		}
	}
}

// The escaped form is what tview's tag parser sees; these two shapes are the
// ones a reviewer flagged as unpinned — a region-tag-shaped `[red]` and a
// bracket-with-quotes payload that tview.Escape's character class leaves alone.
func TestRenderExpanded_KeepsBracketBearingArgsIntact(t *testing.T) {
	th := colors.NewDarkTheme()
	// The pretty-printed line each payload produces, and the form tview must
	// receive for it: the tag-shaped `[red]` gets escaped, the quote-bearing
	// bracket is outside Escape's class and must survive verbatim.
	cases := []struct{ payload, want string }{
		{`{"p":"[red]"}`, tview.Escape(`"p": "[red]"`)},
		{`{"p":"[\"id\"]"}`, `"p": "[\"id\"]"`},
	}
	for _, c := range cases {
		b := New("t1", "bash", "{}", &th)
		b.SetRawArgs(c.payload)
		b.Toggle()
		if !strings.Contains(b.Render(), c.want) {
			t.Errorf("payload %q did not render %q: %q", c.payload, c.want, b.Render())
		}
	}
}

// An empty argument line renders a truly blank row — no gutter, no trailing
// space (yaah-t12a removed the box-drawing border).
func TestRenderExpanded_EmptyArgLineRendersBlankRow(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", "{}", &th)
	b.SetRawArgs("first\n\nthird")
	b.Toggle()
	out := b.Render()
	// "first" ends with the reset tag + newline, then the empty arg line is a
	// bare newline, then "third": a blank row between them, no gutter glyph.
	if !strings.Contains(out, th.ResetTag()+"\n\n") {
		t.Errorf("an empty arg line did not render a blank row: %q", out)
	}
	if strings.Contains(out, "│") {
		t.Errorf("borderless output still draws a gutter glyph: %q", out)
	}
}

// TestRenderExpanded_Borderless pins yaah-t12a: the expanded block draws no
// box-drawing border in any state — no ─ header fill, no │ gutter, no │────
// separator, no ╰──── closing rule. A regression that re-introduces any glyph
// fails here rather than silently restoring the misshapen border.
func TestRenderExpanded_Borderless(t *testing.T) {
	th := colors.NewDarkTheme()
	for _, state := range []string{"running", "done", "error", "interrupted"} {
		b := New("t1", "bash", `{"command":"ls"}`, &th)
		switch state {
		case "done":
			b.Complete("ok", "result line")
		case "error":
			b.Fail("boom", "error text")
		case "interrupted":
			b.Interrupt()
		}
		b.Toggle()
		out := b.Render()
		for _, glyph := range []string{"─", "│", "╰"} {
			if strings.Contains(out, glyph) {
				t.Errorf("%s expanded output still draws border glyph %q: %q", state, glyph, out)
			}
		}
	}
}

func TestRenderExpanded_SingularMoreLine(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("t1", "bash", "{}", &th)
	lines := make([]string, 41)
	for i := range lines {
		lines[i] = `"k": 1`
	}
	b.SetRawArgs(strings.Join(lines, "\n"))
	b.Toggle()
	if !strings.Contains(b.Render(), "+1 more line") {
		t.Errorf("41 lines did not render the singular notice: %q", b.Render())
	}
}

// A restored row passes one string as both args and rawArgs; :search must not
// lowercase it twice.
func TestSearchText_DoesNotDuplicateRestoredArgs(t *testing.T) {
	th := colors.NewDarkTheme()
	args := `{"path":"/very/long/path.go"}`
	b := New("t1", "read", args, &th)
	b.SetRawArgs(args)
	if n := strings.Count(b.SearchText(), args); n != 1 {
		t.Errorf("restored args appear %d times in SearchText; want 1", n)
	}
}

// TestRender_ToolDetailTag pins the themeable detail colour (yaah-1616.8):
// the args/tag/result rows render inside ToolDetailTag — a regression to
// DimTag (or a dropped tag) must fail, not just change the look.
func TestRender_ToolDetailTag(t *testing.T) {
	th := colors.NewDarkTheme()

	t.Run("collapsed row opens the detail tag", func(t *testing.T) {
		b := New("t1", "bash", `{"command":"ls"}`, &th)
		b.Complete("ok", "files")
		out := b.Render()
		if !strings.Contains(out, th.ToolDetailTag()) {
			t.Errorf("collapsed output = %q, want the tool_detail tag", out)
		}
		if strings.Contains(out, th.DimTag()) {
			t.Errorf("collapsed output = %q, a detail row must not fall back to dim", out)
		}
	})

	t.Run("expanded rows open the detail tag", func(t *testing.T) {
		b := New("t1", "bash", `{}`, &th)
		b.Complete("ok", "result line")
		b.Toggle()
		out := b.Render()
		for _, want := range []string{
			th.ToolDetailTag() + "Duration:",
			th.ToolDetailTag() + tview.Escape("result line"),
		} {
			if !strings.Contains(out, want) {
				t.Errorf("expanded output = %q, want %q", out, want)
			}
		}
	})

	t.Run("bracket-bearing result is escaped", func(t *testing.T) {
		b := New("t1", "bash", `{}`, &th)
		b.Complete("ok", "see [red] and [123] tags")
		b.Toggle()
		out := b.Render()
		if !strings.Contains(out, tview.Escape("see [red] and [123] tags")) {
			t.Errorf("expanded output = %q, result brackets must be escaped", out)
		}
	})
}

// TestRenderCtx_LevelExpandsBlocks pins the expansion precedence AS SHIPPED:
// expanded = manual || level >= LevelFull. A manual EXPAND wins at any level
// that paints the block; LevelFull and above FORCE expansion, so a manual
// collapse is inert there (the tri-state override that wins in both
// directions is a follow-up bead under yaah-74ff). The table covers every
// level × manual state so neither the boundary (LevelDetail vs LevelFull)
// nor the forced direction can drift silently.
func TestRenderCtx_LevelExpandsBlocks(t *testing.T) {
	const result = "RESULT-BODY-ONLY-WHEN-EXPANDED"
	for _, level := range []int{colors.LevelOutput, colors.LevelSummary, colors.LevelDetail, colors.LevelFull, colors.LevelEverything} {
		for _, manual := range []bool{false, true} {
			t.Run(fmt.Sprintf("level%d_manual%v", level, manual), func(t *testing.T) {
				th := colors.NewDarkTheme()
				b := New("t1", "bash", `{"command":"ls"}`, &th)
				b.SetRawArgs(`{"command":"ls"}`)
				b.Complete("done", result)
				if manual {
					b.Toggle()
				}
				out := b.RenderCtx(colors.RenderCtx{Width: 80, Theme: &th, Level: level})
				wantExpanded := manual || level >= colors.LevelFull
				if got := strings.Contains(out, result); got != wantExpanded {
					t.Errorf("level %d manual=%v: result body painted=%v, want %v (expanded = manual || level>=LevelFull)",
						level, manual, got, wantExpanded)
				}
			})
		}
	}
}

// TestRender_CollapsedEscapesBracketText pins the collapsed rows' escape:
// args and tag text are arbitrary model- or runner-authored strings, and an
// unescaped [name] run would be read as a tview tag and paint the row wrong
// — the same rule the expanded view's argument lines already follow
// (Robin #659 r2).
func TestRender_CollapsedEscapesBracketText(t *testing.T) {
	th := colors.NewDarkTheme()

	t.Run("running args", func(t *testing.T) {
		b := New("t1", "bash", `echo [red] gotcha`, &th)
		out := b.Render()
		if strings.Contains(out, "[red]") {
			t.Errorf("collapsed running args rendered a live tag: %q", out)
		}
		if !strings.Contains(out, "gotcha") {
			t.Errorf("collapsed running args lost the text: %q", out)
		}
	})

	t.Run("done tag", func(t *testing.T) {
		b := New("t1", "delegate", `{}`, &th)
		b.Complete("sub-agent: reviewer — report — ⚠ [yellow] steering", "ok")
		out := b.Render()
		if strings.Contains(out, "[yellow]") {
			t.Errorf("collapsed done tag rendered a live tag: %q", out)
		}
		if !strings.Contains(out, "steering") {
			t.Errorf("collapsed done tag lost the text: %q", out)
		}
	})

	t.Run("error tag", func(t *testing.T) {
		b := New("t1", "bash", `{}`, &th)
		b.Fail("bash [green] ❌", "boom")
		out := b.Render()
		if strings.Contains(out, "[green]") {
			t.Errorf("collapsed error tag rendered a live tag: %q", out)
		}
		if !strings.Contains(out, "❌") {
			t.Errorf("collapsed error tag lost the text: %q", out)
		}
	})

	t.Run("interrupted args and tag", func(t *testing.T) {
		b := New("t1", "bash", `cat [fuchsia] file`, &th)
		b.Interrupt()
		out := b.Render()
		if strings.Contains(out, "[fuchsia]") {
			t.Errorf("collapsed interrupted row rendered a live tag: %q", out)
		}
		if !strings.Contains(out, "file") {
			t.Errorf("collapsed interrupted row lost the text: %q", out)
		}
	})
}
