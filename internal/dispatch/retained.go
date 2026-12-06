package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/goatherdai/yaah/internal/tools/substrate"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	goatherdsandbox "github.com/goatherdai/goatherd-runtime/sandbox"
	goatherdgit "github.com/goatherdai/goatherd-runtime/sandbox/git"
	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/types"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// retained.go implements the retained-run primitive (Plan 7 Phase 2): a
// sub-agent dispatch that runs inside an isolated worktree — its bound world —
// seals its delta as a retained output, and hands the sealed proposal back to
// the orchestrator, which settles it exactly once. The parent tree is untouched
// until a settlement; the orchestrator's own host path is never involved.
//
// This is the default dispatch lane ("retained"). agents.subagent.mode: shared
// keeps the older direct-to-host behaviour for a migration or a benchmark
// baseline.

// RetainedRuntime carries the wiring a retained dispatch needs. It is injected
// by the composition root.
type RetainedRuntime struct {
	// Runner is the sub-agent execution closure (the same one delegate
	// uses). Required.
	Runner jobs.TaskRunner
	// RepoPath is the git repository the worktree is cut from. With a work
	// unit bound, this is the unit's root worktree, not the process cwd.
	RepoPath string
	// WorkUnitID, when non-empty, identifies the work-unit root this runtime
	// is bound to. It is consumed by world resolution to refuse container
	// worlds, which cannot seed from a linked worktree.
	WorkUnitID string
	// ScopeManager is the session's scope registry. Required: a retained run
	// forks an isolated scope through it.
	ScopeManager *goatherd.ScopeManager
	// RootScopeID is the session's root scope — the fork parent, and the merge
	// target a settlement applies to. Required.
	RootScopeID string
	// SessionID is the durable session identity. Container proposals persist
	// it so a resumed session can rehydrate its own artifacts without another
	// session in the same repository claiming them.
	SessionID string
	// WorktreeRoot is the parent directory for retained worktrees. Empty
	// defaults to ".yaah/goatherd-worktrees" inside the repository working
	// tree (project-local).
	WorktreeRoot string
	// WorktreeBootstrap runs inside each worktree after creation, for repos
	// whose build needs gitignored artifacts.
	WorktreeBootstrap string
	// Proposals is the session's registry of open proposals: the dispatch
	// records a sealed proposal here and the proposal tool settles it from
	// here. Required when the retained lane is live: runner.NewDelegateTool
	// creates one per session at construction (yaah-yox), so isolation is a
	// property of building the runtime rather than of a later wiring step.
	Proposals *ProposalRegistry

	// Transcripts reads a durable attempt transcript back by fact id, which is
	// what a continue_from dispatch reseeds from (yaah-szyp). The kernel's
	// ScopeManager can WRITE one and exposes no reader, so the host supplies the
	// store-level reader; nil refuses continue_from with its own message rather
	// than falling back to a sidecar.
	Transcripts TranscriptSource

	// MaxDispatchScopes caps concurrently ACTIVE dispatch scopes (0 =
	// jobs.DefaultMaxDispatchScopes). A container or worktree fork refused
	// at the cap fails fast with jobs.ErrScopeExhausted instead of
	// provisioning into a saturated scope tree (yaah-95ri.4).
	MaxDispatchScopes int

	// ResumedScopes is the scope-ID set startup recovery re-admitted from
	// the trace (yaah-95ri.7). Those scopes hold no loop and provision no
	// world in this process, so the dispatch cap must not count them —
	// dead work from a crashed run must never refuse a live dispatch. Nil
	// means none.
	ResumedScopes map[string]bool

	// inFlight tracks container/worktree dispatch scopes between fork and
	// teardown/seal. The scope reaper's live-set includes them: an
	// in-flight dispatch may legitimately run longer than the reaper's
	// grace period, and its scope is never bridged in the Registry
	// (yaah-95ri.6). It lives behind a pointer because RetainedRuntime is
	// passed by value throughout the dispatch paths — every copy must
	// share the same live set, and a mutex field would both break that
	// convention and trip go vet's lock copying. Entries are keyed in
	// kernel ID form ("scope:<id>") — the form scope.ID() reports and the
	// form the reaper compares against — so Begin and End always meet.
	inFlight *inFlightScopes

	// World is the configured dispatch world (agents.subagent.world:
	// auto | worktree | container). Empty means auto. WorldForRole supplies a
	// per-role override; nil means no override.
	World        string
	WorldForRole func(role string) string

	// Containment and Network are the configured authority axes for a
	// confined dispatch. They participate in world resolution because a
	// fallback is legal only when it can still enforce them. NetworkHosts is
	// the broker allowlist and matters only with Network "broker".
	Containment  string
	Network      string
	NetworkHosts []string

	// Grants is the configured dispatch grant set; GrantsForRole supplies a
	// per-role override. They participate in world resolution because an
	// advisory world cannot enforce a restrictive set.
	Grants        []config.GrantConfig
	GrantsForRole func(role string) []config.GrantConfig

	// Retry is the configured dispatch-boundary retry policy (yaah-dgkh); the
	// zero value is one attempt, i.e. no retry. RetryForRole supplies a per-role
	// override — ok reports that the role declares one, because an override is
	// the whole policy for that role rather than a field-by-field merge.
	Retry        config.RetryConfig
	RetryForRole func(role string) (config.RetryConfig, bool)

	// ContainerWorlds reports whether this session can attempt a per-dispatch
	// container world (yaah-ihfh.3). It is true only in a host session whose
	// config names a container image; a session that offers no container world
	// degrades silently to the worktree, while an explicitly requested
	// container fails closed.
	ContainerWorlds bool

	// DispatchWorlds is the setup a per-dispatch container needs: the same
	// workspace.containerd stanza the session container uses, the backend
	// opener, and the resolved copy-in deny list. Nil when this session cannot
	// offer one, in which case a report dispatch runs in the worktree world.
	DispatchWorlds *DispatchWorlds

	// sealOutput overrides the seal call in tests. Production leaves it nil
	// and seals through ScopeManager.Seal.
	sealOutput func(ctx context.Context, scopeID string, opts ...goatherd.SealOptions) (*goatherd.RetainedOutput, error)
}

// DispatchWorlds carries what a per-dispatch container world needs. The
// composition root builds it from the session's workspace config, so the
// dispatch container and the session container share one image contract and one
// set of connection settings rather than drifting apart.
type DispatchWorlds struct {
	// Config is the workspace stanza (image, namespace, address, snapshotter,
	// fifo_dir, root).
	Config config.WorkspaceConfig
	// Opener constructs the sandbox. Wiring passes
	// OpenContainerdWorkspaceSandbox; tests pass a fake, so no test needs a
	// containerd daemon.
	Opener substrate.SandboxOpener
	// Deny is agents.default.workspace_deny_patterns with its defaults
	// already resolved. It is passed through rather than recomputed: the two
	// substrates must copy the same files in, or a secret readable in one
	// world would be absent from the other.
	Deny []string
	// SessionSandbox is the container session's own sandbox when this dispatch
	// setup belongs to a container session. Its current state seeds each
	// sibling container; a nil value means the host tree is the source (the
	// local-session lane).
	SessionSandbox *substrate.SessionSandbox
}

// proposalEnvelope is the JSON the orchestrator receives from a retained
// dispatch and from a settlement. Status is "proposal" (awaiting a verdict),
// "settled", or "error".
type proposalEnvelope struct {
	Status string `json:"status"`
	// Label is the dispatch's short description, repeated from the background
	// start signal so a completion read can be correlated without keeping the
	// job_id→description mapping in context (yaah-was9.1).
	Label      string `json:"label,omitempty"`
	ProposalID string `json:"proposal_id,omitempty"`
	// Result is the report: the whole text when it fits the envelope's head
	// window, otherwise that head plus a marker naming the total byte count
	// and the retrieval route. The FULL report is never lost — it is retained
	// verbatim in the proposal's sealed metadata / manifest, or in the
	// background job's record, and paged back through `proposal show` or
	// `subagent_jobs status` (yaah-okcl).
	Result string `json:"result,omitempty"`
	// ResultTotalBytes is the full length of the retained report in bytes. It
	// is present when the report was paged (and on every `proposal show`
	// response that has a report), so a caller can plan its reads instead of
	// discovering the size by paging past the end.
	ResultTotalBytes int `json:"result_total_bytes,omitempty"`
	// ResultOffset is the byte offset `result` starts at within the retained
	// report. Absent means 0, which is the head page.
	ResultOffset int `json:"result_offset,omitempty"`
	// ResultLimit is the page window that was applied to this read.
	ResultLimit int `json:"result_limit,omitempty"`
	// ResultNextOffset is the offset of the next page, present when there is
	// one. Passing it back as `report_offset` (or `result_offset` on
	// subagent_jobs) continues the read; a page carries no marker, so pages
	// concatenate to the report exactly.
	ResultNextOffset int `json:"result_next_offset,omitempty"`
	// Diff is the proposal's reviewable diff: the whole text when it fits the
	// envelope's head window, otherwise that head plus a marker naming the
	// total byte count and the `proposal show` retrieval route (yaah-9w01).
	// The FULL diff is never lost — the kernel sealed it — and it is paged back
	// through `proposal show` with `diff_offset`/`diff_limit`.
	Diff string `json:"diff,omitempty"`
	// DiffTotalBytes is the full length of the reviewable diff in bytes. It is
	// present when the diff was paged (and on every `proposal show` response),
	// so a caller can plan its reads.
	DiffTotalBytes int `json:"diff_total_bytes,omitempty"`
	// DiffOffset is the byte offset `diff` starts at within the retained diff.
	// Absent means 0, the head page.
	DiffOffset int `json:"diff_offset,omitempty"`
	// DiffLimit is the page window applied to this read.
	DiffLimit int `json:"diff_limit,omitempty"`
	// DiffNextOffset is the offset of the next diff page, present when there is
	// one; pass it back as `diff_offset` to continue. A page carries no marker,
	// so pages concatenate to the diff exactly.
	DiffNextOffset int      `json:"diff_next_offset,omitempty"`
	Files          []string `json:"files,omitempty"`
	Action         string   `json:"action,omitempty"`
	Error          string   `json:"error,omitempty"`
	// Retained is the path of the exported delta for a release, proving the
	// work survived the teardown that follows it.
	Retained string `json:"retained,omitempty"`
	// Notes carries caveats that do not invalidate the settlement — e.g. a
	// failed teardown that stranded the worktree.
	Notes string `json:"notes,omitempty"`
	// Outcome is the rendered Outcome{Work,Scope,Record,Notes} block for the
	// settlement (yaah-lka3: report state, not just a completion word).
	Outcome string `json:"outcome,omitempty"`
	// World is the resolved dispatch world ("worktree" or "container"). It is
	// absent on a shared-lane dispatch, which has no world.
	World string `json:"world,omitempty"`
	// Target names where settlement writes: host or session.
	Target string `json:"target,omitempty"`
	// Warning carries a world degradation: the dispatch ran, but not in the
	// world that was asked for. The envelope shape and the settlement verbs do
	// not change; only this line does.
	Warning string `json:"warning,omitempty"`
	// Conflicts carries the typed conflict view for an apply refusal or for a
	// show response. The proposal remains open after a refusal.
	Conflicts []proposalConflict `json:"conflicts,omitempty"`
	// Duplicates carries identical-post-image pairs. They are not conflicts,
	// but apply is path-disjoint, so only one can land.
	Duplicates []proposalConflict `json:"duplicates,omitempty"`
	// Changes is the content-aware change metadata for a show response.
	Changes []proposalChange `json:"changes,omitempty"`
	// ChangesError is set when a worktree proposal's post-images could not be
	// inspected; it is not the same fact as no changes.
	ChangesError string `json:"changes_error,omitempty"`
	// BasisHead is the commit the dispatch's work is measured against — the
	// state settlement compares the parent against, not the parent's HEAD at
	// read time. BasisTree is that state's tree and BasisBackend the workspace
	// backend it belongs to. Absent means none: a proposal that recorded no
	// basis omits all three rather than emitting them empty (yaah-witj).
	BasisHead    string `json:"basis_head,omitempty"`
	BasisTree    string `json:"basis_tree,omitempty"`
	BasisBackend string `json:"basis_backend,omitempty"`
	// BaseRef is the caller's own spelling of the ref the basis came from,
	// present when this dispatch was seeded at a ref it named (yaah-witj
	// increment B): `"side"`, whose commit is basis_head. Without it a reader
	// sees a basis that differs from the repository's HEAD and has no way to
	// know the difference was requested — the divergence warning is
	// deliberately suppressed for a named ref, because the mismatch IS the
	// point. Absent means the basis came from the parent's workspace or from
	// seed_from.
	//
	// It is persisted on the durable basis record
	// (retainedProposalMeta.Basis → proposalBasisRecord.Ref) and stamped by
	// setBasis wherever the basis is stamped — the dispatch, show, list and
	// every settlement envelope — because a spelling that only survived as far
	// as the dispatch response left a later reader to read a requested basis as
	// unexplained drift (PR #428 review finding 1). It is a RECORD of the
	// request, never a live lookup: nothing re-resolves it, so a ref that has
	// since moved cannot change what it says.
	BaseRef string `json:"base_ref,omitempty"`
	// Strategy records the apply strategy used by a settlement.
	Strategy string `json:"strategy,omitempty"`
	// StopReason is why a dispatch/continuation run ended: completed,
	// turn_budget, iteration_budget, max_tokens, timeout, stuck, halted,
	// canceled, or provider_error. It turns the continue/fork/redispatch
	// decision from prose inference into a typed signal.
	StopReason string   `json:"stop_reason,omitempty"`
	Next       []string `json:"next,omitempty"`
	// Selectable reports whether `select` is expected to land for this proposal
	// now; SelectableReason explains why not when it is false. It is
	// comparison-metadata like conflict_count: it rides on a show response, the
	// dispatch/continuation envelope that opens a proposal, and every list
	// summary (compact or verbose), and it reaches the settlement filters. It is
	// ABSENT (nil) on a settlement response and on any non-proposal lane — only
	// a proposal that is still open has a select decision to make. A true is
	// advisory: `next` may drop `select` when this is false, but the kernel's
	// Settle(SettleSelect) is still the final authority and fails closed
	// regardless (see selectEligibility).
	Selectable *bool `json:"selectable,omitempty"`
	// SelectableReason is present only when Selectable is false, naming why the
	// kernel would refuse select (a moved parent, a moved host/session, a
	// failed-seal artifact, or an uninspectable basis).
	SelectableReason string `json:"selectable_reason,omitempty"`

	// ---- Universal dispatch-completion fields (yaah-was9.1) -------------
	// The fields below make this one envelope serve every dispatch lane
	// instead of only the proposal lane. They are additive and omitempty, so
	// the settlement vocabulary the proposal tool reads (status, proposal_id,
	// files, diff, next, stop_reason, error, result) is unchanged.
	//
	// DispatchID is the per-dispatch identifier the conflict tracker already
	// mints ("label#n"), so a result envelope and the conflict evidence name
	// the same dispatch.
	DispatchID string `json:"dispatch_id,omitempty"`
	// Role is the sub-agent role that ran.
	Role string `json:"role,omitempty"`
	// Lane is the dispatch lane that produced this result: proposal, report,
	// or shared.
	Lane string `json:"lane,omitempty"`
	// Model is the model the runner resolved for the child; absent when the
	// lane never learned it.
	Model string `json:"model,omitempty"`
	// DurationMs is the wall-clock span of the dispatch.
	DurationMs int64 `json:"duration_ms,omitempty"`
	// Timeout is the effective deadline the dispatch ran under, as a
	// duration string. Absent when the role/config resolved no deadline.
	Timeout string `json:"timeout,omitempty"`
	// Contract is RESERVED for yaah-was9.2 (the per-role completion
	// contract). It is always absent today.
	Contract *ResultContract `json:"contract,omitempty"`
	// Warnings is the typed list of caveats: world degradations, teardown
	// notes. Warning above keeps the first of them as a single line.
	Warnings []string `json:"warnings,omitempty"`
	// Partial reports that result is what the run produced before it stopped,
	// not a finished deliverable.
	Partial bool `json:"partial,omitempty"`
	// TranscriptID names the durable conversation a stopped report attempt left
	// behind (yaah-szyp): the fact id a continue_from dispatch reseeds from.
	// Absent means no conversation was retained, which is the answer for every
	// lane that persists none as well as for a report whose convo was dropped.
	TranscriptID string `json:"transcript_id,omitempty"`
	// TranscriptOmitted reports that the attempt HAD a conversation and it was
	// too large to retain (over the durable cap), so it was dropped rather than
	// truncated. It is not continuable, and the recovery advice says so.
	TranscriptOmitted bool `json:"transcript_omitted,omitempty"`
	// Artifacts is the nested view of the work a dispatch produced. The flat
	// proposal_id/files/diff above stay authoritative for settlement.
	Artifacts *ResultArtifacts `json:"artifacts,omitempty"`
	// Recovery says whether re-dispatching can make progress and what to do
	// next. It is derived from stop_reason, never from prose.
	Recovery *ResultRecovery `json:"recovery,omitempty"`
	// FailureClass is the dispatch-level classification of how this attempt
	// failed (yaah-i5k8): one of preflight_transient, provider_transient,
	// timeout, stuck, content, configuration, cancelled, or sealed. It is
	// absent when the attempt did not fail, and two readers must not confuse
	// the two: absence means "no failure", never "unclassified failure".
	FailureClass string `json:"failure_class,omitempty"`
	// Attempts is how many attempts this envelope reports, always >= 1. A
	// dispatch that was retried at the boundary reports the total
	// (yaah-dgkh); every dispatch today reports 1.
	Attempts int `json:"attempts,omitempty"`
	// Retried reports that this envelope covers more than one attempt. It is
	// derived from Attempts and is present only when true, so a
	// single-attempt dispatch carries Attempts 1 and no Retried.
	Retried bool `json:"retried,omitempty"`
	// AttemptIDs names the attempts this envelope covers, in order. Absent
	// when the lane minted no id to name one with.
	AttemptIDs []string `json:"attempt_ids,omitempty"`
}

// proposalVerbs is the settlement vocabulary advertised to the orchestrator,
// mirroring Goatherd's run select | apply | release | discard.
func proposalVerbs() []string { return []string{"select", "apply", "release", "discard"} }

// continuableVerbs is the open-worktree vocabulary: the settlement verbs plus
// the re-run verbs a proposal whose conversation was captured accepts.
func continuableVerbs() []string {
	return []string{"select", "apply", "release", "discard", "continue", "fork"}
}

// nextVerbsFor returns the legal next verbs for one proposal. A worktree
// proposal with a captured transcript can be continued or forked; a container
// proposal's world ended at seal, so it settles only. When selectable is false
// the select verb is dropped — a caller that knows the kernel would refuse
// select should not be handed it (see selectEligibility).
func nextVerbsFor(p *retainedProposal, selectable bool) []string {
	if p != nil && p.failedSeal != nil {
		return sealFailedVerbs(p.failedSeal)
	}
	var verbs []string
	if p != nil && p.delta == nil && len(p.transcript) > 0 {
		verbs = continuableVerbs()
	} else {
		verbs = proposalVerbs()
	}
	if !selectable {
		verbs = withoutVerb(verbs, "select")
	}
	return verbs
}

// withoutVerb returns verbs with every occurrence of want removed. It never
// mutates the input slice, so the package-level verb tables stay intact.
func withoutVerb(verbs []string, want string) []string {
	out := make([]string, 0, len(verbs))
	for _, v := range verbs {
		if v != want {
			out = append(out, v)
		}
	}
	return out
}

// selectEligibility reports whether `select` is expected to land for this
// proposal now, and why not when it cannot.
//
// ONE PREDICATE, BOTH LANES. Selectability is classified from the parent-drift
// proxy for every lane: parentDrift is lane-aware (a worktree proposal measures
// the parent against its fork baseline, a container proposal the host tree or
// session container against the basis captured at dispatch), so `show`, `list`
// and the settle-time conflict response all ask the same question of the same
// drift facts. Classifying a container proposal by any other route — e.g. a
// capture-and-digest guard that only `show` ran — let the two surfaces report
// DIFFERENT selectable values for the SAME proposal, which is precisely the
// honesty defect this predicate exists to close.
//
// ASYMMETRY — read this before trusting a true. The predicate is a Go-visible
// PROXY for the kernel's precondition, measured against the dispatch basis; it
// never replaces it. It may only NARROW the advertised verbs in the FALSE
// direction: when it returns selectable=false we drop `select` from `next`
// because the drift fact says the kernel will refuse it. When it returns
// selectable=true it promises NOTHING — an empty drift reading is ADVISORY. The
// kernel's settle-time guard (Settle(SettleSelect) → requireHostUnmoved /
// requireSessionUnmoved on the container lane, the fork-basis check on the
// worktree lane) is the authority and still fails closed if the tree moved after
// this reading. A computed true the kernel later rejects is a correct
// fail-closed, not a bug.
func (p *retainedProposal) selectEligibility(ctx context.Context) (selectable bool, reason string) {
	if p == nil {
		return false, "no proposal to settle"
	}
	if p.failedSeal != nil {
		return false, "a failed-seal artifact settles only by discard (or recover/continue)"
	}
	if p.delta == nil && p.output == nil {
		return false, "the proposal has no sealed output or delta to select"
	}
	// Both lanes, one drift fact, one predicate: parentDrift already handles a
	// container proposal's host and session targets as well as a worktree
	// proposal's fork baseline (git_delta.go), so the rule `list` applies to its
	// cached analysis is the rule `show` applies here.
	drift, err := p.parentDrift(ctx)
	return selectEligibleFromDrift(p, drift, err)
}

// selectEligibleFromDrift classifies a proposal's selectability from an
// already-computed parent-drift result, for EITHER lane. The list path reuses
// the drift that analyzeProposals gathered for this proposal, and show reuses
// the same analysis, so the predicate never pays a second git diff and both
// surfaces answer identically. It applies the same asymmetry as
// selectEligibility: a true is advisory, a false is a known refusal.
func selectEligibleFromDrift(p *retainedProposal, drift []string, driftErr error) (bool, string) {
	if p == nil {
		return false, "no proposal to settle"
	}
	if p.failedSeal != nil {
		return false, "a failed-seal artifact settles only by discard (or recover/continue)"
	}
	if p.delta == nil && p.output == nil {
		return false, "the proposal has no sealed output or delta to select"
	}
	if driftErr != nil {
		return false, driftErr.Error()
	}
	if len(drift) > 0 {
		return false, "the parent moved since the dispatch basis (paths: " + strings.Join(drift, ", ") + "); use apply or discard"
	}
	return true, ""
}

// setSelectable stamps the comparison-metadata pair onto an envelope. The
// reason is carried only when selectable is false, so a true never emits an
// empty reason field.
func (e *proposalEnvelope) setSelectable(selectable bool, reason string) {
	e.Selectable = &selectable
	if !selectable {
		e.SelectableReason = reason
	}
}

// markSelectableByConstruction stamps the selectable pair for a proposal that a
// dispatch or continuation JUST sealed, and advertises its verbs.
//
// No drift is computed here, on purpose. The proposal was sealed against the
// basis captured at dispatch start, so select is eligible BY CONSTRUCTION at the
// instant the envelope is built; this is also the dispatch hot path, where an
// eager git diff of the whole host tree would buy every dispatch a comparison
// whose answer cannot differ from the one just enforced — and a transient
// capture error would flip a FRESH proposal to selectable:false and drop select
// from its `next` for no reason the caller can see. `show` and `list` recompute
// against the live tree, and the kernel's settle-time guard is the authority: if
// the tree moved after the dispatch, select still fails closed there. A stale
// true here is therefore advisory, exactly like any other computed true.
func (e *proposalEnvelope) markSelectableByConstruction(p *retainedProposal) {
	e.Next = nextVerbsFor(p, true)
	e.setSelectable(true, "")
}

// Apply strategies. Path-disjoint is the default and the only strategy a
// container proposal can use. Three-way is an explicit worktree-only opt-in;
// it never applies automatically and fails closed on a textual conflict.
const (
	proposalApplyPathDisjoint = "path_disjoint"
	proposalApplyThreeWay     = "three_way"
)

// retainedReviewMaxDiffLines bounds the proposal diff used for review and its
// digest. The trace fact stores the change metadata and digest, not the diff
// body; 1000 lines is generous enough to review the change without turning the
// fact into a copy.
const retainedReviewMaxDiffLines = 1000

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

// proposalSeq disambiguates proposal ids minted within the same nanosecond
// (parallel dispatches are invited), so ids — and their worktree paths — never
// collide.
var proposalSeq atomic.Uint64

// ProposalRegistry is one session's registry of open proposals. A proposal
// outlives the dispatch call that sealed it — the orchestrator settles it later
// — but it never leaves the session that owns it: under `web` or `acp-serve`,
// one session's tool must not list, show (which prints the diff), or settle
// another session's work (yaah-yox).
type ProposalRegistry struct {
	mu            sync.Mutex
	byID          map[string]*retainedProposal
	conflictFacts map[string]bool
	// reservations marks a proposal that an in-flight operation holds, keyed by
	// id with the operation kind as its value: one settlement (select, apply,
	// release, discard) or one continue/fork at a time. Both are reservations
	// rather than two maps so the pair that must exclude each other — settling a
	// proposal and continuing it — is decided by one lookup and cannot both hold
	// the same proposal (yaah-km2s; see settlement_reservation.go).
	reservations map[string]string
	// settleLocks serializes settlements that write the same parent tree, so a
	// three-way apply's write loop cannot interleave with another settlement of
	// that tree. Keyed by settlementTreeKey. Entries are session-lifetime by
	// design: the key space is bounded by the distinct parent trees (scopes or
	// repos) this session settles into, one mutex each; reclaiming a lock while
	// a waiter still holds it would race its re-creation (Robin #653 r2).
	settleLocks map[string]*sync.Mutex
	// transcripts reserves a durable report transcript for one in-flight
	// continue_from, and consumedTranscripts marks the ones a continuation has
	// already spent (yaah-szyp). Both live here because this registry is already
	// the session's consume-once authority for re-run artifacts; the claim is
	// in-process only, so a restarted session forgets it (increment 2 owns
	// durable cross-restart consumption).
	transcripts         map[string]bool
	consumedTranscripts map[string]bool
}

// NewProposalRegistry returns an empty registry for one session.
func NewProposalRegistry() *ProposalRegistry {
	return &ProposalRegistry{
		byID:          make(map[string]*retainedProposal),
		conflictFacts: make(map[string]bool),
	}
}

// add records a sealed proposal as open.
func (r *ProposalRegistry) add(p *retainedProposal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byID == nil {
		r.byID = make(map[string]*retainedProposal)
	}
	r.byID[p.id] = p
}

// get returns an open proposal, or an error naming the id it could not find.
// Has reports whether the registry owns a proposal ID without consuming or
// otherwise touching it. Used by the work-unit manager to route settlement.
func (r *ProposalRegistry) Has(id string) bool {
	if r == nil {
		return false
	}
	_, err := r.get(id)
	return err == nil
}

// ReviewDiff returns one sealed proposal's reviewable diff and the files it
// changes (yaah-rkmw). It is the exported seam for a caller that must read the
// change without holding the proposal: the workflow host door's `include_diff`
// appends this text to a report-lane sub-agent's prompt, because that lane runs
// in a clean world with no proposal tool and cannot reach the worktree.
//
// The diff is the FULL sealed text, the same text `proposal show` pages from —
// not a display clip. Bounding a diff is a DISPLAY concern the envelopes own
// (they page it and name a retrieval route, yaah-9w01); this seam is the door's
// content read, so it must not silently drop bytes a reviewer was asked to
// judge. An unknown or already-settled id is an error naming the id: a caller
// that dispatches on a diff it could not read would be reviewing nothing.
func (r *ProposalRegistry) ReviewDiff(id string) (string, []string, error) {
	if r == nil {
		return "", nil, fmt.Errorf("proposal %q not found — no proposal registry is configured", id)
	}
	p, err := r.get(id)
	if err != nil {
		return "", nil, err
	}
	return p.reviewDiff(), p.changedFiles(), nil
}

// proposalNotFoundError is the ONE message both proposal lookups return for a
// missing id. Both lookups are registry membership, so "already settled"
// (settlement is consume-once) and "never opened in this session" are
// indistinguishable, and the message says both. It names the durable route a
// SETTLED proposal leaves — the settlement's trace fact (recorded on the parent
// scope) and the settlement envelope answered at settle time — and states the
// one exception instead of promising a route that may not exist: a discarded
// failed-seal artifact records no settle fact (its discard path appends none),
// so its discard envelope is the only record of what it was.
func proposalNotFoundError(id string) error {
	return fmt.Errorf("proposal %q not found — it may already have been settled (settlement is consume-once) or never opened in this session. A settled proposal's durable record is the settlement's trace fact and the envelope it answered at settle time — except a discarded failed-seal artifact, which records no settle fact, so its discard envelope is the only record; re-read those rather than re-querying the registry", id)
}

func (r *ProposalRegistry) get(id string) (*retainedProposal, error) {
	r.mu.Lock()
	p, ok := r.byID[id]
	r.mu.Unlock()
	if !ok {
		return nil, proposalNotFoundError(id)
	}
	return p, nil
}

// remove consumes a settled proposal: settlement is exactly once. Any terminal
// verb also dismisses a partial-apply merge journal: a consumed proposal must
// not leave a marker that reads as an interrupted merge forever (yaah-km2s).
func (r *ProposalRegistry) remove(id string) {
	r.mu.Lock()
	p := r.byID[id]
	delete(r.byID, id)
	r.mu.Unlock()
	// Best effort, outside the registry lock: the journal only exists on the
	// worktree lane, a missing one is success, and a cleanup failure must not
	// fail an otherwise complete settlement.
	if p != nil && p.repoPath != "" {
		_ = clearSettlementJournal(proposalSettlementJournalPath(p.repoPath, id))
	}
}

// claimContinue reserves a proposal for one continue/fork. It reports false
// when another operation already holds id — a second continue/fork, or a
// settlement of the same proposal — which is what keeps two callers from both
// seeding a continuation from the same sealed output, and from reading a
// proposal that a settlement is consuming (yaah-km2s).
func (r *ProposalRegistry) claimContinue(id string) bool {
	_, ok := r.reserve(id, reservationContinue)
	return ok
}

// releaseContinue clears a claimContinue reservation (deferred by the continue
// path, including on refusal/failure).
func (r *ProposalRegistry) releaseContinue(id string) {
	r.releaseReservation(id, reservationContinue)
}

// claimTranscript reserves a durable report transcript for one continue_from
// (yaah-szyp), so two callers cannot reseed the same conversation at once and
// both produce a report from it.
func (r *ProposalRegistry) claimTranscript(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.transcripts == nil {
		r.transcripts = make(map[string]bool)
	}
	if r.transcripts[id] {
		return false
	}
	r.transcripts[id] = true
	return true
}

// releaseTranscript clears a claimTranscript reservation (deferred by the
// continue_from path, including on refusal/failure).
func (r *ProposalRegistry) releaseTranscript(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.transcripts, id)
}

// consumeTranscript marks a transcript as spent: the continuation that used it
// produced a report, so the same conversation is not replayed a second time.
func (r *ProposalRegistry) consumeTranscript(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.consumedTranscripts == nil {
		r.consumedTranscripts = make(map[string]bool)
	}
	r.consumedTranscripts[id] = true
}

// transcriptConsumed reports whether a continuation already spent id.
func (r *ProposalRegistry) transcriptConsumed(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.consumedTranscripts[id]
}

// all returns the open proposals, ordered by id so a listing is stable.
func (r *ProposalRegistry) all() []*retainedProposal {
	r.mu.Lock()
	ps := make([]*retainedProposal, 0, len(r.byID))
	for _, p := range r.byID {
		ps = append(ps, p)
	}
	r.mu.Unlock()
	sort.Slice(ps, func(i, j int) bool { return ps[i].id < ps[j].id })
	return ps
}

// proposalSummary is one entry of the list envelope: the id to settle, the
// files the proposal changes, and what is already visible about settlement
// friction.
type proposalSummary struct {
	ProposalID string   `json:"proposal_id"`
	Files      []string `json:"files"`
	// Status is "seal_failed" for a recoverable artifact, empty for an open
	// proposal. Next lists the verbs this specific entry accepts.
	Status string   `json:"status,omitempty"`
	Next   []string `json:"next,omitempty"`
	// Selectable reports whether `select` is expected to land for this entry
	// now; SelectableReason explains why not when it is false. It is
	// comparison-metadata and SURVIVES the compact list (like conflict_count),
	// so a caller can see the select decision without reading `changes` or the
	// conflict detail views. A true is advisory; the kernel is authoritative.
	Selectable *bool `json:"selectable,omitempty"`
	// SelectableReason is present only when Selectable is false.
	SelectableReason string `json:"selectable_reason,omitempty"`
	Target           string `json:"target,omitempty"`
	// ParentDrift lists paths the parent changed since this proposal's dispatch
	// basis. Those paths are legal for select only when the whole basis still
	// matches; apply refuses if they intersect the proposal's own Files.
	ParentDrift []string `json:"parent_drift,omitempty"`
	// ParentDriftError is set when the basis could not be inspected; it is not
	// the same fact as an empty ParentDrift.
	ParentDriftError string `json:"parent_drift_error,omitempty"`
	// Conflicts carries the typed conflicts that involve this proposal. In the
	// compact list each entry is trimmed to kind/paths/proposals — its
	// base/current/proposed Details are dropped and DetailsAvailable says so,
	// because those excerpts are the list's largest per-path cost (yaah-9w01).
	Conflicts []proposalConflict `json:"conflicts,omitempty"`
	// Duplicates carries identical-post-image pairs involving this proposal,
	// compacted the same way as Conflicts.
	Duplicates []proposalConflict `json:"duplicates,omitempty"`
	// ConflictCount is how many typed conflicts involve this proposal. It is
	// present on every list response, compact or verbose, so a caller still
	// sees how much friction an entry carries without the bytes.
	ConflictCount int `json:"conflict_count,omitempty"`
	// DetailsAvailable reports that this entry's content was withheld from the
	// compact list — its conflict/duplicate detail views and/or its per-path
	// `changes` — and can be read with `proposal show {"proposal_id": …}` or by
	// passing `verbose: true`. It tracks what was actually dropped, so an entry
	// whose only withheld content is `changes` does not report false
	// (yaah-9w01).
	DetailsAvailable bool `json:"details_available,omitempty"`
	// Changes carries the per-path content, mode, and basis metadata used for
	// conflict classification. Omitted in the compact list; `verbose: true`
	// restores it.
	Changes []proposalChange `json:"changes,omitempty"`
	// ChangesError is set when the post-images could not be inspected.
	ChangesError string `json:"changes_error,omitempty"`
	// BasisHead, BasisTree and BasisBackend are the commit, tree and backend the
	// dispatch's work is measured against, with the same absent-means-none rule
	// the show envelope follows (yaah-witj).
	BasisHead    string `json:"basis_head,omitempty"`
	BasisTree    string `json:"basis_tree,omitempty"`
	BasisBackend string `json:"basis_backend,omitempty"`
	// BaseRef is the caller's spelling of the ref that basis came from, on the
	// same terms as the envelope's field of the same name: a list entry that
	// names a basis without naming the ref it was seeded from leaves the same
	// unexplained-drift reading as a dispatch response would.
	BaseRef string `json:"base_ref,omitempty"`
}

// proposalListEnvelope is the JSON a `list` action answers with: the same
// status/next frame as the other verbs, with one summary per open proposal and
// the complete pairwise overlap set.
type proposalListEnvelope struct {
	Status    string            `json:"status"`
	Proposals []proposalSummary `json:"proposals"`
	// Conflicts is always present (an explicit empty list when nothing
	// conflicts), so a caller can tell "no conflict" from a missing field.
	Conflicts []proposalConflict `json:"conflicts"`
	// Duplicates is always present; identical post-images are not conflicts,
	// but apply is path-disjoint, so only one side can land.
	Duplicates []proposalConflict `json:"duplicates"`
	// ProposalCount is how many proposals this list carries.
	ProposalCount int `json:"proposal_count,omitempty"`
	// ConflictCount is how many typed conflicts this list carries, so a caller
	// can gauge friction without reading each entry's conflicts.
	ConflictCount int `json:"conflict_count,omitempty"`
	// Note states what the compact default withheld and how to retrieve it (the
	// `proposal show` route or `verbose: true`), present only when something was
	// omitted — the list-level analogue of a page marker (yaah-9w01).
	Note string   `json:"note,omitempty"`
	Next []string `json:"next,omitempty"`
}

// summaries renders the open proposals as prose, for a human reader.
func (r *ProposalRegistry) summaries() string {
	ps := r.all()
	if len(ps) == 0 {
		return "No open proposals."
	}

	var b strings.Builder
	b.WriteString("Open proposals:\n")
	for _, p := range ps {
		files := p.changedFiles()
		fmt.Fprintf(&b, "  %s  files=%d", p.id, len(files))
		if p.world != "" {
			fmt.Fprintf(&b, "  world=%s", p.world)
		}
		if p.runErr != "" {
			fmt.Fprintf(&b, "  (run error: %s)", p.runErr)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// listEnvelope is the JSON a `list` action answers with: the same envelope
// shape the other verbs use, so a caller parses one format. An empty registry
// still carries "proposals": [], because "nothing is open" must be a parsed
// fact rather than prose a caller cannot tell from a failed parse (yaah-yox).
//
// The default list is COMPACT (yaah-9w01): each entry omits its per-path
// `changes` and each conflict's base/current/proposed detail views — the list's
// largest unbounded cost — and carries counts plus a list-level note naming the
// `proposal show` route (or `verbose: true`). This is the JSON analogue of a
// report page: bounded, with the totals present and the route to the full text.
// `verbose` restores the dropped content in full.
func (r *ProposalRegistry) listEnvelope(ctx context.Context, verbose bool) string {
	// One registry snapshot serves the entries, the conflict analysis and the
	// list-level verbs below, so a summary cannot be built from one snapshot and
	// judged against another.
	open := r.all()
	analyses := analyzeProposalsFrom(ctx, open)
	conflicts, duplicates := proposalConflicts(analyses)
	if verbose {
		// Only the verbose list emits the detail views, so only the verbose
		// list pays for them: attaching builds a base/current/proposed window
		// per conflicting path, which is a whole-path read plus a base lookup
		// each. The compact default would discard every one of those views
		// below, so attaching there was pure read amplification with no output
		// change (yaah-9w01). The conflict FACTS still record, because
		// conflictFactPayload reads Changes, never Details.
		conflicts = attachProposalConflictDetails(ctx, conflicts, analyses)
	}
	r.recordConflictFacts(ctx, analyses, conflicts)

	omittedChanges := false
	list := make([]proposalSummary, 0, len(analyses))
	for _, analysis := range analyses {
		p := analysis.proposal
		files := p.changedFiles()
		if files == nil {
			files = []string{}
		}
		target := p.target
		if target == "" {
			target = "host"
		}
		selectable, selectableReason := selectEligibleFromDrift(p, analysis.drift, analysis.driftErr)
		summary := proposalSummary{
			ProposalID: p.id,
			Files:      files,
			Status:     p.status,
			Next:       nextVerbsFor(p, selectable),
			Target:     target,
			Conflicts:  conflictsWith(conflicts, p.id),
			Duplicates: conflictsWith(duplicates, p.id),
			Changes:    analysis.changes,
		}
		summary.Selectable = &selectable
		if !selectable {
			summary.SelectableReason = selectableReason
		}
		summary.setBasis(p.dispatchBasisRecord())
		if analysis.driftErr != nil {
			summary.ParentDriftError = analysis.driftErr.Error()
		} else {
			summary.ParentDrift = analysis.drift
		}
		if analysis.changesErr != nil {
			summary.ChangesError = analysis.changesErr.Error()
		}
		summary.ConflictCount = len(summary.Conflicts)
		if !verbose {
			// Drop the compact list's two big surfaces: the per-path changes and
			// each conflict entry's base/current/proposed detail views. The
			// entry keeps kind/paths/proposals so conflicts stay legible, and
			// DetailsAvailable says the full views live behind `proposal show`.
			//
			// It reports ANYTHING withheld for this entry, not only conflict
			// views: a changes-only entry also has content behind the route, so
			// it must not say details_available=false (yaah-9w01).
			if len(summary.Changes) > 0 || len(summary.Conflicts) > 0 || len(summary.Duplicates) > 0 {
				summary.DetailsAvailable = true
			}
			if len(summary.Changes) > 0 {
				omittedChanges = true
			}
			summary.Changes = nil
			summary.Conflicts = compactConflictEntries(summary.Conflicts, false)
			summary.Duplicates = compactConflictEntries(summary.Duplicates, false)
		}
		list = append(list, summary)
	}
	// analyzeProposals excludes failed-seal artifacts (they have no sealed output
	// to compare pairwise), but an artifact is still an OPEN proposal: a
	// seal_failed summary is the only discovery route to the recover/continue/
	// discard verbs, and the tool docs promise the status/next pair on a list
	// summary. Listing them from the same snapshot also keeps a registry whose
	// only entries are artifacts from reading as an empty list below. They carry
	// no conflicts (the pairwise view does not apply) and never select, which
	// selectEligibility answers without inspecting git.
	for _, p := range open {
		if p.failedSeal == nil {
			continue
		}
		files := p.changedFiles()
		if files == nil {
			files = []string{}
		}
		target := p.target
		if target == "" {
			target = "host"
		}
		selectable, selectableReason := p.selectEligibility(ctx)
		summary := proposalSummary{
			ProposalID: p.id,
			Files:      files,
			Status:     p.status,
			Next:       nextVerbsFor(p, selectable),
			Target:     target,
			Selectable: &selectable,
		}
		if !selectable {
			summary.SelectableReason = selectableReason
		}
		summary.setBasis(p.dispatchBasisRecord())
		list = append(list, summary)
	}
	// Id order, like every other listing, so a mixed list stays stable.
	sort.Slice(list, func(i, j int) bool { return list[i].ProposalID < list[j].ProposalID })
	if !verbose {
		// The global conflict/duplicate views keep their comparison metadata
		// (kind/paths/proposals/changes) but drop the base/current/proposed
		// detail views, which is what the note routes to `proposal show`. They
		// are compacted AFTER the per-entry copies are built, so each entry saw
		// the full conflict before trimming its own copy.
		conflicts = compactConflictEntries(conflicts, true)
		duplicates = compactConflictEntries(duplicates, true)
	}
	if conflicts == nil {
		conflicts = []proposalConflict{}
	}
	if duplicates == nil {
		duplicates = []proposalConflict{}
	}
	// Advertise the union of verbs the listed proposals actually accept, so
	// `next` is a real eligibility list: a failed-seal entry contributes
	// recover/continue only when its handle can actually be reseeded, an
	// ordinary worktree contributes continue/fork, and select is advertised only
	// when at least one entry could actually select now — a set of proposals all
	// blocked by parent drift must not offer a select the kernel would refuse.
	next := proposalVerbs()
	anySelectable := false
	for _, analysis := range analyses {
		p := analysis.proposal
		if p == nil {
			continue
		}
		if selectable, _ := selectEligibleFromDrift(p, analysis.drift, analysis.driftErr); selectable {
			anySelectable = true
		}
		if p.delta == nil && len(p.transcript) > 0 {
			for _, verb := range continuableVerbs() {
				if !hasVerb(next, verb) {
					next = append(next, verb)
				}
			}
		}
	}
	// A failed-seal entry is not in analyses, so its verbs come from the registry
	// snapshot. It never selects, so it adds no selectability — but it is an
	// entry, so a list made only of artifacts must still drop select.
	for _, p := range open {
		if p.failedSeal == nil {
			continue
		}
		for _, verb := range sealFailedVerbs(p.failedSeal) {
			if !hasVerb(next, verb) {
				next = append(next, verb)
			}
		}
	}
	// An empty list keeps the generic verb set; a non-empty list that offers no
	// selectable entry drops select, so `next` never advertises a verb every
	// entry would refuse. Membership is the LIST's, not the analysis count's: a
	// registry whose only entries are failed-seal artifacts (which
	// analyzeProposals skips) is not an empty list.
	if len(list) > 0 && !anySelectable {
		next = withoutVerb(next, "select")
	}
	env := proposalListEnvelope{
		Status:        "open",
		Proposals:     list,
		Conflicts:     conflicts,
		Duplicates:    duplicates,
		ProposalCount: len(list),
		ConflictCount: len(conflicts),
		Next:          next,
	}
	if !verbose && (omittedChanges || len(conflicts) > 0 || len(duplicates) > 0) {
		env.Note = `compact list: per-proposal ` + "`changes`" + ` and conflict detail views are omitted; ` +
			`read one proposal with proposal show {"proposal_id":"<id>"} for its changes and details, ` +
			`or pass verbose:true for every entry`
	}
	data, err := json.Marshal(env)
	if err != nil {
		return `{"status":"open","proposals":[],"conflicts":[],"duplicates":[]}`
	}
	return string(data)
}

// compactConflictEntries returns copies of conflicts with their heavy detail
// views stripped for the compact list. When keepChanges is true the comparison
// metadata (per-proposal digests/modes) stays; when false the entry is reduced
// to kind/paths/proposals only. It never mutates the input slice: the compact
// list runs after each summary captured its own copy, so trimming one view must
// not trim another.
func compactConflictEntries(conflicts []proposalConflict, keepChanges bool) []proposalConflict {
	if len(conflicts) == 0 {
		return conflicts
	}
	out := make([]proposalConflict, len(conflicts))
	for i, c := range conflicts {
		c.Details = nil
		if !keepChanges {
			c.Changes = nil
		}
		out[i] = c
	}
	return out
}

// sessionContainerFallback runs a report dispatch in the container session
// itself when a sibling world is unavailable or policy-refused. It records the
// degradation on the root owner path and carries it into the report, so the
// trace and the orchestrator both see the weaker world.
func sessionContainerFallback(
	ctx context.Context,
	rt RetainedRuntime,
	prompt string,
	subParams jobs.SubAgentParams,
	budget time.Duration,
	requested subagent.WorldKind,
	reason string,
) (retainedRunResult, error) {
	if requested == "" {
		requested = subagent.WorldAuto
	}
	// The session container is the fallback world: the attempt runs in it, not
	// in a world of its own, and that is a fact the retry policy needs whether
	// the body succeeds or fails (yaah-dgkh review).
	fallback := func(r retainedRunResult) retainedRunResult {
		r.SessionFallback = true
		r.Stage = RetainedStageBody
		return r
	}
	recordWorldFact(ctx, rt.ScopeManager, rt.RootScopeID, subagent.WorldResolution{
		Requested: requested,
		Resolved:  subagent.WorldShared,
		Degraded:  true,
		Reason:    reason,
	})
	// The body runs in the session container, not in the worktree the
	// step-down may have named, so the dispatch event carries shared.
	recordDispatchWorld(ctx, subagent.WorldResolution{
		Requested: requested,
		Resolved:  subagent.WorldShared,
		Degraded:  true,
		Reason:    reason,
	})
	runCtx := ctx
	if budget = remainingAllowance(ctx, budget); budget > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, budget)
		defer cancel()
	}
	// Which deadline governs this run, so a parent deadline (or a provider's own
	// per-request timeout) is not misreported as role-budget exhaustion — the
	// same bookkeeping the retained body does (yaah-dgkh review).
	budgetDeadline := time.Now().Add(budget)
	parentDeadline, parentHasDeadline := ctx.Deadline()
	budgetGoverns := budget > 0 && (!parentHasDeadline || !parentDeadline.Before(budgetDeadline))
	// The world this dispatch runs in is the session container itself, and
	// it already exists: the child starts here, so the stuck-child deadline
	// may start counting (yaah-95ri.2).
	NotifySubAgentReady(runCtx)
	// The fallback still runs the same guarded child; its refusals must reach
	// the envelope like any other lane's (yaah-938), and so must the
	// supervisor's interventions on it (yaah-vaxv).
	var denials []jobs.SubAgentDenial
	runCtx = jobs.WithSubAgentDenials(runCtx, &denials)
	var interventions []jobs.SubAgentIntervention
	runCtx = jobs.WithSubAgentInterventions(runCtx, &interventions)
	// The runner reports its typed stop through the same sink the retained body
	// and the direct shared runner install, so a report the provider cut at its
	// output token limit — or one that ended on a turn/iteration budget — is
	// classified as a fragment here too instead of being stamped completed on the
	// one report path that had no body sink of its own (yaah-tv32).
	var stop jobs.SubAgentStop
	runCtx = jobs.WithSubAgentStop(runCtx, &stop)
	result, err := rt.Runner(runCtx, prompt, subParams)
	runErr := runCtx.Err()
	// The stop reason is read the way the retained body reads it: the runner's
	// typed stop wins over the error's shape (a budget end can surface as a nil
	// error), and the error's own shape names the budget or parent deadline that
	// actually fired. Both return paths below carry it — the dispatch boundary
	// classifies a successful run from this string alone, and the error's shape
	// still decides an error's class (yaah-tv32).
	stopReason := retainedStopReason(&stop, err, classifyRetainedBodyFailure(err, budget, runErr, ctx.Err(), budgetGoverns))
	warnings := append(denialWarnings(denials), interventionWarnings(interventions)...)
	if err != nil {
		return fallback(retainedRunResult{Warnings: warnings, StopReason: stopReason}), err
	}
	return fallback(retainedRunResult{Report: retainedNote(result, "dispatch world degraded: "+reason), Warnings: warnings, StopReason: stopReason}), nil
}

// retainedRunResult is the typed result of one retained dispatch. Exactly one
// of Report and Proposal is set: a report lane carries plain result text, and a
// proposal lane carries the sealed envelope.
type retainedRunResult struct {
	Report   string
	Proposal *proposalEnvelope
	// FullReport is the untruncated body behind a proposal envelope's bounded
	// head. A background job retains it separately so result_offset pages
	// reach the sealed report (yaah-qqx9); foreground callers ignore it.
	FullReport string

	// StopReason is why this run ended, in the envelope's stop_reason
	// vocabulary (yaah-tv32). The report lane computes it for the envelope it
	// does not build, so it is what keeps a generator cut at its output token
	// limit from being classified as a completed run by the dispatch boundary.
	StopReason string

	// Stage records how far the start got before it failed (yaah-dgkh review),
	// so the dispatch boundary can tell a retryable provisioning failure from a
	// permanent refusal and from a failure after the body ran. Empty on success.
	Stage RetainedFailureStage

	// SessionFallback reports that the attempt ran in the session container —
	// the predecessor world a degraded report dispatch steps down to — instead
	// of a world of its own, including when its body then failed. That world is
	// mutable and outlives the attempt, so a re-run cannot start from the same
	// place (yaah-dgkh review).
	SessionFallback bool

	// Warnings are the attempt's own caveats (a teardown that left a worktree
	// on disk). The retry loop carries them forward, because a report dispatch
	// registers no proposal for the orchestrator to recover the scratch
	// through later (yaah-dgkh review).
	Warnings []string

	// TranscriptID names the durable conversation a stopped report attempt left
	// behind, and TranscriptOmitted reports that one existed but was over the
	// durable cap so nothing was persisted (yaah-szyp). Only the report lane
	// sets them, and only on a body error: a finished report needs no reseed.
	TranscriptID      string
	TranscriptOmitted bool
}

// String renders the result in the model-facing shape for callers that still
// need a single string (the background job contract and the legacy wrapper).
// A background dispatch has no envelope to carry warnings, so they are folded
// into the persisted report here — otherwise guard refusals are lost across
// the job boundary (yaah-938 review).
func (r retainedRunResult) String() string {
	if r.Proposal != nil {
		return marshalProposalEnvelope(*r.Proposal)
	}
	return appendResultWarnings(r.Report, r.Warnings)
}

// appendResultWarnings appends caveats to a plain report for the string-only
// callers. It mirrors the envelope's warnings channel without changing the
// report body when there is nothing to say.
func appendResultWarnings(report string, warnings []string) string {
	if len(warnings) == 0 {
		return report
	}
	var b strings.Builder
	b.WriteString(report)
	for _, w := range warnings {
		b.WriteString("\nwarning: ")
		b.WriteString(w)
	}
	return b.String()
}

// startRetainedRun dispatches one sub-agent into an isolated worktree and seals
// its delta into a proposal, returning the typed result. A body error still
// yields a sealed (partial) proposal, exactly as the review fork does; only a
// provisioning or sealing failure has no output.
//
// When report is set (yaah-7yf), the isolation is kept but the sealing is
// skipped: the result is the sub-agent's report text, the world is torn down
// before returning, and no proposal is registered — a report-role dispatch
// carries no delta to settle.
func startRetainedRun(
	ctx context.Context,
	base context.Context,
	rt RetainedRuntime,
	prompt string,
	subParams jobs.SubAgentParams,
	timeout time.Duration,
	remaining time.Duration,
	report bool,
) (out retainedRunResult, err error) {
	// stage records how far the start got before it failed, so a failed attempt
	// is classified by what it actually did rather than by the shape of its
	// error (yaah-dgkh review). It starts at the refusal it is until a world is
	// being provisioned, and the body and seal steps raise it further.
	stage := RetainedStageRefused
	defer func() {
		if out.Stage == "" {
			out.Stage = stage
		}
	}()
	if rt.Runner == nil {
		return retainedRunResult{}, fmt.Errorf("delegate: sub-agent runner not configured")
	}
	mgr := rt.ScopeManager
	if mgr == nil {
		return retainedRunResult{}, fmt.Errorf("delegate: retained mode needs the goatherd scope manager (trace store unavailable)")
	}
	if rt.RootScopeID == "" {
		return retainedRunResult{}, fmt.Errorf("delegate: retained mode needs a goatherd root scope to fork from")
	}
	// The registry is required, not defaulted: a process-wide fallback would
	// let one session list, show, or settle another's proposal. The runtime is
	// built by runner.NewDelegateTool, which mints one per session (yaah-yox).
	if rt.Proposals == nil {
		return retainedRunResult{}, fmt.Errorf("delegate: retained mode needs a proposal registry — runner.NewDelegateTool creates one per session")
	}
	parent, ok := mgr.Get(rt.RootScopeID)
	if !ok {
		return retainedRunResult{}, fmt.Errorf("delegate: root scope %s not found", rt.RootScopeID)
	}

	// A repo path defaults to the process working directory, as root-scope
	// creation does — so a session that never set retained_repo_path still gets a
	// real worktree repository.
	if rt.RepoPath == "" {
		wd, werr := os.Getwd()
		if werr != nil {
			return retainedRunResult{}, fmt.Errorf("delegate: resolve repo path: %w", werr)
		}
		rt.RepoPath = wd
	}

	// Resolve the dispatch world before anything is provisioned. A refusal
	// here fails the dispatch; a degradation is recorded and carried into the
	// envelope. The world is decided once, before the body starts: switching
	// worlds after work exists would change the basis of the sealed output.
	requested := strings.TrimSpace(rt.World)
	if rt.WorldForRole != nil {
		if w := strings.TrimSpace(rt.WorldForRole(subParams.Role)); w != "" {
			requested = w
		}
	}
	explicitWorld := strings.EqualFold(requested, "container") || strings.EqualFold(requested, "worktree")
	requestedKind := subagent.WorldKind(strings.ToLower(strings.TrimSpace(requested)))
	if requestedKind == "" {
		requestedKind = subagent.WorldAuto
	}
	containerSession := rt.DispatchWorlds != nil && rt.DispatchWorlds.SessionSandbox != nil

	worldRes, werr := resolveDispatchWorld(rt, subParams.Role, report)
	if werr != nil {
		// Only an unavailable world is a ladder fact we may degrade from. A
		// typo'd world or an explicit worktree/container request is a
		// configuration error and must surface.
		if containerSession && report && !explicitWorld && errors.Is(werr, subagent.ErrWorldUnavailable) {
			if !sessionContainerFallbackAllowed(rt, subParams.Role) {
				return retainedRunResult{}, fmt.Errorf("delegate: container world unavailable, and the session container cannot preserve the dispatch authority: %w", werr)
			}
			// The session container is the predecessor world in the ladder;
			// a report seals nothing, so it can run there unretained.
			//
			// A caller-named basis is the exception, and it is refused rather
			// than degraded: that fallback runs the body on the SESSION's tree,
			// so a dispatch that asked to start at `base_ref` would silently
			// read a different commit — the class of silent substitution
			// increment A exists to prevent (a caller-named basis must never
			// degrade to a different tree without the caller knowing).
			if subParams.BaseRef != "" {
				return retainedRunResult{}, fmt.Errorf("delegate: base_ref %q cannot be honoured: no world is available to seed it in (the container world is unavailable and the session-container fallback would run this dispatch on the session's tree, not at the named ref); dispatch with a world that can be seeded, or omit base_ref: %w", subParams.BaseRef, werr)
			}
			return sessionContainerFallback(base, rt, prompt, subParams, remaining, requestedKind, werr.Error())
		}
		return retainedRunResult{}, fmt.Errorf("delegate: %w", werr)
	}
	recordDispatchWorld(ctx, worldRes)

	// Retained-result threading (seed_from) is worktree-only: a report dispatch
	// seals nothing to thread, and a container world ends at seal so it has no
	// live world to seed a new dispatch from.
	if subParams.SeedFrom != "" {
		if report {
			return retainedRunResult{}, fmt.Errorf("delegate: seed_from cannot seed a report dispatch")
		}
		if worldRes.Resolved == subagent.WorldContainer {
			return retainedRunResult{}, fmt.Errorf("delegate: seed_from is worktree-lane only; the container lane ends its world at seal")
		}
	}

	// continue_from (yaah-szyp) re-runs a stopped report dispatch's conversation
	// on a fresh world. It is a report-lane verb with a conversation-only source,
	// so every other combination is refused here — before a world exists — rather
	// than being resolved by a silent priority.
	if subParams.ContinueFrom != "" {
		if !report {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: continue_from cannot reseed a proposal dispatch; a proposal is continued through the proposal tool, by proposal id")
		}
		if subParams.SeedFrom != "" || subParams.BaseRef != "" {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: continue_from names a conversation and seed_from/base_ref name a workspace basis; pass one — a continuation starts from the parent's current tree")
		}
		if reason := continueFromRoleRefusal(subParams.Role); reason != "" {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %s", reason)
		}
		if worldRes.Resolved == subagent.WorldContainer {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: continue_from is worktree-lane only; the container lane destroys its world when the body ends, so a continuation reseeds in a worktree — dispatch without a container world to continue")
		}
	}

	// A caller-named basis (base_ref) is worktree-lane only; the rule and its
	// rationale live in baseRefWorldRefusal, which is pure so a table can pin it
	// across every world a resolution can produce.
	if reason := baseRefWorldRefusal(subParams.BaseRef, worldRes.Resolved); reason != "" {
		return retainedRunResult{}, fmt.Errorf("delegate: %s", reason)
	}

	// A container world serves both lanes. A report never seals, so the
	// container is simply destroyed. A proposal seals a GitDelta manifest
	// before the container is destroyed: the manifest is the proposal, so no
	// live world (and no kernel output) has to survive settlement.
	if worldRes.Resolved == subagent.WorldContainer {
		// Past this point a world is being built: a failure here left at most a
		// partially provisioned world behind, so it is retryable provisioning —
		// except for the declaration gates, which are refusals no re-run can
		// fix and say so at their own return.
		stage = RetainedStageProvisioning
		var basis kerneltrace.WorkspaceState
		var basisDigest string
		if !report && !containerSession {
			// The select precondition is the host workspace state captured
			// before the copy-in. Proposal bookkeeping is excluded from git
			// first: the manifest lives in the host tree, and writing it after
			// the basis capture would otherwise move the very state select
			// compares against.
			if err := ensureProposalPathsExcluded(ctx, rt.RepoPath); err != nil {
				return retainedRunResult{}, fmt.Errorf("delegate: container proposal: exclude proposal path: %w", err)
			}
			var cerr error
			basis, cerr = parent.CaptureWorkspace(ctx)
			if cerr != nil {
				return retainedRunResult{}, fmt.Errorf("delegate: container proposal: capture host basis: %w", cerr)
			}
			digest, derr := basis.Digest()
			if derr != nil {
				return retainedRunResult{}, fmt.Errorf("delegate: container proposal: digest host basis: %w", derr)
			}
			basisDigest = digest
		}
		// Dispatch-scope cap (yaah-95ri.6): refuse BEFORE the dispatch world is
		// provisioned — openDispatchWorld below is the expensive, stateful
		// step, and a cap refusal after it would leave a world to tear down.
		if capErr := dispatchScopeCapExceeded(rt); capErr != nil {
			return retainedRunResult{}, capErr
		}
		authority, aerr := resolveDispatchAuthority(rt, subParams.Role)
		if aerr != nil {
			// The declaration could not be compiled into a plan its monitors
			// cover: refuse before the world exists, so no unenforceable
			// posture is ever provisioned (Stage 2 fail-closed gate). A refusal
			// is permanent — re-running the same dispatch cannot compile it.
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %w", aerr)
		}
		ss, seedBasis, seedDigest, perr := openDispatchWorld(ctx, rt, authority)
		if perr == nil {
			// The dispatch world exists; the child starts inside it, so the
			// stuck-child deadline may start counting (yaah-95ri.2). The body is
			// the stage from here on, so no container-lane failure after this
			// point reads as a preflight one (yaah-dgkh review).
			stage = RetainedStageBody
			NotifySubAgentReady(ctx)
			if report {
				return runDispatchContainer(ctx, rt, parent, prompt, subParams, timeout, worldRes, authority, ss)
			}
			if containerSession {
				basis, basisDigest = seedBasis, seedDigest
			}
			return runDispatchContainerProposal(ctx, rt, parent, prompt, subParams, timeout, worldRes, authority, ss, basis, basisDigest)
		}
		// Preflight failed before any work exists: auto may step down to the
		// worktree (recording the degradation); an explicit container fails
		// closed. Nothing was provisioned, so the world can still change.
		worldRes, werr = dispatchWorldPreflightFailure(worldRes, perr)
		if werr != nil {
			return retainedRunResult{}, werr
		}
		if containerSession {
			if !report {
				return retainedRunResult{}, fmt.Errorf("delegate: sibling container unavailable in a container session: %w", perr)
			}
			if !sessionContainerFallbackAllowed(rt, subParams.Role) {
				return retainedRunResult{}, fmt.Errorf("delegate: sibling container unavailable, and the session container cannot preserve the dispatch authority: %w", perr)
			}
			return sessionContainerFallback(base, rt, prompt, subParams, remaining, worldRes.Requested, worldRes.Reason)
		}
		if worldRes.Resolved == subagent.WorldWorktree && !worktreeFallbackAllowed(rt, subParams.Role, report) {
			return retainedRunResult{}, fmt.Errorf("delegate: container world unavailable, and the worktree cannot preserve the dispatch authority: %w", perr)
		}
		// The world changed (a preflight failure stepped auto down): the
		// event must carry the world the dispatch actually runs in.
		recordDispatchWorld(ctx, worldRes)
	}

	// The worktree world's declaration is gated before anything is provisioned:
	// a declaration no plan covers refuses the dispatch instead of running a
	// world that cites no authority — the same fail-closed gate the container
	// lane applies before it opens a container. The citation itself is resolved
	// after the run (see the seal below), because it names the confinement the
	// run had rather than the one its config asked for; with no run yet there is
	// nothing to establish, so the gate validates the declared posture.
	if _, digestErr := compileWorktreePlan(rt, subParams.Role, nil); digestErr != nil {
		return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %w", digestErr)
	}

	// The proposal's delta is everything the sub-agent changes relative to the
	// basis; for a threaded dispatch it is therefore cumulative (the source's
	// work plus this run's edits). A container report dispatch never needs it —
	// it returns above, before the copy-in.
	//
	// The basis has exactly THREE sources, and they are mutually exclusive:
	//
	//   1. seed_from — a retained proposal's sealed workspace. The child starts
	//      from that proposal's work and its delta is measured against that
	//      proposal's recorded basis, which is what keeps a cumulative delta
	//      stable across host drift (yaah-9m0c).
	//   2. base_ref — a ref the caller named, resolved in the PARENT's
	//      repository. The child starts at that commit and is measured against
	//      it.
	//   3. neither — the parent's workspace captured at dispatch: the default,
	//      where seed and basis are the same capture.
	//
	// Exclusive by construction, not by priority. api.go refuses seed_from +
	// base_ref and base_ref + seed_mode before a world is resolved, and it is
	// the single enforcement point for every production caller (Run);
	// StartRetainedRun is a test-only adapter. The switch below therefore is not
	// a precedence order. That guarantee would be lost silently if a future
	// in-package caller reached this function directly, so the exclusive claim
	// is ALSO asserted here, right where the arms select — defence in depth for
	// an invariant the docs and this comment assert.
	var forkSeed threadSeed
	var seedMessages []types.Message
	// basisWarnings carries the dispatch-basis caveats this dispatch recorded,
	// onto whichever envelope or report path it returns through, and
	// basisDivergenceFact is the same finding in the shape the durable fact
	// takes (both empty when the basis and the repo agree).
	var basisWarnings []string
	var basisDivergenceFact map[string]any
	switch {
	case subParams.SeedFrom != "" && subParams.BaseRef != "":
		// Unreachable through Run (api.go refuses the pair first). A caller that
		// arrives here has skipped that gate, and the silent outcome would be
		// that the seed_from arm wins and the base_ref the caller asked for is
		// dropped without a word — so it is refused instead.
		return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: seed_from %q and base_ref %q both name a basis for this dispatch; pass one — seed_from continues a proposal's sealed work, base_ref starts from a ref", subParams.SeedFrom, subParams.BaseRef)
	case subParams.SeedFrom != "":
		fs, serr := resolveThreadSeed(rt, subParams.SeedFrom, subParams.SeedMode, subParams.Role)
		if serr != nil {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %w", serr)
		}
		forkSeed, seedMessages = fs, fs.messages
	case subParams.ContinueFrom != "":
		// A continue_from reseed (yaah-szyp): the conversation comes from the
		// durable transcript, the workspace from the parent's CURRENT tree. The
		// basis is therefore the same fresh capture the default arm takes — the
		// continuation shares the parent's basis, not the stopped attempt's,
		// whose worktree was destroyed with it.
		//
		// Consume-once, in process: a second concurrent continuation of one
		// transcript is refused while the first runs, and a transcript that has
		// already produced a report is refused outright. Cross-restart tracking
		// is deliberately out of scope for this increment.
		if rt.Proposals.transcriptConsumed(subParams.ContinueFrom) {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: continue_from %q has already been continued in this session; a transcript is consume-once — continue the new dispatch's own transcript, or dispatch the task again", subParams.ContinueFrom)
		}
		messages, lerr := loadContinueMessages(ctx, rt, subParams.ContinueFrom)
		if lerr != nil {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %w", lerr)
		}
		if !rt.Proposals.claimTranscript(subParams.ContinueFrom) {
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: continue_from %q: a continuation of this transcript is already in progress", subParams.ContinueFrom)
		}
		defer rt.Proposals.releaseTranscript(subParams.ContinueFrom)
		stage = RetainedStageProvisioning
		state, cerr := parent.CaptureWorkspace(ctx)
		if cerr != nil {
			return retainedRunResult{}, fmt.Errorf("delegate: capture basis: %w", cerr)
		}
		forkSeed = freshForkSeed(state)
		seedMessages = messages
		prompt = reportContinuationPrompt
		if w, fact := basisDivergence(ctx, rt.RepoPath, state); w != "" {
			basisWarnings = append(basisWarnings, w)
			basisDivergenceFact = fact
		}
		// The one thing a continuation must not let a reader assume: the world is
		// not where the stopped attempt worked. Its edits are gone with it.
		basisWarnings = append(basisWarnings, fmt.Sprintf("continued from transcript %s only: the conversation was reseeded, and the workspace is a fresh worktree at the parent's current state — any edits the stopped attempt made are gone", subParams.ContinueFrom))
	case subParams.BaseRef != "":
		// A caller-named basis (yaah-witj increment B): the ref is resolved in
		// the PARENT's repository BEFORE the worktree exists, then synthesized
		// into the workspace state the fork applies. Routing it through
		// freshForkSeed is what makes the seed and the baseline the same state,
		// so the recorded basis describes this child's fork point.
		commit, rerr := resolveBaseRef(ctx, rt.RepoPath, subParams.BaseRef)
		if rerr != nil {
			// A ref that does not resolve is as permanent as a seed_from
			// naming no proposal: re-running the same dispatch resolves the
			// same name to the same nothing.
			return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %w", rerr)
		}
		forkSeed = freshForkSeed(commit.workspaceState())
		// The resolved commit and tree are the basis; the spelling the
		// caller used rides WITH them, so every envelope that names the basis
		// (this one, show, list, settlement) can also say the basis was
		// requested rather than drifted (see proposalBasisRecord.Ref).
		forkSeed.ref = commit.Ref
		// No basis-divergence warning here on purpose: the basis is
		// DELIBERATELY not the repository's HEAD, so the check would fire on
		// every base_ref dispatch and tell the reader nothing. That warning
		// exists to catch an ACCIDENTAL basis/HEAD mismatch (increment A); a
		// named ref is not one, exactly as a threaded dispatch's source basis
		// is not.
	default:
		// The basis is the first provisioning work the worktree lane does: from
		// here a failure leaves nothing to retry against less than a partially
		// created world.
		stage = RetainedStageProvisioning
		state, cerr := parent.CaptureWorkspace(ctx)
		if cerr != nil {
			return retainedRunResult{}, fmt.Errorf("delegate: capture basis: %w", cerr)
		}
		forkSeed = freshForkSeed(state)
		// The worktree is checked out from the repo path's HEAD while the basis
		// comes from the parent scope's sandbox; nothing but this check makes
		// the two name the same commit (yaah-witj increment A).
		//
		// A threaded dispatch (seed_from) is deliberately exempt: its fork is a
		// continuation, measured against the SOURCE's recorded basis rather than
		// the branch it is checked out from, so warning on every seed_from after
		// any commit would be noise about the intended semantics. The exemption
		// is the threaded case, not a general argument that divergence is rare.
		if w, fact := basisDivergence(ctx, rt.RepoPath, state); w != "" {
			basisWarnings = append(basisWarnings, w)
			basisDivergenceFact = fact
		}
	}

	id := fmt.Sprintf("proposal:%d:%d", time.Now().UnixNano(), proposalSeq.Add(1))
	rt.BeginDispatchScope(id)
	// Every return path below — provisioning failure, report lane, success
	// proposal — must clear the in-flight mark once the scope is either
	// dead or handed to the pending-proposal set, which takes over the
	// sparing (yaah-95ri.6 review).
	defer rt.EndDispatchScope(id)
	wt := retainedWorktreePath(rt, id)

	scopeID, provErr := provisionRetainedBranch(ctx, rt, id, wt, forkSeed)
	env := proposalEnvelope{ProposalID: id, Next: proposalVerbs(), World: string(worldRes.Resolved)}
	// One stamp for both halves of the basis — the resolved state and the
	// caller's spelling of the ref it came from (see setBasis).
	env.setBasis(forkSeed.resolvedBasisRecord())
	addDispatchWarnings(&env, worldRes, basisWarnings)
	if scopeID == "" {
		// A report that could not get a disposable worktree world still runs in
		// the session container — the world that preserves the report's
		// authority — rather than returning an empty error envelope (yaah-apjo).
		// Its result is mutable, so the retry policy treats it as final.
		//
		// NOT for a caller-named basis: the session container is the session's
		// tree, so this fallback would run the body on a tree the caller did not
		// name. The dispatch fails instead, and the envelope says why the
		// fallback was declined — a refusal the caller can act on, where a
		// silent different tree is one it cannot even see.
		if subParams.BaseRef == "" && report && sessionContainerFallbackAllowed(rt, subParams.Role) {
			return sessionContainerFallback(base, rt, prompt, subParams, remaining, worldRes.Requested, provErr.Error())
		}
		// Nothing ran and nothing was sealed: report, register nothing. The
		// world was never provisioned, so this is the one retryable failure the
		// proposal lane has — and it carries no error value to say so.
		env.Status = "error"
		env.Error = provErr.Error()
		if subParams.BaseRef != "" && report && sessionContainerFallbackAllowed(rt, subParams.Role) {
			env.AddWarning(fmt.Sprintf("the session-container fallback was declined: it would have run this dispatch on the session's tree instead of at base_ref %q", subParams.BaseRef))
		}
		return retainedRunResult{Proposal: &env, Stage: RetainedStageProvisioning}, nil
	}
	recordWorldFact(ctx, mgr, scopeID, worldRes)
	// A divergence is the same kind of caveat a degraded world is, so it gets
	// the same durable treatment: the envelope's warning is ephemeral, the fact
	// outlives it (yaah-witj increment A).
	recordBasisDivergenceFact(ctx, mgr, scopeID, basisDivergenceFact)

	sp := subParams
	sp.Workdir = wt
	sp.SeedMessages = seedMessages
	if subParams.SeedFrom != "" || subParams.ContinueFrom != "" {
		// A threaded or continued dispatch carries the source's conversation;
		// name the live root so the model does not echo a prior-run absolute
		// path.
		prompt = withWorkspaceNotice(wt, prompt)
	}

	// The dispatch budget is a wall-clock limit on the whole run, provisioning
	// included: a world that took most of the budget must not hand the body a
	// fresh copy of it (yaah-dgkh review). Track which deadline governed the run
	// context so a parent deadline (or a provider's own per-request timeout) is
	// not misreported as role-budget exhaustion.
	timeout = remainingAllowance(ctx, timeout)
	budgetDeadline := time.Now().Add(timeout)
	parentDeadline, parentHasDeadline := ctx.Deadline()
	budgetGoverns := timeout > 0 && (!parentHasDeadline || !parentDeadline.Before(budgetDeadline))

	// Capture the sub-agent's final conversation so a continuation can resume
	// from its context instead of restarting cold, and the confinement it ran
	// under so the seal below cites the jail this body actually had.
	var transcript []types.Message
	var stop jobs.SubAgentStop
	var confinement jobs.SubAgentConfinement
	// The supervisor-guard refusals this body recorded (yaah-938), carried into
	// the envelope's warnings below: the trace records them for an operator, but
	// this envelope is what the orchestrator reads. The supervision
	// interventions on this run ride the same channel (yaah-vaxv, design
	// §4.10).
	var denials []jobs.SubAgentDenial
	var interventions []jobs.SubAgentIntervention
	runCtx := jobs.WithSubAgentTranscript(ctx, &transcript)
	runCtx = jobs.WithSubAgentStop(runCtx, &stop)
	runCtx = jobs.WithSubAgentConfinement(runCtx, &confinement)
	runCtx = jobs.WithSubAgentDenials(runCtx, &denials)
	runCtx = jobs.WithSubAgentInterventions(runCtx, &interventions)
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(runCtx, timeout)
	}
	// The worktree world exists and the child is about to start in it:
	// provisioning time is over, so the stuck-child deadline may start
	// counting from here (yaah-95ri.2). The body is the stage from here on, so
	// a failure inside it is never read as a preflight one.
	stage = RetainedStageBody
	NotifySubAgentReady(runCtx)
	result, bodyErr := runRetainedBody(runCtx, rt, prompt, sp)
	runErr := runCtx.Err()
	parentErr := ctx.Err()
	if cancel != nil {
		cancel()
	}
	env.StopReason = retainedStopReason(&stop, bodyErr, classifyRetainedBodyFailure(bodyErr, timeout, runErr, parentErr, budgetGoverns))
	// The refusals this body recorded ride on the envelope the orchestrator
	// settles (yaah-938): a sealed proposal whose child was refused part of what
	// it attempted must say so, whether it sealed completely or as a partial.
	// The interventions the supervisor made on it follow the same route
	// (yaah-vaxv).
	addRunWarnings(&env, denials, interventions)

	// The report lane (yaah-7yf) never seals: the deliverable is the
	// result text. Surface any provisioning problem the proposal lane
	// would have put in the envelope (seed/bootstrap failures return a
	// scope AND an error), tear the worktree down — the scratch goes with
	// it — and hand the report straight back.
	if report {
		var notes []string
		// What the guard refused is one of the attempt's caveats: a report that
		// could only gather part of what it was asked for must say so
		// (yaah-938). A supervision intervention on the run is one too
		// (yaah-vaxv).
		warnings := append(denialWarnings(denials), interventionWarnings(interventions)...)
		warnings = append(warnings, basisWarnings...)
		if worldRes.Degraded {
			notes = append(notes, "dispatch world degraded: "+worldRes.Reason)
		}
		if provErr != nil {
			// A provisioning error's reason is at its front, so it is
			// head-capped here — the note budget of foldRetainedPartial
			// tail-keeps, which would keep the wrong half. The report
			// body itself is bounded by the role's output_limit; only the
			// caveat gets this tool-side budget, and the remainder is gone
			// (no spool), so the cap uses the dropped marker.
			notes = append(notes, substrate.TruncateAtDropped(provErr.Error(), noteBudget))
		}
		// yaah-szyp: a report attempt that stopped early is the one case where the
		// conversation is the whole of what survives, and the teardown below
		// destroys the world that produced it. Persist it FIRST — on a context the
		// attempt's own deadline cannot cancel — so the envelope can name a
		// continuation instead of telling the orchestrator to pay for the same
		// exploration twice. A persistence failure is a caveat on the failure, never
		// a replacement for it: the caller's error stays the body's.
		var transcriptID string
		var transcriptOmitted bool
		if bodyErr != nil && len(transcript) > 0 {
			tid, omitted, terr := persistProposalTranscript(context.WithoutCancel(ctx), mgr, id, scopeID, transcript)
			if terr != nil {
				notes = append(notes, "durable transcript: "+substrate.TruncateAtDropped(terr.Error(), noteBudget))
			} else if omitted {
				// The helper records an EMPTY transcript for an over-cap
				// conversation (the messages are dropped, never truncated), so its
				// id names nothing a continuation could reseed. Do not advertise a
				// route to it: report honestly that nothing was kept.
				transcriptOmitted = true
			} else {
				transcriptID = tid
			}
		}
		// yaah-atn: a report dispatch registers no proposal, so a scratch
		// that does not come down has no record to be recovered through
		// later. Report it in the result — the same channel provErr uses —
		// instead of a log line the orchestrator never sees.
		if note := teardownReportScratch(ctx, rt, wt, func() (bool, error) {
			scope, gok := mgr.Get(scopeID)
			if !gok {
				return false, nil
			}
			return true, parent.Discard(scope)
		}); note != "" {
			notes = append(notes, note)
			warnings = append(warnings, note)
		}
		caveat := strings.Join(notes, "\n\n")
		if bodyErr != nil {
			// Carry the caveat out of band: the body is model output that may
			// legitimately contain "note: " lines, so re-parsing the result to
			// find the caveat would misattribute one of them. The caller folds
			// both halves back together with the right bounds.
			return retainedRunResult{Report: result, Warnings: warnings, TranscriptID: transcriptID, TranscriptOmitted: transcriptOmitted, StopReason: env.StopReason}, &RetainedRunError{cause: bodyErr, note: caveat}
		}
		// A continuation that produced its report has spent its source transcript
		// (yaah-szyp), so a second continue_from of the same id is refused rather
		// than replaying the same conversation. In-process only: the mark is not
		// durable, which is what increment 2 exists to change.
		if subParams.ContinueFrom != "" {
			rt.Proposals.consumeTranscript(subParams.ContinueFrom)
		}
		return retainedRunResult{Report: retainedNote(result, caveat), Warnings: warnings, StopReason: env.StopReason}, nil
	}

	// Scrub the confinement scratch before sealing: the env redirect keeps the
	// body's housekeeping writes (HOME/TMPDIR/caches) inside the worktree, and
	// the scrub keeps them out of the proposal's delta.
	ScrubConfinementScratch(wt)

	// Record the review proposal before sealing: the child is still active and
	// the fork baseline is still addressable. A failure here is a caveat, not
	// a reason to discard reviewable work; the seal and settlement still run.
	reviewProposal, reviewFactID, reviewErr := recordRetainedReview(ctx, mgr, scopeID)

	// The body failure note is computed before the seal because it is part of
	// the durable proposal metadata a restart rehydrates.
	bodyFailure := ""
	if bodyErr != nil {
		// The run stopped early (timeout, halt, provider error) but its partial
		// work was still sealed. Say why in the envelope so the orchestrator
		// does not read a truncated result as a finished one.
		source := classifyRetainedBodyFailure(bodyErr, timeout, runErr, parentErr, budgetGoverns)
		bodyFailure = retainedBodyFailure(bodyErr, sp.Role, timeout, source)
	}

	// Seal even after a body error: the partial work is reviewable. A seal
	// failure is surfaced, never dropped. The conversation and the proposal
	// state ride in the sealed output, so no sidecar is written.
	//
	// The citation is resolved here, from the jail the runner reported for this
	// body: a jailed run cites jail/refuse, an advisory run advisory/enforce, and
	// a run that reported no confinement at all cites the declaration the config
	// makes (see worktreeContainment). Compiling it can only fail on values the
	// gate above already accepted, so a failure here is still surfaced rather
	// than sealed away.
	planDigest, digestErr := resolveWorktreePlanDigest(rt, subParams.Role, &confinement)
	if digestErr != nil {
		// The body ran: this is sealing work, so it is never a preflight
		// failure however transient its cause looks (yaah-dgkh review).
		return retainedRunResult{Stage: RetainedStageSeal}, fmt.Errorf("delegate: %w", digestErr)
	}
	// The conversation must be durable BEFORE sealing: a failed seal keeps
	// the artifact and its transcript, so a host can reseed the work.
	transcriptID, omitted, terr := persistProposalTranscript(base, mgr, id, scopeID, transcript)
	if terr != nil {
		// The conversation is a hard guarantee: without a transcript fact a
		// failed seal could not be reseeded. Do not seal; clean up the review
		// pair and the world so nothing is stranded for the reaper.
		var failureNotes []string
		failureNotes = append(failureNotes, "durable transcript: "+terr.Error())
		if derr := recordFailedReviewDecision(ctx, mgr, reviewProposal, reviewFactID, terr); derr != nil {
			failureNotes = append(failureNotes, "review decision: "+derr.Error())
		}
		if scope, gok := mgr.Get(scopeID); gok {
			if derr := parent.Discard(scope); derr != nil {
				failureNotes = append(failureNotes, "scope discard: "+derr.Error())
			}
		} else {
			rt.EndDispatchScope(scopeID)
		}
		env.Status = "error"
		env.Error = trimResult(strings.Join(failureNotes, "; "))
		return retainedRunResult{Proposal: &env}, nil
	}
	// The durable copy gets the only bound this path applies (see
	// maxDurableReportBytes): everything downstream — the seal metadata, the
	// in-session proposal, the envelope head and its total — sees the capped
	// text, so paging always matches what was sealed.
	result = capDurableReport(result)
	seal := mgr.Seal
	if rt.sealOutput != nil {
		seal = rt.sealOutput
	}
	sealOpts, metaErr := proposalSealOptions(retainedProposalMeta{
		ID:            id,
		SessionID:     rt.SessionID,
		ParentScopeID: rt.RootScopeID,
		WorkUnitID:    rt.WorkUnitID,
		RepoPath:      rt.RepoPath,
		// The report is sealed VERBATIM, never the envelope's head: this is the
		// durable copy `proposal show` pages, so a bound here would be the loss
		// the envelope's head-and-route exists to avoid (yaah-okcl).
		Result:            result,
		RunErr:            bodyFailure,
		StopReason:        env.StopReason,
		Params:            subParams,
		TimeoutMS:         timeout.Milliseconds(),
		TranscriptOmitted: omitted,
		// The declaration this proposal's settlement will cite. It rides in
		// the seal's metadata because that is this lane's durable seal record:
		// a worktree proposal has no manifest and no seal fact (its review
		// evidence is the runtime merge-proposal pair), so the sealed output's
		// metadata is where a restarted process finds the digest.
		AuthorityPlanDigest: planDigest,
		// The RESOLVED basis — the state this delta is measured against — not
		// the request parameters. The seal metadata is where a restarted
		// process reads it, so it must name what was used rather than what was
		// asked for (yaah-witj increment A).
		Basis: forkSeed.resolvedBasisRecord(),
	}, transcriptID)
	if forkSeed.source != nil {
		sealOpts.DerivedFrom = forkSeed.source.ID()
	}
	// The seal stages the worktree (`git add -A` into a scratch index), so
	// the harness bookkeeping paths must be excluded before it runs — outside
	// the dispatch budget, which the body has already spent — and fail-closed:
	// staging without the exclusion sweeps a seeded .yaah-scratch into the
	// sealed diff (yaah-2sxa). The transcript is already durable above, so a
	// refused seal loses nothing a re-run cannot redo.
	var output *goatherd.RetainedOutput
	var sealErr error
	if err := ensureWorktreeScratchExcluded(context.WithoutCancel(ctx), wt); err != nil {
		sealErr = fmt.Errorf("exclude harness scratch in worktree %s: %w", wt, err)
	} else {
		output, sealErr = seal(ctx, scopeID, sealOpts)
	}
	var notes []string
	if reviewErr != nil {
		notes = append(notes, "review proposal: "+reviewErr.Error())
	}
	if metaErr != nil {
		notes = append(notes, "durable proposal state: "+metaErr.Error())
	}
	if bodyFailure != "" {
		notes = append(notes, bodyFailure)
	}
	if provErr != nil {
		notes = append(notes, provErr.Error())
	}
	if sealErr != nil {
		notes = append(notes, "seal: "+sealErr.Error())
	}
	if len(notes) > 0 {
		// Same bound as the result: a provider error can carry a trace profile
		// or a long provider message, and the envelope must stay reviewable.
		env.Error = trimResult(strings.Join(notes, "; "))
	}

	if output == nil {
		// Close the review pair so the proposal fact is not an orphan.
		if derr := recordFailedReviewDecision(ctx, mgr, reviewProposal, reviewFactID, sealErr); derr != nil {
			notes = append(notes, "review decision: "+derr.Error())
		}
		var sealErrTyped *goatherd.SealError
		recoverable := errors.As(sealErr, &sealErrTyped) && sealErrTyped.ArtifactID != "" && sealErrTyped.Handle != nil
		if recoverable {
			// The runtime kept the worktree and the transcript behind a
			// durable artifact. Expose it as a failed-seal proposal instead
			// of destroying the world.
			markSealFailedEnvelope(&env, sealErrTyped.Handle)
			if derr := registerFailedSealProposal(sealErrTyped.Handle, mgr, rt); derr != nil {
				notes = append(notes, "failed-seal proposal: "+derr.Error())
			}
		} else {
			// No durable handle: discard the isolated scope as before.
			if scope, gok := mgr.Get(scopeID); gok {
				if derr := parent.Discard(scope); derr != nil {
					notes = append(notes, "scope discard: "+derr.Error())
				}
			} else {
				rt.EndDispatchScope(scopeID)
			}
			env.Status = "error"
		}
		// The envelope carries the head; the sealed metadata (when the runtime
		// kept a recoverable artifact) carries the whole report, which is what
		// the route below pages. An UNRECOVERABLE seal failure registered no
		// proposal, so the marker must not name a proposal show route that
		// cannot serve it (PR #419 review finding 2).
		pagingID := env.ProposalID
		if !recoverable {
			pagingID = ""
		}
		env.setReport(result, retrieveProposalReport(pagingID))
		if len(notes) > 0 {
			env.Error = trimResult(strings.Join(notes, "; "))
		}
		return retainedRunResult{Proposal: &env, FullReport: result}, nil
	}

	proposal := &retainedProposal{
		id:             id,
		scopeID:        scopeID,
		workdir:        wt,
		output:         output,
		result:         result,
		runErr:         bodyFailure,
		parentID:       rt.RootScopeID,
		mgr:            mgr,
		repoPath:       rt.RepoPath,
		workUnitID:     rt.WorkUnitID,
		reviewProposal: reviewProposal,
		reviewFactID:   reviewFactID,
		transcript:     transcript,
		params:         subParams,
		timeout:        timeout,
		stopReason:     env.StopReason,
		// The declaration the seal cited, carried into settlement so the
		// worktree settle fact names the plan this world enforced rather than
		// re-deriving it from config that may have moved since.
		authorityPlanDigest: planDigest,
		basisRef:            forkSeed.ref,
	}
	rt.Proposals.add(proposal)
	rt.Proposals.recordSealConflictFacts(ctx, proposal)
	env.markSelectableByConstruction(proposal)

	env.Status = "proposal"
	env.setReport(result, retrieveProposalReport(id))
	env.setDiff(output.Diff(), retrieveProposalDiff(id))
	env.Files = changesPaths(output.Changes())
	env.setBasis(proposal.dispatchBasisRecord())
	return retainedRunResult{Proposal: &env, FullReport: result}, nil
}

// threadSeed is a resolved source proposal plus the two states a threaded
// fork needs. seed populates the child worktree; baseline is the source
// output's recorded basis, so the new proposal's delta is cumulative
// (source work + this run's edits) against the same basis the source used.
// Keeping the baseline frozen on the source output is what stops host drift
// between the original dispatch and the continuation from leaking phantom
// deletions/reversions into the envelope.
type threadSeed struct {
	source     *goatherd.RetainedOutput
	failedSeal *goatherd.FailedSeal
	seed       kerneltrace.WorkspaceState
	baseline   kerneltrace.WorkspaceState
	messages   []types.Message
	// ref is the caller's own spelling of the ref this seed's basis was
	// resolved from — set when the dispatch named one with base_ref, or
	// inherited from a source proposal that did. It rides beside the states so
	// the basis record every consumer of this seed stamps can name the request
	// that produced the basis, not just the commit it resolved to (see
	// proposalBasisRecord.Ref).
	ref string
}

// resolveThreadSeed resolves a source proposal for retained-result threading:
// its sealed workspace state, its recorded basis, and — for conversation mode
// — its captured messages. It refuses a container source (its world ended at
// seal) and a cross-role conversation seed (the source's system prompt would
// leak into the new role's loop).
func resolveThreadSeed(rt RetainedRuntime, sourceID, seedMode, newRole string) (threadSeed, error) {
	if rt.Proposals == nil {
		return threadSeed{}, fmt.Errorf("seed_from needs a proposal registry")
	}
	src, err := rt.Proposals.get(sourceID)
	if err != nil {
		return threadSeed{}, fmt.Errorf("seed_from: %w", err)
	}
	if src.delta != nil {
		return threadSeed{}, fmt.Errorf("seed_from %s is a container proposal; threading is worktree-lane only", sourceID)
	}
	if src.output == nil {
		return threadSeed{}, fmt.Errorf("seed_from %s has no sealed output", sourceID)
	}
	ts := threadSeed{
		source: src.output,
		seed:   src.output.Workspace(),
	}
	// The recorded basis is copied verbatim and LEFT ZERO when the source
	// recorded none. threadSeed.resolvedBaseline is the one place that decides
	// what a missing basis means (fall back to the seed: incremental, never
	// host-time), and pre-applying that fallback here would be a second
	// statement of the same invariant, free to drift from the one the fork and
	// every reported basis actually use (yaah-9m0c, yaah-witj increment A1).
	if baseline := src.output.Baseline(); baseline.Backend != "" {
		ts.baseline = baseline
	}
	// The basis's provenance travels with the basis: a source seeded at a named
	// ref yields a continuation (or a seed_from dispatch) measured against that
	// ref's commit, and an envelope naming the commit without the ref reads as
	// drift exactly as the original's would (see proposalBasisRecord.Ref).
	if rec := src.dispatchBasisRecord(); rec != nil {
		ts.ref = rec.Ref
	}
	switch seedMode {
	case "", jobs.SeedModeWorkspace:
		return ts, nil
	case jobs.SeedModeConversation:
		if src.params.Role != newRole {
			return threadSeed{}, fmt.Errorf("seed_mode conversation is same-role only (%s != %s); use seed_mode workspace", src.params.Role, newRole)
		}
		if len(src.transcript) == 0 {
			// Never silently degrade to workspace-only: the caller asked for
			// context and would otherwise assume it got some. The transcript
			// may be absent because it was never captured or because it was
			// omitted over the durable size bound.
			return threadSeed{}, fmt.Errorf("seed_mode conversation needs the source's captured conversation, but it is empty (never captured or omitted over the size bound); use seed_mode workspace")
		}
		ts.messages = src.transcript
		return ts, nil
	default:
		return threadSeed{}, fmt.Errorf("seed_mode %q must be %q or %q", seedMode, jobs.SeedModeWorkspace, jobs.SeedModeConversation)
	}
}

// retainedStopReason classifies why a worktree run ended for the envelope's
// stop_reason field. The runner's typed stop wins over the error shape: a
// turn-budget end returns a nil error, and a supervisor halt can surface as a
// bare cancellation.
func retainedStopReason(stop *jobs.SubAgentStop, bodyErr error, source retainedFailureSource) string {
	if stop != nil {
		switch {
		case stop.HaltedBySupervisor:
			return "halted"
		case stop.IterationBudgetExhausted:
			return "iteration_budget"
		case stop.TurnBudgetExhausted:
			return "turn_budget"
		}
	}
	// A terminal error wins over the last finish reason: LastFinishReason is
	// only overwritten by a successful model call, so a stale "length" from an
	// earlier turn must not mask a later timeout/cancel/provider error.
	if bodyErr != nil {
		if errors.Is(bodyErr, context.Canceled) {
			return "canceled"
		}
		if errors.Is(bodyErr, context.DeadlineExceeded) {
			// Only the role/global budget or the parent deadline is a "timeout".
			// A provider-internal deadline while the dispatch was live is a
			// provider error, matching the error text classifyRetainedBodyFailure
			// produces.
			switch source {
			case retainedFailureBudget, retainedFailureParent:
				return "timeout"
			default:
				return "provider_error"
			}
		}
		return "provider_error"
	}
	// No terminal error: the runner's typed stop decides, through the one
	// mapping the whole dispatch boundary shares — a provider that truncated
	// the successful final answer (max_tokens), a budget flag, a halt.
	return stopReasonFromStop(stop)
}

// withWorkspaceNotice prepends the live workspace root to a re-run prompt.
// Seeded conversations carry the prior run's absolute paths and the model
// echoes them; stating the current root (and that prior paths are refused) is
// the cheap mitigation for the one-turn containment refusal.
func withWorkspaceNotice(workdir, prompt string) string {
	if strings.TrimSpace(workdir) == "" {
		return prompt
	}
	return fmt.Sprintf("WORKSPACE: your workspace root is %s. Prior-run absolute paths are refused; use paths relative to this root.\n\n%s", workdir, prompt)
}

// ContinueRetainedRun re-runs an open worktree proposal with extraTurns more
// turns, seeded from its captured conversation and its sealed workspace state,
// and seals the result as a new proposal. When consumeOriginal is set the
// original is discarded so settlement stays consume-once ("continue"); when
// clear the original stays settle-able and the new proposal is a branch
// ("fork"). Container-lane proposals are refused: their world ended at seal.
//
// The continuation's world is a fresh clone seeded with Apply(sealed state) —
// the same "fork = Create + Apply" recipe provisionRetainedBranch already uses
// — so each proposal owns its own world and is cleaned up when it settles.
func ContinueRetainedRun(ctx context.Context, rt RetainedRuntime, id string, extraTurns int, prompt string, consumeOriginal bool) (string, error) {
	if rt.Runner == nil {
		return "", fmt.Errorf("delegate: sub-agent runner not configured")
	}
	mgr := rt.ScopeManager
	if mgr == nil {
		return "", fmt.Errorf("delegate: retained mode needs the goatherd scope manager (trace store unavailable)")
	}
	if rt.Proposals == nil {
		return "", fmt.Errorf("delegate: retained mode needs a proposal registry — runner.NewDelegateTool creates one per session")
	}
	parent, ok := mgr.Get(rt.RootScopeID)
	if !ok {
		return "", fmt.Errorf("delegate: root scope %s not found", rt.RootScopeID)
	}
	p, err := rt.Proposals.get(id)
	if err != nil {
		return "", err
	}
	if p.delta != nil {
		return "", fmt.Errorf("proposal %s: continue/fork is worktree-lane only; a container proposal's world ended at seal", id)
	}
	if p.output == nil && p.failedSeal == nil {
		return "", fmt.Errorf("proposal %s has no sealed output or failed-seal artifact to continue", id)
	}
	// One policy for an out-of-range extra_turns: REFUSE, never clamp. The tool
	// gate refuses it too, so this is only reachable by a direct caller — and a
	// silent clamp here would be a second, quieter policy that hands the caller a
	// continuation with fewer turns than it asked for and no way to tell.
	if extraTurns <= 0 {
		return "", fmt.Errorf("proposal %s: extra_turns must be positive", id)
	}
	if extraTurns > maxContinueTurns {
		return "", fmt.Errorf("proposal %s: extra_turns must be between 1 and %d; got %d (out-of-range values are refused, not clamped)", id, maxContinueTurns, extraTurns)
	}
	if len(p.transcript) == 0 {
		return "", fmt.Errorf("proposal %s has no captured conversation to continue from", id)
	}

	// One continue/fork per proposal at a time: without this, two concurrent
	// calls both seed from the same sealed output and both register a
	// continuation before either discards the original. The same reservation
	// also keeps a settlement of this proposal from consuming the sealed output
	// underneath the continuation (yaah-km2s).
	if !rt.Proposals.claimContinue(id) {
		holder, _ := rt.Proposals.reservationHolder(id)
		return "", inFlightRefusal(id, holder)
	}
	defer rt.Proposals.releaseContinue(id)

	// Seed the continuation's world from the original's sealed state and
	// conversation, not the parent's current state, so it resumes exactly
	// where the original stopped and its delta shares the source's basis.
	var seed threadSeed
	if p.failedSeal != nil {
		// A failed seal has no output; its runtime artifact carries the same
		// workspace, baseline and verified transcript a sealed output would.
		// The basis's provenance comes from the artifact's record, since
		// resolveThreadSeed (the branch below) is not on this path and the
		// request fields on sp are cleared a few lines down.
		seed = threadSeed{
			failedSeal: p.failedSeal,
			seed:       p.failedSeal.Workspace,
			baseline:   p.failedSeal.Baseline,
			messages:   p.transcript,
		}
		if rec := p.dispatchBasisRecord(); rec != nil {
			seed.ref = rec.Ref
		}
		// The artifact's baseline is recorded as it stands, zero included. The
		// fork resolves a missing one to the artifact's own workspace
		// (failedSealForkHandle → resolvedBaseline), so a seeded continuation is
		// never measured against the parent's live tree.
	} else {
		var serr error
		seed, serr = resolveThreadSeed(rt, id, jobs.SeedModeConversation, p.params.Role)
		if serr != nil {
			return "", serr
		}
	}

	// The continuation is a worktree world of its own, so its declaration is the
	// same one the original cited — gated before the new worktree exists, so an
	// uncompilable declaration refuses the continuation rather than sealing a
	// proposal that names no authority. The citation itself is resolved after the
	// run, from the confinement this body established (see the seal below); with
	// no run yet there is nothing to establish, so the gate validates the
	// declared posture.
	if _, derr := compileWorktreePlan(rt, p.params.Role, nil); derr != nil {
		return "", fmt.Errorf("continue: %w", derr)
	}

	newID := fmt.Sprintf("proposal:%d:%d", time.Now().UnixNano(), proposalSeq.Add(1))
	wt := retainedWorktreePath(rt, newID)
	rt.BeginDispatchScope(newID)
	defer rt.EndDispatchScope(newID)

	scopeID, provErr := provisionRetainedBranch(ctx, rt, newID, wt, seed)
	if scopeID == "" {
		return "", fmt.Errorf("continue: %w", provErr)
	}
	recordWorldFact(ctx, mgr, scopeID, subagent.WorldResolution{Resolved: subagent.WorldWorktree})

	sp := p.params
	sp.Workdir = wt
	// A continuation seeds from the original itself, not from whatever that
	// proposal was originally threaded from; clear the thread fields so a
	// continuation of a threaded proposal cannot re-resolve an older source.
	// BaseRef is cleared for the same reason (yaah-witj increment B): a ref
	// name here would be resolved AGAIN, against a repository that may have
	// moved, and the seed would come from a different commit than the basis
	// this continuation is measured against. The basis — and the spelling it
	// reports — comes from the source's recorded basis (seed.ref), never from
	// re-reading the name.
	sp.SeedFrom = ""
	sp.SeedMode = ""
	sp.BaseRef = ""
	sp.SeedMessages = seed.messages
	sp.MaxToolTurns = extraTurns
	if strings.TrimSpace(prompt) == "" {
		prompt = fmt.Sprintf("SUPERVISOR: continue the task for up to %d more turns, then produce your complete final report.", extraTurns)
	}
	prompt = withWorkspaceNotice(wt, prompt)

	budgetDeadline := time.Now().Add(p.timeout)
	parentDeadline, parentHasDeadline := ctx.Deadline()
	budgetGoverns := p.timeout > 0 && (!parentHasDeadline || parentDeadline.After(budgetDeadline))

	var transcript []types.Message
	var stop jobs.SubAgentStop
	// The confinement sink: the runner reports the jail this body actually ran
	// under, and the seal below cites it.
	var confinement jobs.SubAgentConfinement
	// The continuation's own guard refusals (yaah-938), carried into the
	// envelope below like the original run's, and the supervision interventions
	// it was subject to (yaah-vaxv).
	var denials []jobs.SubAgentDenial
	var interventions []jobs.SubAgentIntervention
	runCtx := jobs.WithSubAgentTranscript(ctx, &transcript)
	runCtx = jobs.WithSubAgentStop(runCtx, &stop)
	runCtx = jobs.WithSubAgentConfinement(runCtx, &confinement)
	runCtx = jobs.WithSubAgentDenials(runCtx, &denials)
	runCtx = jobs.WithSubAgentInterventions(runCtx, &interventions)
	var cancel context.CancelFunc
	if p.timeout > 0 {
		runCtx, cancel = context.WithTimeout(runCtx, p.timeout)
	}
	NotifySubAgentReady(runCtx)
	result, bodyErr := runRetainedBody(runCtx, rt, prompt, sp)
	runErr := runCtx.Err()
	parentErr := ctx.Err()
	if cancel != nil {
		cancel()
	}
	stopReason := retainedStopReason(&stop, bodyErr, classifyRetainedBodyFailure(bodyErr, p.timeout, runErr, parentErr, budgetGoverns))

	ScrubConfinementScratch(wt)
	reviewProposal, reviewFactID, reviewErr := recordRetainedReview(ctx, mgr, scopeID)

	bodyFailure := ""
	if bodyErr != nil {
		source := classifyRetainedBodyFailure(bodyErr, p.timeout, runErr, parentErr, budgetGoverns)
		bodyFailure = retainedBodyFailure(bodyErr, sp.Role, p.timeout, source)
	}
	transcriptID, omitted, terr := persistProposalTranscript(ctx, mgr, newID, scopeID, transcript)
	if terr != nil {
		var failureNotes []string
		failureNotes = append(failureNotes, "durable transcript: "+terr.Error())
		if derr := recordFailedReviewDecision(ctx, mgr, reviewProposal, reviewFactID, terr); derr != nil {
			failureNotes = append(failureNotes, "review decision: "+derr.Error())
		}
		if scope, gok := mgr.Get(scopeID); gok {
			if derr := parent.Discard(scope); derr != nil {
				failureNotes = append(failureNotes, "scope discard: "+derr.Error())
			}
		} else {
			rt.EndDispatchScope(scopeID)
		}
		env := proposalEnvelope{
			ProposalID: newID,
			Status:     "error",
			Error:      trimResult(strings.Join(failureNotes, "; ")),
			Next:       proposalVerbs(),
			World:      string(subagent.WorldWorktree),
		}
		// The fork already happened, so name the basis it was measured against
		// even on this failure: an error envelope is still a statement about
		// this continuation (yaah-witj increment A).
		env.setBasis(seed.resolvedBasisRecord())
		return marshalProposalEnvelope(env), nil
	}
	seal := mgr.Seal
	if rt.sealOutput != nil {
		seal = rt.sealOutput
	}
	// The continuation's own declaration citation: a fork is a new world, so the
	// sealed metadata carries the digest its settlement will record rather than
	// inheriting the source proposal's. It is read from the jail this body
	// established — the same rule the original seal used (see
	// worktreeContainment).
	planDigest, derr := resolveWorktreePlanDigest(rt, p.params.Role, &confinement)
	if derr != nil {
		return "", fmt.Errorf("continue: %w", derr)
	}
	// The durable copy gets the only bound this path applies (see
	// maxDurableReportBytes), same as the first-run seal.
	result = capDurableReport(result)
	sealOpts, metaErr := proposalSealOptions(retainedProposalMeta{
		ID:                  newID,
		SessionID:           rt.SessionID,
		ParentScopeID:       rt.RootScopeID,
		WorkUnitID:          rt.WorkUnitID,
		RepoPath:            rt.RepoPath,
		Result:              result, // verbatim: the durable copy `proposal show` pages
		RunErr:              bodyFailure,
		StopReason:          stopReason,
		Params:              p.params,
		TimeoutMS:           p.timeout.Milliseconds(),
		TranscriptOmitted:   omitted,
		AuthorityPlanDigest: planDigest,
		// The continuation's resolved basis: the state its cumulative delta is
		// measured against, which is the source's recorded basis rather than the
		// parent's current workspace (yaah-9m0c, yaah-witj increment A).
		Basis: seed.resolvedBasisRecord(),
	}, transcriptID)
	// Native lineage: a continuation derives from its source; consuming a
	// sealed source also supersedes it. A failed-seal recovery derives from
	// the artifact (the runtime fork already records that edge) and has no
	// sealed fact to supersede.
	if seed.failedSeal != nil {
		sealOpts.DerivedFrom = seed.failedSeal.ArtifactID
	} else {
		sealOpts.DerivedFrom = seed.source.ID()
		if consumeOriginal {
			sealOpts.Supersedes = seed.source.ID()
		}
	}
	// Same rule as the first-run seal: the worktree is staged at seal time,
	// so the scratch exclusion must hold first, fail-closed, outside the
	// dispatch budget (yaah-2sxa).
	var output *goatherd.RetainedOutput
	var sealErr error
	if err := ensureWorktreeScratchExcluded(context.WithoutCancel(ctx), wt); err != nil {
		sealErr = fmt.Errorf("exclude harness scratch in worktree %s: %w", wt, err)
	} else {
		output, sealErr = seal(ctx, scopeID, sealOpts)
	}

	var notes []string
	if reviewErr != nil {
		notes = append(notes, "review proposal: "+reviewErr.Error())
	}
	if metaErr != nil {
		notes = append(notes, "durable proposal state: "+metaErr.Error())
	}
	if bodyFailure != "" {
		notes = append(notes, bodyFailure)
	}
	if provErr != nil {
		notes = append(notes, provErr.Error())
	}
	if sealErr != nil {
		notes = append(notes, "seal: "+sealErr.Error())
	}

	env := proposalEnvelope{
		ProposalID: newID,
		Next:       proposalVerbs(),
		World:      string(subagent.WorldWorktree),
		StopReason: stopReason,
	}
	env.setBasis(seed.resolvedBasisRecord())
	// The same refusals channel the original run's do (yaah-938): a continuation
	// is a dispatch of its own, and its envelope is what the orchestrator reads.
	// The interventions made on it follow the same route (yaah-vaxv).
	addRunWarnings(&env, denials, interventions)
	if output == nil {
		if derr := recordFailedReviewDecision(ctx, mgr, reviewProposal, reviewFactID, sealErr); derr != nil {
			notes = append(notes, "review decision: "+derr.Error())
		}
		var sealErrTyped *goatherd.SealError
		recoverable := errors.As(sealErr, &sealErrTyped) && sealErrTyped.ArtifactID != "" && sealErrTyped.Handle != nil
		if recoverable {
			markSealFailedEnvelope(&env, sealErrTyped.Handle)
			if derr := registerFailedSealProposal(sealErrTyped.Handle, mgr, rt); derr != nil {
				notes = append(notes, "failed-seal proposal: "+derr.Error())
			}
		} else {
			if scope, gok := mgr.Get(scopeID); gok {
				if derr := parent.Discard(scope); derr != nil {
					notes = append(notes, "scope discard: "+derr.Error())
				}
			} else {
				rt.EndDispatchScope(scopeID)
			}
			env.Status = "error"
		}
		// An UNRECOVERABLE seal failure registered no proposal: the marker must
		// not name a proposal show route that cannot serve it (PR #419 review
		// finding 2).
		pagingID := env.ProposalID
		if !recoverable {
			pagingID = ""
		}
		env.setReport(result, retrieveProposalReport(pagingID))
		if len(notes) > 0 {
			env.Error = trimResult(strings.Join(notes, "; "))
		}
		return marshalProposalEnvelope(env), nil
	}

	cont := &retainedProposal{
		id:             newID,
		scopeID:        scopeID,
		workdir:        wt,
		output:         output,
		result:         result,
		runErr:         bodyFailure,
		parentID:       rt.RootScopeID,
		mgr:            mgr,
		repoPath:       rt.RepoPath,
		workUnitID:     rt.WorkUnitID,
		reviewProposal: reviewProposal,
		reviewFactID:   reviewFactID,
		transcript:     transcript,
		params:         p.params,
		timeout:        p.timeout,
		stopReason:     stopReason,
		// Same citation as the seal: settlement records the declaration the
		// continuation's world enforced.
		authorityPlanDigest: planDigest,
		basisRef:            seed.ref,
	}
	rt.Proposals.add(cont)
	rt.Proposals.recordSealConflictFacts(ctx, cont)
	env.markSelectableByConstruction(cont)

	if consumeOriginal {
		env.Notes = "continued from " + id
	} else {
		env.Notes = "fork of " + id
	}
	// Flag a byte-identical continuation: the sub-agent changed nothing this
	// turn, which is legitimate but worth stating in the envelope. Only a
	// successful run gets the note — a failed one may be identical for the
	// wrong reason.
	if bodyErr == nil && p.output != nil {
		if srcDigest, derr := p.output.Workspace().Digest(); derr == nil {
			if outDigest, oerr := output.Workspace().Digest(); oerr == nil && outDigest == srcDigest {
				env.Notes += " (no delta vs parent)"
			}
		}
	}
	if consumeOriginal {
		// The discard runs UNDER the continue's reservation (settleClaimed):
		// releasing the claim first would let a second continue seed from the
		// still-unconsumed source before this discard lands (Robin #653 r2).
		// The deferred releaseContinue frees it once the source is consumed.
		if p.failedSeal != nil {
			if derr := clearFailedSealArtifact(ctx, mgr, rt.Proposals, p); derr != nil {
				notes = append(notes, "failed-seal artifact "+id+" could not be discarded: "+derr.Error())
				env.Notes += " (artifact could not be discarded)"
			} else {
				env.Notes += " (failed-seal artifact discarded)"
			}
		} else if _, derr := rt.Proposals.settleClaimed(ctx, p, "discard"); derr != nil {
			notes = append(notes, "original proposal "+id+" could not be discarded: "+derr.Error())
			env.Notes += " (original could not be discarded)"
		} else {
			env.Notes += " (original discarded)"
		}
	}
	if len(notes) > 0 {
		env.Error = trimResult(strings.Join(notes, "; "))
	}

	env.Status = "proposal"
	env.setReport(result, retrieveProposalReport(newID))
	env.setDiff(output.Diff(), retrieveProposalDiff(newID))
	env.Files = changesPaths(output.Changes())
	env.setBasis(cont.dispatchBasisRecord())
	return marshalProposalEnvelope(env), nil
}

// resolveDispatchWorld applies the dispatch-world ladder
// (docs/goatherd-parity.md) to one dispatch. It is pure over the runtime's
// config and this host's capabilities: it provisions nothing, so a refusal
// costs a failed call rather than a stranded world.
func resolveDispatchWorld(rt RetainedRuntime, role string, report bool) (subagent.WorldResolution, error) {
	requested := strings.TrimSpace(rt.World)
	if rt.WorldForRole != nil {
		if w := strings.TrimSpace(rt.WorldForRole(role)); w != "" {
			requested = w
		}
	}

	lane := "proposal"
	if report {
		lane = "report"
	}

	// A host-session container proposal settles onto the host git tree. A
	// container-session proposal settles into the session container; its
	// manifest is session-lifetime (see the session-target decision in
	// docs/goatherd-parity.md). Both lanes get a sibling world when the setup
	// is wired.
	containerSession := rt.DispatchWorlds != nil && rt.DispatchWorlds.SessionSandbox != nil

	// The availability record — the reason strings, the retain rule, and the
	// jail capability — comes from internal/worldinfo, so a dispatch resolves
	// against exactly the record every display surface and doctor describe.
	// Only the wiring facts are this file's business: a per-dispatch container
	// is created only where the session wired the setup, i.e. on a Linux host
	// with workspace.containerd.image on session or dispatch config.
	av := worldinfo.AvailabilityFor(worldinfo.ContainerSetup{
		Offered: rt.ContainerWorlds,
		Retains: rt.DispatchWorlds != nil,
		Session: containerSession,
	}, worldinfo.JailAvailable())

	grants := dispatchGrants(rt, role)
	res, err := subagent.ResolveWorld(subagent.WorldRequest{
		Requested:         requested,
		Lane:              lane,
		Retained:          !report,
		Containment:       rt.Containment,
		Network:           rt.Network,
		RestrictiveGrants: len(grants) > 0,
	}, av)
	if err != nil {
		return res, err
	}
	if rt.WorkUnitID != "" && strings.EqualFold(fmt.Sprint(res.Resolved), "container") {
		return res, fmt.Errorf("container world is not available with work unit %s: its source is a linked worktree", rt.WorkUnitID)
	}
	return res, nil
}

// recordDispatchWorld publishes the resolved world to the run context so the
// start/end notifier reports the same world the dispatch actually got. The
// write happens before the child body starts and before the runner fires the
// start notifier, so a live view never sees an unresolved dispatch.
func recordDispatchWorld(ctx context.Context, res subagent.WorldResolution) {
	WriteSubAgentWorld(ctx, SubAgentWorld{
		Resolved: string(res.Resolved),
		Degraded: res.Degraded,
		Reason:   res.Reason,
	})
}

// recordWorldFact appends the resolved world to the dispatch's scope, so a
// degraded dispatch is legible in the trace after the fact — the same channel
// confinement uses. A failure to record is advisory: the run already happened.
func recordWorldFact(ctx context.Context, mgr *goatherd.ScopeManager, scopeID string, res subagent.WorldResolution) {
	if mgr == nil || scopeID == "" {
		return
	}
	scope, ok := mgr.Get(scopeID)
	if !ok {
		return
	}
	if _, err := scope.AppendFact(ctx, "yaah.subagent.world.v1", "world", worldFactPayload(res)); err != nil {
		slog.Debug("world fact: append failed", "scope", scope.ID(), "err", err)
	}
}

// worldFactPayload is the recorded shape of a dispatch-world resolution. Kept
// separate so the ledger and a test can pin the same key set.
func worldFactPayload(res subagent.WorldResolution) map[string]any {
	return map[string]any{
		"requested": string(res.Requested),
		"resolved":  string(res.Resolved),
		"degraded":  res.Degraded,
		"reason":    res.Reason,
	}
}

// retainedNote appends a caveat to a result instead of replacing it: the
// deliverable stays readable and the caveat travels in the channel the
// orchestrator actually reads (yaah-atn).
func retainedNote(result, note string) string {
	note = strings.TrimSpace(note)
	if note == "" {
		return result
	}
	if strings.TrimSpace(result) == "" {
		return "note: " + note
	}
	return result + "\n\nnote: " + note
}

// RetainedRunError is a report-lane body failure carrying the lane's caveat
// out of band. The caveat used to be appended to the result and parsed back out
// with a "note: " search, but the result is model output: a report that
// legitimately contains (or opens with) a "note: " line was cut there and the
// remainder re-labelled as the caveat. An error wrapper keeps the two apart.
//
// Error renders body failure plus caveat so a caller that only sees the error
// (the background lane delivers result and error separately) still keeps the
// caveat; Unwrap exposes the cause for errors.Is/As classification.
type RetainedRunError struct {
	cause error
	note  string
}

func (e *RetainedRunError) Error() string {
	if e.note == "" {
		return e.cause.Error()
	}
	return e.cause.Error() + "\n\nnote: " + e.note
}

func (e *RetainedRunError) Unwrap() error { return e.cause }

// Note budgets for the report lane: a provisioning error is head-capped at
// its call site (its reason is at the front), and a caveat folded into a
// delegate error is tail-capped by foldRetainedPartial (a teardown note ends
// with the worktree path it reports).
const noteBudget = 4096

// NoteBudget is the exported face of noteBudget for the tools layer.
const NoteBudget = noteBudget

// remainingAllowance shortens a phase's allowance to what is left of the
// caller's own deadline, so provisioning and the body share one absolute budget
// instead of each getting a fresh copy of it (yaah-dgkh review). A caller with
// no deadline keeps the allowance unchanged, and a spent budget yields a tiny
// positive allowance so the body fails as a deadline rather than running
// unbounded — a non-positive timeout means "no timeout" everywhere else here.
func remainingAllowance(ctx context.Context, allowance time.Duration) time.Duration {
	if allowance <= 0 {
		return allowance
	}
	dl, ok := ctx.Deadline()
	if !ok {
		return allowance
	}
	left := time.Until(dl)
	if left >= allowance {
		return allowance
	}
	if left <= 0 {
		return time.Nanosecond
	}
	return left
}

// foldRetainedPartial projects a failed operation's partial result into an
// error text. Both halves are bounded, because the loop delivers error text
// verbatim: the body keeps its head (the part that orients), the caveat
// keeps its tail (teardown notes end with the worktree path they report).
func foldRetainedPartial(body, note string) string {
	// TruncateAtDropped, not TruncateAt: the folded body's remainder is
	// discarded with no spool behind it, so the marker must say "dropped and
	// not stored" — the plain TruncationMarker means "bounded view, full text
	// still on disk" since yaah-vw1v and would promise a read that cannot
	// serve it.
	return retainedNote(substrate.TruncateAtDropped(body, substrate.ToolResultMaxBytes), keepTail(note, noteBudget))
}

// worktreeOnDisk reports whether a worktree directory still exists.
func worktreeOnDisk(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// teardownReportScratch tears a report dispatch's scratch down and describes
// what it could not remove. A report dispatch registers no proposal, so a
// worktree that does not come down has no record to be recovered through
// later — the caller receives a note instead (yaah-atn). discard reports
// (handled, err); handled=false means the scope was already gone.
func teardownReportScratch(ctx context.Context, rt RetainedRuntime, wt string, discard func() (bool, error)) string {
	handled, err := discard()
	if !handled {
		// The scope went away before we could discard it. A worktree still
		// registered with the repo can be destroyed directly; one that is not
		// registered has no owner left to remove it, so it must be reported.
		if !recovery.IsRegisteredWorktree(ctx, rt.RepoPath, wt) {
			if !worktreeOnDisk(wt) {
				return ""
			}
			return fmt.Sprintf("the report dispatch could not discard its isolated scope; it left the worktree at %s", wt)
		}
		err = goatherdgit.NewWorktreeSandbox(rt.RepoPath, wt).Destroy(context.WithoutCancel(ctx))
		if err == nil {
			return ""
		}
	}
	if err == nil {
		return ""
	}
	if worktreeOnDisk(wt) {
		return fmt.Sprintf("worktree teardown failed: %v; the worktree is still on disk at %s", err, wt)
	}
	return fmt.Sprintf("worktree teardown reported an error (%v) but the worktree at %s is gone", err, wt)
}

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

// strandedWorktreeError reports a worktree a settlement could not tear down
// because the scope that owned it is gone. It is NOT a settlement failure —
// the work already landed — but the residue must be named so the caller
// records the stranded path and the janitor's settled-worktree classes can
// reclaim it (yaah-8esy finding 1).
type strandedWorktreeError struct {
	path   string
	reason string
}

func (e *strandedWorktreeError) Error() string {
	return fmt.Sprintf("worktree at %s was not torn down: %s", e.path, e.reason)
}

// strandedWorkdir returns the recorded workdir when it still exists on disk,
// or "" when nothing is stranded (empty path, or already removed). The disk
// check keeps a repeat teardown idempotent: a scope whose worktree was already
// removed reports no residue. Only a CONFIRMED absence (fs.ErrNotExist) counts
// as removed; a permission or transient stat error must not be read as "gone"
// and silently skip the residue.
func strandedWorkdir(workdir string) string {
	if strings.TrimSpace(workdir) == "" {
		return ""
	}
	if _, err := os.Stat(workdir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}
		return workdir
	}
	return workdir
}

// teardownReleasedProposal discards the isolated child scope a released
// proposal owned, removing its worktree. It returns an error when teardown
// could not complete, in which case the worktree is left stranded: either the
// parent.Discard failed, or the scopes that owned the worktree are already
// gone and the worktree still stands on disk. The gone-scope case used to
// return nil, reporting success over on-disk residue — it now returns a
// stranded-worktree error naming the path so the caller records it and the
// janitor can reclaim it.
func teardownReleasedProposal(p *retainedProposal) error {
	if p.mgr == nil {
		return nil
	}
	parent, parentOK := p.mgr.Get(p.parentID)
	scope, scopeOK := p.mgr.Get(p.scopeID)
	if !parentOK || !scopeOK {
		// The scopes that owned this worktree are gone (a restart reaped the
		// child, or the parent root was discarded), so parent.Discard cannot
		// run. If the recorded worktree still stands, teardown did NOT
		// happen — report it rather than pretending success.
		if wt := strandedWorkdir(p.workdir); wt != "" {
			return &strandedWorktreeError{path: wt, reason: "the scope that owned it is gone"}
		}
		return nil
	}
	return parent.Discard(scope)
}

// exportReleasedDelta writes the sealed delta of a released proposal to a
// retention path next to its worktree, so release is honest about preserving
// the work before the worktree is torn down. It returns the path written.
func exportReleasedDelta(p *retainedProposal) (string, error) {
	if p.output == nil {
		return "", fmt.Errorf("no sealed output to export")
	}
	dir := filepath.Join(filepath.Dir(p.workdir), "releases")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, sanitizeRetainedID(p.id)+".release.patch")

	var b strings.Builder
	fmt.Fprintf(&b, "release record for proposal %s\n", p.id)
	if p.result != "" {
		fmt.Fprintf(&b, "\nresult:\n%s\n", p.result)
	}
	if files := changesPaths(p.output.Changes()); len(files) > 0 {
		fmt.Fprintf(&b, "\nfiles:\n%s\n", strings.Join(files, "\n"))
	}
	// The sealed output retains the diff, so a recovered proposal exports
	// the same review text it was sealed with.
	fmt.Fprintf(&b, "\ndiff:\n%s\n", p.reviewDiff())

	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return path, nil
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

// PendingScopeIDs lists the scope IDs of open proposals awaiting
// settlement. The scope reaper's live set includes them: an open proposal
// keeps its scope active on purpose, so the reaper must not treat it as
// an orphan (yaah-95ri.4).
func (r *ProposalRegistry) PendingScopeIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.byID))
	for _, p := range r.byID {
		ids = append(ids, p.scopeID)
	}
	return ids
}

// PendingProposalScopeIDs exposes the open proposals' scope IDs for the
// scope reaper's live set (yaah-95ri.4).
func (rt *RetainedRuntime) PendingProposalScopeIDs() []string {
	if rt.Proposals == nil {
		return nil
	}
	return rt.Proposals.PendingScopeIDs()
}

// inFlightScopes is the shared live set of container/worktree dispatch
// scopes currently between fork and teardown/seal. RetainedRuntime holds
// it behind a pointer so its pass-by-value copies share one set.
type inFlightScopes struct {
	mu  sync.Mutex
	ids map[string]struct{}
}

func newInFlightScopes() *inFlightScopes {
	return &inFlightScopes{ids: make(map[string]struct{})}
}

func (f *inFlightScopes) begin(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids[id] = struct{}{}
}

func (f *inFlightScopes) end(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.ids, id)
}

func (f *inFlightScopes) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]string, 0, len(f.ids))
	for id := range f.ids {
		ids = append(ids, id)
	}
	return ids
}

// EnsureInFlight initializes the shared in-flight live set. Call once at
// construction, before the runtime is copied into the dispatch paths
// (yaah-95ri.6).
func (rt *RetainedRuntime) EnsureInFlight() {
	if rt.inFlight == nil {
		rt.inFlight = newInFlightScopes()
	}
}

// dispatchScopeKey normalizes an owner id to the kernel scope-ID form
// ("scope:<id>") — the form scope.ID() reports, the reaper compares
// against, and Begin/End must therefore agree on (yaah-95ri.6 review).
func dispatchScopeKey(id string) string {
	if strings.HasPrefix(id, "scope:") {
		return id
	}
	return "scope:" + id
}

// BeginDispatchScope marks a container or worktree dispatch scope as in
// flight so the scope reaper spares it for as long as the dispatch runs
// (yaah-95ri.6). Accepts either the raw owner id or the kernel scope-ID
// form.
func (rt *RetainedRuntime) BeginDispatchScope(id string) {
	if rt.inFlight == nil {
		return
	}
	rt.inFlight.begin(dispatchScopeKey(id))
}

// EndDispatchScope clears a dispatch scope's in-flight mark. Accepts
// either form; see dispatchScopeKey.
func (rt *RetainedRuntime) EndDispatchScope(id string) {
	if rt.inFlight == nil {
		return
	}
	rt.inFlight.end(dispatchScopeKey(id))
}

// InFlightDispatchScopeIDs returns the in-flight dispatch scope IDs
// unioned with pending retained-proposal scope IDs — the scope reaper's
// live-set complement: these scopes are mid-dispatch or awaiting
// settlement and must never be reaped, however long the dispatch runs
// (yaah-95ri.6).
func (rt *RetainedRuntime) InFlightDispatchScopeIDs() []string {
	var ids []string
	if rt.inFlight != nil {
		ids = rt.inFlight.list()
	}
	// Pending proposals are spared regardless of in-flight bookkeeping —
	// a runtime without an initialized live set must not silently stop
	// protecting unsettled proposals (yaah-95ri.6 review).
	return append(ids, rt.PendingProposalScopeIDs()...)
}

// recordRetainedReview writes the proposal half of the review provenance pair.
// It runs while the child is active and the fork baseline is available; the
// decision is written at settlement, after the output is consumed.
func recordRetainedReview(ctx context.Context, mgr *goatherd.ScopeManager, scopeID string) (*goatherd.MergeProposal, string, error) {
	proposal, err := mgr.ProposeMerge(ctx, scopeID, retainedReviewMaxDiffLines)
	if err != nil {
		return nil, "", fmt.Errorf("propose merge: %w", err)
	}
	factID, err := mgr.RecordMergeProposal(ctx, proposal)
	if err != nil {
		return nil, "", fmt.Errorf("record merge proposal: %w", err)
	}
	return proposal, factID, nil
}

// recordFailedReviewDecision closes a review pair whose seal failed. The run
// context may be exactly what failed, so the terminal decision must not inherit
// its cancellation; the reason is bounded like every other envelope caveat.
func recordFailedReviewDecision(ctx context.Context, mgr *goatherd.ScopeManager, proposal *goatherd.MergeProposal, factID string, sealErr error) error {
	if proposal == nil || factID == "" {
		return nil
	}
	reason := "seal failed"
	if sealErr != nil {
		reason += ": " + substrate.TruncateAtDropped(sealErr.Error(), noteBudget)
	}
	if _, err := mgr.RecordMergeDecision(context.WithoutCancel(ctx), proposal, false, reason, "seal_failed", factID); err != nil {
		return fmt.Errorf("record merge decision: %w", err)
	}
	return nil
}

// recordReviewDecision writes the verdict half of the provenance pair. select
// and apply are approvals; release and discard are not integrations. A settle
// error that nevertheless landed the effect still records the approval with
// the error as its note, so the trace does not hide a partial settlement.
func (p *retainedProposal) recordReviewDecision(ctx context.Context, action goatherd.SettlementAction, settleErr error) error {
	if p.reviewProposal == nil || p.reviewFactID == "" {
		return nil
	}
	approved := action == goatherd.SettleSelect || action == goatherd.SettleApply
	reason := ""
	if !approved {
		switch action {
		case goatherd.SettleRelease:
			reason = "released without integration"
		case goatherd.SettleDiscard:
			reason = "proposal discarded"
		}
	}
	if settleErr != nil {
		if reason != "" {
			reason += "; "
		}
		reason += settleErr.Error()
	}
	_, err := p.mgr.RecordMergeDecision(ctx, p.reviewProposal, approved, reason, string(action), p.reviewFactID)
	if err != nil {
		return fmt.Errorf("record merge decision: %w", err)
	}
	return nil
}

// runRetainedBody invokes the sub-agent runner with its workdir set to the
// worktree. The caller owns any dispatch timeout on ctx.
func runRetainedBody(ctx context.Context, rt RetainedRuntime, prompt string, sp jobs.SubAgentParams) (string, error) {
	return rt.Runner(ctx, prompt, sp)
}

// retainedWorktreeRoot returns the absolute parent directory for retained
// worktrees.
func retainedWorktreeRoot(rt RetainedRuntime) string {
	root := rt.WorktreeRoot
	if root == "" {
		root = filepath.Join(rt.RepoPath, ".yaah", "goatherd-worktrees")
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	return root
}

// retainedWorktreePath returns the worktree directory for a proposal.
func retainedWorktreePath(rt RetainedRuntime, id string) string {
	safe := strings.NewReplacer(":", "-", "/", "-", "\\", "-").Replace(id)
	return filepath.Join(retainedWorktreeRoot(rt), safe)
}

// ensureWorktreeRootExcluded makes the retained-worktree root invisible to the
// target repo's git status. The .yaah/ entry in yaah's own .gitignore only
// protects yaah's checkout; when retained_repo_path points at a different repo,
// that repo would otherwise see the worktrees as untracked content (and could
// sweep them into a commit — the kernel's CleanPreserveUntracked policy would
// evacuate them). We append the
// root — relative to that repo — to its .git/info/exclude, a local, uncommitted
// exclusion.
func ensureWorktreeRootExcluded(ctx context.Context, rt RetainedRuntime) error {
	repoPath, err := filepath.Abs(rt.RepoPath)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(repoPath, retainedWorktreeRoot(rt))
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil // root is outside the repo; nothing to exclude
	}
	return appendGitInfoExclude(ctx, repoPath, filepath.ToSlash(rel))
}

// ensureWorktreeScratchExcluded hides yaah's in-worktree bookkeeping paths from
// the worktree's own git staging. The runtime's basis capture and seal stage
// the tree (`git add -A` into a scratch index), which honours the standard
// ignore machinery: confinement redirects (the .yaah-scratch tree — housekeeping
// writes, HOME shims, a worker-seeded GOMODCACHE) and any .yaah state inside the
// worktree are bookkeeping, never deliverables, so without this exclude they
// sweep into the sealed proposal diff (yaah-2sxa). Fail-closed where
// ensureWorktreeRootExcluded is best-effort: without these lines the seal is
// wrong, so a refusal is better than a silent sweep.
func ensureWorktreeScratchExcluded(ctx context.Context, wtPath string) error {
	for _, rel := range []string{substrate.ConfinementScratchName + "/", ".yaah/"} {
		if err := appendGitInfoExcludeLiteral(ctx, wtPath, rel); err != nil {
			return err
		}
	}
	return nil
}

// appendGitInfoExclude appends a relative path (gitignore syntax, directory
// semantics) to the target repo's .git/info/exclude, unless already present.
func appendGitInfoExclude(ctx context.Context, repoPath, rel string) error {
	return appendGitInfoExcludeLiteral(ctx, repoPath, strings.TrimSuffix(rel, "/")+"/")
}

// appendGitInfoExcludeLiteral appends a literal gitignore pattern (a file
// path must not get the directory slash appendGitInfoExclude adds).
func appendGitInfoExcludeLiteral(ctx context.Context, repoPath, line string) error {
	excludePath, err := gitInfoExcludePath(ctx, repoPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	for _, existing := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(existing) == line {
			return nil // already present
		}
	}

	f, err := os.OpenFile(excludePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		if _, err := f.WriteString("\n"); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(f, "%s\n", line)
	return err
}

// gitInfoExcludePath resolves the absolute path of the target repo's
// .git/info/exclude, handling linked worktrees (where .git is a file).
func gitInfoExcludePath(ctx context.Context, repoPath string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	cmd.Dir = repoPath
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func marshalProposalEnvelope(env proposalEnvelope) string {
	data, err := json.Marshal(env)
	if err != nil {
		return fmt.Sprintf(`{"status":%q}`, env.Status)
	}
	return string(data)
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

type retainedFailureSource int

const (
	// retainedFailureProvider is a provider or body error while the dispatch
	// context was still live (for example a provider's own request timeout).
	retainedFailureProvider retainedFailureSource = iota
	// retainedFailureBudget is the role/global wall-clock budget expiring.
	retainedFailureBudget
	// retainedFailureParent is the parent context deadline expiring first.
	retainedFailureParent
)

// classifyRetainedBodyFailure identifies which deadline actually stopped the
// run. A body error that is a deadline while both contexts remain live is a
// provider-internal timeout, not budget exhaustion.
func classifyRetainedBodyFailure(err error, timeout time.Duration, runErr, parentErr error, budgetGoverns bool) retainedFailureSource {
	if !errors.Is(err, context.DeadlineExceeded) {
		return retainedFailureProvider
	}
	if budgetGoverns && runErr == context.DeadlineExceeded {
		return retainedFailureBudget
	}
	if parentErr == context.DeadlineExceeded {
		return retainedFailureParent
	}
	if timeout > 0 && runErr == context.DeadlineExceeded {
		// The run context expired, but the parent deadline was earlier.
		return retainedFailureParent
	}
	return retainedFailureProvider
}

// retainedBodyFailure describes why a retained run stopped. Budget and parent
// deadlines must not be reported as provider rejections: name the role and the
// budget to raise, or the parent deadline that actually fired, so the
// orchestrator does not chase the service that was merely in flight.
func retainedBodyFailure(err error, role string, timeout time.Duration, source retainedFailureSource) string {
	if !errors.Is(err, context.DeadlineExceeded) {
		return errorString(err)
	}
	switch source {
	case retainedFailureBudget:
		if timeout <= 0 {
			break
		}
		msg := "sub-agent timed out after " + timeout.String()
		if role != "" {
			msg += " (role " + role + ")"
		}
		return msg + "; raise the role timeout or agents.subagent.default_timeout for long reasoning runs"
	case retainedFailureParent:
		msg := "sub-agent run ended because the parent context deadline expired"
		if role != "" {
			msg += " (role " + role + ")"
		}
		if timeout > 0 {
			msg += " before its " + timeout.String() + " dispatch budget"
		}
		return msg
	}
	// Provider-internal deadline while the dispatch was live (or an
	// unclassified deadline): preserve the original error.
	return errorString(err)
}

// changesPaths projects a sealed output's frozen changes as the changed file
// list the envelopes carry.
func changesPaths(changes []goatherd.ProposedChange) []string {
	if len(changes) == 0 {
		return nil
	}
	paths := make([]string, 0, len(changes))
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	return paths
}

// trimResult normalizes a failure note or caveat for an envelope: trims
// whitespace and caps length.
//
// It is NOT the report path. A report goes through setReport (see report.go),
// which names the total byte count and the route that pages the rest; a report
// cut by this function is the loss yaah-okcl removed, because the note this
// returns carries no way back to what it dropped. Error and notes are
// generated here — one line, no retrieval handle — so the plain cap is honest
// for them.
func trimResult(s string) string {
	const maxResult = 4000
	return substrate.TruncateAtDropped(strings.TrimRight(s, " \t\r\n"), maxResult)
}

// runWorktreeBootstrap runs the configured bootstrap command inside a freshly
// created worktree. A git worktree checks out tracked files only, so a repo
// whose build needs gitignored artifacts (node_modules, caches, .env) recreates
// them here.
func runWorktreeBootstrap(ctx context.Context, dir, command string) error {
	shell, shellArg := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, shellArg = "pwsh", "-Command"
		if _, err := exec.LookPath("pwsh"); err != nil {
			shell, shellArg = "powershell", "-Command"
		}
	}
	cmd := exec.CommandContext(ctx, shell, shellArg, command)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Cause returns the underlying failure a retained note rides with. The tools
// layer reads it through this accessor because the fields stay unexported.
func (e *RetainedRunError) Cause() error { return e.cause }

// Note returns the caveat (a stranded worktree, a provisioning problem) the
// retained failure carries out of band.
func (e *RetainedRunError) Note() string { return e.note }

// ProposalEnvelope is the exported face of proposalEnvelope for the tools
// layer's tests, which decode retained results through their dispatch seam.
type ProposalEnvelope = proposalEnvelope

// Summaries is the exported face of summaries for the tools layer's tests.
func (r *ProposalRegistry) Summaries() string { return r.summaries() }

// NewRetainedRunError builds a retained failure with its caveat. The tools
// layer (and its tests) construct failures through this because the fields
// stay unexported.
func NewRetainedRunError(cause error, note string) *RetainedRunError {
	return &RetainedRunError{cause: cause, note: note}
}

// reportContinuationPrompt is the wrap-up ask for a continue_from dispatch
// (yaah-szyp). The conversation already holds the findings, so the resumed
// report lane is told to write the report rather than start exploring again —
// the budget that ran out is not spent a second time on work already done.
const reportContinuationPrompt = "SUPERVISOR: the previous attempt hit its wall-clock budget. Write your complete final report now from the findings already in this conversation; do not start new exploration unless a critical fact is missing."

// continueFromRoleRefusal reports why role cannot be a continue_from target, or
// "" when it can. The source of the answer is the live role profile's `output`
// contract, not the lane a caller happened to route: a proposal role's work is
// reviewed and settled by proposal id, whereas the conversation being reseeded
// belongs to a role whose deliverable was its report.
func continueFromRoleRefusal(role string) string {
	profile := subagent.RoleProfileFor(subagent.SubAgentRole(role))
	if profile.Output == "report" {
		return ""
	}
	declared := profile.Output
	if declared == "" {
		declared = "unset (proposal)"
	}
	return fmt.Sprintf("continue_from needs a report-output role; %q declares output: %s, so its dispatches return a proposal rather than a report — continue the proposal by id instead", role, declared)
}
