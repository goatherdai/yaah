package messages

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/tui/lolcat"
)

func TestRender_Empty(t *testing.T) {
	th := colors.NewDarkTheme()
	if out := Render(Item{}, colors.RenderCtx{Width: 80, Theme: &th}); out != "" {
		t.Errorf("an empty item should emit nothing, got %q", out)
	}
}

func TestRender_TextOnly(t *testing.T) {
	th := colors.NewDarkTheme()
	rctx := colors.RenderCtx{Width: 80, Theme: &th}
	out := Render(Item{Text: "Hello, world"}, rctx)
	if !strings.Contains(out, "Hello, world") {
		t.Errorf("should contain text, got %q", out)
	}
	if !strings.HasPrefix(out, "\n") || !strings.HasSuffix(out, "\n\n") {
		t.Errorf("text emission must open with a separator and close with a blank hand-off, got %q", out)
	}
}

func TestRender_ToolBlock(t *testing.T) {
	th := colors.NewDarkTheme()
	tb := toolblock.New("t1", "bash", `{"command":"ls"}`, &th)
	tb.Complete("done", "output")
	out := Render(Item{ToolBlock: tb}, colors.RenderCtx{Width: 80, Theme: &th})
	if !strings.Contains(out, "bash") {
		t.Errorf("should contain tool name, got %q", out)
	}
	if !strings.HasSuffix(out, "\n") {
		t.Errorf("tool emission must end with a newline, got %q", out)
	}
}

func TestRender_ReasoningBlock(t *testing.T) {
	th := colors.NewDarkTheme()
	rb := reasoning.New("r1", "model thoughts", reasoning.Done, &th)
	out := Render(Item{ReasBlock: rb}, colors.RenderCtx{Width: 80, Theme: &th})
	plain := lolcat.StripTags(out)
	if !strings.Contains(plain, reasoning.Label) {
		t.Errorf("should contain reasoning label, got %q", plain)
	}
}

func TestRender_MixedBlocks(t *testing.T) {
	th := colors.NewDarkTheme()
	tb := toolblock.New("t1", "read", `{"path":"/foo"}`, &th)
	tb.Complete("done", "content")
	rb := reasoning.New("r1", "thoughts", reasoning.Done, &th)
	rctx := colors.RenderCtx{Width: 80, Theme: &th}

	out := Render(Item{Text: "User: do something"}, rctx)
	if !strings.Contains(out, "User: do something") {
		t.Error("should contain user text")
	}
	if !strings.Contains(Render(Item{ToolBlock: tb}, rctx), "read") {
		t.Error("should contain tool")
	}
	if plain := lolcat.StripTags(Render(Item{ReasBlock: rb}, rctx)); !strings.Contains(plain, reasoning.Label) {
		t.Error("should contain reasoning")
	}
}

func TestRender_WidthPropagation(t *testing.T) {
	th := colors.NewDarkTheme()
	tb := toolblock.New("t1", "bash", `{"command":"ls"}`, &th)
	tb.Complete("done", "out")
	tb.Toggle()
	wide := Render(Item{ToolBlock: tb}, colors.RenderCtx{Width: 120, Theme: &th})
	narrow := Render(Item{ToolBlock: tb}, colors.RenderCtx{Width: 40, Theme: &th})
	// Borderless tool output (yaah-t12a): no width-sized rule, so the pane
	// width no longer changes the rendered block.
	if wide != narrow {
		t.Errorf("borderless output must not depend on width:\nwide=%q\nnarrow=%q", wide, narrow)
	}
}

// TestBlockHeaders_ShareTheSiblingPrefix pins the ONE shape a reasoning header
// and a tool block header duplicate rather than share (yaah-u8pf review): a
// 2-space indent, the theme's colour tag, the state glyph, ONE space, the icon,
// ONE space, the name, then the reset tag. Extracting a helper across the two
// components would have tied two independently-themable headers (and two
// different glyph/icon sets) together to save four bytes of overlap, so the
// duplication is PINNED instead: an edit to either header that breaks the
// sibling reading — the indent, the glyph placement, the single spaces, the
// reset position — fails here, which is the only thing the reasoning component's
// "reads as one more block in the stream" claim rests on.
func TestBlockHeaders_ShareTheSiblingPrefix(t *testing.T) {
	th := colors.NewDarkTheme()
	rctx := colors.RenderCtx{Width: 80, Theme: &th}

	tool := toolblock.New("t1", "bash", `{"command":"ls"}`, &th)
	tool.Complete("done", "output")
	reas := reasoning.New("r1", "a thought", reasoning.Done, &th)

	// shape returns the header's first PAINTED line plus its tag-stripped fields
	// (glyph, icon, name) — the reading order, independent of the tags. The
	// reasoning item opens with a separator row, so the first line is skipped
	// when it is blank.
	shape := func(t *testing.T, out string) (string, []string) {
		t.Helper()
		var line string
		for _, l := range strings.Split(out, "\n") {
			if strings.TrimSpace(lolcat.StripTags(l)) == "" {
				continue
			}
			line = l
			break
		}
		fields := strings.Fields(lolcat.StripTags(line))
		if len(fields) < 3 {
			t.Fatalf("header line has fewer than three readable fields: %q", line)
		}
		return line, fields
	}

	toolLine, toolFields := shape(t, Render(Item{ToolBlock: tool}, rctx))
	reasLine, reasFields := shape(t, Render(Item{ReasBlock: reas}, rctx))

	for _, c := range []struct {
		what  string
		line  string
		hex   string
		icon  string
		label string
		glyph string
	}{
		{"tool block", toolLine, th.ToolHex(tool.Name()), toolFields[1], toolFields[2], toolFields[0]},
		{"reasoning", reasLine, th.ReasoningHex(), reasFields[1], reasFields[2], reasFields[0]},
	} {
		if c.icon != toolblock.Icon(tool.Name()) && c.what == "tool block" {
			t.Errorf("the tool header's icon field %q is not the block's icon", c.icon)
		}
		want := "  [" + c.hex + "]" + c.glyph + " " + c.icon + " " + c.label + th.ResetTag()
		if !strings.HasPrefix(c.line, want) {
			t.Errorf("%s header prefix = %q, want it to start with %q", c.what, c.line, want)
		}
	}

	// Both blocks are Done, so both paint the same check in the same position —
	// the glyph is what makes a reader see two siblings rather than two widgets.
	if toolFields[0] != reasFields[0] {
		t.Errorf("Done blocks paint different glyphs: tool %q, reasoning %q", toolFields[0], reasFields[0])
	}
}

// (yaah-u8pf): a reasoning block must stand out from the blocks around it, so
// its emission hands itself a leading blank row and closes with a blank hand-off
// row. It is the shape a text item already had; a tool block deliberately keeps
// its tight one so the two stay distinguishable in a stream of calls.
func TestRender_ReasoningSeparatedByBlankRows(t *testing.T) {
	th := colors.NewDarkTheme()
	rctx := colors.RenderCtx{Width: 80, Theme: &th}

	out := Render(Item{ReasBlock: reasoning.New("r1", "thoughts", reasoning.Done, &th)}, rctx)
	if !strings.HasPrefix(out, "\n") {
		t.Errorf("a reasoning item must open with a separator row, got %q", out)
	}
	if !strings.HasSuffix(out, "\n\n") {
		t.Errorf("a reasoning item must close with a blank hand-off row, got %q", out)
	}

	tb := toolblock.New("t1", "bash", `{"command":"ls"}`, &th)
	tb.Complete("done", "out")
	toolOut := Render(Item{ToolBlock: tb}, rctx)
	if strings.HasPrefix(toolOut, "\n") || strings.HasSuffix(toolOut, "\n\n") {
		t.Errorf("the tool block gained a separator of its own: %q", toolOut)
	}
}
