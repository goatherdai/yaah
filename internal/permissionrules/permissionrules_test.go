package permissionrules

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func mustParse(t *testing.T, src string) Rules {
	t.Helper()
	var r Rules
	if err := yaml.Unmarshal([]byte(src), &r); err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	return r
}

// TestParsePlan pins the YAML decoding this leaf owns: source order is the
// order the last-match-wins rule depends on, and the boundary case of the
// plan's example (a bare effect plus a resource map) decodes to the fields
// written.
func TestParsePlan(t *testing.T) {
	got := mustParse(t, `
edit: { "*.md": allow, "*": deny }
bash: { "git push*": ask, "git status*": allow }
webfetch: deny
`)
	if len(got) != 5 {
		t.Fatalf("expected 5 rules, got %d: %+v", len(got), got)
	}
	// Order is source order: the first two are edit's.
	if got[0].Tool != "edit" || got[0].Resource != "*.md" || got[0].Effect != Allow {
		t.Fatalf("rule 0 = %+v", got[0])
	}
	if got[1].Resource != "*" || got[1].Effect != Deny {
		t.Fatalf("rule 1 = %+v", got[1])
	}
	if got[4].Tool != "webfetch" || got[4].Resource != "" || got[4].Effect != Deny {
		t.Fatalf("rule 4 = %+v", got[4])
	}
}

func TestRejectUnknownEffect(t *testing.T) {
	for _, src := range []string{"edit: {\"*.md\": allo}\n", "webfetch: deney\n"} {
		var r Rules
		if err := yaml.Unmarshal([]byte(src), &r); err == nil {
			t.Errorf("unknown effect must fail parse: %q", src)
		}
	}
}

func TestRejectNonMapping(t *testing.T) {
	var r Rules
	if err := yaml.Unmarshal([]byte("[1,2]\n"), &r); err == nil {
		t.Error("sequence form must fail")
	}
}

// TestAllowPrefixScopeRejectedAtParse pins the allow_prefix scope check as a
// config-load failure, not a matching-time surprise: a rule that could never
// match safely must fail when the document is decoded.
func TestAllowPrefixScopeRejectedAtParse(t *testing.T) {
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
}

func TestMarshalRoundTrip(t *testing.T) {
	src := `
edit: { "*.md": allow, "*": deny }
bash: { "git push*": ask, "git status*": allow }
webfetch: deny
`
	parsed := mustParse(t, src)
	out, err := yaml.Marshal(parsed)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	reparsed := mustParse(t, string(out))
	if len(reparsed) != len(parsed) {
		t.Fatalf("round trip changed rule count: %d -> %d", len(parsed), len(reparsed))
	}
	for i := range parsed {
		if parsed[i] != reparsed[i] {
			t.Errorf("rule %d: %+v -> %+v", i, parsed[i], reparsed[i])
		}
	}
}

// TestRetiredToolWarning pins that a rule naming the retired `supervisor`
// tool produces a warning naming the rename, while current tool names and
// an empty ruleset warn nothing.
func TestRetiredToolWarning(t *testing.T) {
	t.Run("names the retired supervisor tool", func(t *testing.T) {
		rules := mustParse(t, `
supervisor: { "*": deny }
`)
		got := RetiredToolWarning(rules)
		if got == "" {
			t.Fatal("expected a warning for a rule naming the retired supervisor tool, got none")
		}
		for _, want := range []string{"supervisor", "scope_ops", "no longer matches"} {
			if !strings.Contains(got, want) {
				t.Errorf("warning %q missing %q", got, want)
			}
		}
	})

	t.Run("current tool names warn nothing", func(t *testing.T) {
		rules := mustParse(t, `
scope_ops: deny
bash: { "git push*": ask }
`)
		if got := RetiredToolWarning(rules); got != "" {
			t.Errorf("expected no warning, got %q", got)
		}
	})

	t.Run("empty rules", func(t *testing.T) {
		if got := RetiredToolWarning(nil); got != "" {
			t.Errorf("expected no warning, got %q", got)
		}
	})
}
