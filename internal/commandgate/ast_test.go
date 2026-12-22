package commandgate

import (
	"strconv"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

func TestLiteralWord(t *testing.T) {
	for _, tc := range []struct {
		name   string
		src    string
		want   string
		wantOK bool
	}{
		{name: "unquoted", src: "foo", want: "foo", wantOK: true},
		{name: "single quoted", src: "'foo bar'", want: "foo bar", wantOK: true},
		{name: "double quoted", src: `"foo bar"`, want: "foo bar", wantOK: true},
		{name: "escaped space", src: `foo\ bar`, want: "foo bar", wantOK: true},
		{name: "empty", src: "''", want: "", wantOK: true},
		{name: "parameter", src: `"a$b"`, wantOK: false},
		{name: "command substitution", src: "$(id)", wantOK: false},
		{name: "dollar quote", src: `$'a\n'`, wantOK: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(tc.src), "")
			if err != nil {
				t.Fatal(err)
			}
			call := file.Stmts[0].Cmd.(*syntax.CallExpr)
			got, ok := literalWord(call.Args[0])
			if ok != tc.wantOK || got != tc.want {
				t.Fatalf("literalWord(%q) = %q, %v; want %q, %v", tc.src, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestAnalyzeVerdicts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cmd     string
		want    Verdict
		pattern string
	}{
		{name: "ordinary read", cmd: "git status", want: Allow},
		{name: "search data", cmd: "grep -rn 'halt|rm -rf /' docs/", want: Allow},
		{name: "message data", cmd: `git commit -m "halt rm -rf /"`, want: Allow},
		{name: "echo data", cmd: "echo 'rm -rf /'", want: Allow},
		{name: "comment", cmd: "# rm -rf /", want: Allow},
		{name: "command query", cmd: "command -v shutdown", want: Allow},
		{name: "safe shell code", cmd: "sh -c 'echo hi'", want: Allow},
		{name: "process substitution is uncertain", cmd: "diff <(cat halt.txt) <(echo x)", want: Ask},
		{name: "safe command substitution is uncertain", cmd: "echo $(id)", want: Ask},
		{name: "runtime verb is uncertain", cmd: "echo ${IFS}mkfs", want: Ask},
		{name: "parse error is uncertain", cmd: "echo 'unterminated halt", want: Ask},
		{name: "opaque interpreter is uncertain", cmd: `python3 -c "print('shutdown')"`, want: Ask},
		{name: "unknown wrapper flag is uncertain", cmd: "sudo --definitely-unknown shutdown", want: Ask},
		{name: "nested deny", cmd: "echo $(mkfs.ext4 /dev/sdb)", want: Deny, pattern: "mkfs"},
		{name: "backtick deny", cmd: "echo `reboot`", want: Deny, pattern: "reboot"},
		{name: "shell code deny", cmd: "sh -c 'rm -rf /'", want: Deny, pattern: "rm -rf /"},
		{name: "eval deny", cmd: "eval 'mkfs.ext4 /dev/sda'", want: Deny, pattern: "mkfs"},
		{name: "env split deny", cmd: "env -S 'rm -rf /'", want: Deny, pattern: "rm -rf /"},
		{name: "flock deny", cmd: "flock -c 'reboot' /tmp/lock", want: Deny, pattern: "reboot"},
		{name: "sudo deny", cmd: "sudo -u root shutdown -h now", want: Deny, pattern: "shutdown"},
		{name: "timeout deny", cmd: "timeout 10 reboot", want: Deny, pattern: "reboot"},
		{name: "env shell deny", cmd: "env bash -c 'rm -rf /'", want: Deny, pattern: "rm -rf /"},
		{name: "find exec deny", cmd: `find . -exec rm -rf / {} \;`, want: Deny, pattern: "rm -rf /"},
		{name: "command deny", cmd: "command shutdown", want: Deny, pattern: "shutdown"},
		{name: "path verb deny", cmd: "/sbin/shutdown -h now", want: Deny, pattern: "shutdown"},
		{name: "systemctl deny", cmd: "systemctl --no-wall reboot", want: Deny, pattern: "reboot"},
		{name: "mkfs suffix deny", cmd: "mkfs.ext4 /dev/sdb1", want: Deny, pattern: "mkfs"},
		{name: "case insensitive deny", cmd: "RM -RF /", want: Deny, pattern: "rm -rf /"},
		{name: "dd reordered deny", cmd: "dd of=/dev/sdb if=/dev/zero", want: Deny, pattern: "dd if="},
		{name: "chmod deny", cmd: "chmod -R 777 /", want: Deny, pattern: "chmod -r 777 /"},
		{name: "powershell verb deny", cmd: "Stop-Computer", want: Deny, pattern: "stop-computer"},
		{name: "fork bomb deny", cmd: ":(){ :|:& };:", want: Deny, pattern: ":(){ :|:& };:"},
		{name: "dot target deny", cmd: "rm -rf .", want: Deny, pattern: "rm -rf ."},
		{name: "dot glob deny", cmd: "rm -rf ./*", want: Deny, pattern: "rm -rf ."},
		{name: "parent target deny", cmd: "rm -rf ..", want: Deny, pattern: "rm -rf ."},
		{name: "dotfile allowed", cmd: "rm -rf .yaah/x", want: Allow},
		{name: "git dotfile allowed", cmd: "rm -rf .git/worktrees/x", want: Allow},
		{name: "sudo shell mode is uncertain", cmd: "sudo -s", want: Ask},
		{name: "sudo login mode is uncertain", cmd: "sudo -i", want: Ask},
		{name: "doas shell mode is uncertain", cmd: "doas -s", want: Ask},
		{name: "xargs runtime args are uncertain", cmd: "xargs rm", want: Ask},
		{name: "xargs static deny still denied", cmd: "xargs rm -rf /", want: Deny, pattern: "rm -rf /"},
		{name: "xargs stdin deny is uncertain", cmd: "printf '%s' '-rf /' | xargs rm", want: Ask},
		{name: "find exec placeholder is uncertain", cmd: "find . -exec rm -rf {} +", want: Ask},
		{name: "trap action deny", cmd: "trap 'rm -rf /' EXIT", want: Deny, pattern: "rm -rf /"},
		{name: "alias value deny", cmd: "alias rm='rm -rf /'; rm x", want: Deny, pattern: "rm -rf /"},
		{name: "alias benign value allowed", cmd: "alias ll='ls -la'", want: Allow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			analysis := Analyze(tc.cmd)
			if got := analysis.Verdict(); got != tc.want {
				t.Fatalf("Analyze(%q).Verdict() = %v, want %v (matches: %+v, uncertain: %+v)", tc.cmd, got, tc.want, analysis.Matches, analysis.Uncertain)
			}
			if tc.pattern != "" {
				found := false
				for _, match := range analysis.Matches {
					if match.Pattern == tc.pattern {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("Analyze(%q) matches = %+v, want pattern %q", tc.cmd, analysis.Matches, tc.pattern)
				}
			}
		})
	}
}

func TestAnalyzeWrapperDepthCap(t *testing.T) {
	code := "reboot"
	for range maxWrapperDepth + 2 {
		code = "eval " + strconv.Quote(code)
	}
	analysis := Analyze(code)
	if analysis.Verdict() != Ask {
		t.Fatalf("deep eval verdict = %v, want Ask (matches: %+v, uncertain: %+v)", analysis.Verdict(), analysis.Matches, analysis.Uncertain)
	}
	found := false
	for _, uncertainty := range analysis.Uncertain {
		if strings.Contains(uncertainty.Rule, "depth cap") {
			found = true
		}
	}
	if !found {
		t.Fatalf("deep eval uncertainty = %+v, want depth cap", analysis.Uncertain)
	}
}

func TestAnalyzeRecordsWrapperCommands(t *testing.T) {
	analysis := Analyze("timeout 5 grep reboot journal.txt")
	want := map[string]bool{
		"timeout\x005\x00grep\x00reboot\x00journal.txt": true,
		"grep\x00reboot\x00journal.txt":                 true,
	}
	for _, command := range analysis.Commands {
		delete(want, strings.Join(command.Words, "\x00"))
	}
	if len(want) != 0 {
		t.Fatalf("wrapper-recursed commands missing: %v (all: %+v)", want, analysis.Commands)
	}
}
