package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// settlement_atomicity_test.go pins the two guarantees yaah-km2s added around
// settlement: the three-way apply's journal (so a half-merged parent is always
// detectable and the error names what landed), and the registry's settlement
// reservation + parent-tree lock (so two settlements, or a settlement and a
// continue, cannot both act on one proposal).

// failingWriteWorkspace fails the Nth WriteFile, so a test can pin the behaviour
// of a write loop that dies part-way through. Reads, ResolvePath, and Stat all
// come from the real workspace underneath.
type failingWriteWorkspace struct {
	Workspace
	failAt int
	writes int
}

func (w *failingWriteWorkspace) WriteFile(ctx context.Context, path string, data []byte, perm fs.FileMode) error {
	w.writes++
	if w.writes == w.failAt {
		return fmt.Errorf("injected failure writing %s", filepath.Base(path))
	}
	return w.Workspace.WriteFile(ctx, path, data, perm)
}

func readSettlementJournal(t *testing.T, path string) proposalSettlementJournalRecord {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read merge journal %s: %v", path, err)
	}
	var rec proposalSettlementJournalRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatalf("parse merge journal %s: %v", path, err)
	}
	return rec
}

func mergeWrite(path, body string) proposalMergeWrite {
	return proposalMergeWrite{path: path, data: []byte(body), mode: 0o644, modeSet: true}
}

// TestApplyProposalMergeWrites_JournalsPartialFailure: a write loop that dies at
// path N>1 reports the paths that already landed and leaves a journal naming
// them, so a half-merged parent is never an untracked mystery.
func TestApplyProposalMergeWrites_JournalsPartialFailure(t *testing.T) {
	root := t.TempDir()
	ws := newLocalWorkspace(mustRepoValidator(root))
	journalPath := proposalSettlementJournalPath(root, "proposal:100:1")
	writes := []proposalMergeWrite{mergeWrite("a.txt", "first\n"), mergeWrite("b.txt", "second\n"), mergeWrite("c.txt", "third\n")}
	journal, err := newSettlementJournal(journalPath, proposalSettlementJournalRecord{
		ProposalID: "proposal:100:1",
		Action:     "apply",
		Strategy:   proposalApplyThreeWay,
		Planned:    proposalMergeWritePaths(writes),
	})
	if err != nil {
		t.Fatalf("record merge journal: %v", err)
	}

	landed, err := applyProposalMergeWrites(context.Background(), &failingWriteWorkspace{Workspace: ws, failAt: 2}, writes, journal)
	if err == nil {
		t.Fatal("an injected write failure must be returned")
	}
	if !strings.Contains(err.Error(), "b.txt") {
		t.Errorf("error = %v, want it to name the path that failed", err)
	}
	if want := []string{"a.txt"}; !slices.Equal(landed, want) {
		t.Errorf("landed = %v, want %v (the already-written paths, in order)", landed, want)
	}

	// The parent tree really is half-merged: this is the condition the journal
	// exists to make detectable.
	if got, rerr := os.ReadFile(filepath.Join(root, "a.txt")); rerr != nil || string(got) != "first\n" {
		t.Errorf("a.txt = %q, %v — the first write landed and must not be silently reverted", got, rerr)
	}
	for _, path := range []string{"b.txt", "c.txt"} {
		if _, serr := os.Stat(filepath.Join(root, path)); !errors.Is(serr, fs.ErrNotExist) {
			t.Errorf("%s must not exist after the failure (err=%v)", path, serr)
		}
	}

	rec := readSettlementJournal(t, journalPath)
	if want := []string{"a.txt"}; !slices.Equal(rec.Landed, want) {
		t.Errorf("journal landed = %v, want %v", rec.Landed, want)
	}
	if rec.InFlight != "b.txt" {
		t.Errorf("journal in_flight = %q, want %q — the path whose write was in progress", rec.InFlight, "b.txt")
	}
	if want := []string{"a.txt", "b.txt", "c.txt"}; !slices.Equal(rec.Planned, want) {
		t.Errorf("journal planned = %v, want %v", rec.Planned, want)
	}
	if rec.Strategy != proposalApplyThreeWay || rec.Action != "apply" {
		t.Errorf("journal = %+v, want apply/three_way so a reader knows what ran", rec)
	}
}

// TestApplyProposalMergeWrites_FirstWriteFailureLandsNothing: a failure before
// any path changed leaves the parent untouched and a landed list that says so,
// which is what lets the caller drop the journal and keep the proposal
// retryable.
func TestApplyProposalMergeWrites_FirstWriteFailureLandsNothing(t *testing.T) {
	root := t.TempDir()
	ws := newLocalWorkspace(mustRepoValidator(root))
	journalPath := proposalSettlementJournalPath(root, "proposal:101:1")
	writes := []proposalMergeWrite{mergeWrite("a.txt", "first\n")}
	journal, err := newSettlementJournal(journalPath, proposalSettlementJournalRecord{
		ProposalID: "proposal:101:1",
		Action:     "apply",
		Strategy:   proposalApplyThreeWay,
		Planned:    proposalMergeWritePaths(writes),
	})
	if err != nil {
		t.Fatalf("record merge journal: %v", err)
	}

	landed, err := applyProposalMergeWrites(context.Background(), &failingWriteWorkspace{Workspace: ws, failAt: 1}, writes, journal)
	if err == nil {
		t.Fatal("an injected write failure must be returned")
	}
	if len(landed) != 0 {
		t.Errorf("landed = %v, want none", landed)
	}
	if _, serr := os.Stat(filepath.Join(root, "a.txt")); !errors.Is(serr, fs.ErrNotExist) {
		t.Errorf("a.txt must not exist (err=%v)", serr)
	}
	rec := readSettlementJournal(t, journalPath)
	if len(rec.Landed) != 0 || rec.InFlight != "a.txt" {
		t.Errorf("journal = landed %v / in_flight %q, want none landed and a.txt in flight", rec.Landed, rec.InFlight)
	}
}

// TestClearSettlementJournal: clearing is idempotent, so a settlement that never
// got as far as writing a journal (or already cleaned one up) is not an error.
func TestClearSettlementJournal(t *testing.T) {
	root := t.TempDir()
	journalPath := proposalSettlementJournalPath(root, "proposal:102:1")
	if _, err := newSettlementJournal(journalPath, proposalSettlementJournalRecord{ProposalID: "proposal:102:1"}); err != nil {
		t.Fatalf("record merge journal: %v", err)
	}
	if err := clearSettlementJournal(journalPath); err != nil {
		t.Fatalf("clear merge journal: %v", err)
	}
	if _, err := os.Stat(journalPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("journal must be gone after a clear (err=%v)", err)
	}
	if err := clearSettlementJournal(journalPath); err != nil {
		t.Errorf("clearing a journal that is already gone must be nil, got %v", err)
	}
}

// TestProposalSettlementJournalPath pins the id sanitization: a worktree
// proposal id carries colons and must not mint a path component with them.
func TestProposalSettlementJournalPath(t *testing.T) {
	got := proposalSettlementJournalPath("/repo", "proposal:1796358193457864393:1")
	want := filepath.Join("/repo", ".yaah", "settlements", "proposal-1796358193457864393-1.applying.json")
	if got != want {
		t.Errorf("journal path = %q, want %q", got, want)
	}
}

// TestSettlementReservation_ClaimIsExclusive: one settlement per proposal, and
// the refusal names the holder so the caller knows the verb wrote nothing.
func TestSettlementReservation_ClaimIsExclusive(t *testing.T) {
	r := NewProposalRegistry()
	if holder, ok := r.claimSettlement("p1"); !ok {
		t.Fatalf("first claim refused (holder %q)", holder)
	}
	holder, ok := r.claimSettlement("p1")
	if ok {
		t.Fatal("a second settlement claim on one proposal must be refused")
	}
	if holder != reservationSettlement {
		t.Errorf("holder = %q, want %q", holder, reservationSettlement)
	}
	r.releaseSettlement("p1")
	if _, ok := r.claimSettlement("p1"); !ok {
		t.Fatal("claim after release must succeed")
	}
}

// TestSettlementReservation_SettlementAndContinueExclude: the reservation is one
// map for both operations, so neither a settlement nor a continue/fork can start
// while the other holds the proposal.
func TestSettlementReservation_SettlementAndContinueExclude(t *testing.T) {
	t.Run("continue blocks settlement", func(t *testing.T) {
		r := NewProposalRegistry()
		if !r.claimContinue("p1") {
			t.Fatal("continue claim refused")
		}
		if holder, ok := r.claimSettlement("p1"); ok || holder != reservationContinue {
			t.Fatalf("settlement claim = (%q, %v), want it refused with the continue holder", holder, ok)
		}
	})
	t.Run("settlement blocks continue", func(t *testing.T) {
		r := NewProposalRegistry()
		if _, ok := r.claimSettlement("p1"); !ok {
			t.Fatal("settlement claim refused")
		}
		if r.claimContinue("p1") {
			t.Fatal("a continue/fork must be refused while a settlement holds the proposal")
		}
		if holder, _ := r.reservationHolder("p1"); holder != reservationSettlement {
			t.Errorf("holder = %q, want %q", holder, reservationSettlement)
		}
	})
	t.Run("different proposals do not collide", func(t *testing.T) {
		r := NewProposalRegistry()
		if _, ok := r.claimSettlement("p1"); !ok {
			t.Fatal("settlement claim p1 refused")
		}
		if !r.claimContinue("p2") {
			t.Fatal("a continue of another proposal must not be refused")
		}
	})
}

// TestSettlementReservation_StaleReleaseCannotFreeNewerHolder: a deferred release
// carries the kind it released, so it cannot clear a reservation a later
// operation took for the same id.
func TestSettlementReservation_StaleReleaseCannotFreeNewerHolder(t *testing.T) {
	r := NewProposalRegistry()
	if _, ok := r.claimSettlement("p1"); !ok {
		t.Fatal("settlement claim refused")
	}
	r.releaseSettlement("p1")
	if !r.claimContinue("p1") {
		t.Fatal("continue claim refused")
	}
	r.releaseSettlement("p1")
	if holder, ok := r.reservationHolder("p1"); !ok || holder != reservationContinue {
		t.Fatalf("holder = (%q, %v), want the continue reservation to survive a settlement release", holder, ok)
	}
}

// TestSettlementReservation_RefusesConcurrentSettleOnContainerLane: the second
// settlement of one container proposal is refused, nothing is written, and the
// proposal stays open until the holder releases it.
func TestSettlementReservation_RefusesConcurrentSettleOnContainerLane(t *testing.T) {
	f := newDeltaFixture(t)
	p := f.add(t, "proposal:settle-race", &GitDelta{Changes: []DeltaChange{
		{Path: "out.txt", Kind: deltaKindAdd, Mode: 0o644, Content: []byte("landed\n")},
	}})
	if _, ok := f.registry.claimSettlement(p.id); !ok {
		t.Fatal("claiming the settlement reservation failed")
	}

	ctx := context.Background()
	if _, err := f.registry.settleRetainedProposalWithStrategy(ctx, p.id, "apply", proposalApplyPathDisjoint); !errors.Is(err, ErrSettlementInFlight) {
		t.Fatalf("concurrent apply error = %v, want ErrSettlementInFlight", err)
	}
	if _, err := os.Stat(filepath.Join(f.repo, "out.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a refused settlement must write nothing (err=%v)", err)
	}
	if _, err := f.registry.get(p.id); err != nil {
		t.Errorf("a refused settlement must leave the proposal open: %v", err)
	}

	// Once the holder finishes, the same call goes through: the reservation is a
	// refusal, never a poisoning.
	f.registry.releaseSettlement(p.id)
	env := f.settle(t, p.id, "apply")
	if env.Status != "settled" || env.Action != "apply" {
		t.Fatalf("settle after release = %+v, want settled apply", env)
	}
	if got, err := os.ReadFile(filepath.Join(f.repo, "out.txt")); err != nil || string(got) != "landed\n" {
		t.Errorf("out.txt = %q, %v", got, err)
	}
}

// TestSettlementReservation_RefusesDiscardDuringContinue: discard cannot consume
// a proposal whose sealed output an in-flight continue is reading, on either
// lane. The refusal is typed so the caller can retry rather than diagnose.
func TestSettlementReservation_RefusesDiscardDuringContinue(t *testing.T) {
	f := newDeltaFixture(t)
	p := f.add(t, "proposal:discard-race", &GitDelta{Changes: []DeltaChange{
		{Path: "out.txt", Kind: deltaKindAdd, Mode: 0o644, Content: []byte("landed\n")},
	}})
	if !f.registry.claimContinue(p.id) {
		t.Fatal("claiming the continue reservation failed")
	}
	defer f.registry.releaseContinue(p.id)

	_, err := f.registry.settleRetainedProposalWithStrategy(context.Background(), p.id, "discard", "")
	if !errors.Is(err, ErrSettlementInFlight) {
		t.Fatalf("discard during continue error = %v, want ErrSettlementInFlight", err)
	}
	if !strings.Contains(err.Error(), "continue/fork") {
		t.Errorf("error = %v, want it to name the operation that holds the proposal", err)
	}
	if _, gerr := f.registry.get(p.id); gerr != nil {
		t.Errorf("the proposal must stay open while the continue runs: %v", gerr)
	}
	if _, serr := os.Stat(p.artifactDir); serr != nil {
		t.Errorf("the manifest directory must not be consumed by a refused discard: %v", serr)
	}
}

// TestSettlementReservation_ConcurrentSettlesWriteOnce: with the reservation
// released only when a settlement finishes, concurrent settles of one proposal
// cannot both write one parent tree. Exactly one settlement is allowed to
// proceed; every other caller is either refused as in-flight or finds the
// proposal already consumed.
func TestSettlementReservation_ConcurrentSettlesWriteOnce(t *testing.T) {
	f := newDeltaFixture(t)
	p := f.add(t, "proposal:concurrent", &GitDelta{Changes: []DeltaChange{
		{Path: "out.txt", Kind: deltaKindAdd, Mode: 0o644, Content: []byte("landed\n")},
	}})

	const callers = 8
	start := make(chan struct{})
	results := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.registry.settleRetainedProposalWithStrategy(context.Background(), p.id, "apply", proposalApplyPathDisjoint)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var settled, refused int
	for err := range results {
		switch {
		case err == nil:
			settled++
		case errors.Is(err, ErrSettlementInFlight):
			refused++
		case strings.Contains(err.Error(), "not found"), strings.Contains(err.Error(), "already settled"):
			// The winner finished and consumed the proposal before this caller
			// reached the registry: also a single-write outcome.
			refused++
		default:
			t.Errorf("unexpected error from a concurrent settle: %v", err)
		}
	}
	if settled != 1 {
		t.Fatalf("settled = %d, want exactly 1 (refused %d)", settled, refused)
	}
	if got, err := os.ReadFile(filepath.Join(f.repo, "out.txt")); err != nil || string(got) != "landed\n" {
		t.Errorf("out.txt = %q, %v — the parent must hold the post-image exactly once", got, err)
	}
	if _, err := f.registry.get(p.id); err == nil {
		t.Error("the proposal must be consumed exactly once")
	}
}

// TestSettlementReservation_SerializesSettlementsOfOneParentTree: two proposals
// of one parent scope cannot run their settlements at the same time, so a
// three-way apply's write loop cannot interleave with another settlement's
// write of the same tree.
func TestSettlementReservation_SerializesSettlementsOfOneParentTree(t *testing.T) {
	r := NewProposalRegistry()
	first := &retainedProposal{id: "proposal:1:1", parentID: "scope:root", repoPath: "/repo"}
	second := &retainedProposal{id: "proposal:2:1", parentID: "scope:root", repoPath: "/repo"}

	releaseFirst, err := r.beginSettlement(first)
	if err != nil {
		t.Fatalf("begin first settlement: %v", err)
	}

	acquired := make(chan func(), 1)
	go func() {
		release, berr := r.beginSettlement(second)
		if berr != nil {
			acquired <- nil
			return
		}
		acquired <- release
	}()

	select {
	case <-acquired:
		t.Fatal("a settlement of the same parent tree must wait for the in-flight one")
	case <-time.After(150 * time.Millisecond):
	}

	releaseFirst()
	select {
	case release := <-acquired:
		if release == nil {
			t.Fatal("the second settlement was refused instead of serialized")
		}
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("the second settlement never acquired the parent-tree lock")
	}
}

// TestSettlementReservation_IndependentParentTreesDoNotBlock: the lock is per
// tree, not global — settlements of different parents still run in parallel.
func TestSettlementReservation_IndependentParentTreesDoNotBlock(t *testing.T) {
	r := NewProposalRegistry()
	a := &retainedProposal{id: "proposal:1:1", parentID: "scope:a", repoPath: "/repo"}
	b := &retainedProposal{id: "proposal:2:1", parentID: "scope:b", repoPath: "/repo"}
	releaseA, err := r.beginSettlement(a)
	if err != nil {
		t.Fatalf("begin a: %v", err)
	}
	defer releaseA()
	releaseB, err := r.beginSettlement(b)
	if err != nil {
		t.Fatalf("begin b: %v", err)
	}
	releaseB()
}

// TestProposalTool_ThreeWayRefusesStaleJournal pins the restart guard
// (yaah-km2s, Robin #653 r1): a journal left by an interrupted apply must
// refuse a later three_way apply — the parent may carry writes this
// settlement knows nothing about — until an operator removes it.
func TestProposalTool_ThreeWayRefusesStaleJournal(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	writeTestFile(t, repo, "README.md", "line1\nline2\nline3\n")
	mustRunGit(t, repo, "add", "-A")
	mustRunGit(t, repo, "commit", "-m", "readme")

	runner := &sessionRunner{}
	runner.sideEffect = func(call int, _ string) {
		writeTestFile(t, runner.workdirFor(t, call), "README.md", "proposal1\nline2\nline3\n")
	}
	rt := RetainedRuntime{
		Runner:       runner.run(),
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
	}
	res, err := StartRetainedRun(context.Background(), rt, "change the first line", SubAgentParams{Role: "worker"}, 0, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	journalPath := proposalSettlementJournalPath(repo, env.ProposalID)

	// Simulate a crashed prior apply: a journal left on disk.
	if err := os.MkdirAll(filepath.Dir(journalPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(journalPath, []byte(`{"proposal_id":"stale"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, repo, "README.md", "line1\nline2\nhost3\n")
	apply := `{"action":"apply","proposal_id":` + jsonString(env.ProposalID) + `,"strategy":"three_way"}`
	if _, err := (&ProposalTool{Proposals: rt.Proposals}).Execute(context.Background(), apply); err == nil || !strings.Contains(err.Error(), "merge journal") {
		t.Fatalf("expected a stale-journal refusal naming the journal, got %v", err)
	}
	// The refusal wrote nothing and consumed nothing: removing the journal
	// re-enables the same apply.
	if err := os.Remove(journalPath); err != nil {
		t.Fatal(err)
	}
	if _, err := (&ProposalTool{Proposals: rt.Proposals}).Execute(context.Background(), apply); err != nil {
		t.Fatalf("apply after journal removal: %v", err)
	}
}

// TestRemoveDismissesPartialApplyJournal pins the terminal-verb cleanup
// (yaah-km2s, Robin #653 r1): any verb that consumes the proposal — including
// discard/release after a partial three_way apply — dismisses the journal, so
// a consumed proposal never leaves a marker reading as an interrupted merge.
func TestRemoveDismissesPartialApplyJournal(t *testing.T) {
	dir := t.TempDir()
	r := NewProposalRegistry()
	id := "proposal:123:1"
	jp := proposalSettlementJournalPath(dir, id)
	if err := os.MkdirAll(filepath.Dir(jp), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jp, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.byID[id] = &retainedProposal{id: id, repoPath: dir}
	r.mu.Unlock()
	r.remove(id)
	if _, err := os.Stat(jp); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a consumed proposal must leave no merge journal at %s (err=%v)", jp, err)
	}
}

// TestSettleClaimed_DiscardUnderContinueClaim pins the nested-settlement
// contract (yaah-km2s, Robin #653 r2): continue's consume-original discard
// runs UNDER the continue's reservation — settleClaimed must neither refuse
// itself nor release the caller's claim, so a second continue cannot seed
// from the still-unconsumed source mid-discard.
func TestSettleClaimed_DiscardUnderContinueClaim(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	writeTestFile(t, repo, "README.md", "line1\nline2\n")
	mustRunGit(t, repo, "add", "-A")
	mustRunGit(t, repo, "commit", "-m", "readme")
	runner := &sessionRunner{}
	rt := RetainedRuntime{
		Runner:       runner.run(),
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
	}
	res, err := StartRetainedRun(context.Background(), rt, "no-op", SubAgentParams{Role: "worker"}, 0, false)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	p, err := rt.Proposals.get(env.ProposalID)
	if err != nil {
		t.Fatal(err)
	}
	if !rt.Proposals.claimContinue(env.ProposalID) {
		t.Fatal("continue claim refused")
	}
	if _, err := rt.Proposals.settleClaimed(context.Background(), p, "discard"); err != nil {
		t.Fatalf("nested discard under the continue claim must succeed: %v", err)
	}
	// The continue claim survived the nested discard: a settlement (or a
	// second continue) is still refused until the holder releases.
	if _, ok := rt.Proposals.claimSettlement(env.ProposalID); ok {
		t.Error("the nested discard released the continue's reservation")
	}
	if rt.Proposals.claimContinue(env.ProposalID) {
		t.Error("a second continue slipped in during the nested discard")
	}
	rt.Proposals.releaseContinue(env.ProposalID)
}
