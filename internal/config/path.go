package config

import (
	"os"
	"path/filepath"
	"strings"
)

// PrependPath puts extra ahead of current in a PATH-list value. Both sides
// are parsed with filepath.SplitList and rejoined with os.PathListSeparator,
// so a Windows PATH (`;`-separated, with drive letters) is handled the same
// way as a Unix one (`:`-separated).
//
// It is idempotent: a directory already present in current (exact string
// match) is not added again, and a duplicate inside extra itself is
// collapsed to its first occurrence, so re-applying the same extra never
// duplicates an entry — the startup wiring can run more than once without a
// guard. An empty extra (or one whose directories are all already present)
// returns current unchanged, and an empty current yields the missing extra
// directories alone.
//
// The input extra is expected already `~`/`$HOME`-expanded: expansion and
// empty-segment dropping happen at load time in expandPathList, not here.
func PrependPath(extra, current string) string {
	extraDirs := filepath.SplitList(extra)
	if len(extraDirs) == 0 {
		return current
	}
	curDirs := filepath.SplitList(current)
	present := make(map[string]bool, len(curDirs))
	for _, dir := range curDirs {
		present[dir] = true
	}
	toPrepend := make([]string, 0, len(extraDirs))
	for _, dir := range extraDirs {
		if !present[dir] {
			toPrepend = append(toPrepend, dir)
			present[dir] = true
		}
	}
	if len(toPrepend) == 0 {
		return current
	}
	return strings.Join(append(toPrepend, curDirs...), string(os.PathListSeparator))
}

// expandPathList normalizes a PATH-list directory list (agents.path): it
// splits the list with filepath.SplitList, runs every segment through
// expandHomeDir so `~/go/bin` and `$HOME/bin` resolve like the other path
// fields, and rejoins the surviving segments with os.PathListSeparator. The
// separator is platform-correct — `:` on Unix, `;` on Windows. Empty
// segments are dropped: a leading, trailing, or doubled separator would
// otherwise survive as an entry meaning "the current directory". An empty
// list, like a list of separators only, stays empty.
func expandPathList(list string) string {
	if list == "" {
		return ""
	}
	segments := filepath.SplitList(list)
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		out = append(out, expandHomeDir(seg))
	}
	return strings.Join(out, string(os.PathListSeparator))
}
