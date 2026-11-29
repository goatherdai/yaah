package transcript

import (
	"strings"

	"github.com/rivo/tview"
)

// wrapTagged wraps tagged text at width w and carries the active color
// onto every continuation line. tview.WordWrap slices the string
// lexically — at explicit newlines and at soft-wrap points — so a
// continuation line carries no opening color tag, and the pane paints
// each row independently: without the carry, every line after the first
// of a colored multi-line item (a user prompt, say) paints in the
// default color. The lone trailing empty segment is the pending row a
// trailing newline hands the next item; it is dropped, the same rule
// every wrap path follows.
func wrapTagged(tagged string, w int) []string {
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
