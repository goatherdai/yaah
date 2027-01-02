package dispatch

// proposal_selectable_test.go pins the show/list/settle honesty contract for the
// selectable comparison metadata (yaah-lwkz): the SAME proposal must report the
// SAME selectable, selectable_reason and select verb on every surface that makes
// the select decision, whichever lane it came from; the field must survive the
// compact list; it must be ABSENT on settlement and conflict responses; and a
// dispatch envelope stamps it by construction instead of measuring the tree on
// the dispatch hot path.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
)

// showEnvelope runs the real `show` action against reg.
func showEnvelope(t *testing.T, reg *ProposalRegistry, id string) proposalEnvelope {
	t.Helper()
	out, err := (&ProposalTool{Proposals: reg}).Execute(context.Background(), `{"action":"show","proposal_id":"`+id+`"}`)
	if err != nil {
		t.Fatalf("show %s: %v", id, err)
	}
	return decodeProposalEnvelope(t, out)
}

// listEnvelopeFor runs the real COMPACT `list` action and returns the entry for
// id together with the list-level next verbs.
func listEnvelopeFor(t *testing.T, reg *ProposalRegistry, id string) (proposalSummary, []string) {
	t.Helper()
	out := reg.listEnvelope(context.Background(), false)
	var env proposalListEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("list is not valid JSON: %v\n%s", err, out)
	}
	for _, entry := range env.Proposals {
		if entry.ProposalID == id {
			return entry, env.Next
		}
	}
	t.Fatalf("list has no entry for %s:\n%s", id, out)
	return proposalSummary{}, nil
}

// assertShowListAgree asserts show and list reach the same select decision for
// one proposal and that `select` is advertised exactly when it is selectable.
func assertShowListAgree(t *testing.T, reg *ProposalRegistry, id string, wantSelectable bool) {
	t.Helper()
	show := showEnvelope(t, reg, id)
	entry, listNext := listEnvelopeFor(t, reg, id)

	if show.Selectable == nil {
		t.Fatalf("show carries no selectable for %s", id)
	}
	if entry.Selectable == nil {
		t.Fatalf("list entry carries no selectable for %s", id)
	}
	if *show.Selectable != wantSelectable {
		t.Errorf("show selectable = %v, want %v (reason %q)", *show.Selectable, wantSelectable, show.SelectableReason)
	}
	if *entry.Selectable != wantSelectable {
		t.Errorf("list selectable = %v, want %v (reason %q)", *entry.Selectable, wantSelectable, entry.SelectableReason)
	}
	if show.SelectableReason != entry.SelectableReason {
		t.Errorf("show selectable_reason = %q, list = %q; the two surfaces must agree", show.SelectableReason, entry.SelectableReason)
	}
	if got := contains(show.Next, "select"); got != wantSelectable {
		t.Errorf("show next = %v, want select advertised = %v", show.Next, wantSelectable)
	}
	if got := contains(entry.Next, "select"); got != wantSelectable {
		t.Errorf("list entry next = %v, want select advertised = %v", entry.Next, wantSelectable)
	}
	if got := contains(listNext, "select"); got != wantSelectable {
		t.Errorf("list next = %v, want select advertised = %v", listNext, wantSelectable)
	}
}

// TestSelectable_ShowListAgree_Container pins the unification: a CONTAINER
// proposal is classified from the same parent-drift fact by show and list, so a
// moved host cannot make one surface offer select while the other drops it.
func TestSelectable_ShowListAgree_Container(t *testing.T) {
	newContainer := func(t *testing.T, id string) *deltaFixture {
		t.Helper()
		f := newDeltaFixture(t)
		f.add(t, id, &GitDelta{Changes: []DeltaChange{
			{Path: "out.txt", Kind: deltaKindAdd, Mode: 0o644, Content: []byte("landed\n")},
		}})
		return f
	}

	t.Run("unchanged host", func(t *testing.T) {
		f := newContainer(t, "proposal:agreed-clean")
		assertShowListAgree(t, f.registry, "proposal:agreed-clean", true)
	})

	t.Run("moved host", func(t *testing.T) {
		f := newContainer(t, "proposal:agreed-moved")
		writeTestFile(t, f.repo, "README.md", "# the host moved\n")
		assertShowListAgree(t, f.registry, "proposal:agreed-moved", false)
		// The reason names the drift fact, not an unrelated capture failure.
		if show := showEnvelope(t, f.registry, "proposal:agreed-moved"); !strings.Contains(show.SelectableReason, "parent moved") {
			t.Errorf("selectable_reason = %q, want it to name the parent drift", show.SelectableReason)
		}
	})
}

// worktreeSelectableFixture dispatches one real worktree proposal over a temp
// git repository and returns its registry, the parent repo and the dispatch
// envelope. duringRun, when set, runs on the host repo while the child runs.
func worktreeSelectableFixture(t *testing.T, duringRun func(repo string)) (*ProposalRegistry, string, proposalEnvelope) {
	t.Helper()
	fx, repo, rootID := newSessionFixtures(t)
	rt := RetainedRuntime{
		Runner: func(ctx context.Context, _ SubAgentRun, prompt string, params SubAgentParams) (SubAgentResult, error) {
			writeTestFile(t, params.Workdir, "work.txt", "work\n")
			if duringRun != nil {
				duringRun(repo)
			}
			return SubAgentResult{Text: "done"}, nil
		},
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		SessionID:    "sess-selectable",
		Proposals:    NewProposalRegistry(),
	}
	res, err := StartRetainedRun(context.Background(), rt, "go", SubAgentParams{Role: "developer"}, 10*time.Second, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	if env.Status != "proposal" {
		t.Fatalf("dispatch status = %q (%s)", env.Status, env.Error)
	}
	return rt.Proposals, repo, env
}

// TestSelectable_ShowListAgree_Worktree is the worktree half of the agreement
// pin: same parent, same predicate, same answer on both surfaces.
func TestSelectable_ShowListAgree_Worktree(t *testing.T) {
	t.Run("unchanged parent", func(t *testing.T) {
		reg, _, env := worktreeSelectableFixture(t, nil)
		assertShowListAgree(t, reg, env.ProposalID, true)
	})

	t.Run("moved parent", func(t *testing.T) {
		reg, repo, env := worktreeSelectableFixture(t, nil)
		writeTestFile(t, repo, "host-moved.txt", "moved\n")
		assertShowListAgree(t, reg, env.ProposalID, false)
	})
}

// TestDispatchEnvelopeSelectableByConstruction pins the hot-path rule: the
// dispatch envelope stamps selectable:true WITHOUT measuring the tree, because
// the proposal was just sealed against the basis captured at dispatch start.
// The host moves while the child runs, so a measured dispatch envelope would say
// false; the show immediately after says false, which is where the live
// comparison belongs.
func TestDispatchEnvelopeSelectableByConstruction(t *testing.T) {
	reg, repo, env := worktreeSelectableFixture(t, func(repo string) {
		writeTestFile(t, repo, "host-moved.txt", "moved while the child ran\n")
	})
	if _, err := os.Stat(filepath.Join(repo, "host-moved.txt")); err != nil {
		t.Fatalf("fixture did not move the host during the run: %v", err)
	}
	if env.Selectable == nil {
		t.Fatalf("dispatch envelope carries no selectable: %+v", env)
	}
	if !*env.Selectable {
		t.Errorf("dispatch selectable = false (%q), want true by construction", env.SelectableReason)
	}
	if env.SelectableReason != "" {
		t.Errorf("dispatch selectable_reason = %q, want none for a true", env.SelectableReason)
	}
	if !contains(env.Next, "select") {
		t.Errorf("dispatch next = %v, want select advertised", env.Next)
	}
	if show := showEnvelope(t, reg, env.ProposalID); show.Selectable == nil || *show.Selectable {
		t.Errorf("show selectable = %v, want false: the host moved after the seal", show.Selectable)
	}
}

// TestSelectableSurvivesCompactList pins that the comparison metadata is not one
// of the compact list's omissions: the select decision stays readable without
// the per-path `changes` or the conflict detail views.
func TestSelectableSurvivesCompactList(t *testing.T) {
	f := newDeltaFixture(t)
	p := f.add(t, "proposal:compact", &GitDelta{Changes: []DeltaChange{
		{Path: "out.txt", Kind: deltaKindAdd, Mode: 0o644, Content: []byte("landed\n")},
	}})

	clean, _ := listEnvelopeFor(t, f.registry, p.id)
	if clean.Selectable == nil || !*clean.Selectable {
		t.Fatalf("compact list selectable = %v, want true", clean.Selectable)
	}
	if clean.SelectableReason != "" {
		t.Errorf("compact list selectable_reason = %q, want none for a true", clean.SelectableReason)
	}
	if clean.Changes != nil {
		t.Errorf("fixture is not the COMPACT list: entry still carries %d changes", len(clean.Changes))
	}

	writeTestFile(t, f.repo, "README.md", "# the host moved\n")
	moved, _ := listEnvelopeFor(t, f.registry, p.id)
	if moved.Selectable == nil || *moved.Selectable {
		t.Fatalf("compact list selectable = %v, want false after the host moved", moved.Selectable)
	}
	if !strings.Contains(moved.SelectableReason, "parent moved") {
		t.Errorf("compact list selectable_reason = %q, want it to name the parent drift", moved.SelectableReason)
	}
	if moved.Changes != nil {
		t.Errorf("the compact list must still omit changes, got %d", len(moved.Changes))
	}
	if !moved.DetailsAvailable {
		t.Error("details_available must report the content withheld behind the show route")
	}
}

// TestSelectableAbsentOnSettlementAndConflict pins the other half of the field's
// contract: only a proposal that is still open has a select decision, so a
// settlement — and the conflict response a refused apply answers with — must
// leave the pair absent rather than report a decision it just took.
func TestSelectableAbsentOnSettlementAndConflict(t *testing.T) {
	newProposal := func(t *testing.T, id string) (*deltaFixture, *retainedProposal) {
		t.Helper()
		f := newDeltaFixture(t)
		p := f.add(t, id, &GitDelta{Changes: []DeltaChange{
			{Path: "README.md", Kind: deltaKindModify, Mode: 0o644, Content: []byte("# from the container\n")},
		}})
		return f, p
	}

	t.Run("settlement", func(t *testing.T) {
		f, p := newProposal(t, "proposal:settled")
		env := f.settle(t, p.id, "discard")
		if env.Selectable != nil {
			t.Errorf("settlement envelope carries selectable = %v, want absent", *env.Selectable)
		}
		if data := marshalProposalEnvelope(env); strings.Contains(data, `"selectable"`) {
			t.Errorf("settlement JSON names selectable: %s", data)
		}
	})

	t.Run("conflict", func(t *testing.T) {
		f, p := newProposal(t, "proposal:conflicted")
		writeTestFile(t, f.repo, "README.md", "# the host's version\n")
		settlement, err := Settle(context.Background(), f.registry, p.id, SettleApply, SettleOpts{})
		if err != nil {
			t.Fatalf("an apply refusal is an outcome, not a tool error: %v", err)
		}
		env := settlement.Envelope()
		if env.Status != "conflict" {
			t.Fatalf("envelope status = %q, want conflict", env.Status)
		}
		if env.Selectable != nil {
			t.Errorf("conflict envelope carries selectable = %v, want absent", *env.Selectable)
		}
		if data := marshalProposalEnvelope(env); strings.Contains(data, `"selectable"`) {
			t.Errorf("conflict JSON names selectable: %s", data)
		}
		if contains(env.Next, "select") {
			t.Errorf("conflict next = %v, want select dropped: the moved basis would refuse it", env.Next)
		}
	})
}

// TestContinueRetainedRunRefusesOutOfRangeExtraTurns pins the single policy for
// a direct caller: out-of-range extra_turns is REFUSED, never silently clamped
// down to the cap, while a non-positive value keeps its own refusal.
func TestContinueRetainedRunRefusesOutOfRangeExtraTurns(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	reg := NewProposalRegistry()
	rt := RetainedRuntime{
		Runner: func(ctx context.Context, _ SubAgentRun, prompt string, params SubAgentParams) (SubAgentResult, error) {
			return SubAgentResult{Text: ""}, nil
		},
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		Proposals:    reg,
	}

	// A sealed output is what the direct caller would continue; the range checks
	// run before anything touches it, so a bare handle is enough to reach them.
	reg.add(&retainedProposal{id: "proposal:turns-sealed", parentID: rootID, repoPath: repo, output: &goatherd.RetainedOutput{}})

	if _, err := ContinueRetainedRun(context.Background(), rt, "proposal:turns-sealed", maxContinueTurns+1, "", false, SubAgentRun{}); err == nil {
		t.Error("extra_turns above the cap must be refused, not clamped")
	} else if !strings.Contains(err.Error(), "refused, not clamped") || !strings.Contains(err.Error(), "50") {
		t.Errorf("error = %v, want the out-of-range refusal naming the cap", err)
	}
	if _, err := ContinueRetainedRun(context.Background(), rt, "proposal:turns-sealed", 0, "", false, SubAgentRun{}); err == nil {
		t.Error("extra_turns of 0 must still be refused")
	} else if !strings.Contains(err.Error(), "must be positive") {
		t.Errorf("error = %v, want the positivity refusal", err)
	}
}

// TestList_FailedSealOnlyRegistryDropsSelect pins the list-level verb union to
// ACTUAL registry membership (yaah-lwkz review): a registry whose only proposal
// is a failed-seal artifact is NOT an empty list, so the generic `next` must not
// keep advertising `select`. analyzeProposals skips artifacts, so a union driven
// by the analysis count read that registry as empty and kept the whole generic
// verb set — select included, which every entry would refuse.
//
// It also pins that the artifact is LISTED at all: a seal_failed summary is the
// only discovery route to its recover/continue/discard verbs, which is what the
// tool docs promise and what registering the handle is for.
func TestList_FailedSealOnlyRegistryDropsSelect(t *testing.T) {
	h := &goatherd.FailedSeal{
		ArtifactID: "proposal:failed-only",
		// A decodable, non-empty conversation plus a workspace seed is what makes
		// recover/continue reachable (sealFailedVerbs).
		Transcript: []byte(`["do the work"]`),
		Workspace:  kerneltrace.WorkspaceState{Backend: "git", Revision: "abc"},
		Changes:    []goatherd.ProposedChange{{Path: "out.txt", Kind: goatherd.ChangeCreate}},
		Diff:       "a reviewable diff",
	}
	reg := NewProposalRegistry()
	reg.add(&retainedProposal{id: h.ArtifactID, status: "seal_failed", failedSeal: h, world: "worktree"})

	out := reg.listEnvelope(context.Background(), false)
	var env proposalListEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("list is not valid JSON: %v\n%s", err, out)
	}
	if len(env.Proposals) != 1 || env.Proposals[0].ProposalID != h.ArtifactID {
		t.Fatalf("list entries = %+v, want exactly the failed-seal artifact %s:\n%s", env.Proposals, h.ArtifactID, out)
	}
	entry := env.Proposals[0]
	if entry.Status != "seal_failed" {
		t.Errorf("entry status = %q, want seal_failed", entry.Status)
	}
	if contains(env.Next, "select") {
		t.Errorf("list next = %v, want select dropped: the only entry is an artifact, which never selects", env.Next)
	}
	if want := sealFailedVerbs(h); !reflect.DeepEqual(entry.Next, want) {
		t.Errorf("entry next = %v, want the failed-seal verbs %v", entry.Next, want)
	}
	if !contains(env.Next, "recover") {
		t.Errorf("list next = %v, want the entry's recover verb advertised", env.Next)
	}
	if entry.Selectable == nil || *entry.Selectable {
		t.Errorf("entry selectable = %v, want an explicit false", entry.Selectable)
	}
	if !strings.Contains(entry.SelectableReason, "failed-seal") {
		t.Errorf("entry selectable_reason = %q, want it to name the artifact", entry.SelectableReason)
	}
}
