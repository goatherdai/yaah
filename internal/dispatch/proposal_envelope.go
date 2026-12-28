package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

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
	// proposal's fork baseline (delta.go), so the rule `list` applies to its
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

func marshalProposalEnvelope(env proposalEnvelope) string {
	data, err := json.Marshal(env)
	if err != nil {
		return fmt.Sprintf(`{"status":%q}`, env.Status)
	}
	return string(data)
}

// ProposalEnvelope is the exported face of proposalEnvelope for the tools
// layer's tests, which decode retained results through their dispatch seam.
type ProposalEnvelope = proposalEnvelope
