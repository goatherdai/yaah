package permissions

import (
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

func TestMatchLastWins(t *testing.T) {
	rules := mustParse(t, `
edit: { "*": deny, "*.md": allow }
`)
	cases := []struct {
		resource string
		want     Effect
		wantOK   bool
	}{
		{"notes.md", Allow, true},
		{"docs/notes.md", Allow, true}, // *.md crosses directories
		{"docs/deep/x.md", Allow, true},
		{"main.go", Deny, true},
		{"", Deny, true}, // "*" matches anything, including empty
		{"sub/main.go", Deny, true},
	}
	for _, tc := range cases {
		got, ok := Match(rules, "edit", tc.resource)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("Match(edit, %q) = (%v, %v), want (%v, %v)", tc.resource, got, ok, tc.want, tc.wantOK)
		}
	}
	if _, ok := Match(rules, "bash", "ls"); ok {
		t.Error("unlisted tool must not match")
	}
}

func TestMatchToolNameOnly(t *testing.T) {
	rules := mustParse(t, "webfetch: deny\n")
	if got, ok := Match(rules, "webfetch", ""); !ok || got != Deny {
		t.Errorf("bare effect must match any resource, got (%v, %v)", got, ok)
	}
}

func TestMatchEmptyResourceAgainstGlob(t *testing.T) {
	// A narrowing glob cannot match a call with no resource: the call
	// cannot be shown to be in the glob's scope, so only name-only rules
	// catch it.
	rules := mustParse(t, "edit: { \"*.md\": allow }\n")
	if _, ok := Match(rules, "edit", ""); ok {
		t.Error("glob rule must not match an empty resource")
	}
}

func TestResourceForDomains(t *testing.T) {
	cases := []struct {
		tool, args, want string
	}{
		{"bash", `{"command":"git push origin main"}`, "git push origin main"},
		{"powershell", `{"command":"Get-ChildItem"}`, "Get-ChildItem"},
		{"edit", `{"filePath":"docs/x.md","oldString":"a"}`, "docs/x.md"},
		{"write", `{"filePath":"main.go","content":"x"}`, "main.go"},
		{"patch", `{"filePath":"a.go","patch":"..."}`, "a.go"},
		{"move", `{"path":"docs/a.md","to":"docs/b.md"}`, "docs/a.md"}, // source wins
		{"rmdir", `{"path":".git/objects"}`, ".git/objects"},
		{"bulk", `{"pattern":"*.tmp","path":"tmp"}`, "tmp"},
		{"webfetch", `{"url":"https://evil.example/x"}`, "https://evil.example/x"},
		{"read", `{"filePath":"main.go"}`, "main.go"}, // read-only tools resource-match too
		{"grep", `{"pattern":"x"}`, ""},               // no target arg: name-only
		{"bash", `not json`, ""},
	}
	for _, tc := range cases {
		if got := ResourceFor(tc.tool, tc.args); got != tc.want {
			t.Errorf("ResourceFor(%s, %s) = %q, want %q", tc.tool, tc.args, got, tc.want)
		}
	}
}

func TestWindowsPathGlob(t *testing.T) {
	rules := mustParse(t, "edit: { \"docs/*.md\": deny }\n")
	if _, ok := Match(rules, "edit", `docs\notes.md`); !ok {
		t.Error("backslash path must match forward-slash glob")
	}
}

// TestAskRules pins the helper the role loader uses to name the boundaries
// a headless run cannot honour: ask rules only, in source order, and
// resource-less (tool-name-only) rules included — those are still asks.
func TestAskRules(t *testing.T) {
	rules := mustParse(t, `
edit: { "*": deny, "*.md": allow }
bash: { "git push*": ask, "git status*": allow, "rm -rf*": ask }
webfetch: ask
`)
	got := AskRules(rules)
	want := []Rule{
		{Tool: "bash", Resource: "git push*", Effect: Ask},
		{Tool: "bash", Resource: "rm -rf*", Effect: Ask},
		{Tool: "webfetch", Effect: Ask},
	}
	if len(got) != len(want) {
		t.Fatalf("AskRules = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("ask rule %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if len(AskRules(nil)) != 0 {
		t.Errorf("nil rules must yield no ask rules, got %+v", AskRules(nil))
	}
}

// TestStricter pins the ordering the single authorization evaluator combines a
// posture and a user rule with: Deny > Ask > Allow, with the empty effect
// ("no constraint") ranking as Allow. It also pins commutativity, which is what
// lets the evaluator treat "the posture narrowed the call" and "the rule
// narrowed the call" as one comparison instead of two branches.
func TestStricter(t *testing.T) {
	cases := []struct{ a, b, want Effect }{
		{"", "", Allow},
		{"", Allow, Allow},
		{"", Ask, Ask},
		{"", Deny, Deny},
		{Allow, Allow, Allow},
		{Allow, Ask, Ask},
		{Ask, Allow, Ask},
		{Allow, Deny, Deny},
		{Deny, Allow, Deny},
		{Ask, Ask, Ask},
		{Ask, Deny, Deny},
		{Deny, Ask, Deny},
		{Deny, Deny, Deny},
	}
	for _, tc := range cases {
		t.Run(string(tc.a)+"/"+string(tc.b), func(t *testing.T) {
			if got := Stricter(tc.a, tc.b); got != tc.want {
				t.Errorf("Stricter(%q, %q) = %q, want %q", tc.a, tc.b, got, tc.want)
			}
			if got := Stricter(tc.b, tc.a); got != tc.want {
				t.Errorf("Stricter(%q, %q) = %q, want %q (not commutative)", tc.b, tc.a, got, tc.want)
			}
		})
	}
}
