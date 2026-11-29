package dispatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/jobs"
)

// TestTwoWorkUnitsSettleIndependently is the Phase 2A end-to-end criterion:
// two work units in one process, each backed by a different canonical repo,
// dispatch and settle into their own root without cross-contamination.
func TestTwoWorkUnitsSettleIndependently(t *testing.T) {
	ctx := context.Background()
	fxA, repoA, _ := newSessionFixtures(t)
	fxB, repoB, _ := newSessionFixtures(t)

	newUnit := func(t *testing.T, fx *sessionFixtures, repo, name, file string) (WorkUnit, *RetainedRuntime) {
		t.Helper()
		inv, err := LoadWorkUnitInventory(repo)
		if err != nil {
			t.Fatalf("inventory: %v", err)
		}
		unit, err := inv.Create(ctx, "", name, "")
		if err != nil {
			t.Fatalf("create unit: %v", err)
		}
		sb := goatherdgit.NewLocalGitSandbox(unit.RootWorktree, goatherdgit.WithCleanPolicy(goatherdgit.CleanPreserveUntracked))
		if _, err := sb.Capture(ctx); err != nil {
			t.Fatalf("capture W: %v", err)
		}
		root, err := fx.mgr.Create(unit.ID, sb)
		if err != nil {
			t.Fatalf("root scope: %v", err)
		}
		worker := writingRunner(t, file)
		rt := &RetainedRuntime{
			Runner:       worker.run(),
			RepoPath:     unit.RootWorktree,
			WorkUnitID:   unit.ID,
			ScopeManager: fx.mgr,
			RootScopeID:  root.ID(),
			WorktreeRoot: unit.WorktreeRoot,
			Proposals:    NewProposalRegistry(),
		}
		return unit, rt
	}

	unitA, rtA := newUnit(t, fxA, repoA, "alpha", "out-alpha.txt")
	unitB, rtB := newUnit(t, fxB, repoB, "beta", "out-beta.txt")

	manager := NewWorkUnitManager()
	for _, pair := range []struct {
		unit WorkUnit
		rt   *RetainedRuntime
	}{{unitA, rtA}, {unitB, rtB}} {
		if err := manager.Register(pair.unit.ID, pair.rt.RootScopeID, pair.rt.Proposals, pair.rt); err != nil {
			t.Fatalf("register: %v", err)
		}
		if err := manager.SetUnitInfo(pair.unit.ID, pair.unit); err != nil {
			t.Fatalf("unit info: %v", err)
		}
	}

	results := map[string]string{}
	for _, tc := range []struct {
		unit WorkUnit
		rt   *RetainedRuntime
		file string
		repo string
	}{{unitA, rtA, "out-alpha.txt", repoA}, {unitB, rtB, "out-beta.txt", repoB}} {
		res, err := StartRetainedRun(ctx, *tc.rt, "do the work", jobs.SubAgentParams{Role: "worker", WorkUnitID: tc.unit.ID}, 0, false)
		if err != nil {
			t.Fatalf("dispatch %s: %v", tc.unit.ID, err)
		}
		env := decodeProposalEnvelope(t, res)
		results[tc.unit.ID] = env.ProposalID

		owner, err := manager.FindProposal(env.ProposalID)
		if err != nil || owner.UnitID != tc.unit.ID {
			t.Fatalf("proposal %s routed to %#v, %v; want %s", env.ProposalID, owner, err, tc.unit.ID)
		}
		if _, err := tc.rt.Proposals.settleRetainedProposal(ctx, env.ProposalID, "select"); err != nil {
			t.Fatalf("settle %s: %v", tc.unit.ID, err)
		}
		if _, err := os.Stat(filepath.Join(tc.unit.RootWorktree, tc.file)); err != nil {
			t.Errorf("work did not land in %s: %v", tc.unit.RootWorktree, err)
		}
		for _, foreign := range []string{repoA, repoB, otherRoot(t, tc.unit, unitA, unitB)} {
			if _, err := os.Stat(filepath.Join(foreign, tc.file)); !os.IsNotExist(err) {
				t.Errorf("cross-contamination: %s appeared in %s", tc.file, foreign)
			}
		}
	}
	if results[unitA.ID] == results[unitB.ID] {
		t.Error("both units produced the same proposal id")
	}
}

func otherRoot(t *testing.T, current WorkUnit, a, b WorkUnit) string {
	t.Helper()
	if current.ID == a.ID {
		return b.RootWorktree
	}
	return a.RootWorktree
}
