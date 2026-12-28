package dispatch

import (
	"time"

	"github.com/goatherdai/yaah/internal/tools/substrate"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/types"
)

// retainedProposal is one sealed sub-agent run awaiting settlement: the isolated
// child scope that owns the worktree, and the retained output its workspace was
// sealed into (nil when the run errored before sealing).
//
// A container proposal carries no live scope and no sealed kernel output: the
// container is destroyed at seal and the proposal is the GitDelta manifest.
// Exactly one of output (worktree lane) and delta (container lane) is set for a
// sealed proposal.
type retainedProposal struct {
	id      string
	scopeID string
	workdir string
	output  *goatherd.RetainedOutput
	delta   *GitDelta
	// failedSeal is set for an open proposal whose seal did not complete. It
	// carries the runtime's recovery handle; there is no sealed output to
	// settle, but the worktree and transcript survived.
	failedSeal *goatherd.FailedSeal
	// status distinguishes a failed seal from a normal open proposal.
	status   string
	review   string
	result   string
	runErr   string
	parentID string
	mgr      *goatherd.ScopeManager

	// transcript is the sub-agent's final conversation, captured so a
	// continuation can resume from its context instead of restarting cold.
	transcript []types.Message
	// params and timeout are the dispatch's role/config and wall-clock budget,
	// reused when this proposal is continued or forked.
	params  jobs.SubAgentParams
	timeout time.Duration
	// stopReason is the typed outcome of the run that sealed this proposal
	// (completed, turn_budget, iteration_budget, timeout, halted, canceled,
	// provider_error).
	stopReason string

	// Review provenance for a worktree proposal: the proposal recorded before
	// sealing and the fact it was recorded as. The decision is recorded when
	// the sealed output is settled, so review rationale is part of the trace
	// even though integration is settlement-only.
	reviewProposal *goatherd.MergeProposal
	reviewFactID   string

	// Container-lane settlement state. repoPath is the host repository that
	// holds the durable artifacts (and is the settlement target for a host
	// proposal); basisDigest is the parent workspace state captured before the
	// dispatch; artifactDir is the durable proposal directory; target is
	// "host" or "session"; world records the lane for envelopes.
	repoPath    string
	workUnitID  string
	basisState  kerneltrace.WorkspaceState
	basisDigest string
	artifactDir string
	deltaDigest string
	// sealBasisRecord is the basis the seal persisted as a legible record (see
	// retainedProposalMeta.Basis). Every lane prefers the workspace STATE — an
	// output's baseline, the container's basis.json — and this is what the
	// envelope reports when that state is no longer readable, e.g. a worktree
	// proposal rehydrated from a trace whose sealed output lost its baseline.
	// It never substitutes for the state where the state is used to VERIFY
	// anything: an unverified basis fails select closed.
	sealBasisRecord *proposalBasisRecord
	// basisRef is the caller's spelling of the ref this proposal's basis came
	// from, when the dispatch named one. The live state cannot answer it (a
	// kernel capture holds no request), and most in-session proposals have no
	// sealBasisRecord to read it from either, so it is carried here and merged
	// into every dispatchBasisRecord (see proposalBasisRecord.Ref).
	basisRef string
	// authorityPlanDigest is the compiled permission plan the world that
	// produced this proposal enforced — the seal fact's citation, carried so
	// settlement can record the declaration it is the commit-time monitor for.
	authorityPlanDigest string
	world               string
	// target is "host" for a host-git settlement or "session" for a manifest
	// that settles into the container session's workspace. session is the
	// live world for the latter; a session-target proposal is not rehydrated.
	target  string
	session *substrate.SessionSandbox
}

// changedFiles is the proposal's file list, whichever lane produced it.
func (p *retainedProposal) changedFiles() []string {
	switch {
	case p.failedSeal != nil:
		paths := make([]string, 0, len(p.failedSeal.Changes))
		for _, c := range p.failedSeal.Changes {
			paths = append(paths, c.Path)
		}
		return paths
	case p.delta != nil:
		return p.delta.Paths()
	case p.output != nil:
		return changesPaths(p.output.Changes())
	default:
		return nil
	}
}

// reviewDiff is the proposal's reviewable diff, whichever lane produced it.
func (p *retainedProposal) reviewDiff() string {
	switch {
	case p.failedSeal != nil:
		return p.failedSeal.Diff
	case p.review != "":
		return p.review
	case p.delta != nil:
		return p.delta.RenderDiff()
	case p.output != nil:
		return p.output.Diff()
	default:
		return ""
	}
}
