// Package sessioninfo formats the agent info section.
package sessioninfo

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

// Info holds the current agent details.
type Info struct {
	Model    string
	Provider string
	Status   string
}

// Format returns the agent info rows (provider, model, status). The "yaah"
// section (version, embedding status, working directory) is rendered by
// Header and placed above the Agent block by the info pane, so it stays out
// of these rows.
func Format(s Info, th *colors.Theme) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("  Provider: %s\n", th.Tag(th.Detail, s.Provider)))
	b.WriteString(fmt.Sprintf("  Model: %s\n", th.Tag(th.Detail, s.Model)))
	b.WriteString(fmt.Sprintf("  Status: %s\n", th.Tag(th.Detail, s.Status)))
	return b.String()
}

// Yaah holds the top "yaah" section facts: the binary's version, whether
// embedding is active, the transcript's zoom level, and the working directory
// the harness was launched from. Cwd is empty when the caller has none to show;
// the row is omitted then. Zoom has no such omission: rung 0 (output) is a real
// level, so the zero value is a level the pane must name rather than a "not
// set" sentinel, and the row is always painted.
//
// Width is the pane's usable TEXT width in cells, and it exists for the one
// row that can outrun the pane: a working directory is routinely longer than
// the info pane is wide, and left to the TextView's own word wrap the
// continuation restarts at column 0 and reads as an unrelated row. Wrapping it
// here, at the shared wrap width, keeps every continuation under the value.
// Zero means "not laid out yet" — the row is then emitted on one line, the
// same rule the pane's status line follows.
type Yaah struct {
	Version          string
	EmbeddingEnabled bool
	// Zoom is the transcript's current zoom level (see the colors.Level*
	// ladder). The info pane is the ladder's ONLY indicator — deliberately a
	// key/value row here rather than chrome on the activity line, which is
	// transient (it blanks when idle) and therefore the wrong home for a
	// setting the reader looks up whenever the transcript looks wrong.
	Zoom  int
	Cwd   string
	Width int
}

// cwdLabel is the prefix the working-directory row renders at. A wrapped cwd's
// continuation rows align under the value, i.e. at this prefix's width, so the
// label doubles as the continuation indent. It is ASCII, so its byte length is
// its cell width.
const cwdLabel = "  Cwd: "

// Header renders the "yaah" section at the top of the pane: a bold lowercase
// "yaah" heading with the version, embedding status, zoom level, and working
// directory as key-value rows. Dev builds (no version baked in) render
// "Version: dev"; releases render "Version: <semver>" with the v prefix and
// commit suffix stripped. A working directory wider than the pane wraps with a
// hanging indent (see Yaah.Width).
//
// The zoom row reads "Zoom: <level> <name>" (e.g. "Zoom: 1 summary") and is
// painted at EVERY level, the default included. Without that it would be
// indistinguishable from not existing: the reader who wants to know why the
// transcript is terse is precisely the reader who has never left the default,
// so hiding the row there hides it from everyone who has not already worked
// the ladder out. The level is clamped and named through colors, the ladder's
// owner, so the row cannot drift from what the renderers honour.
func Header(y Yaah, th *colors.Theme) string {
	v := shortVersion(strings.TrimPrefix(y.Version, "v"))
	switch v {
	case "", "0.0.0", "dev", "(devel)":
		v = "dev"
	}
	level := colors.ClampLevel(y.Zoom)
	var b strings.Builder
	b.WriteString(th.TagBold(th.Heading, "yaah\n"))
	b.WriteString(fmt.Sprintf("  Version: %s\n", th.Tag(th.Detail, v)))
	if y.EmbeddingEnabled {
		b.WriteString(fmt.Sprintf("  Embedding: %s\n", th.Tag(th.Detail, "active")))
	} else {
		b.WriteString(fmt.Sprintf("  Embedding: %s\n", th.Tag(th.Dim, "inactive")))
	}
	b.WriteString(fmt.Sprintf("  Zoom: %s\n", th.Tag(th.Detail, fmt.Sprintf("%d %s", level, colors.LevelName(level)))))
	if y.Cwd != "" {
		// Control runes cannot reach the fixed-row layout or the terminal:
		// a directory name may legally contain a newline or an ESC (which
		// tview.Escape does not strip), so drop them before tagging —
		// same posture as the resume picker's safeLabel for titles.
		clean := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, y.Cwd)
		// Wrap the clean text (its cells are what the pane shows), then
		// escape each row: escaping first would count the inserted literal
		// brackets as width. One colour tag spans the whole value — a
		// TextView carries style state across newlines — so the wrapped
		// rows need no per-row re-tagging.
		wrapped := WrapIndented(clean, strings.Repeat(" ", len(cwdLabel)), y.Width)
		b.WriteString(cwdLabel)
		b.WriteString(th.Tag(th.Detail, escapeRows(wrapped)))
		b.WriteString("\n")
	}
	return b.String()
}

// escapeRows runs tview.Escape over each row of a wrapped value so a
// bracket-bearing directory name stays literal text instead of being read as a
// tag. Escaping per row (rather than over the joined value) keeps "\n" out of
// the escape pass, and Escape preserves rendered width either way.
func escapeRows(wrapped string) string {
	rows := strings.Split(wrapped, "\n")
	for i, r := range rows {
		rows[i] = tview.Escape(r)
	}
	return strings.Join(rows, "\n")
}

// WrapIndented hard-wraps text to at most width CELLS per row, breaking on
// spaces first and on the cell boundary when a single word is longer than the
// row, and prefixes every row after the first with indent. The caller supplies
// the first row's own prefix (a label), which is why indent is not written
// before the first row: a wrapped key-value row then reads as one row with its
// tail aligned under its value.
//
// width is the total row width, prefix included, so the text budget is
// width minus indent's cells. width <= 0 means the pane has not been laid out
// yet, and the text is returned unwrapped. Empty text wraps to empty text.
//
// A word longer than the budget is SPLIT rather than dropped: a path or an
// error code is usually the one part of a message worth reading, and a clipped
// cause is a message that says nothing. The split can land mid-word, which is
// the price of never losing the tail. Words are delimited by any run of
// whitespace, which collapses in the output (a directory name with two spaces
// in a row reads as one) — the same simplification the pane's status line has
// always made, and the reason this is the single wrap both use.
func WrapIndented(text, indent string, width int) string {
	if width <= 0 {
		return text
	}
	avail := width - utf8.RuneCountInString(indent)
	if avail < 1 {
		return text
	}
	var b strings.Builder
	line := 0
	// newline starts the next row at the hanging indent.
	newline := func() {
		b.WriteByte('\n')
		b.WriteString(indent)
		line = 0
	}
	for i, word := range strings.Fields(text) {
		if i > 0 {
			if line+1+utf8.RuneCountInString(word) <= avail {
				b.WriteByte(' ')
				line++
			} else {
				newline()
			}
		}
		for _, r := range word {
			if line >= avail {
				newline()
			}
			b.WriteRune(r)
			line++
		}
	}
	return b.String()
}

func shortVersion(v string) string {
	if idx := strings.IndexByte(v, '-'); idx > 0 {
		return v[:idx]
	}
	return v
}
