package janitor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/dispatch"
)

func workUnitCollectorFixture(t *testing.T) (root, nested string, store *kerneltrace.SQLiteTraceStore) {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	root = filepath.Join(dir, "wu-root")
	makeRealWorktree(t, repo, root)
	nested = filepath.Join(root, ".yaah", "goatherd-worktrees", "proposal-1")
	makeRealWorktree(t, root, nested)
	return root, nested, newTestStore(t)
}

// TestCollectorReclaimsNestedWorktree pins the M4 cleanup criterion: a
// settled proposal worktree cut from a linked root worktree is reclaimed
// using W as its provenance, not the canonical repo.
func TestCollectorReclaimsNestedWorktree(t *testing.T) {
	root, nested, store := workUnitCollectorFixture(t)
	deregisterWorktree(t, root, nested)
	ageWorktree(t, nested, 72*time.Hour)
	appendProposalFact(t, store, "scope:proposal:wu:1", dispatch.SchemaProposalSealed, "proposal:wu:1")
	appendProposalFact(t, store, "scope:proposal:wu:1", dispatch.SchemaProposalSettled, "proposal:wu:1")

	registry := &recovery.Report{
		Orphans: []recovery.Orphan{{ScopeID: "scope:proposal:wu:1", Path: nested, Repo: root}},
	}
	c := NewCollector(store, registry, root, SweepOptions{
		Now:                time.Now,
		SettledWorktreeAge: 24 * time.Hour,
	})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 1 || targets[0].Path != nested {
		t.Fatalf("targets = %#v, want the nested proposal worktree", targets)
	}
	res := c.Execute(context.Background(), targets)
	if res.DeletedWorktrees != 1 || len(res.Failed) != 0 {
		t.Fatalf("execute = %+v, want one clean nested deletion", res)
	}
	if _, err := os.Stat(nested); !os.IsNotExist(err) {
		t.Errorf("nested worktree still exists after reclaim: %v", err)
	}
}

func TestCollectorRefusesLiveNestedWorktree(t *testing.T) {
	root, nested, store := workUnitCollectorFixture(t)
	ageWorktree(t, nested, 72*time.Hour)
	appendProposalFact(t, store, "scope:proposal:wu:2", dispatch.SchemaProposalSealed, "proposal:wu:2")
	appendProposalFact(t, store, "scope:proposal:wu:2", dispatch.SchemaProposalSettled, "proposal:wu:2")

	registry := &recovery.Report{
		Orphans: []recovery.Orphan{{ScopeID: "scope:proposal:wu:2", Path: nested, Repo: root}},
	}
	c := NewCollector(store, registry, root, SweepOptions{Force: true})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 0 {
		t.Fatalf("a still-registered nested worktree must be spared, got %#v", targets)
	}
}
