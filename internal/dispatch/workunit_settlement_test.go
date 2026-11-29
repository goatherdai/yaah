package dispatch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/jobs"
)

// newWorkUnitRuntime builds a retained runtime bound to a real work-unit
// root worktree W over a canonical repo, with the work unit's own root scope.
func newWorkUnitRuntime(t *testing.T, name string) (*sessionFixtures, RetainedRuntime, string) {
	t.Helper()
	fx, repo, _ := newSessionFixtures(t)
	inv, err := LoadWorkUnitInventory(repo)
	if err != nil {
		t.Fatalf("LoadWorkUnitInventory: %v", err)
	}
	unit, err := inv.Create(context.Background(), "", name, "")
	if err != nil {
		t.Fatalf("Create work unit: %v", err)
	}
	sb := goatherdgit.NewLocalGitSandbox(unit.RootWorktree, goatherdgit.WithCleanPolicy(goatherdgit.CleanPreserveUntracked))
	if _, err := sb.Capture(context.Background()); err != nil {
		t.Fatalf("capture W: %v", err)
	}
	root, err := fx.mgr.Create(unit.ID, sb)
	if err != nil {
		t.Fatalf("create work unit root scope: %v", err)
	}
	return fx, RetainedRuntime{
		RepoPath:     unit.RootWorktree,
		WorkUnitID:   unit.ID,
		ScopeManager: fx.mgr,
		RootScopeID:  root.ID(),
		WorktreeRoot: unit.WorktreeRoot,
		Proposals:    NewProposalRegistry(),
	}, repo
}

// TestWorkUnitThreeWayApplyIntoRoot: settlement (including a three-way
// merge) writes to W, never to the orchestrator's canonical repo.
func TestWorkUnitThreeWayApplyIntoRoot(t *testing.T) {
	fx, rt, canonicalRepo := newWorkUnitRuntime(t, "threeway")
	writeTestFile(t, rt.RepoPath, "README.md", "line1\nline2\nline3\nline4\nline5\n")
	mustRunGit(t, rt.RepoPath, "add", "-A")
	mustRunGit(t, rt.RepoPath, "commit", "-m", "multi-line readme")

	runner := &sessionRunner{}
	runner.sideEffect = func(call int, _ string) {
		writeTestFile(t, runner.workdirFor(t, call), "README.md", "proposal1\nline2\nline3\nline4\nline5\n")
	}
	rt.Runner = runner.run()
	res, err := StartRetainedRun(context.Background(), rt, "change the first line", jobs.SubAgentParams{Role: "worker"}, 0, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	env := decodeProposalEnvelope(t, res)

	writeTestFile(t, rt.RepoPath, "README.md", "line1\nline2\nline3\nline4\nhost5\n")
	out, err := (&ProposalTool{Proposals: rt.Proposals}).Execute(context.Background(),
		`{"action":"apply","proposal_id":`+jsonString(env.ProposalID)+`,"strategy":"three_way"}`)
	if err != nil {
		t.Fatalf("three-way apply: %v", err)
	}
	var got proposalEnvelope
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("apply result is not JSON: %v\n%s", err, out)
	}
	if got.Status != "settled" || got.Strategy != proposalApplyThreeWay {
		t.Fatalf("apply envelope = %+v, want settled three_way", got)
	}
	data, err := os.ReadFile(filepath.Join(rt.RepoPath, "README.md"))
	if err != nil {
		t.Fatalf("read merged README: %v", err)
	}
	for _, want := range []string{"proposal1", "host5"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("W README missing %q:\n%s", want, data)
		}
	}
	if _, err := os.Stat(filepath.Join(canonicalRepo, "README.md")); err != nil {
		t.Fatalf("canonical repo README vanished: %v", err)
	}
	parent, ok := fx.mgr.Get(rt.RootScopeID)
	if !ok {
		t.Fatal("work unit root scope missing")
	}
	for _, fact := range findRetainedFacts(t, fx.store, parent.OwnerID(), SchemaProposalSettled) {
		var payload struct {
			ProposalID string `json:"proposal_id"`
			WorkUnitID string `json:"work_unit_id"`
			RepoPath   string `json:"repo_path"`
		}
		data, _ := json.Marshal(fact.Body.Payload)
		if json.Unmarshal(data, &payload) == nil && payload.ProposalID == env.ProposalID {
			if payload.WorkUnitID != rt.WorkUnitID || payload.RepoPath != rt.RepoPath {
				t.Errorf("three-way settle fact provenance = %q/%q, want %q/%q",
					payload.WorkUnitID, payload.RepoPath, rt.WorkUnitID, rt.RepoPath)
			}
			return
		}
	}
	t.Fatalf("no three-way settle fact for proposal %s", env.ProposalID)
}

func TestWorkUnitSettleFactNamesWorkUnit(t *testing.T) {
	fx, rt, _ := newWorkUnitRuntime(t, "facts")
	runner := writingRunner(t, "out.txt")
	rt.Runner = runner.run()
	res, err := StartRetainedRun(context.Background(), rt, "do the work", jobs.SubAgentParams{Role: "worker"}, 0, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	if _, err := rt.Proposals.settleRetainedProposal(context.Background(), env.ProposalID, "select"); err != nil {
		t.Fatalf("select: %v", err)
	}
	parent, ok := fx.mgr.Get(rt.RootScopeID)
	if !ok {
		t.Fatal("work unit root scope missing")
	}
	facts := findRetainedFacts(t, fx.store, parent.OwnerID(), SchemaProposalSettled)
	for _, fact := range facts {
		var payload struct {
			ProposalID string `json:"proposal_id"`
			WorkUnitID string `json:"work_unit_id"`
			RepoPath   string `json:"repo_path"`
		}
		data, _ := json.Marshal(fact.Body.Payload)
		if json.Unmarshal(data, &payload) == nil && payload.ProposalID == env.ProposalID {
			if payload.WorkUnitID != rt.WorkUnitID {
				t.Errorf("settle fact work_unit_id = %q, want %q", payload.WorkUnitID, rt.WorkUnitID)
			}
			if payload.RepoPath != rt.RepoPath {
				t.Errorf("settle fact repo_path = %q, want %q", payload.RepoPath, rt.RepoPath)
			}
			return
		}
	}
	t.Fatalf("no settle fact for proposal %s: %+v", env.ProposalID, facts)
}

func TestWorkUnitReleaseExportsPatchFromRoot(t *testing.T) {
	_, rt, _ := newWorkUnitRuntime(t, "release")
	runner := writingRunner(t, "out.txt")
	rt.Runner = runner.run()
	res, err := StartRetainedRun(context.Background(), rt, "do the work", jobs.SubAgentParams{Role: "worker"}, 0, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	settled, err := rt.Proposals.settleRetainedProposal(context.Background(), env.ProposalID, "release")
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	renv := decodeProposalEnvelope(t, settled)
	if renv.Retained == "" {
		t.Fatalf("release envelope must name the exported patch: %+v", renv)
	}
	if !strings.HasPrefix(renv.Retained, rt.WorktreeRoot) {
		t.Errorf("exported patch %q is not under W's release root %q", renv.Retained, rt.WorktreeRoot)
	}
	if data, err := os.ReadFile(renv.Retained); err != nil || len(data) == 0 {
		t.Errorf("exported patch unreadable or empty: %v", err)
	}
}
