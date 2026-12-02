package tui

// spool.go — the TUI's bounded reader for a tool result's SPILL file, and the
// ingestion seam that feeds it to a tool block.
//
// The engine cuts an over-cap tool result and writes the raw output to a spill
// file under the spill root, publishing the path on ToolEndEvent.SpillPath
// (internal/agent/agent_truncation.go). The retired level-4 render rung painted
// that full output (yaah-zstk); it is DORMANT under the 0-3 ladder (yaah-fhot),
// kept compiling for a future design. This file is the only place that opens it.
//
// Two rules shape it:
//
//  1. The path came from an event, so it is UNTRUSTED here. It must be
//     absolute and inside the spill root, resolved through symlinks, before a
//     single byte is read — a forged or stale path must never turn a render
//     into an arbitrary file read.
//
//  2. The read happens at an INGESTION boundary — block settlement, or a zoom
//     to the top level — never inside Repaint/itemRows/renderExpanded, which
//     run per painted frame. A multi-megabyte read in the render path is the
//     yaah-30t6 freeze shape, and the render gate measures exactly that span.
//     Loaded content is BOUNDED at ingestion (lines, bytes, line width) so no
//     single block can outgrow the window budget: the transcript cannot split
//     one item across windows, so an unbounded item defeats WindowRows.
//
// A missing, unreadable or refused spill is not an error the user sees: the
// block keeps painting its published truncated result and that result's own
// notice, which already says where the rest of the output went.

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// Ingestion budgets for one spilled result. They bound what ONE block can add
// to the painted buffer: SpoolMaxLines rows before wrapping, each at most
// toolblock.SpoolLineRunes runes. Together they stay well under the
// transcript's row window, so a spool paints as a large-but-finite block
// instead of a freeze.
//
// SpoolMaxBytes is the read budget rather than a refusal: a bigger file is read
// head-first and the marker states how many bytes were left, so a 200 MB log
// still shows its beginning instead of nothing.
const (
	SpoolMaxBytes = 2 << 20
	SpoolMaxLines = 200
)

// Errors a refused spill read returns. They are distinguishable so a test can
// pin WHICH guard fired, and so a log line names the reason: the three cases
// have different causes (a wiring bug, a forged path, a deleted file) and only
// the last is routine.
var (
	// ErrSpoolRootUnset: the session wired no spill root, so no path can be
	// validated and nothing is read.
	ErrSpoolRootUnset = errors.New("no tool-result spill root is configured")
	// ErrSpoolPathNotAbsolute: the reported path is not absolute. The engine
	// always reports an absolute path, so this is a malformed event.
	ErrSpoolPathNotAbsolute = errors.New("spill path is not absolute")
	// ErrSpoolPathOutsideRoot: the path resolves outside the spill root. This
	// is the guard that makes the path safe to open.
	ErrSpoolPathOutsideRoot = errors.New("spill path is outside the spill root")
	// ErrSpoolNotRegular: the path exists but is not a regular file (a
	// directory, a device, a FIFO). Opening a FIFO would block the UI.
	ErrSpoolNotRegular = errors.New("spill path is not a regular file")
)

// SetSpillRoot records the directory the engine spills oversized tool results
// into (cmd/yaah's toolSpillDir). The App validates every reported spill path
// against it, so this is what makes the path in an event safe to open; without
// it the reader refuses everything (ErrSpoolRootUnset) and level 4 paints the
// published truncated results, which is the pre-D1 rendering.
func (t *App) SetSpillRoot(dir string) { t.spillRoot = dir }

// loadToolSpill resolves the pending spill of the tool block carrying key when
// that block is part of the window the reader is looking at. It must run on the
// UI goroutine, at an ingestion boundary (settlement, or an inherited start) —
// never per frame.
//
// The window gate is what keeps a burst of settled tools from reading every
// off-screen spool: on a manual or reveal window, a block outside the window
// keeps its spill PENDING and is resolved by the backfill/reveal hook when the
// window paints it. On the live tail every settlement is at the visible tail,
// so the read proceeds and a call settling in a live session still shows in
// full — see transcript.Model.ToolSpillInLoadWindow.
//
// A block is read at most once: the block records the attempt whichever way it
// went, so a missing file cannot cost a stat per repaint.
func (t *App) loadToolSpill(key string) {
	if t.tr.Level() < colors.LevelEverything {
		return
	}
	if !t.tr.ToolSpillInLoadWindow(key) {
		return
	}
	t.resolveToolSpill(key)
}

// resolveToolSpill performs the bounded read for key and stores the result on
// the block, reporting whether any content landed. It is the UNGATED half: its
// callers have already vetted the key by window membership (loadWindowToolSpills
// over PendingToolSpills), so it must not re-derive the gate from the painted
// range — a backfill or reveal installs the window and loads BEFORE the
// repaint, when the painted range is still the previous frame's and would
// reject the very item the new window is showing.
func (t *App) resolveToolSpill(key string) bool {
	if t.tr.Level() < colors.LevelEverything {
		return false
	}
	path, ok := t.tr.PendingToolSpill(key)
	if !ok {
		return false
	}
	content, err := loadSpoolContent(t.spillRoot, path)
	if err != nil || content.Empty() {
		// Debug, not a user-facing message: the block's own truncated result
		// still carries the notice that names the spill, and a display detail
		// is not worth interrupting the transcript for.
		slog.Debug("tool result spool not painted in full",
			"spill", path, "err", err, "empty", content.Empty())
		t.tr.MarkToolSpillUnavailable(key)
		return false
	}
	t.tr.SetToolSpillContent(key, content)
	return true
}

// loadWindowToolSpills resolves every pending spill in the window the reader is
// looking at, reporting whether any content landed (so a caller that must
// repaint only for a load can skip the frame otherwise). A level change, a
// backfill and a reveal each call it BEFORE their repaint so the frame that
// lands already shows the full results, instead of flashing the truncated
// bodies and correcting itself one repaint later.
func (t *App) loadWindowToolSpills() bool {
	loaded := false
	for _, key := range t.tr.PendingToolSpills() {
		if t.resolveToolSpill(key) {
			loaded = true
		}
	}
	return loaded
}

// loadSpoolContent reads a spill file under root into bounded content.
//
// The path is validated before the open: absolute, inside root, and (when the
// link can be resolved) still inside root after following symlinks, so a link
// planted in the spill directory cannot point the reader at, say,
// /etc/shadow. A resolved path that leaves the root is refused outright rather
// than clamped.
//
// The read is bounded three ways — bytes off the file, lines kept, runes per
// line — and every bound states what it dropped, so the rendering never claims
// to be the whole output when it is not.
func loadSpoolContent(root, path string) (toolblock.SpoolContent, error) {
	resolved, err := resolveSpillPath(root, path)
	if err != nil {
		return toolblock.SpoolContent{}, err
	}

	// Require a regular file BEFORE opening: os.Open(O_RDONLY) on a FIFO
	// blocks until a writer appears, so a post-open IsRegular check would
	// never fire and the read — on the tview UI goroutine — would freeze the
	// whole TUI. Lstat rejects FIFO/dir/device/socket without an open attempt.
	pre, err := os.Lstat(resolved)
	if err != nil {
		return toolblock.SpoolContent{}, err
	}
	if !pre.Mode().IsRegular() {
		return toolblock.SpoolContent{}, ErrSpoolNotRegular
	}

	f, err := os.Open(resolved)
	if err != nil {
		return toolblock.SpoolContent{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return toolblock.SpoolContent{}, err
	}
	if !info.Mode().IsRegular() {
		return toolblock.SpoolContent{}, ErrSpoolNotRegular
	}

	data, err := io.ReadAll(io.LimitReader(f, SpoolMaxBytes))
	if err != nil {
		return toolblock.SpoolContent{}, err
	}

	var content toolblock.SpoolContent
	if size := info.Size(); size > int64(len(data)) {
		content.DroppedBytes = int(size) - len(data)
	}

	lines := strings.Split(string(data), "\n")
	// A file that ends with a newline splits into a final empty element; that
	// is the line terminator, not an invisible extra line to paint.
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	// Apply the LINE budget before clipping line widths: a newline-flood spill
	// is millions of short lines, and clipping every one of them before keeping
	// the first SpoolMaxLines does the width work on lines that are never
	// painted. Cutting first keeps the work bounded to the rows that render
	// (the DroppedLines count still comes from the full line total).
	if len(lines) > SpoolMaxLines {
		content.DroppedLines = len(lines) - SpoolMaxLines
		lines = lines[:SpoolMaxLines]
	}
	for i, line := range lines {
		if clipped := textclip.HeadRunesWithin(line, toolblock.SpoolLineRunes, "\u2026"); clipped != line {
			lines[i] = clipped
			content.ClippedLines++
		}
	}
	content.Lines = lines
	return content, nil
}

// resolveSpillPath validates a reported spill path against the spill root and
// returns the path to open.
func resolveSpillPath(root, path string) (string, error) {
	if root == "" {
		return "", ErrSpoolRootUnset
	}
	if !filepath.IsAbs(path) {
		return "", ErrSpoolPathNotAbsolute
	}
	if !withinDir(root, path) {
		return "", ErrSpoolPathOutsideRoot
	}
	// Containment is checked twice because the lexical answer is not the one
	// that matters: a symlink inside the root can name a file outside it.
	// Fail CLOSED when the path cannot be resolved: rather than fall through
	// to a lexical open whose safety rests on open/resolve agreeing, refuse.
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		// A missing file is an ordinary degradation, not an escape: let the
		// open report ENOENT so the block falls back to its published result.
		// Any OTHER resolution failure (unsearchable parent, link loop) fails
		// CLOSED rather than falling through to a lexical open.
		if os.IsNotExist(err) {
			return filepath.Clean(path), nil
		}
		return "", ErrSpoolPathOutsideRoot
	}
	realRoot, rootErr := filepath.EvalSymlinks(root)
	if rootErr != nil {
		realRoot = filepath.Clean(root)
	}
	if !withinDir(realRoot, real) {
		return "", ErrSpoolPathOutsideRoot
	}
	return real, nil
}

// withinDir reports whether path is root itself or sits under it. Both are
// cleaned first, so a ".." segment cannot sneak past the prefix test.
func withinDir(root, path string) bool {
	root = filepath.Clean(root)
	path = filepath.Clean(path)
	if root == path {
		return true
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
