package yaah

import (
	"os"

	"github.com/goatherdai/yaah/internal/termcolor"
)

// Bold wraps text in ANSI bold when stdout is a terminal.
func Bold(s string) string { return wrapColor(os.Stdout, "1", s) }

// Dim wraps text in ANSI dim when stdout is a terminal.
func Dim(s string) string { return wrapColor(os.Stdout, "2", s) }

// BoldErr is Bold for text written to stderr.
func BoldErr(s string) string { return wrapColor(os.Stderr, "1", s) }

// DimErr is Dim for text written to stderr.
func DimErr(s string) string { return wrapColor(os.Stderr, "2", s) }

func wrapColor(f *os.File, code, s string) string {
	if !termcolor.Enabled(f) {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}
