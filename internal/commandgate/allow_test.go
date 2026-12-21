package commandgate

import (
	"reflect"
	"testing"
)

func TestMatchAllowPrefixLine(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cmd       string
		prefix    string
		wantMatch bool
		wantOK    bool
	}{
		{name: "plain prefix", cmd: "git status --short", prefix: "git status", wantMatch: true, wantOK: true},
		{name: "trailing marker", cmd: "git status --short", prefix: "git status*", wantMatch: true, wantOK: true},
		{name: "marker is not a partial word glob", cmd: "git status", prefix: "git stat*", wantOK: true},
		{name: "path normalized", cmd: "/usr/bin/git status", prefix: "git status", wantMatch: true, wantOK: true},
		{name: "absolute prefix pins binary", cmd: "git status", prefix: "/usr/bin/git status", wantOK: true},
		{name: "quoted prefix words", cmd: "git status --short", prefix: "'git' 'status'", wantMatch: true, wantOK: true},
		{name: "quoted space is one word", cmd: "git 'status --short'", prefix: "git 'status --short'", wantMatch: true, wantOK: true},
		{name: "quoted space is not field split", cmd: "git status --short", prefix: "git 'status --short'", wantOK: true},
		{name: "escaped space is one word", cmd: "git status\\ --short", prefix: "git status\\ --short", wantMatch: true, wantOK: true},
		{name: "escaped trailing star is literal", cmd: "git 'status*'", prefix: "git status\\*", wantMatch: true, wantOK: true},
		{name: "command chain rejected", cmd: "git status; rm -rf /", prefix: "git status"},
		{name: "prefix chain rejected", cmd: "git status", prefix: "git status; cat"},
		{name: "wrapper prefix rejected", cmd: "sudo git status", prefix: "sudo git"},
		{name: "empty prefix rejected", cmd: "git status", prefix: "*"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matched, ok := MatchAllowPrefixLine(tc.cmd, tc.prefix)
			if matched != tc.wantMatch || ok != tc.wantOK {
				t.Fatalf("MatchAllowPrefixLine(%q, %q) = %v, %v; want %v, %v", tc.cmd, tc.prefix, matched, ok, tc.wantMatch, tc.wantOK)
			}
		})
	}
}

func TestMatchAllowPrefix(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cmd        string
		prefixes   [][]string
		wantMatch  bool
		wantPrefix []string
		wantOK     bool
	}{
		{
			name: "longest prefix wins", cmd: "git status --short",
			prefixes:  [][]string{{"git"}, {"git", "status"}},
			wantMatch: true, wantPrefix: []string{"git", "status"}, wantOK: true,
		},
		{
			name: "path normalized", cmd: "/usr/bin/git status",
			prefixes:  [][]string{{"git", "status"}},
			wantMatch: true, wantPrefix: []string{"git", "status"}, wantOK: true,
		},
		{
			name: "absolute prefix exact match", cmd: "/usr/bin/git status",
			prefixes:  [][]string{{"/usr/bin/git", "status"}},
			wantMatch: true, wantPrefix: []string{"/usr/bin/git", "status"}, wantOK: true,
		},
		{
			name: "absolute prefix does not match PATH resolver", cmd: "git status",
			prefixes: [][]string{{"/usr/bin/git", "status"}}, wantOK: true,
		},
		{
			name: "different absolute prefix does not match", cmd: "/bin/git status",
			prefixes: [][]string{{"/usr/bin/git", "status"}}, wantOK: true,
		},
		{
			name: "quoted literals", cmd: "'git' 'status'",
			prefixes:  [][]string{{"git", "status"}},
			wantMatch: true, wantPrefix: []string{"git", "status"}, wantOK: true,
		},
		{
			name: "valid nonmatch", cmd: "git status",
			prefixes: [][]string{{"git", "diff"}}, wantOK: true,
		},
		{
			name: "case sensitive nonmatch", cmd: "GIT status",
			prefixes: [][]string{{"git", "status"}}, wantOK: true,
		},
		{name: "pipeline", cmd: "git status | cat", prefixes: [][]string{{"git", "status"}}},
		{name: "chain", cmd: "git status && cat", prefixes: [][]string{{"git", "status"}}},
		{name: "two statements", cmd: "git status; rm -rf /", prefixes: [][]string{{"git", "status"}}},
		{name: "redirect", cmd: "git status > /tmp/x", prefixes: [][]string{{"git", "status"}}},
		{name: "fd redirect", cmd: "git status 2>/dev/null", prefixes: [][]string{{"git", "status"}}},
		{name: "assignment", cmd: "FOO=bar git status", prefixes: [][]string{{"git", "status"}}},
		{name: "substitution", cmd: "echo $(id)", prefixes: [][]string{{"echo"}}},
		{name: "parameter substitution", cmd: "echo $HOME", prefixes: [][]string{{"echo"}}},
		{name: "sudo wrapper", cmd: "sudo git status", prefixes: [][]string{{"git", "status"}}},
		{name: "env wrapper", cmd: "env git status", prefixes: [][]string{{"git", "status"}}},
		{name: "shell wrapper", cmd: "sh -c 'git status'", prefixes: [][]string{{"git", "status"}}},
		{name: "background", cmd: "git status &", prefixes: [][]string{{"git", "status"}}},
		{name: "negated", cmd: "! git status", prefixes: [][]string{{"git", "status"}}},
		{name: "no prefixes", cmd: "git status"},
		{name: "empty prefix", cmd: "git status", prefixes: [][]string{{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matched, prefix, ok := MatchAllowPrefix(tc.cmd, tc.prefixes...)
			if matched != tc.wantMatch || ok != tc.wantOK || !reflect.DeepEqual(prefix, tc.wantPrefix) {
				t.Fatalf("MatchAllowPrefix(%q) = matched %v, prefix %v, ok %v; want %v, %v, %v", tc.cmd, matched, prefix, ok, tc.wantMatch, tc.wantPrefix, tc.wantOK)
			}
		})
	}
}
