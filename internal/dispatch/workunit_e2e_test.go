package dispatch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/jobs"
)

// TestWorkUnitProposalSettlesIntoRoot is the M3 end-to-end criterion: a
// proposal is cut from the work unit's root worktree W, the sub-agent works in
// a nested worktree under W, and select lands the change in W — never in the
// orchestrator's canonical repository.
func TestWorkUnitProposalSettlesIntoRoot(t *testing.T) {
	ctx := context.Background()
	fx, repo, _ := newSessionFixtures(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	unit, err := inv.Create(ctx, "", "e2e", "")
	if err != nil {
		t.Fatalf("Create work unit: %v", err)
	}
	sb := goatherdgit.NewLocalGitSandbox(unit.RootWorktree, goatherdgit.WithCleanPolicy(goatherdgit.CleanPreserveUntracked))
	if _, err := sb.Capture(ctx); err != nil {
		t.Fatalf("capture W: %v", err)
	}
	root, err := fx.mgr.Create(unit.ID, sb)
	if err != nil {
		t.Fatalf("create work unit root scope: %v", err)
	}

	worker := writingRunner(t, "out.txt")
	rt := RetainedRuntime{
		Runner:       worker.run(),
		RepoPath:     unit.RootWorktree,
		WorkUnitID:   unit.ID,
		ScopeManager: fx.mgr,
		RootScopeID:  root.ID(),
		WorktreeRoot: unit.WorktreeRoot,
		Proposals:    NewProposalRegistry(),
	}
	res, err := StartRetainedRun(ctx, rt, "do the work", jobs.SubAgentParams{Role: "worker"}, 0, false)
	if err != nil {
		t.Fatalf("StartRetainedRun: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	wd := worker.workdirFor(t, 0)
	if !strings.HasPrefix(wd, unit.WorktreeRoot+string(filepath.Separator)) {
		t.Fatalf("proposal worktree %q is not nested under %q", wd, unit.WorktreeRoot)
	}
	if _, err := os.Stat(filepath.Join(wd, "out.txt")); err != nil {
		t.Fatalf("work missing from proposal worktree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "out.txt")); !os.IsNotExist(err) {
		t.Fatalf("canonical repo modified before settlement: %v", err)
	}

	settled, err := rt.Proposals.settleRetainedProposal(ctx, env.ProposalID, "select")
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if got := decodeProposalEnvelope(t, settled); got.Status != "settled" {
		t.Fatalf("settle envelope = %+v, want settled", got)
	}
	if _, err := os.Stat(filepath.Join(unit.RootWorktree, "out.txt")); err != nil {
		t.Fatalf("select must land the change in W: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "out.txt")); !os.IsNotExist(err) {
		t.Fatalf("select must not write to the canonical repo: %v", err)
	}
}
