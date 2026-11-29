// Package termcolor is the single decision point for ANSI color in CLI output.
package termcolor

import "os"

// Enabled reports whether ANSI color should be written to f.
//
// NO_COLOR (any non-empty value) always wins. FORCE_COLOR or CLICOLOR_FORCE
// (any non-empty value) opts back in when output is not a terminal. Otherwise
// color is on only for a terminal.
//
// The stat-based terminal check is stdlib-only: a char device such as
// /dev/null is treated as a terminal, which is harmless because that output
// is discarded. Terminals that are not char devices are rare on the platforms
// yaah supports.
func Enabled(f *os.File) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" || os.Getenv("CLICOLOR_FORCE") != "" {
		return true
	}
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
