package runner

import (
	"context"
	"path/filepath"
	"testing"

	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/dispatch"
)

// TestNewDelegateToolBindsWorkUnit pins M3: when a work unit is bound, the
// retained runtime and the sub-agent task runner both resolve against its
// root worktree and fork from its root scope, never from the process cwd.
func TestNewDelegateToolBindsWorkUnit(t *testing.T) {
	mgr, _ := newScopeManagerForTest(t)
	repo := newRunnerTestGitRepo(t)
	unitRoot := filepath.Join(repo, ".yaah", "work-units", "alpha")
	sb := goatherdgit.NewWorktreeSandbox(repo, unitRoot)
	if err := sb.Create(context.Background(), goatherdsandbox.SandboxSpec{}); err != nil {
		t.Fatalf("create work unit worktree: %v", err)
	}
	t.Cleanup(func() { _ = sb.Destroy(context.Background()) })

	root, err := CreateWorkUnitRootScope(mgr, "wu:alpha", unitRoot)
	if err != nil {
		t.Fatalf("CreateWorkUnitRootScope: %v", err)
	}

	tool := NewDelegateTool(DelegateToolOpts{
		Retain:               true,
		ScopeManager:         mgr,
		RootScopeID:          "scope:session",
		SessionID:            "sess-1",
		SubCfg:               config.SubAgentConfig{},
		WorkUnitID:           "wu:alpha",
		WorkUnitRepoPath:     unitRoot,
		WorkUnitWorktreeRoot: filepath.Join(unitRoot, ".yaah", "goatherd-worktrees"),
		WorkUnitRootScopeID:  root.ID(),
	})
	if tool.WorkUnitID != "wu:alpha" {
		t.Errorf("tool.WorkUnitID = %q, want wu:alpha", tool.WorkUnitID)
	}
	if tool.Retained == nil {
		t.Fatal("retained runtime was not built for a bound work unit")
	}
	if tool.Retained.RepoPath != unitRoot {
		t.Errorf("Retained.RepoPath = %q, want %q", tool.Retained.RepoPath, unitRoot)
	}
	if tool.Retained.RootScopeID != root.ID() {
		t.Errorf("Retained.RootScopeID = %q, want %q", tool.Retained.RootScopeID, root.ID())
	}
	wantRoot := filepath.Join(unitRoot, ".yaah", "goatherd-worktrees")
	if tool.Retained.WorktreeRoot != wantRoot {
		t.Errorf("Retained.WorktreeRoot = %q, want %q", tool.Retained.WorktreeRoot, wantRoot)
	}
}

func TestNewDelegateToolSharedModeIgnoresWorkUnits(t *testing.T) {
	units := dispatch.NewWorkUnitManager()
	if err := units.Register("wu:alpha", "scope:wu:alpha", dispatch.NewProposalRegistry(), nil); err != nil {
		t.Fatalf("Register: %v", err)
	}
	tool := NewDelegateTool(DelegateToolOpts{
		Retain:    false,
		WorkUnits: units,
		SubCfg:    config.SubAgentConfig{},
	})
	if tool.WorkUnits != nil {
		t.Error("shared mode must not install a work-unit manager with no runtimes")
	}
}

func TestNewDelegateToolWithoutWorkUnitUsesSessionRoot(t *testing.T) {
	mgr, _ := newScopeManagerForTest(t)
	repo := newRunnerTestGitRepo(t)
	root, err := CreateRootScope(mgr, "sess-plain", repo, false)
	if err != nil {
		t.Fatalf("CreateRootScope: %v", err)
	}
	tool := NewDelegateTool(DelegateToolOpts{
		Retain:           true,
		ScopeManager:     mgr,
		RootScopeID:      root.ID(),
		SessionID:        "sess-plain",
		SubCfg:           config.SubAgentConfig{},
		RetainedRepoPath: repo,
	})
	if tool.WorkUnitID != "" {
		t.Errorf("WorkUnitID = %q, want empty", tool.WorkUnitID)
	}
	if tool.Retained == nil || tool.Retained.RootScopeID != root.ID() || tool.Retained.RepoPath != repo {
		t.Fatalf("unbound runtime = %#v, want session root over %s", tool.Retained, repo)
	}
}
