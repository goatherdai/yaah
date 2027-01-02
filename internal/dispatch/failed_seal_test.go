package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/types"
)

// TestSealFailureWithArtifactIsRecoverable pins yaah-9nqf: a typed seal error
// carrying a runtime artifact must keep the worktree, surface a failed-seal
// proposal, and advertise recovery verbs instead of discarding the world.
func TestSealFailureWithArtifactIsRecoverable(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	const artifactID = "art:failed:1"
	const sessionID = "test-session"

	rt := RetainedRuntime{
		Runner:       writingRunner(t, "out.txt").run(),
		RepoPath:     repo,
		SessionID:    sessionID,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    NewProposalRegistry(),
		sealOutput: func(_ context.Context, scopeID string, _ ...goatherd.SealOptions) (*goatherd.RetainedOutput, error) {
			meta := retainedProposalMeta{
				ID:            "proposal:failed:1",
				SessionID:     sessionID,
				ParentScopeID: rootID,
				Result:        "partial work",
				RunErr:        "turn_budget",
			}
			metaData, err := json.Marshal(meta)
			if err != nil {
				t.Fatalf("marshal failed-seal metadata: %v", err)
			}
			transcriptData, err := json.Marshal([]types.Message{{Role: "user", Content: "do the work"}})
			if err != nil {
				t.Fatalf("marshal failed-seal transcript: %v", err)
			}
			h := &goatherd.FailedSeal{
				ArtifactID: artifactID,
				OutputID:   "out:failed:1",
				ScopeID:    scopeID,
				OwnerID:    strings.TrimPrefix(scopeID, "scope:"),
				Transcript: transcriptData,
				Metadata:   metaData,
				Workspace:  kerneltrace.WorkspaceState{Backend: "git", Revision: "abc"},
				Baseline:   kerneltrace.WorkspaceState{Backend: "git", Revision: "base"},
				Changes:    []goatherd.ProposedChange{{Path: "out.txt", Kind: goatherd.ChangeCreate}},
				Diff:       "a reviewable diff",
				Stage:      "sealed_append",
				Reason:     "injected append failure",
			}
			return nil, &goatherd.SealError{
				Stage:      "sealed_append",
				ArtifactID: artifactID,
				Handle:     h,
				Err:        errors.New("injected append failure"),
			}
		},
	}

	res, err := StartRetainedRun(context.Background(), rt, "do the work", SubAgentParams{Role: "worker"}, 0, false)
	if err != nil {
		t.Fatalf("StartRetainedRun: %v", err)
	}
	env := decodeProposalEnvelope(t, res)
	if env.Status != "seal_failed" {
		t.Fatalf("status = %q, want seal_failed (error: %s)", env.Status, env.Error)
	}
	if env.ProposalID != artifactID {
		t.Errorf("proposal_id = %q, want %q", env.ProposalID, artifactID)
	}
	if !contains(env.Next, "recover") || !contains(env.Next, "discard") {
		t.Errorf("next = %v, want recover and discard", env.Next)
	}
	if env.FailureClass != FailureClassSealFailed {
		t.Errorf("failure_class = %q, want %q", env.FailureClass, FailureClassSealFailed)
	}
	if env.Recovery != nil && env.Recovery.Retryable {
		t.Errorf("recovery = %+v, want non-retryable (recover the artifact)", env.Recovery)
	}

	p, err := rt.Proposals.get(artifactID)
	if err != nil {
		t.Fatalf("failed-seal proposal not registered: %v", err)
	}
	if p.failedSeal == nil || p.status != "seal_failed" {
		t.Fatalf("proposal = %+v, want a failed-seal handle with status", p)
	}
	if got := nextVerbsFor(p, false); len(got) != 3 || got[0] != "recover" {
		t.Errorf("next verbs = %v, want %v", got, sealFailedVerbs(p.failedSeal))
	}
	if files := p.changedFiles(); len(files) != 1 || files[0] != "out.txt" {
		t.Errorf("changed files = %v, want [out.txt] from the handle", files)
	}
	if p.reviewDiff() != "a reviewable diff" {
		t.Errorf("review diff = %q, want the handle's diff", p.reviewDiff())
	}
	if p.workdir == "" {
		t.Error("failed-seal proposal has no workdir; the reaper must still spare its scope")
	}
	scope, ok := fx.mgr.Get(p.scopeID)
	if !ok || scope.State() != goatherd.ScopeActive {
		t.Errorf("worktree scope was discarded after a recoverable seal failure: ok=%v", ok)
	}
	if ids := rt.Proposals.PendingScopeIDs(); len(ids) != 1 || ids[0] != p.scopeID {
		t.Errorf("pending scopes = %v, want the retained scope to be spared", ids)
	}
}

// TestFailedSealWithoutTranscriptAdvertisesOnlyDiscard pins the honest verb
// contract: a failed seal whose conversation was too large or unencodable
// cannot be reseeded, so recover/continue must not be advertised.
func TestFailedSealWithoutTranscriptAdvertisesOnlyDiscard(t *testing.T) {
	fx, _, rootID := newSessionFixtures(t)
	mgr := fx.mgr
	h := &goatherd.FailedSeal{
		ArtifactID: "art:no-transcript:1",
		ScopeID:    "scope:no-transcript",
		OwnerID:    "no-transcript",
		Metadata:   []byte(`{"id":"proposal:no-transcript","parent_scope_id":"` + rootID + `"}`),
		Transcript: []byte("[]"),
		Stage:      "sealed_append",
	}
	reg := NewProposalRegistry()
	if err := registerFailedSealProposal(h, mgr, RetainedRuntime{
		RootScopeID: rootID,
		Proposals:   reg,
	}); err != nil {
		t.Fatalf("register failed-seal proposal: %v", err)
	}
	p, err := reg.get(h.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if got := nextVerbsFor(p, false); len(got) != 1 || got[0] != "discard" {
		t.Fatalf("next verbs = %v, want [discard]", got)
	}
}

// TestFailedSealWithoutWorkspaceSeedAdvertisesOnlyDiscard pins the other half
// of the honest verb contract: a handle with a captured conversation but no
// usable workspace seed cannot seed a continuation — ForkFromFailedSeal
// refuses a handle whose workspace state is empty, which is exactly what a
// digest-failure handle looks like after a restart (the state values fact is
// never written on a failed hard path) — so recover/continue must not be
// advertised even though the transcript survived.
func TestFailedSealWithoutWorkspaceSeedAdvertisesOnlyDiscard(t *testing.T) {
	fx, _, rootID := newSessionFixtures(t)
	mgr := fx.mgr
	h := &goatherd.FailedSeal{
		ArtifactID: "art:no-workspace:1",
		ScopeID:    "scope:no-workspace",
		OwnerID:    "no-workspace",
		Metadata:   []byte(`{"id":"proposal:no-workspace","parent_scope_id":"` + rootID + `"}`),
		Transcript: []byte(`[{"role":"user","content":"do the work"}]`),
		Stage:      "digest_state",
	}
	reg := NewProposalRegistry()
	if err := registerFailedSealProposal(h, mgr, RetainedRuntime{
		RootScopeID: rootID,
		Proposals:   reg,
	}); err != nil {
		t.Fatalf("register failed-seal proposal: %v", err)
	}
	p, err := reg.get(h.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if got := nextVerbsFor(p, false); len(got) != 1 || got[0] != "discard" {
		t.Fatalf("next verbs = %v, want [discard]", got)
	}
	var env proposalEnvelope
	env.Status = EnvelopeStatusSealFailed
	markSealFailedEnvelope(&env, h)
	if len(env.Next) != 1 || env.Next[0] != "discard" {
		t.Fatalf("envelope next = %v, want [discard]", env.Next)
	}
}

// TestRecoverFailedSealProposal_ReseedsFromHandle exercises the full recovery
// path: a failed-seal proposal seeds a fresh worktree via ForkFromFailedSeal,
// runs, and seals a new proposal with its own durable transcript.
func TestRecoverFailedSealProposal_ReseedsFromHandle(t *testing.T) {
	fx, repo, rootID := newSessionFixtures(t)
	ctx := context.Background()
	root, ok := fx.mgr.Get(rootID)
	if !ok {
		t.Fatal("root scope missing")
	}
	state, err := root.Sandbox().Capture(ctx)
	if err != nil {
		t.Fatalf("capture root workspace: %v", err)
	}
	transcript := []types.Message{{Role: "user", Content: "finish the task"}}
	transcriptData, err := json.Marshal(transcript)
	if err != nil {
		t.Fatal(err)
	}
	metaData, err := json.Marshal(retainedProposalMeta{
		ID: "proposal:failed:recover", SessionID: "s", ParentScopeID: rootID, Result: "partial",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &goatherd.FailedSeal{
		ID: "art:recover:1", ArtifactID: "art:recover:1", OutputID: "out:recover:1",
		ScopeID: "scope:failed-source", OwnerID: "failed-source",
		Metadata: metaData, Transcript: transcriptData,
		Workspace: state, Baseline: state, Stage: "sealed_append", Reason: "injected",
	}
	reg := NewProposalRegistry()
	reg.add(&retainedProposal{
		id:         h.ArtifactID,
		scopeID:    h.ScopeID,
		transcript: transcript,
		params:     SubAgentParams{Role: "worker"},
		timeout:    2 * time.Minute,
		parentID:   rootID,
		mgr:        fx.mgr,
		repoPath:   repo,
		world:      "worktree",
		status:     "seal_failed",
		failedSeal: h,
	})
	rt := RetainedRuntime{
		Runner:       writingRunner(t, "out.txt").run(),
		RepoPath:     repo,
		ScopeManager: fx.mgr,
		RootScopeID:  rootID,
		WorktreeRoot: t.TempDir(),
		Proposals:    reg,
	}
	result, err := ContinueRetainedRun(ctx, rt, h.ArtifactID, 2, "finish", false, SubAgentRun{})
	if err != nil {
		t.Fatalf("recover failed-seal proposal: %v", err)
	}
	env := decodeProposalEnvelope(t, result)
	if env.Status != "proposal" || env.ProposalID == h.ArtifactID {
		t.Fatalf("recovery envelope = %+v, want a new sealed proposal", env)
	}
	newProposal, err := reg.get(env.ProposalID)
	if err != nil {
		t.Fatalf("recovered proposal not registered: %v", err)
	}
	if newProposal.output == nil || newProposal.failedSeal != nil {
		t.Fatalf("recovered proposal = %+v, want a sealed output", newProposal)
	}
	if newProposal.output.DerivedFrom() != h.ArtifactID {
		t.Errorf("derived_from = %q, want %q", newProposal.output.DerivedFrom(), h.ArtifactID)
	}
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

// TestFailedSealEmptyTranscriptArrayAdvertisesOnlyDiscard pins finding
// #7 (yaah-iw8v): recoverability is gated on DECODED MESSAGES, not
// transcript bytes. `[]` is non-empty bytes carrying zero messages and
// must not be advertised for recovery — the same decoded-message gate
// the retained_run.go continuation path applies.
//
// Cross-repo assumption (deps pinned in go.mod): goatherd.FailedSeal's
// Transcript is a JSON-encoded []types.Message array, and a handoff
// that recorded no messages leaves `[]` rather than nil. The shape is
// pinned by the goatherd-runtime module version in go.mod.
func TestFailedSealEmptyTranscriptArrayAdvertisesOnlyDiscard(t *testing.T) {
	h := &goatherd.FailedSeal{
		ArtifactID: "art:empty:1",
		Transcript: []byte("[]"),
		Workspace:  kerneltrace.WorkspaceState{Backend: "git", Revision: "abc"},
		Baseline:   kerneltrace.WorkspaceState{Backend: "git", Revision: "base"},
	}
	verbs := sealFailedVerbs(h)
	for _, v := range verbs {
		if v == "recover" || v == "continue" {
			t.Errorf("sealFailedVerbs() = %v: an empty transcript array must not advertise %q (byte length lies; count decoded messages)", verbs, v)
		}
	}

	// Control: one decoded message IS a recoverable conversation.
	full, err := json.Marshal([]types.Message{{Role: "user", Content: "do the work"}})
	if err != nil {
		t.Fatalf("marshal transcript: %v", err)
	}
	h2 := &goatherd.FailedSeal{
		ArtifactID: "art:one-msg:1",
		Transcript: full,
		Workspace:  kerneltrace.WorkspaceState{Backend: "git", Revision: "abc"},
		Baseline:   kerneltrace.WorkspaceState{Backend: "git", Revision: "base"},
	}
	var recoverable bool
	for _, v := range sealFailedVerbs(h2) {
		if v == "recover" {
			recoverable = true
		}
	}
	if !recoverable {
		t.Errorf("sealFailedVerbs() with one decoded message = %v, want recover advertised", sealFailedVerbs(h2))
	}
}

// TestFailedSealStaleOrInvalidAdvertisesOnlyDiscard pins the discard-only
// contract for a handle the runtime refuses to fork even though it looks
// usable: a Stale handle (its worktree drifted since the artifact was
// recorded) or a transcript-invalid one carries a valid non-empty conversation
// AND a workspace seed. The old sealFailedVerbs consulted only those two, so
// it advertised recover/continue for a fork ForkFromFailedSeal rejects — the
// exact lie the pre-PR skip avoided. Both must be discard-only, on the raw
// verbs, nextVerbsFor, and the envelope alike (yaah-8esy PR-B review HIGH).
func TestFailedSealStaleOrInvalidAdvertisesOnlyDiscard(t *testing.T) {
	full, err := json.Marshal([]types.Message{{Role: "user", Content: "do the work"}})
	if err != nil {
		t.Fatalf("marshal transcript: %v", err)
	}
	seed := kerneltrace.WorkspaceState{Backend: "git", Revision: "abc"}
	baseline := kerneltrace.WorkspaceState{Backend: "git", Revision: "base"}

	cases := []struct {
		name string
		h    goatherd.FailedSeal
	}{
		{"stale", goatherd.FailedSeal{ArtifactID: "art:stale:1", Transcript: full, Workspace: seed, Baseline: baseline, Stale: true}},
		{"transcript-invalid", goatherd.FailedSeal{ArtifactID: "art:invalid:1", Transcript: full, Workspace: seed, Baseline: baseline, TranscriptInvalid: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Direct: a usable seed + conversation, yet the runtime refuses the
			// fork, so discard is the only honest verb.
			if got := sealFailedVerbs(&tc.h); len(got) != 1 || got[0] != "discard" {
				t.Fatalf("sealFailedVerbs(%s) = %v, want [discard]", tc.name, got)
			}

			// Through the registry: the surface the agent actually reads.
			fx, _, rootID := newSessionFixtures(t)
			h := tc.h
			h.ScopeID = "scope:" + tc.name
			h.Metadata = []byte(`{"id":"proposal:` + tc.name + `","parent_scope_id":"` + rootID + `"}`)
			reg := NewProposalRegistry()
			if err := registerFailedSealProposal(&h, fx.mgr, RetainedRuntime{RootScopeID: rootID, Proposals: reg}); err != nil {
				t.Fatalf("register failed-seal proposal: %v", err)
			}
			p, err := reg.get(h.ArtifactID)
			if err != nil {
				t.Fatal(err)
			}
			if got := nextVerbsFor(p, false); len(got) != 1 || got[0] != "discard" {
				t.Fatalf("nextVerbsFor(%s) = %v, want [discard]", tc.name, got)
			}

			// The envelope's recovery text must not recommend a verb the list
			// withholds.
			var env proposalEnvelope
			env.Status = EnvelopeStatusSealFailed
			markSealFailedEnvelope(&env, p.failedSeal)
			if len(env.Next) != 1 || env.Next[0] != "discard" {
				t.Fatalf("envelope next(%s) = %v, want [discard]", tc.name, env.Next)
			}
			if env.Recovery != nil && strings.Contains(env.Recovery.Recommended, "recover it") {
				t.Errorf("envelope recovery(%s) recommends recovering a discard-only handle: %q", tc.name, env.Recovery.Recommended)
			}
		})
	}
}
