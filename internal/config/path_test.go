package config

import (
	"os"
	"strings"
	"testing"
)

// TestPrependPath pins the joining rule the startup PATH wiring relies on: an
// empty extra must leave the inherited PATH byte for byte, and neither side
// may contribute a leading, trailing, or doubled separator. It also pins
// idempotency: a directory already present in current is not prepended again,
// so a second apply cannot accumulate duplicates.
func TestPrependPath(t *testing.T) {
	sep := string(os.PathListSeparator)
	tests := []struct {
		name    string
		extra   string
		current string
		want    string
	}{
		{
			name:    "empty extra leaves current unchanged",
			extra:   "",
			current: strings.Join([]string{"/usr/bin", "/bin"}, sep),
			want:    strings.Join([]string{"/usr/bin", "/bin"}, sep),
		},
		{
			name:    "empty current yields extra alone",
			extra:   "/opt/homebrew/bin",
			current: "",
			want:    "/opt/homebrew/bin",
		},
		{
			name:    "both set join with one separator",
			extra:   strings.Join([]string{"/opt/homebrew/bin", "/home/u/go/bin"}, sep),
			current: strings.Join([]string{"/usr/bin", "/bin"}, sep),
			want:    strings.Join([]string{"/opt/homebrew/bin", "/home/u/go/bin", "/usr/bin", "/bin"}, sep),
		},
		{
			name:    "both empty stays empty",
			extra:   "",
			current: "",
			want:    "",
		},
		{
			name:    "already-present extra leaves current unchanged",
			extra:   strings.Join([]string{"/opt/homebrew/bin", "/home/u/go/bin"}, sep),
			current: strings.Join([]string{"/usr/bin", "/opt/homebrew/bin", "/home/u/go/bin", "/bin"}, sep),
			want:    strings.Join([]string{"/usr/bin", "/opt/homebrew/bin", "/home/u/go/bin", "/bin"}, sep),
		},
		{
			name:    "only the missing extras are prepended",
			extra:   strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin"}, sep),
			current: strings.Join([]string{"/usr/local/bin", "/usr/bin"}, sep),
			want:    strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"}, sep),
		},
		{
			name:    "duplicate inside extra collapses to first occurrence",
			extra:   strings.Join([]string{"/opt/homebrew/bin", "/opt/homebrew/bin"}, sep),
			current: strings.Join([]string{"/usr/bin", "/bin"}, sep),
			want:    strings.Join([]string{"/opt/homebrew/bin", "/usr/bin", "/bin"}, sep),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := PrependPath(tc.extra, tc.current); got != tc.want {
				t.Errorf("PrependPath(%q, %q) = %q, want %q", tc.extra, tc.current, got, tc.want)
			}
		})
	}
}

// TestExpandPathList pins the segment handling: empty segments are dropped (a
// leading, trailing, or doubled separator would otherwise become an entry
// meaning "the current directory") and segments are rejoined with the
// platform's PATH list separator. The home expansion itself is pinned end to
// end by TestLoad_agentsPath, so the inputs here are already-expanded
// absolute paths.
func TestExpandPathList(t *testing.T) {
	sep := string(os.PathListSeparator)
	tests := []struct {
		name string
		list string
		want string
	}{
		{name: "empty list stays empty", list: "", want: ""},
		{
			name: "absolute segments pass through",
			list: strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin"}, sep),
			want: strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin"}, sep),
		},
		{
			name: "doubled and trailing separators are dropped",
			list: sep + strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin"}, sep+sep) + sep,
			want: strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin"}, sep),
		},
		{name: "separator-only list collapses to empty", list: sep + sep, want: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := expandPathList(tc.list); got != tc.want {
				t.Errorf("expandPathList(%q) = %q, want %q", tc.list, got, tc.want)
			}
		})
	}
}
