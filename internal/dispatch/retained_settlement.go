package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"

	goatherd "github.com/goatherdai/goatherd-runtime"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/agent/subagent"
)

// settleRetainedProposalWithStrategy settles one proposal once. Three-way is
// accepted only for an explicit worktree apply; every other verb and every
// container proposal uses the path-disjoint lane.
//
// This is the registry's single settlement choke point, so it is also where the
// settlement reservation and the parent-tree lock are taken (yaah-km2s): a
// settlement refused here has written nothing.
func (r *ProposalRegistry) settleRetainedProposalWithStrategy(ctx context.Context, id, action, strategy string) (Settlement, error) {
	if strategy == "" {
		strategy = proposalApplyPathDisjoint
	}
	if strategy != proposalApplyPathDisjoint && strategy != proposalApplyThreeWay {
		return Settlement{}, fmt.Errorf("proposal: unknown apply strategy %q (path_disjoint, three_way)", strategy)
	}
	if strategy == proposalApplyThreeWay && action != "apply" {
		return Settlement{}, fmt.Errorf("proposal: strategy three_way is only valid with apply")
	}
	p, err := r.get(id)
	if err != nil {
		return Settlement{}, err
	}
	done, err := r.beginSettlement(p)
	if err != nil {
		return Settlement{}, err
	}
	defer done()
	// The fetch and the claim are not one atomic step: another settlement may
	// have consumed the proposal between get and claim. Now that this call
	// holds the reservation no one else can consume it, so re-fetch and verify
	// the record held is still the current registry entry — a stale pointer
	// must never settle an already-consumed proposal (Robin #653 r2).
	if cur, cerr := r.get(id); cerr != nil || cur != p {
		return Settlement{}, fmt.Errorf("proposal %s: consumed by another settlement while this one was starting; nothing was written", id)
	}
	if strategy == proposalApplyThreeWay {
		if p.delta != nil {
			return Settlement{}, fmt.Errorf("proposal %s: three_way apply is worktree-lane only; the container lane writes whole-path post-images", id)
		}
		return r.settleWorktreeThreeWay(ctx, p)
	}
	return r.settleRetainedProposalDefault(ctx, id, action)
}

func (r *ProposalRegistry) settleRetainedProposalDefault(ctx context.Context, id, action string) (Settlement, error) {
	p, err := r.get(id)
	if err != nil {
		return Settlement{}, err
	}
	if p.failedSeal != nil {
		if action != "discard" {
			return Settlement{}, fmt.Errorf("proposal %s: a failed-seal artifact can only be discarded or recovered; it has no output to settle", id)
		}
		if derr := clearFailedSealArtifact(ctx, p.mgr, r, p); derr != nil {
			return Settlement{}, derr
		}
		discardEnv := proposalEnvelope{
			Status:     "settled",
			ProposalID: id,
			Action:     "discard",
			Result:     "failed-seal artifact discarded",
		}
		// The artifact was measured against its own recorded basis, so a
		// discarded artifact reports it like any other settlement response
		// (yaah-witj increment A).
		discardEnv.setBasis(p.dispatchBasisRecord())
		return newSettlement(discardEnv, Outcome{}), nil
	}
	if _, ok := settlementVerb(action); !ok {
		return Settlement{}, fmt.Errorf("proposal: unknown action %q (select, apply, release, discard)", action)
	}
	if p.delta != nil {
		return r.settleGitDeltaProposal(ctx, p, action)
	}
	if p.output == nil {
		return Settlement{}, fmt.Errorf("proposal %s has no sealed output to settle", id)
	}
	verb, _ := settlementVerb(action)

	// The basis this settlement was decided against, read BEFORE the sealed
	// output is consumed. Every fact and envelope below reads this one snapshot:
	// re-reading after Settle would let a consumed output answer differently from
	// the response that reported it, and the settle fact is the only durable
	// record left once the output is gone (yaah-witj increment A).
	basisRec := p.dispatchBasisRecord()
	env := proposalEnvelope{
		Status:     "settled",
		ProposalID: id,
		Action:     action,
		Files:      p.changedFiles(),
	}
	env.setBasis(basisRec)
	if action == "apply" {
		env.Strategy = proposalApplyPathDisjoint
	}

	// Release integrates nothing and leaves the isolated scope — and its
	// worktree — untouched (the kernel's release is "keep, don't integrate").
	// Because the sealed delta never reaches the parent, export it to disk
	// BEFORE Settle consumes the sealed output; if the export fails, the
	// output is still intact and the release can be retried.
	if verb == goatherd.SettleRelease {
		retained, err := exportReleasedDelta(p)
		if err != nil {
			// Do NOT tear down on an export failure: the worktree still holds
			// the delta, so leaving it in place is safer than destroying it.
			return Settlement{}, fmt.Errorf("proposal %s: release could not preserve the delta: %w", id, err)
		}
		env.Retained = retained
	}

	// The kernel's ErrApplyConflict names overlap paths only from its own
	// drift capture, which proposal_merge.go documents as unreliable for
	// working-tree rewrites (yaah-610z), and a path_disjoint apply
	// whole-path overwrites the parent's disk content for the proposal's
	// paths: an uncommitted parent edit to an owned path was silent data
	// loss on the no-conflict path. Content decides, pre-write (yaah-gkll.2).
	if verb == goatherd.SettleApply {
		if drifted := p.driftedApplyPaths(ctx); len(drifted) > 0 {
			return Settlement{}, &proposalApplyConflict{
				ProposalID: id,
				Paths:      drifted,
				Strategy:   proposalApplyPathDisjoint,
				Changes:    proposalChangesForPaths(ctx, p, drifted),
				Cause:      goatherd.ErrApplyConflict,
			}
		}
	}
	settleErr := p.output.Settle(ctx, verb)
	if settleErr != nil {
		switch {
		case errors.Is(settleErr, goatherd.ErrOutputConsumed):
			return Settlement{}, fmt.Errorf("proposal %s was already settled — a sealed output is consumed once", id)
		case errors.Is(settleErr, goatherd.ErrApplyConflict):
			// The kernel refuses an overlap but does not expose the paths in a
			// typed form. Re-read the parent drift so the refusal carries the
			// same machine-readable shape as the container lane. The envelope
			// is unconditional; if the basis can no longer be inspected, its
			// paths are empty rather than guessed.
			overlap := []string{}
			if drift, derr := p.parentDrift(ctx); derr == nil {
				overlap = overlappingPaths(p.changedFiles(), drift)
			}
			return Settlement{}, &proposalApplyConflict{
				ProposalID: id,
				Paths:      overlap,
				Strategy:   proposalApplyPathDisjoint,
				Changes:    proposalChangesForPaths(ctx, p, overlap),
				Cause:      settleErr,
			}
		case errors.Is(settleErr, goatherd.ErrSettleEffectLanded):
			// The work is on the parent; only the causal merge failed to finish.
			// End the proposal with the failure noted — a retry would re-apply
			// an effect that already happened.
			env.Error = settleErr.Error()
		default:
			return Settlement{}, fmt.Errorf("proposal %s: %w", id, settleErr)
		}
	}
	if reviewErr := p.recordReviewDecision(ctx, verb, settleErr); reviewErr != nil {
		env.Notes = appendSettleNote(env.Notes, "review decision: "+reviewErr.Error())
	}

	// The settlement must be legible in the causal record even though the
	// sealed output it consumes is gone: append to the parent scope, which
	// outlives the child scope this proposal owned, exactly as the container
	// lane and the three-way merge do. The citation is the digest the seal
	// recorded — the declaration the world that produced this work enforced —
	// rather than one re-derived now, because config can move between dispatch
	// and settlement.
	if p.mgr != nil && p.parentID != "" {
		payload := map[string]any{
			"proposal_id":           p.id,
			"action":                action,
			"work_unit_id":          p.workUnitID,
			"repo_path":             p.repoPath,
			"world":                 string(subagent.WorldWorktree),
			"authority_plan_digest": p.authorityPlanDigest,
			"files":                 env.Files,
		}
		// The basis must stay legible after the proposal is consumed with its
		// sealed output, so the settle fact names it — from the snapshot taken
		// before the consume (yaah-witj increment A).
		for k, v := range basisRec.factFields() {
			payload[k] = v
		}
		if verb == goatherd.SettleApply {
			payload["strategy"] = proposalApplyPathDisjoint
		}
		if scope, ok := p.mgr.Get(p.parentID); ok {
			if _, ferr := scope.AppendFact(ctx, SchemaProposalSettled, "proposal", payload); ferr != nil {
				env.Notes = appendSettleNote(env.Notes, "trace: settle fact: "+ferr.Error())
			}
		} else {
			env.Notes = appendSettleNote(env.Notes, "trace: settle fact skipped: parent scope is gone")
		}
	}

	// Only after a successful release settle do we tear the child down;
	// select, apply, and discard already end the child scope themselves.
	if verb == goatherd.SettleRelease {
		if err := teardownReleasedProposal(p); err != nil {
			env.Notes = appendSettleNote(env.Notes, fmt.Sprintf("release worktree teardown: %v; worktree %s", err, p.workdir))
		}
	}

	outcome := settleOutcome(verb, p, env)
	env.Outcome = outcome.String()

	// Consume-once: a settled proposal leaves the registry. Its durable
	// record is the sealed output, which settlement just consumed.
	r.remove(id)
	return newSettlement(env, outcome), nil
}

// settleOutcome renders the four-field Outcome for a settled proposal so the
// envelope carries "state, not completion" in one place (yaah-lka3).
func settleOutcome(verb goatherd.SettlementAction, p *retainedProposal, env proposalEnvelope) Outcome {
	oc := Outcome{
		Scope:  strings.Join(env.Files, ", "),
		Record: "proposal " + p.id,
		Notes:  env.Notes,
	}
	switch verb {
	case goatherd.SettleSelect:
		oc.Work = "worktree landed"
	case goatherd.SettleApply:
		oc.Work = "delta integrated into parent"
	case goatherd.SettleRelease:
		oc.Work = "delta exported and worktree torn down"
		oc.Record = "retained " + env.Retained
	case goatherd.SettleDiscard:
		oc.Work = "delta discarded"
		oc.Record = ""
	}
	return oc
}

// sanitizeRetainedID maps proposal ids to path-safe segment names (ids may
// contain colons and slashes, which are legal in memory but not on every
// filesystem).
func sanitizeRetainedID(id string) string {
	return strings.NewReplacer(":", "-", "/", "-", "\\", "-").Replace(id)
}

// settlementVerb maps a proposal verb to the kernel's settlement action.
func settlementVerb(action string) (goatherd.SettlementAction, bool) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "select":
		return goatherd.SettleSelect, true
	case "apply":
		return goatherd.SettleApply, true
	case "release":
		return goatherd.SettleRelease, true
	case "discard":
		return goatherd.SettleDiscard, true
	default:
		return "", false
	}
}

// provisionRetainedBranch creates the worktree, forks an isolated child scope
// over it, seeds it with the fork point, and bootstraps it. On any failure it
// returns "" and the error; the caller has nothing to settle and the worktree
// (if created) has been torn down.
func provisionRetainedBranch(
	ctx context.Context,
	rt RetainedRuntime,
	ownerID, wtPath string,
	seed threadSeed,
) (string, error) {
	// Hide the worktree root from the target repo's git status before the
	// worktree exists. Best-effort: failure only means the repo may surface
	// the scratch dirs as untracked; the worktree itself is unaffected.
	_ = ensureWorktreeRootExcluded(ctx, rt)

	// Dispatch-scope cap (yaah-95ri.6): refuse BEFORE the worktree is
	// created — a refusal after sb.Create would leave a worktree to clean
	// up.
	if capErr := dispatchScopeCapExceeded(rt); capErr != nil {
		return "", capErr
	}

	sb := goatherdgit.NewWorktreeSandbox(rt.RepoPath, wtPath)
	if err := sb.Create(ctx, goatherdsandbox.SandboxSpec{}); err != nil {
		// A worktree left behind by a killed run can occupy the path. Only
		// clear it when it is actually a worktree registered with this repo.
		if recovery.IsRegisteredWorktree(ctx, rt.RepoPath, wtPath) {
			_ = sb.Destroy(context.WithoutCancel(ctx))
		}
		if retryErr := sb.Create(ctx, goatherdsandbox.SandboxSpec{}); retryErr != nil {
			return "", fmt.Errorf("create worktree %s: %v (first attempt: %v)", wtPath, retryErr, err)
		}
	}

	// The fork decides both the child's contents and its delta base. The
	// runtime applies the seed itself, so there is no capture-then-Apply
	// window for the host to move inside. A threaded fork names its source
	// output, which also records derived_from lineage on the fork record.
	mgr := rt.ScopeManager
	var scope *goatherd.Scope
	var err error
	// Each arm builds the options it actually passes, so a fork path that skips
	// the pairing is visible here instead of swallowing a pair computed above it.
	// The failed-seal arm has no options argument at all: ForkFromFailedSeal
	// builds its own from the handle, so the handle carries the resolved pair
	// (see threadSeed.failedSealForkHandle).
	switch {
	case seed.failedSeal != nil:
		scope, err = mgr.ForkFromFailedSeal(ctx, rt.RootScopeID, ownerID, seed.failedSealForkHandle(), sb)
	case seed.source != nil:
		scope, err = mgr.ForkFromOutput(ctx, rt.RootScopeID, ownerID, seed.source, sb, seed.forkOptionsFor())
	default:
		scope, err = mgr.ForkIsolated(rt.RootScopeID, ownerID, nil, sb, seed.forkOptionsFor())
	}
	if err != nil {
		_ = sb.Destroy(context.WithoutCancel(ctx))
		return "", fmt.Errorf("fork retained scope: %w", err)
	}

	if rt.WorktreeBootstrap != "" {
		if err := runWorktreeBootstrap(ctx, wtPath, rt.WorktreeBootstrap); err != nil {
			return scope.ID(), fmt.Errorf("bootstrap: %w", err)
		}
	}
	return scope.ID(), nil
}
