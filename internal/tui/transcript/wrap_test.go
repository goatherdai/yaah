package transcript

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// TestWrapTagged_CarriesColorAcrossNewlines pins the multi-line prompt
// defect: every line after the first of a colored item must keep the
// color — tview.WordWrap slices lexically and the pane paints each row
// independently, so the carry is what keeps continuation lines colored.
func TestWrapTagged_CarriesColorAcrossNewlines(t *testing.T) {
	lines := wrapTagged("[#ff00ff]🍖 line one\nline two\nline three[-]", 40)
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d: %q", len(lines), lines)
	}
	for i, ln := range lines {
		if !strings.HasPrefix(ln, "[#ff00ff]") {
			t.Errorf("line %d lost the color: %q", i, ln)
		}
	}
}

func TestWrapTagged_CarriesColorAcrossSoftWrap(t *testing.T) {
	lines := wrapTagged("[#ff00ff]"+strings.Repeat("word ", 30)+"[-]", 20)
	if len(lines) < 2 {
		t.Fatalf("expected a soft wrap, got %q", lines)
	}
	for i, ln := range lines {
		if !strings.HasPrefix(ln, "[#ff00ff]") {
			t.Errorf("soft-wrapped line %d lost the color: %q", i, ln)
		}
	}
}

func TestWrapTagged_ResetStopsCarry(t *testing.T) {
	lines := wrapTagged("[#ff00ff]a\n[-]b\nc", 40)
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %q", lines)
	}
	if !strings.HasSuffix(lines[1], "[-]b") {
		t.Errorf("reset line altered: %q", lines[1])
	}
	if strings.Contains(lines[2], "[#ff00ff]") {
		t.Errorf("color carried past a reset: %q", lines[2])
	}
}

func TestWrapTagged_EscapedBracketsAreLiteral(t *testing.T) {
	tagged := "[#ff00ff]" + tview.Escape("literal [x]\nnext line") + "[-]"
	lines := wrapTagged(tagged, 40)
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %q", lines)
	}
	if !strings.HasPrefix(lines[1], "[#ff00ff]") {
		t.Errorf("continuation lost the color: %q", lines[1])
	}
	if !strings.Contains(lines[0], "[]") {
		t.Errorf("escaped bracket form not preserved: %q", lines[0])
	}
	if strings.Contains(lines[1], "[x]") {
		t.Errorf("literal bracket carried as a tag: %q", lines[1])
	}
}

func TestWrapTagged_DropsLoneTrailingEmpty(t *testing.T) {
	lines := wrapTagged("[#ff00ff]a\n", 40)
	if len(lines) != 1 {
		t.Fatalf("trailing empty segment not dropped: %q", lines)
	}
}

// TestModel_MultiLinePromptRowsCarryColor pins the wiring: the model's
// item wrap path must use the color-carrying wrap, so a submitted
// multi-line prompt paints every row in the user color.
func TestModel_MultiLinePromptRowsCarryColor(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	raw := "first line\nsecond line\nthird line"
	m.Append(PromptItem(th.Tag(th.User, tview.Escape("🍖 "+raw)), raw))
	m.Repaint(40)
	rows := m.Rows()
	colored := 0
	for i, r := range rows {
		if strings.TrimSpace(r) == "" {
			continue // blank separator rows carry no text to color
		}
		if !strings.HasPrefix(r, "["+th.User+"]") {
			t.Errorf("prompt row %d lost the user color: %q", i, r)
		}
		colored++
	}
	if colored < 3 {
		t.Fatalf("expected >=3 colored prompt rows, got %d: %q", colored, rows)
	}
}
