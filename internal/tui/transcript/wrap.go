package transcript

import (
	"strings"
	"unicode/utf8"

	"github.com/rivo/tview"
)

// tabSize matches tview.TabSize: a tab advances to the next multiple of this
// many cells. The transcript paints rows with tview.Print, which (unlike
// tview.TextView's own draw) does NOT expand tabs — a tab paints as a
// zero-width control cell, so tab-indented code (Go, makefiles, …) read via
// the read tool rendered flush left. Expanding tabs to spaces here, before
// the wrap, restores the indent and lets the wrap measure the real width.
const tabSize = 4

// wrapTagged wraps tagged text at width w, carrying the active color AND
// the leading indent onto every continuation row.
//
// Color carry: the pane paints each row independently, so a continuation
// row carries no opening color tag of its own. Without the carry, every
// row after the first of a colored item (a user prompt, say) paints in
// the default color.
//
// Hanging indent (yaah-t12a): a row may open with literal spaces — a
// tool block's args/result rows sit at a 2-space indent under the
// icon/label header — and tview.WordWrap, wrapping the item as one
// string, restarts a soft-wrapped continuation at column 0. The
// continuation then hangs left of the row it belongs to and reads as a
// different item. So the item is wrapped PER SOURCE LINE: the run of
// space characters opening a source line is its indent, the rest is the
// body, the body wraps at (w - indent) and the indent is prepended to
// every wrapped segment — first and continuations alike. A line with no
// leading spaces has indent "" and wraps exactly as before, so prompts,
// markdown and chrome rows are byte-identical.
//
// The split is on explicit newlines only, so interior blank lines survive
// as one blank row each; the single trailing empty element is the pending
// row a trailing newline would hand the next item and is dropped, the
// same rule every wrap path follows.
func wrapTagged(tagged string, w int) []string {
	// Zero width is "no wrap available" (an unsized pane); WordWrap
	// returns nothing and so do we.
	if w <= 0 {
		return nil
	}
	src := strings.Split(tagged, "\n")
	if n := len(src); n > 0 && src[n-1] == "" {
		src = src[:n-1]
	}
	lines := make([]string, 0, len(src))
	active := ""
	for _, line := range src {
		// A carriage return is a line break tview trims at a mandatory
		// split; splitting on "\n" here would leave it in the painted
		// row, so drop it with the break it belongs to.
		line = strings.TrimSuffix(line, "\r")
		line = expandTabs(line)
		indent, body := splitIndent(line)
		// The indent is literal spaces — one cell each — so it comes
		// straight off the available width; a clamp at 1 keeps a deeply
		// indented row from asking for a zero or negative width.
		avail := w - len(indent)
		if avail < 1 {
			avail = 1
		}
		segs := tview.WordWrap(body, avail)
		// A line that fills the width exactly can hand back a final empty
		// remainder, which paints nothing. Drop it — but only when the
		// line produced rows: a blank source line's lone empty segment IS
		// the blank row it stands for.
		if n := len(segs); n > 1 && segs[n-1] == "" {
			segs = segs[:n-1]
		}
		for _, seg := range segs {
			row := seg
			if active != "" {
				row = active + seg
			}
			lines = append(lines, indent+row)
			active = activeColor(seg, active)
		}
	}
	return lines
}

// splitIndent separates a source line's leading indent from its body: the
// indent is the run of space characters at the very start, before any
// color tag or content. A line that opens with a tag (or with anything
// else) has no indent, which is what keeps the un-indented render paths
// byte-identical.
func splitIndent(line string) (indent, body string) {
	i := 0
	for i < len(line) && line[i] == ' ' {
		i++
	}
	return line[:i], line[i:]
}

// expandTabs replaces each tab in a tagged line with the spaces that advance
// to the next tab stop (tabSize), tracking the visible column so the stop is
// correct. Color/region tags are zero-width and copied verbatim; an escaped
// literal bracket ("[]") paints one cell. A line with no tab is returned
// unchanged, so the un-tabbed render paths stay byte-identical. Rune width is
// taken as one cell per rune — code content is overwhelmingly ASCII, and the
// approximation only shifts a tab stop, never drops the indent.
func expandTabs(line string) string {
	if !strings.ContainsRune(line, '\t') {
		return line
	}
	var b strings.Builder
	col := 0
	for i := 0; i < len(line); {
		c := line[i]
		switch {
		case c == '[' && i+1 < len(line) && line[i+1] == ']':
			b.WriteString("[]") // escaped literal bracket: one painted cell
			i += 2
			col++
		case c == '[':
			if end := strings.IndexByte(line[i+1:], ']'); end >= 0 {
				b.WriteString(line[i : i+end+2]) // a tag: zero width
				i += end + 2
				continue
			}
			b.WriteByte(c) // unterminated '[' is literal text
			i++
			col++
		case c == '\t':
			n := tabSize - col%tabSize
			b.WriteString(strings.Repeat(" ", n))
			col += n
			i++
		default:
			r, size := utf8.DecodeRuneInString(line[i:])
			b.WriteRune(r)
			col++
			i += size
		}
	}
	return b.String()
}

// activeColor walks tagged text and returns the foreground color tag in
// effect at its end, starting from active. It mirrors tview's tag
// grammar for the color-carry case: "[]" is an escaped literal bracket,
// region tags (["..."]) carry no style, a "-" foreground resets to the
// default, an empty foreground leaves the current color, and anything
// else that looks like a color (hex or name) sets it. The whole tag is
// carried so background and flags ride along.
func activeColor(text, active string) string {
	for i := 0; i < len(text); i++ {
		if text[i] != '[' {
			continue
		}
		if i+1 < len(text) && text[i+1] == ']' {
			i++ // escaped literal bracket
			continue
		}
		end := strings.IndexByte(text[i+1:], ']')
		if end < 0 {
			break
		}
		content := text[i+1 : i+1+end]
		i += end + 1
		if strings.HasPrefix(content, "\"") {
			continue // region tag
		}
		fg, _, _ := strings.Cut(content, ":")
		switch {
		case fg == "-":
			active = ""
		case looksLikeColor(fg):
			active = "[" + content + "]"
		}
	}
	return active
}

// looksLikeColor reports whether s is a plausible tview color field: a
// hex value or an alphanumeric color name. Invalid fields are literal
// text to tview and must not be carried.
func looksLikeColor(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '#' {
		return true
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
