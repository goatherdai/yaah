package tools

import (
	"testing"

	"github.com/goatherdai/yaah/internal/commandgate"
)

func TestAssessShellCommandTriState(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cmd     string
		want    commandgate.Verdict
		pattern string
	}{
		{name: "ordinary read", cmd: "git status", want: commandgate.Allow},
		{name: "search data", cmd: "grep -rn 'halt|rm -rf /' docs/", want: commandgate.Allow},
		{name: "message data", cmd: `git commit -m "halt rm -rf /"`, want: commandgate.Allow},
		{name: "grouped fallback false positive dropped", cmd: "(grep halt internal/)", want: commandgate.Allow},
		{name: "grouped pattern data dropped", cmd: "(echo 'rm -rf /')", want: commandgate.Allow},
		{name: "grouped message data dropped", cmd: `(git commit -m "halt rm -rf /")`, want: commandgate.Allow},
		{name: "grouped remote executor stays denied", cmd: "(ssh buildhost 'rm -rf /')", want: commandgate.Deny, pattern: "rm -rf /"},
		{name: "grouped container executor stays denied", cmd: "{ docker exec c1 rm -rf /; }", want: commandgate.Deny, pattern: "rm -rf /"},
		{name: "grouped parallel executor stays denied", cmd: "(parallel 'mkfs.ext4 /dev/sdb')", want: commandgate.Deny, pattern: "mkfs"},
		{name: "grouped remote power verb asks", cmd: "(ssh buildhost 'shutdown')", want: commandgate.Ask, pattern: "shutdown"},
		{name: "grouped container power verb asks", cmd: "(docker exec c1 reboot)", want: commandgate.Ask, pattern: "reboot"},
		{name: "grouped test selector prose stays allowed", cmd: "(go test -run TestShutdown ./internal/...)", want: commandgate.Allow},
		{name: "ungrouped remote power verb asks", cmd: "ssh buildhost shutdown", want: commandgate.Ask, pattern: "shutdown"},
		{name: "remote command string power verb asks", cmd: "ssh buildhost 'shutdown -h now'", want: commandgate.Ask, pattern: "shutdown"},
		{name: "ungrouped container power verb asks", cmd: "docker exec c1 reboot", want: commandgate.Ask, pattern: "reboot"},
		{name: "sudo wrapped remote power verb asks", cmd: "sudo ssh host halt", want: commandgate.Ask, pattern: "halt"},
		{name: "timeout wrapped remote power verb asks", cmd: "timeout 5 ssh host halt", want: commandgate.Ask, pattern: "halt"},
		{name: "find wrapped remote power verb asks", cmd: "find . -exec ssh host halt {} +", want: commandgate.Ask, pattern: "halt"},
		{name: "wrapped read-only power data stays allowed", cmd: "timeout 5 grep reboot journal.txt", want: commandgate.Allow},
		{name: "find filename power data stays allowed", cmd: "find . -name halt -delete", want: commandgate.Allow},
		{name: "test selector power data stays allowed", cmd: "go test -run TestShutdown ./internal/...", want: commandgate.Allow},
		{name: "issue title power data stays allowed", cmd: `bleat create "shutdown"`, want: commandgate.Allow},
		{name: "tag message power data stays allowed", cmd: `git tag -m "halt" v1`, want: commandgate.Allow},
		{name: "sed replacement power data stays allowed", cmd: `sed -i 's/halt/x/' notes.md`, want: commandgate.Allow},
		{name: "sed execute power verb asks", cmd: `sed '1e shutdown' notes.md`, want: commandgate.Ask, pattern: "shutdown"},
		{name: "sed separate line length execute power verb asks", cmd: `sed -l 0 'e shutdown' notes.md`, want: commandgate.Ask, pattern: "shutdown"},
		{name: "sed long separate line length execute power verb asks", cmd: `sed --line-length 0 'e shutdown' notes.md`, want: commandgate.Ask, pattern: "shutdown"},
		{name: "sed clustered line length execute power verb asks", cmd: `sed -nl 0 'e shutdown' notes.md`, want: commandgate.Ask, pattern: "shutdown"},
		{name: "sed clustered expression data stays allowed", cmd: `sed -ne 's/halt/x/' notes.md`, want: commandgate.Allow},
		{name: "sed clustered in-place data stays allowed", cmd: `sed -ni 's/halt/x/' notes.md`, want: commandgate.Allow},
		{name: "unknown git alias power verb asks", cmd: "git shutdown", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git bisect run power verb asks", cmd: "git bisect run shutdown", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git receive pack power verb asks", cmd: "git push --receive-pack shutdown ssh://h/r", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git upload pack power verb asks", cmd: "git clone --upload-pack shutdown ssh://h/r", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git remote helper power verb asks", cmd: "git fetch ext::shutdown", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git submodule foreach power verb asks", cmd: "git submodule foreach shutdown", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git rebase exec power verb asks", cmd: "git rebase -x shutdown", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git merge strategy power verb asks", cmd: "git merge -s shutdown", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git archive exec power verb asks", cmd: "git archive --exec shutdown HEAD", want: commandgate.Ask, pattern: "shutdown"},
		{name: "git grep attached pager power verb denies", cmd: "git grep -Oshutdown foo", want: commandgate.Deny, pattern: "shutdown"},
		{name: "git grep bundled pager power verb denies", cmd: "git grep -nOshutdown foo", want: commandgate.Deny, pattern: "shutdown"},
		{name: "git grep long pager power verb denies", cmd: "git grep --open-files-in-pager=shutdown foo", want: commandgate.Deny, pattern: "shutdown"},
		{name: "git grep attached executor pager asks", cmd: `git grep -O"ssh shutdown" foo`, want: commandgate.Ask, pattern: "shutdown"},
		{name: "git grep bundled executor pager asks", cmd: `git grep -nO"ssh shutdown" foo`, want: commandgate.Ask, pattern: "shutdown"},
		{name: "git grep separate pager flag pattern data stays allowed", cmd: "git grep -O shutdown foo", want: commandgate.Allow},
		{name: "git grep bundled bare pager flag pattern data stays allowed", cmd: "git grep -nO shutdown foo", want: commandgate.Allow},
		{name: "git grep expression value is not pager", cmd: "git grep -e -Oshutdown foo", want: commandgate.Allow},
		{name: "git grep option terminator is not pager", cmd: "git grep -- -Oshutdown foo", want: commandgate.Allow},
		{name: "git grep benign attached pager pattern data stays allowed", cmd: "git grep -Oless shutdown foo", want: commandgate.Allow},
		{name: "ordinary fetch without power data stays allowed", cmd: "git fetch origin", want: commandgate.Allow},
		{name: "sudo wrapped read-only power data stays allowed", cmd: "sudo grep reboot journal.txt", want: commandgate.Allow},
		{name: "sudo flags wrapped read-only power data stays allowed", cmd: "sudo -u root grep reboot f", want: commandgate.Allow},
		{name: "nohup wrapped read-only power data stays allowed", cmd: "nohup cat shutdown", want: commandgate.Allow},
		{name: "nice wrapped read-only power data stays allowed", cmd: "nice grep halt f", want: commandgate.Allow},
		{name: "doas wrapped read-only power data stays allowed", cmd: "doas grep reboot f", want: commandgate.Allow},
		{name: "direct wrapped power verb stays denied", cmd: "sudo shutdown", want: commandgate.Deny, pattern: "shutdown"},
		{name: "echo power data stays allowed", cmd: "echo shutdown", want: commandgate.Allow},
		{name: "certain deny wins over earlier power ambiguity", cmd: "(ssh host shutdown; docker exec c1 rm -rf /)", want: commandgate.Deny, pattern: "rm -rf /"},
		{name: "nested substitution executor asks", cmd: "(echo $(ssh buildhost 'rm -rf /'))", want: commandgate.Ask},
		{name: "AST deny", cmd: "rm -rf /", want: commandgate.Deny, pattern: "rm -rf /"},
		{name: "nested AST deny", cmd: "echo $(mkfs.ext4 /dev/sdb)", want: commandgate.Deny, pattern: "mkfs"},
		{name: "structural deny", cmd: "echo hi > /dev/sda", want: commandgate.Deny},
		{name: "protected push deny", cmd: "git push --force origin main", want: commandgate.Deny},
		{name: "specific pattern wins", cmd: "chmod -R 777 /", want: commandgate.Deny, pattern: "chmod -r 777 /"},
		{name: "runtime verb asks", cmd: "echo ${IFS}mkfs", want: commandgate.Ask},
		{name: "parse error asks", cmd: "echo 'unterminated", want: commandgate.Ask},
		{name: "safe substitution asks", cmd: "echo $(id)", want: commandgate.Ask},
		{name: "process substitution asks", cmd: "diff <(cat halt.txt) <(echo x)", want: commandgate.Ask},
		{name: "opaque interpreter asks", cmd: `python3 -c "print('hello')"`, want: commandgate.Ask},
		{name: "pipe fed interpreter asks", cmd: "cat notes.txt | bash", want: commandgate.Ask},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assessment := assessShellCommand(tc.cmd)
			if assessment.Verdict != tc.want {
				t.Fatalf("assessShellCommand(%q).Verdict = %v, want %v (denial: %s)", tc.cmd, assessment.Verdict, tc.want, assessment.Denial.String())
			}
			if assessment.Verdict == commandgate.Allow && assessment.HumanOnly {
				t.Error("allow assessment marked HumanOnly")
			}
			if assessment.Verdict != commandgate.Allow && !assessment.HumanOnly {
				t.Error("deny/ask assessment is not marked HumanOnly")
			}
			if tc.pattern != "" && assessment.Denial.Pattern != tc.pattern {
				t.Errorf("denial pattern = %q, want %q", assessment.Denial.Pattern, tc.pattern)
			}
		})
	}
}

func TestDenyShellCommandCompatibilityKeepsRawScanOutcome(t *testing.T) {
	if assessment := assessShellCommand("echo $(id)"); assessment.Verdict != commandgate.Ask {
		t.Fatalf("safe substitution assessment = %v, want Ask", assessment.Verdict)
	}
	if denial, refused := denyShellCommand("echo $(id)"); refused {
		t.Fatalf("compatibility raw scan = refused (%s), want clean allow", denial)
	}

	cmd := "diff <(cat halt.txt) <(echo x)"
	if assessment := assessShellCommand(cmd); assessment.Verdict != commandgate.Ask {
		t.Fatalf("process substitution assessment = %v, want Ask", assessment.Verdict)
	}
	if denial, refused := denyShellCommand(cmd); !refused {
		t.Fatal("compatibility raw scan allowed a line the old table refuses")
	} else if denial.Pattern != "halt" {
		t.Fatalf("compatibility denial pattern = %q, want halt", denial.Pattern)
	}
}
