package permissions

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestAllowPrefixRules(t *testing.T) {
	rules := mustParse(t, `
bash:
  "*": deny
  "git status*": allow_prefix
  "'git' 'diff'": allow_prefix
`)
	if len(rules) != 3 || rules[1].Effect != AllowPrefix || rules[2].Effect != AllowPrefix {
		t.Fatalf("parsed rules = %+v, want two allow_prefix rules after deny", rules)
	}
	for _, tc := range []struct {
		command string
		want    Effect
	}{
		{command: "git status --short", want: Allow},
		{command: "/usr/bin/git status -s", want: Allow},
		{command: "git diff --stat", want: Allow},
		{command: "git status; rm -rf /", want: Deny},
		{command: "git status | cat", want: Deny},
		{command: "git status > /tmp/status", want: Deny},
		{command: "FOO=bar git status", want: Deny},
		{command: "git status $(id)", want: Deny},
		{command: "sudo git status", want: Deny},
		{command: "git push origin main", want: Deny},
		{command: "git statusful", want: Deny},
		{command: "GIT status", want: Deny},
	} {
		t.Run(tc.command, func(t *testing.T) {
			got, ok := rules.Match("bash", tc.command)
			if !ok || got != tc.want {
				t.Errorf("Match(bash, %q) = %v, %v; want %v, true", tc.command, got, ok, tc.want)
			}
		})
	}

	out, err := yaml.Marshal(rules)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !strings.Contains(string(out), "allow_prefix") {
		t.Fatalf("marshal lost allow_prefix:\n%s", out)
	}
	reparsed := mustParse(t, string(out))
	for i := range rules {
		if rules[i] != reparsed[i] {
			t.Errorf("round trip rule %d = %+v -> %+v", i, rules[i], reparsed[i])
		}
	}
}

func TestAllowPrefixKeepsLastMatchWins(t *testing.T) {
	prefixFirst := Rules{
		{Tool: "bash", Resource: "git status", Effect: AllowPrefix},
		{Tool: "bash", Resource: "*", Effect: Deny},
	}
	if got, ok := prefixFirst.Match("bash", "git status --short"); !ok || got != Deny {
		t.Fatalf("later catch-all deny = %v, %v; want Deny, true", got, ok)
	}
}

func TestAllowPrefixDoesNotChangeAllowGlobs(t *testing.T) {
	rules := mustParse(t, `bash: { "git status*": allow }`)
	for _, command := range []string{"git status --short", "git status; rm -rf /"} {
		if got, ok := rules.Match("bash", command); !ok || got != Allow {
			t.Errorf("existing allow glob Match(%q) = %v, %v; want Allow, true", command, got, ok)
		}
	}
}

func TestAllowPrefixAbsolutePathPinsBinary(t *testing.T) {
	rules := Rules{
		{Tool: "bash", Resource: "*", Effect: Deny},
		{Tool: "bash", Resource: "/usr/bin/git status", Effect: AllowPrefix},
	}
	if got, ok := rules.Match("bash", "git status"); !ok || got != Deny {
		t.Errorf("PATH-resolved git = %v, %v; want catch-all Deny", got, ok)
	}
	if got, ok := rules.Match("bash", "/usr/bin/git status"); !ok || got != Allow {
		t.Errorf("absolute git = %v, %v; want Allow", got, ok)
	}
}

func TestRejectInvalidAllowPrefixConfiguration(t *testing.T) {
	for _, src := range []string{
		"bash: allow_prefix\n",
		"edit: { \"*\": allow_prefix }\n",
		"powershell: { \"Get-*\": allow_prefix }\n",
		"bash: { \"\": allow_prefix }\n",
	} {
		t.Run(src, func(t *testing.T) {
			var rules Rules
			if err := yaml.Unmarshal([]byte(src), &rules); err == nil || !strings.Contains(err.Error(), "allow_prefix") {
				t.Errorf("parse error = %v, want an allow_prefix scope error", err)
			}
		})
	}

	for _, rules := range []Rules{
		{{Tool: "edit", Resource: "*", Effect: AllowPrefix}},
		{{Tool: "bash", Effect: AllowPrefix}},
	} {
		if got, ok := rules.Match(rules[0].Tool, "git status"); ok {
			t.Errorf("programmatically invalid rule matched with effect %v", got)
		}
	}
}
