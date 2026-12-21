package commandgate

import (
	"strings"
	"testing"
)

func TestGitSubcommand(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantSub  string
		wantRest string
		wantOK   bool
	}{
		{name: "plain", args: []string{"status", "--short"}, wantSub: "status", wantRest: "--short", wantOK: true},
		{name: "separate global values", args: []string{"-c", "core.pager=less", "grep", "-Oshutdown", "foo"}, wantSub: "grep", wantRest: "-Oshutdown\x00foo", wantOK: true},
		{name: "global value is not subcommand", args: []string{"--git-dir", "grep", "log", "-Oshutdown"}, wantSub: "log", wantRest: "-Oshutdown", wantOK: true},
		{name: "attached global value", args: []string{"--exec-path=/x", "status"}, wantSub: "status", wantOK: true},
		{name: "missing global value", args: []string{"-c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sub, rest, ok := GitSubcommand(tc.args)
			if ok != tc.wantOK || sub != tc.wantSub || strings.Join(rest, "\x00") != tc.wantRest {
				t.Fatalf("GitSubcommand(%q) = %q, %q, %v; want %q, %q, %v", tc.args, sub, rest, ok, tc.wantSub, tc.wantRest, tc.wantOK)
			}
		})
	}
}

func TestAnalyzeGitGrepPagerValue(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cmd     string
		want    Verdict
		pattern string
	}{
		{name: "attached short pager", cmd: "git grep -Oshutdown foo", want: Deny, pattern: "shutdown"},
		{name: "bundled short pager", cmd: "git grep -nOshutdown foo", want: Deny, pattern: "shutdown"},
		{name: "bundled short pager with equals", cmd: "git grep -nO=shutdown foo", want: Deny, pattern: "shutdown"},
		{name: "ignore case bundled pager", cmd: "git grep -iOshutdown foo", want: Deny, pattern: "shutdown"},
		{name: "filename bundled pager", cmd: "git grep -HOshutdown foo", want: Deny, pattern: "shutdown"},
		{name: "pager after context bundle", cmd: "git grep -nC2 -Oshutdown foo", want: Deny, pattern: "shutdown"},
		{name: "context value is not pager", cmd: "git grep -C2Oshutdown foo", want: Allow},
		{name: "attached long pager", cmd: "git grep --open-files-in-pager=shutdown foo", want: Deny, pattern: "shutdown"},
		{name: "bare short flag leaves pattern data", cmd: "git grep -O shutdown foo", want: Allow},
		{name: "bare bundled flag leaves pattern data", cmd: "git grep -nO shutdown foo", want: Allow},
		{name: "separate expression value is not pager", cmd: "git grep -e -Oshutdown foo", want: Allow},
		{name: "attached expression value is not pager", cmd: "git grep -eOshutdown foo", want: Allow},
		{name: "option terminator leaves pattern data", cmd: "git grep -- -Oshutdown foo", want: Allow},
		{name: "global value named grep is not subcommand", cmd: "git --git-dir grep log -Oshutdown", want: Allow},
		{name: "global options before grep", cmd: "git -c core.pager=less grep -Oshutdown foo", want: Deny, pattern: "shutdown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			analysis := Analyze(tc.cmd)
			if got := analysis.Verdict(); got != tc.want {
				t.Fatalf("Analyze(%q).Verdict() = %v, want %v (matches: %+v, uncertain: %+v)", tc.cmd, got, tc.want, analysis.Matches, analysis.Uncertain)
			}
			if tc.pattern != "" {
				match, ok := analysis.PreferredMatch()
				if !ok || match.Pattern != tc.pattern {
					t.Errorf("PreferredMatch() = %+v, %v; want pattern %q", match, ok, tc.pattern)
				}
			}
		})
	}
}
