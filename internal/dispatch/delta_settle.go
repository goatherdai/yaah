package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent/subagent"
)

// writeProposalMarker records a settlement transition inside the artifact
// directory. The applying marker makes a crash mid-settlement detectable on
// rehydration; the settled marker makes a crash between the host write and the
// directory removal harmless. Both are fsynced: a marker that only lives in the
// page cache cannot serve that purpose.
func writeProposalMarker(dir, name string, payload map[string]any) error {
	if dir == "" {
		return errors.New("no artifact directory")
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(dir, name)
	if err := atomicWriteFile(p, data, 0o600); err != nil {
		return err
	}
	return syncFile(p)
}

// applyGitDeltaWorkspace applies a manifest to a sandbox workspace instead of
// the host tree. Whole-path post-images only; the workspace's ResolvePath
// enforces the container root, and no host filesystem primitive is used.
func applyGitDeltaWorkspace(ctx context.Context, ws Workspace, delta *GitDelta) error {
	if err := validateDelta(delta); err != nil {
		return err
	}
	for _, change := range delta.Changes {
		rel, err := safeDeltaPath(change.Path)
		if err != nil {
			return err
		}
		abs, err := ws.ResolvePath(rel)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", change.Path, err)
		}
		switch change.Kind {
		case deltaKindDelete:
			if err := ws.Remove(ctx, abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("delete %s: %w", change.Path, err)
			}
		case deltaKindAdd, deltaKindModify:
			parent := path.Dir(abs)
			// Never chmod an existing parent: sandboxWorkspace.MkdirAll
			// unconditionally applies its mode, while the host os.MkdirAll
			// leaves existing directories alone. Only create when missing.
			if _, statErr := ws.Stat(ctx, parent); statErr != nil {
				if !errors.Is(statErr, fs.ErrNotExist) {
					return fmt.Errorf("stat parent for %s: %w", change.Path, statErr)
				}
				if err := ws.MkdirAll(ctx, parent, 0o755); err != nil {
					return fmt.Errorf("create parent for %s: %w", change.Path, err)
				}
			}
			if err := ws.WriteFile(ctx, abs, change.Content, change.Mode.Perm()); err != nil {
				return fmt.Errorf("write %s: %w", change.Path, err)
			}
		default:
			return fmt.Errorf("unknown change kind %q", change.Kind)
		}
	}
	return nil
}

// requireSessionUnmoved enforces select's precondition for a session-target
// proposal: the session container must still digest to the basis captured at
// dispatch.
func (p *retainedProposal) requireSessionUnmoved(ctx context.Context) error {
	if p.session == nil {
		return fmt.Errorf("proposal %s: no live session container to settle into", p.id)
	}
	if !p.session.Releasable() {
		return fmt.Errorf("proposal %s: session backend cannot release a captured state", p.id)
	}
	state, err := p.session.Capture(ctx)
	if err != nil {
		return fmt.Errorf("proposal %s: select cannot capture the session state: %w", p.id, err)
	}
	digest, digErr := state.Digest()
	releaseErr := p.session.ReleaseCapture(context.WithoutCancel(ctx), state)
	if digErr != nil {
		return fmt.Errorf("proposal %s: select cannot digest the session state: %w", p.id, digErr)
	}
	if releaseErr != nil {
		return fmt.Errorf("proposal %s: select cannot release the session capture: %w", p.id, releaseErr)
	}
	if digest != p.basisDigest {
		return fmt.Errorf("proposal %s: the session container moved since the dispatch; select applies only onto the dispatch basis — use apply, or discard", p.id)
	}
	return nil
}

// sessionChangedSinceBasis lists the session-container paths changed after the
// dispatch basis, normalized to workspace-relative slash paths.
func (p *retainedProposal) sessionChangedSinceBasis(ctx context.Context) ([]string, error) {
	if p.session == nil {
		return nil, fmt.Errorf("proposal %s: no live session container to settle into", p.id)
	}
	_, files, err := p.session.Sandbox().Diff(ctx, p.basisState, 0)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, path.Clean(filepath.ToSlash(p.session.RootRel(f))))
	}
	return out, nil
}

// settleGitDeltaProposal settles a container proposal. The container is already
// gone (destroyed at seal); the manifest is the proposal. select and apply write
// the host tree for a host-target proposal, or the session container for a
// session-target one; release exports the manifest and discard drops it.
func (r *ProposalRegistry) settleGitDeltaProposal(ctx context.Context, p *retainedProposal, action string) (Settlement, error) {
	verb, ok := settlementVerb(action)
	if !ok {
		return Settlement{}, fmt.Errorf("proposal: unknown action %q (select, apply, release, discard)", action)
	}
	target := p.target
	if target == "" {
		target = "host"
	}
	sessionTarget := target == "session"
	if sessionTarget && p.session == nil {
		return Settlement{}, fmt.Errorf("proposal %s: session target has no live session container", p.id)
	}
	// The basis this settlement was decided against, read BEFORE the manifest is
	// consumed with its artifact directory. The settle fact below is the only
	// post-settlement record of it, so both the response and the fact read this
	// one snapshot (yaah-witj increment A).
	basisRec := p.dispatchBasisRecord()
	env := proposalEnvelope{
		Status:     "settled",
		ProposalID: p.id,
		Action:     action,
		Files:      p.delta.Paths(),
		World:      string(subagent.WorldContainer),
		Target:     target,
	}
	env.setBasis(basisRec)
	if action == "apply" {
		env.Strategy = proposalApplyPathDisjoint
	}
	if !sessionTarget {
		// The proposal directory must be invisible to git before select
		// captures the host state; a new session may not have run the
		// seal-time exclusion. A session target never captures host git.
		if err := ensureProposalPathsExcluded(ctx, p.repoPath); err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: exclude proposal path: %w", p.id, err)
		}
	}
	if err := writeProposalMarker(p.artifactDir, ProposalApplying, map[string]any{
		"proposal_id":     p.id,
		"action":          action,
		"manifest_digest": p.deltaDigest,
	}); err != nil {
		return Settlement{}, fmt.Errorf("proposal %s: cannot record settlement start: %w", p.id, err)
	}
	applied := false
	defer func() {
		if !applied {
			// The action failed before changing anything durable enough to
			// consume the proposal; leave it retryable and drop the start
			// marker so rehydration does not quarantine it.
			_ = os.Remove(filepath.Join(p.artifactDir, ProposalApplying))
		}
	}()

	// A host-target proposal must never delete an untracked parent path: the
	// delete only exists because the dispatch basis staged the parent's
	// untracked files (yaah-3gxh). Drop those deletes before applying and name
	// them so a settlement is never silent about a removal it chose not to make.
	// Release and discard never apply the manifest, so they skip the
	// classification (and its git dependency) entirely.
	applyDelta := p.delta
	var skippedDeletes []string
	if !sessionTarget && (verb == goatherd.SettleSelect || verb == goatherd.SettleApply) {
		headSHA, _ := p.basisState.Data[workspaceStateHeadKey].(string)
		filtered, skipped, serr := stripUntrackedDeletes(ctx, p.repoPath, headSHA, p.delta)
		if serr != nil {
			return Settlement{}, fmt.Errorf("proposal %s: classify untracked deletes: %w", p.id, serr)
		}
		applyDelta = filtered
		if len(skipped) > 0 {
			sort.Strings(skipped)
			skippedDeletes = skipped
			env.Notes = appendSettleNote(env.Notes, "untracked parent paths not removed: "+strings.Join(skipped, ", "))
		}
	}

	switch verb {
	case goatherd.SettleSelect:
		var err error
		if sessionTarget {
			err = p.requireSessionUnmoved(ctx)
		} else {
			err = p.requireHostUnmoved(ctx)
		}
		if err != nil {
			return Settlement{}, err
		}
		if sessionTarget {
			err = applyGitDeltaWorkspace(ctx, p.session.Workspace(), applyDelta)
		} else {
			err = applyGitDelta(ctx, p.repoPath, applyDelta)
		}
		if err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: select: %w", p.id, err)
		}
	case goatherd.SettleApply:
		// Changes *since the dispatch basis*, not everything dirty: the parent
		// is allowed to arrive at settlement already dirty (the basis captured
		// that state), and only work done after the dispatch can collide.
		var changed []string
		var err error
		if sessionTarget {
			changed, err = p.sessionChangedSinceBasis(ctx)
		} else {
			changed, err = p.hostChangedSinceBasis(ctx)
		}
		if err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: apply: cannot determine the parent's changes since the dispatch, refusing to write: %w", p.id, err)
		}
		guard := overlappingPaths(p.delta.Paths(), changed)
		// The changed-since-basis diff is the same capture machinery
		// proposal_merge.go documents as unreliable for working-tree
		// rewrites (yaah-610z); the host lane is a repository on disk, so
		// the content guard applies too. The session target resolves
		// against the session container and keeps the diff check alone.
		if !sessionTarget {
			guard = unionPathLists(guard, p.driftedApplyPaths(ctx))
		}
		if len(guard) > 0 {
			return Settlement{}, &proposalApplyConflict{
				ProposalID: p.id,
				Paths:      guard,
				Strategy:   proposalApplyPathDisjoint,
				Changes:    proposalChangesForPaths(ctx, p, guard),
				Cause:      goatherd.ErrApplyConflict,
			}
		}
		if sessionTarget {
			err = applyGitDeltaWorkspace(ctx, p.session.Workspace(), applyDelta)
		} else {
			err = applyGitDelta(ctx, p.repoPath, applyDelta)
		}
		if err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: apply: %w", p.id, err)
		}
	case goatherd.SettleRelease:
		retained, err := exportGitDelta(ctx, p)
		if err != nil {
			return Settlement{}, fmt.Errorf("proposal %s: release could not preserve the manifest: %w", p.id, err)
		}
		env.Retained = retained
	case goatherd.SettleDiscard:
		// Nothing to write; the manifest is simply consumed.
	}
	applied = true

	// The settlement must be legible in the causal record even after the
	// artifact directory is gone. Append to the host root scope: the dispatch
	// scope is already discarded, and this is where a worktree settlement
	// records its sealed output.
	if p.mgr != nil && p.parentID != "" {
		if scope, ok := p.mgr.Get(p.parentID); ok {
			payload := map[string]any{
				"proposal_id":     p.id,
				"action":          action,
				"world":           string(subagent.WorldContainer),
				"target":          target,
				"manifest_digest": p.deltaDigest,
				// The declaration this settlement is the commit-time monitor for:
				// the same digest the jail lane recorded for the world that
				// produced the manifest.
				"authority_plan_digest": p.authorityPlanDigest,
				"files":                 p.delta.Paths(),
			}
			// The artifact directory is consumed at the end of this settle, so
			// the settle fact is the only post-settlement record of the basis —
			// taken from the pre-consume snapshot (yaah-witj increment A).
			for k, v := range basisRec.factFields() {
				payload[k] = v
			}
			if len(skippedDeletes) > 0 {
				payload["untracked_deletes_not_removed"] = skippedDeletes
			}
			if _, ferr := scope.AppendFact(ctx, SchemaProposalSettled, "proposal", payload); ferr != nil {
				env.Notes = appendSettleNote(env.Notes, "trace: settle fact: "+ferr.Error())
			}
		} else {
			env.Notes = appendSettleNote(env.Notes, "trace: settle fact skipped: host root scope is gone")
		}
	}

	if err := writeProposalMarker(p.artifactDir, ProposalSettled, map[string]any{
		"proposal_id":     p.id,
		"action":          action,
		"manifest_digest": p.deltaDigest,
	}); err != nil {
		env.Notes = appendSettleNote(env.Notes, "settlement marker: "+err.Error())
	}

	// Consume-once: the proposal and its artifact directory go away together.
	// A removal failure does not undo a write that already landed; it is a
	// caveat on a settled proposal, not a reason to report failure.
	if p.artifactDir != "" {
		if err := os.RemoveAll(p.artifactDir); err != nil {
			env.Notes = appendSettleNote(env.Notes, "proposal directory removal failed: "+err.Error())
		}
	}
	r.remove(p.id)
	outcome := gitDeltaSettleOutcome(verb, env)
	env.Outcome = outcome.String()
	return newSettlement(env, outcome), nil
}

// requireHostUnmoved enforces select's precondition: the host's captured
// workspace state must still digest equal to the state captured at dispatch.
// A moved host fails closed rather than fast-forwarding over work it never saw.
func (p *retainedProposal) requireHostUnmoved(ctx context.Context) error {
	if p.mgr == nil || p.parentID == "" {
		return fmt.Errorf("proposal %s: select needs the host basis captured at dispatch", p.id)
	}
	if p.basisDigest == "" {
		return fmt.Errorf("proposal %s: select has no recorded host basis; use apply or discard", p.id)
	}
	parent, ok := p.mgr.Get(p.parentID)
	if !ok {
		return fmt.Errorf("proposal %s: the host root scope is no longer available; use discard", p.id)
	}
	state, err := parent.CaptureWorkspace(ctx)
	if err != nil {
		return fmt.Errorf("proposal %s: select cannot capture the host state: %w", p.id, err)
	}
	digest, err := state.Digest()
	if err != nil {
		return fmt.Errorf("proposal %s: select cannot digest the host state: %w", p.id, err)
	}
	if digest != p.basisDigest {
		return fmt.Errorf("proposal %s: the host tree moved since the dispatch; select applies only onto the dispatch basis — use apply, or discard", p.id)
	}
	return nil
}

// gitDeltaSettleOutcome renders the typed Outcome for a container settlement.
func gitDeltaSettleOutcome(verb goatherd.SettlementAction, env proposalEnvelope) Outcome {
	oc := Outcome{Scope: strings.Join(env.Files, ", "), Record: "proposal " + env.ProposalID, Notes: env.Notes}
	where := "the host tree"
	if env.Target == "session" {
		where = "the session container"
	}
	switch verb {
	case goatherd.SettleSelect:
		oc.Work = "container delta landed on " + where
	case goatherd.SettleApply:
		oc.Work = "container delta applied path-disjoint onto " + where
	case goatherd.SettleRelease:
		oc.Work = "container delta exported; the container world was destroyed at seal"
		oc.Record = "retained " + env.Retained
	case goatherd.SettleDiscard:
		oc.Work = "container delta discarded"
		oc.Record = ""
	}
	return oc
}

// appendSettleNote joins settlement caveats without dropping an earlier one.
func appendSettleNote(existing, note string) string {
	switch {
	case existing == "":
		return note
	case note == "":
		return existing
	default:
		return existing + "; " + note
	}
}
