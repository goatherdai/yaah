package commandgate

import "testing"

func TestMatchDenyPatternWordSequence(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		words   []string
		want    bool
	}{
		{pattern: "rm -rf /", words: []string{"rm", "-rf", "/tmp/scratch"}, want: true},
		{pattern: "rm -rf /", words: []string{"grep", "rm -rf /"}, want: false},
		{pattern: "rm -rf .", words: []string{"rm", "-rf", ".yaah/x"}, want: false},
		{pattern: "rm -rf .", words: []string{"rm", "-rf", "./"}, want: true},
		{pattern: "dd if=", words: []string{"dd", "of=/dev/sdb", "if=/dev/zero"}, want: true},
		{pattern: "mkfs", words: []string{"mkfs.ext4", "/dev/sdb"}, want: true},
		{pattern: "shutdown", words: []string{"shutdown", "-h", "now"}, want: true},
		{pattern: "shutdown", words: []string{"grep", "shutdown"}, want: false},
		{pattern: "shutdown", words: []string{"shutdown.log"}, want: false},
		{pattern: `remove-item -recurse -force c:\`, words: []string{"Remove-Item", "-Recurse", "-Force", `C:\`}, want: true},
	} {
		if got := matchDenyPattern(tc.pattern, tc.words); got != tc.want {
			t.Errorf("matchDenyPattern(%q, %q) = %v, want %v", tc.pattern, tc.words, got, tc.want)
		}
	}
}

func TestIsDotTarget(t *testing.T) {
	for _, tc := range []struct {
		word string
		want bool
	}{
		{word: ".", want: true},
		{word: "./", want: true},
		{word: "..", want: true},
		{word: "../", want: true},
		{word: "./*", want: true},
		{word: ".//*", want: true},
		{word: ".//yaah", want: true},
		{word: ".yaah", want: false},
		{word: ".git/worktrees/x", want: false},
		{word: "..yaah", want: true},
		{word: "normal", want: false},
	} {
		if got := isDotTarget(tc.word); got != tc.want {
			t.Errorf("isDotTarget(%q) = %v, want %v", tc.word, got, tc.want)
		}
	}
}
