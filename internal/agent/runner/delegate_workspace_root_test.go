package runner

// delegate_workspace_root_test.go pins the forwarding seam between the
// composition root's DelegateToolOpts and the delegate tool the session gets
// (yaah-ypqn). The rewrite the tool performs is a no-op when the root arrives
// empty, so a dropped field would silently disable the fix in production while
// every unit test of the rewrite itself stayed green.

import (
	"testing"

	"github.com/goatherdai/yaah/internal/config"
)

// TestNewDelegateToolForwardsWorkspaceRoot fails if DelegateToolOpts.WorkspaceRoot
// stops reaching tools.DelegateTool.
func TestNewDelegateToolForwardsWorkspaceRoot(t *testing.T) {
	root := t.TempDir()

	tool := NewDelegateTool(DelegateToolOpts{SubCfg: config.SubAgentConfig{}, WorkspaceRoot: root})
	if tool.WorkspaceRoot != root {
		t.Fatalf("tool.WorkspaceRoot = %q, want %q", tool.WorkspaceRoot, root)
	}

	t.Run("an unset root stays empty", func(t *testing.T) {
		bare := NewDelegateTool(DelegateToolOpts{SubCfg: config.SubAgentConfig{}})
		if bare.WorkspaceRoot != "" {
			t.Fatalf("tool.WorkspaceRoot = %q, want empty", bare.WorkspaceRoot)
		}
	})
}
