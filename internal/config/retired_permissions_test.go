package config

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/permissionrules"
)

// captureRetiredPermissionWarnings records the call's slog warning without
// touching os.Stderr.
func captureRetiredPermissionWarnings(t *testing.T, rules permissionrules.Rules) string {
	t.Helper()
	return captureWarnMessages(t, func() { warnRetiredPermissionRules(rules) })
}

// TestWarnRetiredPermissionRules pins the load-time warning for a rule that
// still names the retired `supervisor` tool: the failure it prevents is a
// stale deny that silently stops applying to `scope_ops`.
func TestWarnRetiredPermissionRules(t *testing.T) {
	got := captureRetiredPermissionWarnings(t, permissionrules.Rules{
		{Tool: "supervisor", Resource: "*", Effect: permissionrules.Deny},
	})
	for _, want := range []string{"supervisor", "scope_ops"} {
		if !strings.Contains(got, want) {
			t.Errorf("warning missing %q: %q", want, got)
		}
	}

	quiet := captureRetiredPermissionWarnings(t, permissionrules.Rules{
		{Tool: "scope_ops", Effect: permissionrules.Deny},
	})
	if quiet != "" {
		t.Errorf("a rule naming scope_ops must not warn, got %q", quiet)
	}
}
