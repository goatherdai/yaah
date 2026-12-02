package transcript

import (
	"strings"
	"testing"
)

// TestWrapTagged_ExpandsTabs pins yaah-t12a: the transcript paints rows with
// tview.Print, which does not expand tabs (unlike tview.TextView's draw), so
// tab-indented code read via the read tool used to paint flush left. wrapTagged
// expands tabs to tab-stop spaces before wrapping, restoring the indent. The
// detail color tag sits between the 2-space block indent and the code, so the
// expanded spaces land after the tag — the VISIBLE indent is what matters.
func TestWrapTagged_ExpandsTabs(t *testing.T) {
	// One tab from column 2 advances to stop 4: two spaces after the tag.
	got := wrapTagged("  [#888888]\t\"fmt\"[-:-:-]", 80)
	if len(got) != 1 {
		t.Fatalf("want one row, got %d: %q", len(got), got)
	}
	if strings.ContainsRune(got[0], '\t') {
		t.Errorf("a tab survived into the painted row: %q", got[0])
	}
	if want := "  [#888888]  \"fmt\"[-:-:-]"; got[0] != want {
		t.Errorf("one tab expanded wrong:\n got %q\nwant %q", got[0], want)
	}

	// Two tabs from column 2 advance to 4 then 8: six spaces after the tag.
	two := wrapTagged("  [#888888]\t\tfmt.Println()[-:-:-]", 80)
	if want := "  [#888888]      fmt.Println()[-:-:-]"; len(two) != 1 || two[0] != want {
		t.Errorf("two tabs expanded wrong:\n got %q\nwant %q", two, want)
	}

	// A line with no tab is byte-identical (no regression to plain rows).
	plain := "  [#888888]no tabs here[-:-:-]"
	if out := wrapTagged(plain, 80); len(out) != 1 || out[0] != plain {
		t.Errorf("a tab-less row changed: %q", out)
	}
}

// TestWrapTagged_TabIndentedCodeWrapsToIndent pins the two fixes together: a
// long tab-indented code line expands its tab AND keeps the block indent on
// the soft-wrapped continuation (never column 0).
func TestWrapTagged_TabIndentedCodeWrapsToIndent(t *testing.T) {
	line := "  [#888888]\t" + strings.Repeat("word ", 20) + "[-:-:-]"
	got := wrapTagged(line, 30)
	if len(got) < 2 {
		t.Fatalf("a long line did not wrap at width 30: %q", got)
	}
	for i, row := range got {
		if strings.ContainsRune(row, '\t') {
			t.Errorf("row %d kept a tab: %q", i, row)
		}
		// Every row keeps the 2-space block indent, never restarts at col 0.
		if !strings.HasPrefix(row, "  ") {
			t.Errorf("row %d lost its block indent: %q", i, row)
		}
	}
}
