package dispatch

// Failed-seal proposals bridge the runtime's durable failed-seal artifacts to
// the host's proposal vocabulary. A failed seal keeps its worktree and its
// transcript in the runtime; this file exposes that handle as an open proposal
// with status "seal_failed", so the reaper spares it and the orchestrator can
// recover or discard it explicitly.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	goatherd "github.com/goatherdai/goatherd-runtime"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	"github.com/goatherdai/yaah/internal/types"
)

// failedSealHasWorkspaceSeed reports whether a handle carries a usable
// workspace seed. ForkFromFailedSeal refuses a handle whose workspace state
// is empty — which is exactly what a digest-failure handle looks like after
// a restart, because the state values fact is deliberately never written on
// a failed hard path — so recover/continue would fail on it.
func failedSealHasWorkspaceSeed(h *goatherd.FailedSeal) bool {
	return h != nil && h.Workspace.Backend != ""
}

// sealFailedVerbs are the legal next verbs for a failed-seal proposal.
// Recovery needs both a captured conversation and a usable workspace seed:
// without a conversation the reseed fails on the empty-transcript gate, and
// without workspace state ForkFromFailedSeal refuses the fork. Only discard
// is advertised when either is missing.
func sealFailedVerbs(h *goatherd.FailedSeal) []string {
	// A stale handle (its worktree drifted since the artifact was recorded) or
	// one the runtime flagged transcript-invalid is refused by
	// ForkFromFailedSeal, so recover/continue would advertise a fork that
	// cannot happen. Such a handle can still carry a valid non-empty
	// transcript AND a workspace seed, so the conversation/seed gates below
	// would let it through — the stale/invalid check must come first, and it
	// must be discard-only (yaah-8esy PR-B review HIGH).
	if h == nil || h.Stale || h.TranscriptInvalid {
		return []string{"discard"}
	}
	// Transcript is the raw JSON encoding of the captured messages, so
	// byte length lies: the encoding of an EMPTY conversation (`[]`) is
	// non-empty. The decoded message count is the same truth the
	// continuation gate enforces (PR #398 review finding 7).
	var decoded []json.RawMessage
	hasConversation := h != nil && len(h.Transcript) > 0 && json.Unmarshal(h.Transcript, &decoded) == nil && len(decoded) > 0
	if !hasConversation || !failedSealHasWorkspaceSeed(h) {
		return []string{"discard"}
	}
	// Both re-run verbs consume the artifact: the runtime resolves a source
	// artifact when a child citing it seals, so a non-consuming "continue"
	// would silently disappear on the next restart.
	return []string{"recover", "continue", "discard"}
}

// markSealFailedEnvelope stamps the typed recovery contract onto a failed-seal
// result at the lane, so callers that read the lane envelope directly (without
// the dispatch core's finalize step) see the same classification.
func markSealFailedEnvelope(env *proposalEnvelope, h *goatherd.FailedSeal) {
	env.Status = EnvelopeStatusSealFailed
	env.ProposalID = h.ArtifactID
	env.Next = sealFailedVerbs(h)
	env.FailureClass = FailureClassSealFailed
	// Advertise the recovery path only when a re-run verb is actually offered.
	// A stale or transcript-invalid handle carries a conversation and a
	// workspace seed but is still discard-only (the runtime refuses the fork),
	// so recovery text keyed on those fields alone would contradict env.Next.
	// For a fresh handle the two conditions coincide.
	if hasVerb(env.Next, "recover") {
		env.Recovery = &ResultRecovery{
			Recommended: "inspect the failed-seal proposal with proposal show, then recover it or discard it explicitly; do not auto-redispatch",
		}
		env.Notes = trimResult("worktree and conversation retained for recovery; discard explicitly to abandon them")
	} else {
		env.Recovery = &ResultRecovery{
			Recommended: "inspect the failed-seal proposal with proposal show; it cannot be recovered, so discard it explicitly",
		}
		env.Notes = trimResult("worktree retained; the artifact cannot be re-run — no usable workspace seed or conversation, or its worktree drifted / transcript is invalid — so only discard is available")
	}
}

func hasVerb(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

// newFailedSealProposal turns a runtime handle into an open proposal. The
// handle's metadata and transcript use the same envelopes a successful seal
// writes, so a proposal looks the same before and after a restart.
func newFailedSealProposal(h *goatherd.FailedSeal, mgr *goatherd.ScopeManager, rt RetainedRuntime) (*retainedProposal, error) {
	if h == nil || h.ArtifactID == "" {
		return nil, fmt.Errorf("failed-seal handle has no artifact id")
	}
	var meta retainedProposalMeta
	if len(h.Metadata) > 0 {
		if err := json.Unmarshal(h.Metadata, &meta); err != nil {
			return nil, fmt.Errorf("failed-seal artifact %s: decode metadata: %w", h.ArtifactID, err)
		}
	}
	var transcript []types.Message
	if len(h.Transcript) > 0 {
		if err := json.Unmarshal(h.Transcript, &transcript); err != nil {
			// A handle the runtime itself flagged as transcript-invalid (or
			// drifted) is still an artifact on disk. Its conversation is
			// unusable either way — sealFailedVerbs answers discard-only for a
			// handle with no decodable conversation — so carry it with no
			// transcript rather than dropping the artifact out of the registry
			// altogether, where proposal list could never show it and discard
			// could never dispose of it (yaah-8esy PR-B).
			if !h.TranscriptInvalid && !h.Stale {
				return nil, fmt.Errorf("failed-seal artifact %s: decode transcript: %w", h.ArtifactID, err)
			}
			transcript = nil
		}
	}
	workdir := ""
	if scope, ok := mgr.Get(h.ScopeID); ok {
		if addressed, ok := scope.Sandbox().(goatherdsandbox.Addressed); ok {
			workdir = addressed.Address()
		}
	}
	p := &retainedProposal{
		id:                  h.ArtifactID,
		scopeID:             h.ScopeID,
		workdir:             workdir,
		result:              meta.Result,
		runErr:              meta.RunErr,
		parentID:            meta.ParentScopeID,
		mgr:                 mgr,
		transcript:          transcript,
		params:              meta.Params,
		timeout:             time.Duration(meta.TimeoutMS) * time.Millisecond,
		stopReason:          meta.StopReason,
		authorityPlanDigest: meta.AuthorityPlanDigest,
		world:               "worktree",
		repoPath:            rt.RepoPath,
		workUnitID:          rt.WorkUnitID,
		status:              "seal_failed",
		failedSeal:          h,
		// The seal's own legible basis record, read back from the metadata this
		// function already decodes. The handle's workspace state answers first
		// (dispatchBasis), but a handle carrying no workspace state — exactly
		// what a digest-failure artifact looks like, because the state-values
		// fact is deliberately never written on that path — leaves this record
		// as the ONLY surviving copy of the basis. Dropping it made show, list
		// and discard report no basis for an artifact the seal recorded one for
		// (yaah-witj increment A review).
		sealBasisRecord: meta.Basis,
	}
	return p, nil
}

// registerFailedSealProposal adds a fresh handle to the live registry so the
// reaper spares its worktree and proposal list can show it immediately.
func registerFailedSealProposal(h *goatherd.FailedSeal, mgr *goatherd.ScopeManager, rt RetainedRuntime) error {
	if rt.Proposals == nil || h == nil {
		return nil
	}
	p, err := newFailedSealProposal(h, mgr, rt)
	if err != nil {
		return err
	}
	if existing, err := rt.Proposals.get(p.id); err == nil && existing.failedSeal != nil {
		return nil // already registered
	}
	rt.Proposals.add(p)
	return nil
}

// clearFailedSealArtifact disposes of a recoverable handle and its world. The
// runtime removes the handle automatically when a child citing it seals, so a
// "not found" result means the artifact was already resolved, not a failure.
// The registry entry is removed only after disposal succeeds, so a failed
// teardown leaves the handle inspectable and retryable.
func clearFailedSealArtifact(ctx context.Context, mgr *goatherd.ScopeManager, reg *ProposalRegistry, p *retainedProposal) error {
	if p == nil || p.failedSeal == nil {
		return nil
	}
	h := p.failedSeal
	if mgr != nil {
		if _, stillOpen := mgr.FailedSeal(h.ID); stillOpen {
			if err := mgr.DiscardFailedSeal(ctx, h.ID); err != nil {
				return fmt.Errorf("discard failed-seal artifact %s: %w", h.ID, err)
			}
		}
		// The runtime's discard deliberately leaves the sandbox untouched.
		// The host owns the worktree, so a consumed or discarded artifact
		// must tear its scope down too.
		scope, scopeOK := mgr.Get(h.ScopeID)
		parent, parentOK := mgr.Get(p.parentID)
		switch {
		case scopeOK && parentOK:
			if err := parent.Discard(scope); err != nil {
				return fmt.Errorf("discard failed-seal worktree %s: %w", h.ScopeID, err)
			}
		default:
			// A scope that owned the worktree is gone, so the sandbox cannot
			// be torn down through it. If the worktree still stands on disk,
			// teardown did NOT happen: return a stranded-path error (the
			// caller records it and the handle stays inspectable) instead of
			// silently skipping teardown and consuming the handle while the
			// residue survives unreclaimable (yaah-8esy finding 3).
			if wt := strandedWorkdir(p.workdir); wt != "" {
				return &strandedWorktreeError{path: wt, reason: "the failed-seal scope that owned it is gone"}
			}
		}
	}
	if reg != nil {
		reg.remove(p.id)
	}
	return nil
}

// loadFailedSealProposals rehydrates handles after a restart. Handles whose
// transcript failed verification or whose worktree drifted are registered too,
// but only as discard-only entries: the runtime refuses to fork them, so
// sealFailedVerbs advertises discard alone (no recover/continue), and a
// warning still names them at startup. Leaving them out of the registry made a
// retained artifact — and the worktree with it — invisible to proposal list and
// unreclaimable through the agent surface, which is the residue this closes
// (yaah-8esy PR-B).
func loadFailedSealProposals(reg *ProposalRegistry, mgr *goatherd.ScopeManager, rt RetainedRuntime) []string {
	var warnings []string
	for _, h := range mgr.FailedSeals() {
		var meta retainedProposalMeta
		if len(h.Metadata) > 0 {
			_ = json.Unmarshal(h.Metadata, &meta)
		}
		// Ownership must be established before importing a handle from the
		// trace: a session mismatch, or an unknown session paired with a
		// different root scope, means this is another session's work. The check
		// runs for stale handles too — being unrecoverable does not make an
		// artifact ours to show.
		if rt.SessionID != "" && meta.SessionID != "" && meta.SessionID != rt.SessionID {
			continue
		}
		if rt.RootScopeID != "" && meta.SessionID == "" && meta.ParentScopeID != rt.RootScopeID {
			continue
		}
		if reg == nil {
			continue
		}
		p, err := newFailedSealProposal(h, mgr, rt)
		if err != nil {
			warnings = append(warnings, err.Error())
			slog.Warn("proposal rehydrate: failed-seal handle", "err", err)
			continue
		}
		// Rehydrated proposals belong to this session's root, not to the
		// parent id baked into a trace from an earlier session.
		if rt.RootScopeID != "" {
			p.parentID = rt.RootScopeID
		}
		reg.add(p)
		if h.Stale || h.TranscriptInvalid {
			warnings = append(warnings, fmt.Sprintf("failed-seal artifact %s is not recoverable (stale=%v, transcript_invalid=%v); listed for discard", h.ArtifactID, h.Stale, h.TranscriptInvalid))
		}
	}
	return warnings
}
