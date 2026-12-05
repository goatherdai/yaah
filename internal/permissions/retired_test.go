package permissions

import (
	"strings"
	"testing"
)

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
