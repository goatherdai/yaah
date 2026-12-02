package reasoning

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
)

// reasoning_test.go — the reasoning block's rendered contract (yaah-u8pf): a
// TOOL-LIKE header (state glyph + brain icon + label in ONE themeable colour)
// whose body follows the manual toggle and the detail rung, painted borderless
// like the tool block from yaah-t12a.

// hexTagCount counts the colour tags that carry a hex value. A lolcat rainbow
// emits one per rune; a themed header emits exactly one. Counting is how the
// "single themeable colour" requirement is asserted independently of which
// colour the theme holds.
func hexTagCount(s string) int { return strings.Count(s, "[#") }

// TestNew_RunningIsTheLiveShape pins the live shape: the caller that builds a
// block for a streaming phase passes Running, and the block stays collapsed with
// the id and text it was handed. The state is an ARGUMENT of the one constructor
// (yaah-u8pf review), so this test and its Done sibling below pin the two states
// a caller can ask for instead of two constructors.
func TestNew_RunningIsTheLiveShape(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "some reasoning", Running, &th)
	if b == nil {
		t.Fatal("New returned nil")
	}
	if b.ID() != "r1" {
		t.Errorf("ID = %q, want %q", b.ID(), "r1")
	}
	if b.IsExpanded() {
		t.Error("new block should be collapsed")
	}
	// The live shape: a block created for a streaming phase is RUNNING until its
	// phase seals.
	if !b.IsRunning() {
		t.Error("a Running block must report running")
	}
	if got := b.S(); got != Running {
		t.Errorf("state = %v, want Running", got)
	}
}

// TestNew_DoneIsTheResumedShape pins the resumed shape: a block restored from
// history comes from a turn that already finished, so it never paints as
// running — and it keeps the stored text it was given.
func TestNew_DoneIsTheResumedShape(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("history-reason-0", "restored thinking", Done, &th)
	if b.IsRunning() {
		t.Error("a Done block must not report running")
	}
	if got := b.S(); got != Done {
		t.Errorf("state = %v, want Done", got)
	}
	if got := b.Content(); got != "restored thinking" {
		t.Errorf("Content = %q, want the resumed text", got)
	}
}

func TestFinish(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "reasoning", Running, &th)
	if !b.Finish() {
		t.Fatal("Finish on a running block reported no change")
	}
	if b.IsRunning() {
		t.Error("the block is still running after Finish")
	}
	// The seal write is retried, so a second Finish must be a quiet no-op
	// rather than a second state change (and a second repaint).
	if b.Finish() {
		t.Error("a second Finish reported a state change")
	}
}

func TestToggle(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "reasoning", Running, &th)
	if b.IsExpanded() {
		t.Error("should start collapsed")
	}
	b.Toggle()
	if !b.IsExpanded() {
		t.Error("should be expanded after Toggle")
	}
	b.Toggle()
	if b.IsExpanded() {
		t.Error("should be collapsed after second Toggle")
	}
}

// TestRenderCollapsed_RunningPaintsChevronAndBrain pins the running header: the
// FULL chevron the tool blocks use while a call runs, the brain icon, and the
// label — in that order, so it reads as `⟳ 🧠 Reasoning` beside `⟳ 🔧 bash`.
func TestRenderCollapsed_RunningPaintsChevronAndBrain(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "some reasoning", Running, &th)
	out := b.Render()
	if !strings.Contains(out, Icon) {
		t.Errorf("running header lost the brain icon %q: %q", Icon, out)
	}
	if !strings.Contains(out, "⟳") {
		t.Errorf("running header lost the running chevron: %q", out)
	}
	if strings.Contains(out, "✓") {
		t.Errorf("a running block painted the completed check: %q", out)
	}
	if !strings.Contains(out, Label) {
		t.Errorf("header lost the label %q: %q", Label, out)
	}
	if strings.Contains(out, "some reasoning") {
		t.Errorf("the collapsed header painted the body: %q", out)
	}
	// The exact header, so the glyph/icon/label order and the single colour tag
	// cannot drift apart.
	if want := "  [#cc99ff]⟳ " + Icon + " " + Label + "[-:-:-]"; out != want {
		t.Errorf("running header = %q, want %q", out, want)
	}
}

// TestRenderCollapsed_DonePaintsCompletedCheck pins the settled header: the same
// glyph a Done tool block paints, in the same position.
func TestRenderCollapsed_DonePaintsCompletedCheck(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("history-reason-0", "some reasoning", Done, &th)
	out := b.Render()
	if !strings.Contains(out, "✓") {
		t.Errorf("settled header lost the completed check: %q", out)
	}
	if strings.Contains(out, "⟳") {
		t.Errorf("a settled block still paints the running chevron: %q", out)
	}
	if want := "  [#cc99ff]✓ " + Icon + " " + Label + "[-:-:-]"; out != want {
		t.Errorf("settled header = %q, want %q", out, want)
	}
}

// TestRender_HeaderUsesOneThemeColor is the anti-rainbow pin: the header paints
// in ONE colour resolved from the theme — the same colour for glyph, icon and
// label — so a theme controls it and a per-rune rainbow (which no theme could
// reach) cannot come back.
func TestRender_HeaderUsesOneThemeColor(t *testing.T) {
	base := colors.NewDarkTheme()

	t.Run("theme colour reaches the header", func(t *testing.T) {
		th := base
		th.Reasoning = "#123456"
		out := New("r1", "body", Running, &th).Render()
		if !strings.Contains(out, "[#123456]") {
			t.Errorf("header does not carry the theme's reasoning colour: %q", out)
		}
		if got := hexTagCount(out); got != 1 {
			t.Errorf("header paints %d hex colour tags, want exactly 1 (a rainbow emits one per rune): %q", got, out)
		}
		if got := th.ReasoningHex(); got != "#123456" {
			t.Errorf("ReasoningHex() = %q, want the theme value", got)
		}
	})

	t.Run("rainbow is gone in every state", func(t *testing.T) {
		th := base
		for _, b := range []*Block{New("r1", "body", Running, &th), New("r2", "body", Done, &th)} {
			if got := hexTagCount(b.Render()); got != 1 {
				t.Errorf("state %v paints %d hex colour tags, want exactly 1: %q", b.S(), got, b.Render())
			}
		}
	})

	t.Run("both builtin themes resolve a colour", func(t *testing.T) {
		for name, th := range map[string]colors.Theme{"dark": colors.NewDarkTheme(), "light": colors.NewLightTheme()} {
			if got := th.ReasoningHex(); got == "" {
				t.Errorf("%s theme has no reasoning colour", name)
			}
			if out := New("r1", "body", Running, &th).Render(); !strings.Contains(out, "["+th.ReasoningHex()+"]") {
				t.Errorf("%s theme's reasoning colour never reached the header: %q", name, out)
			}
		}
	})
}

// TestRenderExpanded_IsBorderless pins the shape shared with the tool block
// (yaah-t12a): a header line, then the body as plain text at a 2-space indent —
// no │ gutter, no ─ rule, no ╰ closing rule.
func TestRenderExpanded_IsBorderless(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "the model thought about this\nand then some", Done, &th)
	b.Toggle()
	out := b.Render()

	for _, rule := range []string{"│", "╰", "─", "▼"} {
		if strings.Contains(out, rule) {
			t.Errorf("expanded render still draws the box rule %q: %q", rule, out)
		}
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 3 {
		t.Fatalf("expanded render = %d lines, want a header and two body lines: %q", len(lines), out)
	}
	if !strings.HasPrefix(lines[0], "  ") || !strings.Contains(lines[0], Label) {
		t.Errorf("first line is not the indented header: %q", lines[0])
	}
	for i, want := range []string{"  the model thought about this", "  and then some"} {
		if got := lines[i+1]; got != want {
			t.Errorf("body line %d = %q, want %q", i, got, want)
		}
	}
	// The header line is the collapsed rendering, unchanged: expanding the body
	// must not restyle the line the reader keeps looking at.
	if got, want := lines[0], b.header(); got != want {
		t.Errorf("expanded header = %q, want the collapsed header %q", got, want)
	}
}

// TestRenderExpanded_EscapesBrackets pins that a bracket-bearing thought paints
// literally: tview would otherwise read `[red]` as a tag and drop the text,
// which is the rule the tool block's args and results already follow.
func TestRenderExpanded_EscapesBrackets(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "see [red] and [1]", Done, &th)
	b.Toggle()
	out := b.Render()
	if hexTagCount(out) != 1 {
		t.Errorf("body text introduced a colour tag: %q", out)
	}
	if !strings.Contains(out, "[]") {
		t.Errorf("body text was not escaped: %q", out)
	}
}

// TestShowsBody pins the single expansion rule the renderer and the model
// share: the reader's toggle, or the zoom ladder's detail rung.
func TestShowsBody(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "body", Done, &th)
	tests := []struct {
		level int
		want  bool
	}{
		{colors.LevelOutput, false},
		{colors.LevelSummary, false},
		{colors.LevelDetail, true},
		{colors.LevelFull, true},
		{colors.LevelEverything, true},
	}
	for _, tt := range tests {
		if got := b.ShowsBody(tt.level); got != tt.want {
			t.Errorf("ShowsBody(%d) = %v, want %v", tt.level, got, tt.want)
		}
	}
	b.Toggle()
	for _, tt := range tests {
		if !b.ShowsBody(tt.level) {
			t.Errorf("an unfolded block reports no body at level %d", tt.level)
		}
	}
}

// TestRenderCtx_LevelDrivesTheBody pins the two halves of requirement 6: the
// HEADER paints at the default (summary) level with no toggle, and the BODY is
// what the detail rung adds — there is no rung that exists to reveal the block.
func TestRenderCtx_LevelDrivesTheBody(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "REASONING-BODY-TOKEN", Done, &th)

	summary := b.RenderCtx(colors.RenderCtx{Theme: &th, Level: colors.LevelSummary})
	if !strings.Contains(summary, Label) {
		t.Errorf("the default level did not paint the reasoning header: %q", summary)
	}
	if strings.Contains(summary, "REASONING-BODY-TOKEN") {
		t.Errorf("the default level painted the body: %q", summary)
	}

	detail := b.RenderCtx(colors.RenderCtx{Theme: &th, Level: colors.LevelDetail})
	if !strings.Contains(detail, Label) {
		t.Errorf("the detail level dropped the header: %q", detail)
	}
	if !strings.Contains(detail, "REASONING-BODY-TOKEN") {
		t.Errorf("the detail level did not paint the body: %q", detail)
	}
}

// TestRenderCtx_ToggleExpandsAtTheDefaultLevel pins that Ctrl+R still works on
// its own: the body follows the manual toggle without a level change.
func TestRenderCtx_ToggleExpandsAtTheDefaultLevel(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "TOGGLE-BODY-TOKEN", Done, &th)
	rctx := colors.RenderCtx{Theme: &th, Level: colors.LevelSummary}
	if got := b.RenderCtx(rctx); strings.Contains(got, "TOGGLE-BODY-TOKEN") {
		t.Fatalf("the body painted before the toggle: %q", got)
	}
	b.Toggle()
	if got := b.RenderCtx(rctx); !strings.Contains(got, "TOGGLE-BODY-TOKEN") {
		t.Fatalf("the toggle did not expand the body at the default level: %q", got)
	}
}

func TestRenderCtx_ZeroWidth(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "content", Done, &th)
	b.Toggle()
	// Width sizes nothing in the borderless shape; the render must not depend on
	// it (a width-sized rule was the box the shape dropped).
	for _, w := range []int{0, -10, 120} {
		if got, want := b.RenderCtx(colors.RenderCtx{Width: w, Theme: &th}), b.Render(); got != want {
			t.Errorf("RenderCtx(width=%d) = %q, want the width-independent %q", w, got, want)
		}
	}
}

func TestNoColor_HeaderHasNoTags(t *testing.T) {
	th := colors.NewDarkTheme()
	th.NoColor = true
	out := New("r1", "reasoning", Running, &th).Render()
	if strings.Contains(out, "[#") || strings.Contains(out, "[-") {
		t.Errorf("NoColor render should not contain tags, got %q", out)
	}
	if !strings.Contains(out, Label) {
		t.Errorf("NoColor render lost the label: %q", out)
	}
}

func TestExpandedContent_Multiline(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "line1\nline2\nline3", Done, &th)
	b.Toggle()
	out := b.Render()
	for _, want := range []string{"line1", "line2", "line3"} {
		if !strings.Contains(out, want) {
			t.Errorf("expanded render lost %q: %q", want, out)
		}
	}
}

// TestExpandedContent_BlankLineSurvives pins that a paragraph break inside a
// phase stays a blank row rather than becoming an indented empty one.
func TestExpandedContent_BlankLineSurvives(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "para one\n\npara two", Done, &th)
	b.Toggle()
	lines := strings.Split(b.Render(), "\n")
	if len(lines) != 4 {
		t.Fatalf("render = %d lines, want header + 3 body rows: %q", len(lines), b.Render())
	}
	if lines[2] != "" {
		t.Errorf("the paragraph break painted %q, want an empty row", lines[2])
	}
}

// TestExpandedContent_TrailingNewlineAddsNoBlankRow pins that a phase whose
// stored text ends in a newline paints the same rows as one that does not
// (yaah-u8pf review). Both sources of text can carry the trailing break: a
// streamed phase's last delta, and a resumed row read back out of memory.
//
// The renderer splits the content, so a trailing content newline yields a final
// empty element that writes a bare "\n" of its own — the render then ends in one
// newline per trailing content newline. Dropping exactly one of them
// (strings.TrimSuffix) left the rest in place, and the caller's emission
// (messages.EmitItem appends "\n\n") turned that leftover into an extra BLANK
// row INSIDE the item, between the body and the hand-off row.
func TestExpandedContent_TrailingNewlineAddsNoBlankRow(t *testing.T) {
	th := colors.NewDarkTheme()
	clean := New("r1", "the thought", Done, &th)
	clean.Toggle()
	want := clean.Render()
	// The reference must itself be header + one body row, or "identical to the
	// clean render" would be satisfied by a shape that already carries the blank.
	if got := len(strings.Split(want, "\n")); got != 2 {
		t.Fatalf("the fixture paints %d lines, want header + one body row: %q", got, want)
	}

	for _, content := range []string{"the thought\n", "the thought\n\n", "the thought\n\n\n"} {
		b := New("r1", content, Done, &th)
		b.Toggle()
		got := b.Render()
		if got != want {
			t.Errorf("content with %d trailing newline(s) rendered %q, want the newline-free %q",
				strings.Count(content, "\n"), got, want)
		}
		if n := len(strings.Split(got, "\n")); n != 2 {
			t.Errorf("content with %d trailing newline(s) painted %d lines, want header + one body row: %q",
				strings.Count(content, "\n"), n, got)
		}
	}
}

func TestRender_RoundTripsCollapsedToExpanded(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("r1", "content", Done, &th)
	collapsed := b.Render()
	b.Toggle()
	expanded := b.Render()
	b.Toggle()
	collapsed2 := b.Render()
	if collapsed != collapsed2 {
		t.Error("collapsed render should be idempotent after toggle round-trip")
	}
	if collapsed == expanded {
		t.Error("collapsed and expanded renders should differ")
	}
}

// TestSetContent pins the live-capture seam (yaah-ztz5): a block's text grows
// after construction without disturbing its identity, its expansion, or its
// state — so a resumed block and a streamed one render from the same fields.
func TestSetContent(t *testing.T) {
	th := colors.NewDarkTheme()
	b := New("live-reason-1", "first", Running, &th)
	b.Toggle() // the reader unfolded it mid-stream

	b.SetContent("first and second")

	if got := b.Content(); got != "first and second" {
		t.Errorf("Content = %q, want the written text", got)
	}
	if got := b.SearchText(); got != "first and second" {
		t.Errorf("SearchText = %q, want the written text (search reads the raw block)", got)
	}
	if !b.IsExpanded() {
		t.Error("SetContent collapsed the block: it must not disturb the reader's expansion")
	}
	if !b.IsRunning() {
		t.Error("SetContent settled the block: only Finish may do that")
	}
	if got := b.ID(); got != "live-reason-1" {
		t.Errorf("ID = %q, want it unchanged", got)
	}
	b.Toggle()
	if got := b.Render(); got == "" {
		t.Error("Render returned empty after SetContent")
	}
}
