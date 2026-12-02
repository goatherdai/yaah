package transcript

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/rivo/tview"
)

// This file is the hanging-indent gate for the transcript wrap path
// (yaah-t12a). A tool block's args and result render at a 2-space indent
// under the icon/label header; before this, one long line soft-wrapped
// back to column 0 and the continuation read as a row of its own rather
// than the tail of the indented one. The fix is per-source-line wrapping
// with the indent carried onto every segment, and the three properties
// below are what a plausible wrong implementation breaks:
//
//   - the indent: every painted row of the indented line, continuation
//     included, starts at the indent (asserted on PAINTED CELLS — the row
//     strings would pass even if the pane dropped the indent);
//   - the un-indented path: lines with no leading spaces must wrap
//     byte-identically to the pre-fix path, since every prompt, markdown
//     item and chrome marker goes through the same function;
//   - the blank line: an interior blank source line still paints one
//     blank row, and the lone trailing empty segment is still dropped.

// TestWrapTagged_HangingIndentAlignsContinuations pins the wrap contract
// directly: an indented line wider than the pane wraps to several rows,
// every one of them opening with the same 2-space indent.
func TestWrapTagged_HangingIndentAlignsContinuations(t *testing.T) {
	const w = 20
	lines := wrapTagged("  [#888888]"+strings.Repeat("word ", 20)+"[-]", w)
	if len(lines) < 3 {
		t.Fatalf("expected the indented line to wrap to >=3 rows, got %d: %q", len(lines), lines)
	}
	for i, ln := range lines {
		if !strings.HasPrefix(ln, "  [#888888]") {
			t.Errorf("row %d lost the 2-space indent (or the color): %q", i, ln)
		}
		if got := tview.TaggedStringWidth(ln); got > w {
			t.Errorf("row %d width %d exceeds the wrap width %d: %q", i, got, w, ln)
		}
	}
}

// legacyWrapTagged is the pre-fix wrap: tview.WordWrap over the whole
// item, then the color carry. It is kept here as the reference the
// un-indented path must still match — a regression on prompts, markdown
// or chrome rows would otherwise be invisible, because those rows have no
// indent to align and every assertion about them is about bytes.
func legacyWrapTagged(tagged string, w int) []string {
	lines := tview.WordWrap(tagged, w)
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	active := ""
	for i, ln := range lines {
		if active != "" {
			lines[i] = active + ln
		}
		active = activeColor(ln, active)
	}
	return lines
}

// TestWrapTagged_UnindentedLinesAreUnchanged pins the no-regression half of
// the rework: for every line shape the transcript actually emits without a
// leading indent, the new wrap must produce exactly the old rows.
func TestWrapTagged_UnindentedLinesAreUnchanged(t *testing.T) {
	cases := map[string]string{
		"colored prompt":     "[#ff00ff]🍖 line one\nline two\nline three[-]",
		"soft wrap":          "[#ff00ff]" + strings.Repeat("word ", 30) + "[-]",
		"reset stops carry":  "[#ff00ff]a\n[-]b\nc",
		"escaped brackets":   "[#ff00ff]" + tview.Escape("literal [x]\nnext line") + "[-]",
		"interior blank":     "a\n\nb",
		"trailing newline":   "[#ff00ff]a\n",
		"empty":              "",
		"only a newline":     "\n",
		"markdown-ish plain": "The renderer wraps items into rows.\n\nSecond paragraph.",
	}
	for name, tagged := range cases {
		t.Run(name, func(t *testing.T) {
			for _, w := range []int{20, 40, 90} {
				got := wrapTagged(tagged, w)
				want := legacyWrapTagged(tagged, w)
				if !slices.Equal(got, want) {
					t.Errorf("wrap at %d changed for an un-indented item:\n got %q\nwant %q", w, got, want)
				}
			}
		})
	}
}

// TestWrapTagged_KeepsInteriorBlankLines pins the split rule: only the
// single trailing empty element (the pending row a trailing newline hands
// the next item) is dropped; a blank line between content still paints.
// The fixture carries the reset each tool-block row emits at its end,
// which is what keeps the carried color off the blank row — an unreleased
// color legitimately rides onto it, exactly as it did before this change.
func TestWrapTagged_KeepsInteriorBlankLines(t *testing.T) {
	lines := wrapTagged("  [#888888]a[-]\n\n  [#888888]b[-]", 40)
	want := []string{"  [#888888]a[-]", "", "  [#888888]b[-]"}
	if !slices.Equal(lines, want) {
		t.Fatalf("interior blank line not preserved: got %q, want %q", lines, want)
	}
}

// TestToolBlock_ResultWrapKeepsIndentOnPaintedRows is the user-reported
// defect as a painted-cell regression: an expanded tool block's result is
// one long line, so every row it wraps to must start at the block's
// 2-space indent. Asserted on the simulated screen's cells, not on the
// wrapped strings — the defect was visible only once painted.
func TestToolBlock_ResultWrapKeepsIndentOnPaintedRows(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	tb := toolblock.New("t1", "sometool", "sometool", &th)
	tb.Toggle() // expanded: args/result rows are the indented ones
	// One long line with no explicit newline: every row below the label
	// beyond the first comes from a soft wrap.
	tb.Seal(toolblock.Done, "done", strings.Repeat("alpha bravo charlie ", 12), time.Second)
	m.Append(ToolItem(tb))

	p := NewPane(m)
	p.SetBorder(false)
	p.SetRect(0, 0, 40, 24)
	sim := newSim(t, 40, 24)
	rows := paintAt(t, m, p, sim, colors.LevelDetail)

	header := -1
	for i, r := range rows {
		if strings.Contains(r, "sometool") {
			header = i
			break
		}
	}
	if header < 0 {
		t.Fatalf("block label row not painted: %q", rows)
	}

	// Every painted row after the label belongs to the block body and must
	// sit at the indent. The Duration row plus at least three wrapped
	// result rows is the minimum a real wrap produces here.
	var body []string
	for _, r := range rows[header+1:] {
		if strings.TrimSpace(r) == "" {
			continue
		}
		body = append(body, r)
	}
	if len(body) < 4 {
		t.Fatalf("expected the result to wrap to >=3 rows below the label, got %d: %q", len(body), rows)
	}
	for i, r := range body {
		if !strings.HasPrefix(r, "  ") {
			t.Errorf("body row %d does not start at the 2-space indent: %q", i, r)
		}
	}
	if !strings.HasPrefix(body[len(body)-1], "  ") {
		t.Errorf("last wrapped result row lost the indent: %q", body[len(body)-1])
	}
}
