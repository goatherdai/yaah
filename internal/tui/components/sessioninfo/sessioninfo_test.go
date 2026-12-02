package sessioninfo

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

func TestFormat(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Format(Info{Provider: "openai", Model: "gpt-4", Status: "idle"}, &th)
	if !strings.Contains(out, "openai") {
		t.Errorf("should contain provider, got %q", out)
	}
	if !strings.Contains(out, "gpt-4") {
		t.Errorf("should contain model, got %q", out)
	}
	if strings.Contains(out, "Version:") {
		t.Errorf("should not contain a Version row (lives in the yaah section), got %q", out)
	}
}

func TestFormat_EmptyFields(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Format(Info{}, &th)
	if out == "" {
		t.Error("should still produce output with empty fields")
	}
}

func TestHeader_Release(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "v1.2.3-9-gc9023a91", EmbeddingEnabled: true}, &th)
	if !strings.Contains(out, "yaah\n") {
		t.Errorf("header = %q, want yaah heading", out)
	}
	if !strings.Contains(out, "Version: "+th.Tag(th.Detail, "1.2.3")) {
		t.Errorf("header = %q, want Version: 1.2.3", out)
	}
	if strings.Contains(out, "dev") {
		t.Errorf("release header should not say dev, got %q", out)
	}
}

func TestHeader_NoPrefix(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3"}, &th)
	if !strings.Contains(out, "Version: "+th.Tag(th.Detail, "1.2.3")) {
		t.Errorf("header = %q, want Version: 1.2.3", out)
	}
}

func TestHeader_Dev(t *testing.T) {
	th := colors.NewDarkTheme()
	for _, v := range []string{"", "0.0.0", "dev", "(devel)"} {
		out := Header(Yaah{Version: v}, &th)
		if !strings.Contains(out, "Version: "+th.Tag(th.Detail, "dev")) {
			t.Errorf("Header(%q) = %q, want Version: dev", v, out)
		}
	}
}

// TestHeader_Zoom pins the zoom row — the ladder's ONLY indicator (yaah-p4p5).
// It is painted at EVERY level, the default included: a reader who has never
// zoomed is exactly the reader who needs to be told what the ladder is doing,
// so hiding the row at the default would hide it from everyone who has not
// already worked the ladder out. The name comes from colors, the ladder's
// owner, so the row cannot drift from what the renderers honour; a level
// outside the ladder is folded to the rung the renderers would use rather than
// printed as handed over.
func TestHeader_Zoom(t *testing.T) {
	th := colors.NewDarkTheme()
	for _, tc := range []struct {
		name string
		zoom int
		want string
	}{
		{"default level", colors.DefaultLevel, "1 summary"},
		{"output rung", colors.LevelOutput, "0 output"},
		{"top rung", colors.LevelEverything, "4 everything"},
		{"above the ladder", 9, "4 everything"},
		{"below the ladder", -3, "0 output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := Header(Yaah{Version: "1.2.3", Zoom: tc.zoom}, &th)
			if want := "Zoom: " + th.Tag(th.Detail, tc.want); !strings.Contains(out, want) {
				t.Errorf("header = %q, want %q", out, want)
			}
		})
	}
}

func TestHeader_Embedding(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", EmbeddingEnabled: true}, &th)
	if !strings.Contains(out, "Embedding: "+th.Tag(th.Detail, "active")) {
		t.Errorf("header = %q, want Embedding: active", out)
	}
	out = Header(Yaah{Version: "1.2.3"}, &th)
	if !strings.Contains(out, "Embedding: "+th.Tag(th.Dim, "inactive")) {
		t.Errorf("header = %q, want Embedding: inactive", out)
	}
}

func TestHeader_Cwd(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/home/greg/Code"}, &th)
	if !strings.Contains(out, "Cwd: "+th.Tag(th.Detail, "/home/greg/Code")) {
		t.Errorf("header = %q, want Cwd: /home/greg/Code", out)
	}
	out = Header(Yaah{Version: "1.2.3"}, &th)
	if strings.Contains(out, "Cwd:") {
		t.Errorf("empty cwd should omit the row, got %q", out)
	}
}

func TestHeader_CwdEscaped(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/tmp/weird [path]"}, &th)
	if !strings.Contains(out, "Cwd: "+th.Tag(th.Detail, tview.Escape("/tmp/weird [path]"))) {
		t.Errorf("header = %q, want escaped Cwd row", out)
	}
}

func TestHeader_CwdHexTagEscaped(t *testing.T) {
	// tview.Escape's class includes # and ", so a hex-color tag shaped by
	// a directory name is neutralized rather than interpreted as dynamic
	// colour formatting. Pinned here rather than trusted (same posture as
	// the toolblock arg pin).
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/tmp/[#ff0000]"}, &th)
	want := "Cwd: " + th.Tag(th.Detail, tview.Escape("/tmp/[#ff0000]"))
	if !strings.Contains(out, want) {
		t.Errorf("header = %q, want %q", out, want)
	}
}

func TestHeader_CwdControlRunesStripped(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/tmp/new\nline\x1b[31m"}, &th)
	if strings.ContainsRune(out, '\x1b') {
		t.Errorf("header = %q, ESC should be stripped from the cwd row", out)
	}
	// Five lines exactly: yaah, Version, Embedding, Zoom, Cwd — the stripped
	// newline must not add a sixth.
	if got := strings.Count(out, "\n"); got != 5 {
		t.Errorf("header = %q, want 5 newline-terminated rows, got %d", out, got)
	}
	want := "Cwd: " + th.Tag(th.Detail, tview.Escape("/tmp/newline[31m"))
	if !strings.Contains(out, want) {
		t.Errorf("header = %q, want %q", out, want)
	}
}

func TestHeader_RowOrder(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", EmbeddingEnabled: true, Cwd: "/tmp", Zoom: colors.LevelDetail}, &th)
	prev := strings.Index(out, "yaah\n")
	for _, row := range []string{"Version:", "Embedding:", "Zoom:", "Cwd:"} {
		idx := strings.Index(out, row)
		if idx < 0 {
			t.Errorf("header = %q, want a %s row", out, row)
			continue
		}
		if idx < prev {
			t.Errorf("header = %q, %s should come after the previous row", out, row)
		}
		prev = idx
	}
}

func TestShortVersion_Plain(t *testing.T) {
	if got := shortVersion("1.2.3"); got != "1.2.3" {
		t.Errorf("shortVersion(1.2.3) = %q, want 1.2.3", got)
	}
}

func TestShortVersion_WithCommit(t *testing.T) {
	if got := shortVersion("1.2.3-abc1234"); got != "1.2.3" {
		t.Errorf("shortVersion should strip commit suffix, got %q", got)
	}
}

func TestShortVersion_Empty(t *testing.T) {
	if got := shortVersion(""); got != "" {
		t.Errorf("shortVersion(\"\") = %q, want empty", got)
	}
}

func TestShortVersion_MultipleDashes(t *testing.T) {
	if got := shortVersion("1.2.3-beta-1-abc"); got != "1.2.3" {
		t.Errorf("shortVersion should strip at first dash, got %q", got)
	}
}

// cwdValueColumn is where a wrapped working directory's continuation rows must
// align: the cell width of the "  Cwd: " label, i.e. the column the value
// itself starts at.
const cwdValueColumn = len("  Cwd: ")

// TestHeader_WrappedCwdKeepsValueIndent is the info pane's half of the
// hanging-indent fix (yaah-t12a): a working directory wider than the pane used
// to soft-wrap to column 0 inside the TextView, where the tail read as a row of
// its own. It is wrapped here instead, with every continuation row aligned to
// the value's column.
func TestHeader_WrappedCwdKeepsValueIndent(t *testing.T) {
	th := colors.NewDarkTheme()
	th.NoColor = true // plain rows: the indent is what this pins, not the colour
	const width = 24
	const cwd = "/home/greg/Code/Agentic/Frameworks/goatherdai/yaah"
	out := Header(Yaah{Version: "1.2.3", Cwd: cwd, Width: width}, &th)

	rows := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	start := -1
	for i, r := range rows {
		if strings.HasPrefix(r, cwdLabelText) {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("no cwd row in the header:\n%s", out)
	}
	if len(rows)-start < 2 {
		t.Fatalf("a %d-cell cwd did not wrap at width %d:\n%s", len(cwd), width, out)
	}
	value := strings.TrimPrefix(rows[start], cwdLabelText)
	for i, r := range rows[start+1:] {
		if !strings.HasPrefix(r, strings.Repeat(" ", cwdValueColumn)) {
			t.Errorf("continuation row %d does not start at the value column: %q", i, r)
			continue
		}
		if strings.HasPrefix(r[cwdValueColumn:], " ") {
			t.Errorf("continuation row %d opens with a space past the indent: %q", i, r)
		}
		value += r[cwdValueColumn:]
	}
	for _, r := range rows[start:] {
		if n := len([]rune(r)); n > width {
			t.Errorf("cwd row %q is %d cells, want <= %d (the pane's text width)", r, n, width)
		}
	}
	// A split mid-word loses nothing: the value reassembles.
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if got, want := squash(value), squash(cwd); got != want {
		t.Errorf("the wrap lost part of the cwd:\ngot  %q\nwant %q", got, want)
	}
}

// TestHeader_CwdNotWrappedWithoutWidth pins the zero-width rule: before the
// pane is laid out there is no width to wrap to, and the row is emitted on one
// line rather than cut to a guess.
func TestHeader_CwdNotWrappedWithoutWidth(t *testing.T) {
	th := colors.NewDarkTheme()
	th.NoColor = true
	const cwd = "/home/greg/Code/Agentic/Frameworks/goatherdai/yaah"
	out := Header(Yaah{Version: "1.2.3", Cwd: cwd}, &th)
	if !strings.Contains(out, "Cwd: "+cwd+"\n") {
		t.Errorf("a width-less header should keep the cwd on one row:\n%s", out)
	}
}

// cwdLabelText mirrors the package's "  Cwd: " label for assertions written
// against the rendered text.
const cwdLabelText = "  Cwd: "
