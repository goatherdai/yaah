package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// spool_reader_test.go pins the reader's two jobs either side of the read: the
// CONTAINMENT check (the path arrived on an event, so it is untrusted input)
// and the INGESTION bounds (one block must never outgrow the row window).

// writeSpoolFile writes content to <root>/<name> and returns the path.
func writeSpoolFile(t *testing.T, root, name, content string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write spool fixture %s: %v", path, err)
	}
	return path
}

// TestLoadSpoolContent_Contract pins the whole-file read: lines in order, no
// drop, no clip, and the trailing newline not counted as a painted line.
func TestLoadSpoolContent_Contract(t *testing.T) {
	root := t.TempDir()
	path := writeSpoolFile(t, root, "1-tool.txt", "first line\nsecond line\n")

	got, err := loadSpoolContent(root, path)
	if err != nil {
		t.Fatalf("loadSpoolContent: %v", err)
	}
	if want := "first line|second line"; strings.Join(got.Lines, "|") != want {
		t.Fatalf("lines = %q, want %q", strings.Join(got.Lines, "|"), want)
	}
	if got.DroppedLines != 0 || got.DroppedBytes != 0 || got.ClippedLines != 0 {
		t.Fatalf("a whole file reported drops: %+v", got)
	}
	if got.Empty() {
		t.Fatal("content with two lines reported empty")
	}
}

// TestLoadSpoolContent_RefusesUntrustedPaths is the containment gate. Every
// case names a path the engine would never report, and each must be refused
// with the guard that fired — not opened, not silently skipped.
func TestLoadSpoolContent_RefusesUntrustedPaths(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := writeSpoolFile(t, outside, "secret.txt", "SECRET-CONTENT")

	// A link planted INSIDE the spill root that points outside it: the lexical
	// prefix test passes, so only the symlink-resolved check can refuse it.
	link := filepath.Join(root, "escape-link.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}

	cases := []struct {
		name string
		root string
		path string
		want error
	}{
		{name: "no spill root", root: "", path: filepath.Join(root, "x.txt"), want: ErrSpoolRootUnset},
		{name: "relative path", root: root, path: "1-tool.txt", want: ErrSpoolPathNotAbsolute},
		{name: "sibling directory", root: root, path: secret, want: ErrSpoolPathOutsideRoot},
		{name: "dot-dot traversal", root: root, path: filepath.Join(root, "..", filepath.Base(outside), "secret.txt"), want: ErrSpoolPathOutsideRoot},
		{name: "symlink out of the root", root: root, path: link, want: ErrSpoolPathOutsideRoot},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := loadSpoolContent(tc.root, tc.path)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(got.Lines) != 0 {
				t.Fatalf("a refused path returned content: %q", strings.Join(got.Lines, "|"))
			}
		})
	}
}

// TestLoadSpoolContent_MissingFileIsAnOrdinaryError keeps a deleted spill from
// being reported as a containment violation: the block degrades the same way,
// but the log line has to name the real cause.
func TestLoadSpoolContent_MissingFileIsAnOrdinaryError(t *testing.T) {
	root := t.TempDir()
	_, err := loadSpoolContent(root, filepath.Join(root, "gone-tool.txt"))
	if err == nil {
		t.Fatal("a missing spill loaded without error")
	}
	if errors.Is(err, ErrSpoolPathOutsideRoot) || errors.Is(err, ErrSpoolPathNotAbsolute) {
		t.Fatalf("a missing file was reported as a containment failure: %v", err)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want a not-exist error", err)
	}
}

// TestLoadSpoolContent_LineCapStatesTheDrop pins the row budget: one block can
// add at most SpoolMaxLines rows, and what it left out is counted.
func TestLoadSpoolContent_LineCapStatesTheDrop(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	const total = SpoolMaxLines + 37
	for i := 0; i < total; i++ {
		fmt.Fprintf(&b, "line %03d\n", i)
	}
	path := writeSpoolFile(t, root, "1-tool.txt", b.String())

	got, err := loadSpoolContent(root, path)
	if err != nil {
		t.Fatalf("loadSpoolContent: %v", err)
	}
	if len(got.Lines) != SpoolMaxLines {
		t.Fatalf("kept %d lines, want the %d-line budget", len(got.Lines), SpoolMaxLines)
	}
	if got.DroppedLines != 37 {
		t.Fatalf("DroppedLines = %d, want 37", got.DroppedLines)
	}
	if last := got.Lines[len(got.Lines)-1]; last != "line 199" {
		t.Fatalf("last kept line = %q, want the head-first cut to stop at line 199", last)
	}
}

// TestLoadSpoolContent_ByteCapReadsTheHead pins the byte budget: a file larger
// than SpoolMaxBytes is read head-first (not refused), so the beginning of a
// huge output still shows, and the leftover is counted.
func TestLoadSpoolContent_ByteCapReadsTheHead(t *testing.T) {
	root := t.TempDir()
	line := strings.Repeat("x", 1023) + "\n"
	var b strings.Builder
	for b.Len() < SpoolMaxBytes+512*1024 {
		b.WriteString(line)
	}
	path := writeSpoolFile(t, root, "1-tool.txt", b.String())

	got, err := loadSpoolContent(root, path)
	if err != nil {
		t.Fatalf("loadSpoolContent: %v", err)
	}
	if got.DroppedBytes <= 0 {
		t.Fatalf("DroppedBytes = %d, want the unread tail to be counted", got.DroppedBytes)
	}
	if got.DroppedLines <= 0 {
		t.Fatalf("DroppedLines = %d, want the line budget to bind as well", got.DroppedLines)
	}
	if !strings.HasPrefix(got.Lines[0], "xxx") {
		t.Fatalf("the read did not start at the head: %q", got.Lines[0])
	}
}

// TestLoadSpoolContent_LineWidthCap bounds the OTHER axis: a spilled minified
// blob is one line of megabytes, and without a per-line cap WordWrap would turn
// it into thousands of rows — the freeze the window budget cannot stop, because
// an item taller than the window loads wholesale.
func TestLoadSpoolContent_LineWidthCap(t *testing.T) {
	root := t.TempDir()
	blob := strings.Repeat("y", toolblock.SpoolLineRunes*6)
	path := writeSpoolFile(t, root, "1-tool.txt", blob)

	got, err := loadSpoolContent(root, path)
	if err != nil {
		t.Fatalf("loadSpoolContent: %v", err)
	}
	if len(got.Lines) != 1 {
		t.Fatalf("kept %d lines, want the single spilled line", len(got.Lines))
	}
	if n := len([]rune(got.Lines[0])); n > toolblock.SpoolLineRunes {
		t.Fatalf("kept line is %d runes, want at most %d", n, toolblock.SpoolLineRunes)
	}
	if got.ClippedLines != 1 {
		t.Fatalf("ClippedLines = %d, want 1", got.ClippedLines)
	}
}

// TestLoadSpoolContent_LineCapClipWorkBounded pins the ordering of the two
// ingestion caps: the LINE budget is applied BEFORE the per-line width clip, so
// a newline-flood spill does the width work only on the lines it keeps. Every
// fixture line is wide enough to clip, so a clip-before-cut would report a
// ClippedLines count equal to the FULL line total; the correct count is the
// kept-line budget.
func TestLoadSpoolContent_LineCapClipWorkBounded(t *testing.T) {
	root := t.TempDir()
	const total = SpoolMaxLines + 20
	wide := strings.Repeat("z", toolblock.SpoolLineRunes+50)
	var b strings.Builder
	for i := 0; i < total; i++ {
		b.WriteString(wide)
		b.WriteByte('\n')
	}
	path := writeSpoolFile(t, root, "1-tool.txt", b.String())

	got, err := loadSpoolContent(root, path)
	if err != nil {
		t.Fatalf("loadSpoolContent: %v", err)
	}
	if len(got.Lines) != SpoolMaxLines {
		t.Fatalf("kept %d lines, want the %d-line budget", len(got.Lines), SpoolMaxLines)
	}
	if got.DroppedLines != total-SpoolMaxLines {
		t.Fatalf("DroppedLines = %d, want %d", got.DroppedLines, total-SpoolMaxLines)
	}
	if got.ClippedLines != SpoolMaxLines {
		t.Fatalf("ClippedLines = %d, want %d (clip must run only on the kept lines, not the dropped ones)",
			got.ClippedLines, SpoolMaxLines)
	}
}
