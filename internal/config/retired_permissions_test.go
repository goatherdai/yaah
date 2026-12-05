package config

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/permissions"
)

func captureRetiredPermissionWarnings(t *testing.T, rules permissions.Rules) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := stderr
	stderr = func() *os.File { return w }
	defer func() { stderr = prev }()

	warnRetiredPermissionRules(rules)

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestWarnRetiredPermissionRules pins the load-time warning for a rule that
// still names the retired `supervisor` tool: the failure it prevents is a
// stale deny that silently stops applying to `scope_ops`.
func TestWarnRetiredPermissionRules(t *testing.T) {
	got := captureRetiredPermissionWarnings(t, permissions.Rules{
		{Tool: "supervisor", Resource: "*", Effect: permissions.Deny},
	})
	for _, want := range []string{"warning:", "supervisor", "scope_ops"} {
		if !strings.Contains(got, want) {
			t.Errorf("warning missing %q: %q", want, got)
		}
	}

	quiet := captureRetiredPermissionWarnings(t, permissions.Rules{
		{Tool: "scope_ops", Effect: permissions.Deny},
	})
	if quiet != "" {
		t.Errorf("a rule naming scope_ops must not warn, got %q", quiet)
	}
}
