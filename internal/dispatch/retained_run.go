package dispatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/tools/substrate"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/types"
)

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
//
// The run is a sequence of named phases, each extracted along the comment
// section it replaced: prepareRetainedRuntime (validation gates),
// resolveRetainedWorld (world resolution + fallback), verbLaneRefusal
// (lane-constrained verb gates), runRetainedContainerLane (the container
// lane), selectRetainedBasis (the three mutually-exclusive basis sources),
// and — once the body ran — finishRetainedReport or sealRetainedProposal,
// whichever lane the dispatch took. A phase that can end the attempt on its
// own returns handled=true, and the caller returns its result and error
// untouched. The RetainedStage tracking stays here: a phase raises the stage
// through its pointer as far as it got, and the deferred fill below stamps it
// onto every result that did not name its own.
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

	rt, parent, gerr := prepareRetainedRuntime(rt)
	if gerr != nil {
		return retainedRunResult{}, gerr
	}
	mgr := rt.ScopeManager

	worldRes, containerSession, res, werr, handled := resolveRetainedWorld(ctx, base, rt, prompt, subParams, remaining, report)
	if handled {
		return res, werr
	}
	if refusalErr := verbLaneRefusal(subParams, worldRes, report, rt.RoleRegistry); refusalErr != nil {
		return retainedRunResult{Stage: RetainedStageRefused}, refusalErr
	}
	worldRes, res, rerr, handled := runRetainedContainerLane(ctx, base, rt, parent, prompt, subParams, timeout, remaining, report, worldRes, containerSession, &stage)
	if handled {
		return res, rerr
	}

	// The worktree world's declaration is gated before anything is provisioned:
	// a declaration no plan covers refuses the dispatch instead of running a
	// world that cites no authority — the same fail-closed gate the container
	// lane applies before it opens a container. The citation itself is resolved
	// after the run (see sealRetainedProposal), because it names the confinement
	// the run had rather than the one its config asked for; with no run yet
	// there is nothing to establish, so the gate validates the declared
	// posture.
	if _, digestErr := compileWorktreePlan(rt, subParams.Role, nil); digestErr != nil {
		return retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %w", digestErr)
	}

	basis, berr := selectRetainedBasis(ctx, rt, parent, subParams, prompt, &stage)
	// A claimed continue_from transcript is released when the RUN ends, not
	// when the selection returns: the claim must span the body, so the release
	// rides the same defer stack as the dispatch scope below it.
	if basis.release != nil {
		defer basis.release()
	}
	if berr != nil {
		return retainedRunResult{}, berr
	}
	forkSeed, seedMessages := basis.seed, basis.messages
	basisWarnings, basisDivergenceFact := basis.warnings, basis.divergence
	prompt = basis.prompt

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
	// under so sealRetainedProposal cites the jail this body actually had.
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
	source := classifyRetainedBodyFailure(bodyErr, timeout, runErr, parentErr, budgetGoverns)
	env.StopReason = retainedStopReason(&stop, bodyErr, source)
	// The refusals this body recorded ride on the envelope the orchestrator
	// settles (yaah-938): a sealed proposal whose child was refused part of what
	// it attempted must say so, whether it sealed completely or as a partial.
	// The interventions the supervisor made on it follow the same route
	// (yaah-vaxv).
	addRunWarnings(&env, denials, interventions)

	if report {
		return finishRetainedReport(ctx, rt, parent, id, scopeID, wt, subParams, worldRes, basisWarnings, denials, interventions, transcript, result, bodyErr, provErr, env.StopReason)
	}
	return sealRetainedProposal(ctx, base, rt, parent, &env, forkSeed, id, scopeID, wt, subParams, timeout, result, bodyErr, source, transcript, confinement, provErr)
}

// prepareRetainedRuntime runs the validation gates that fire before any world
// exists: the runtime fields a retained run cannot run without, the fork
// parent, and the repo path default. It returns the runtime with the default
// applied — RetainedRuntime travels by value, so the caller must keep the
// returned copy — alongside the parent scope every fork hangs from.
func prepareRetainedRuntime(rt RetainedRuntime) (RetainedRuntime, *goatherd.Scope, error) {
	if rt.Runner == nil {
		return rt, nil, fmt.Errorf("delegate: sub-agent runner not configured")
	}
	if rt.ScopeManager == nil {
		return rt, nil, fmt.Errorf("delegate: retained mode needs the goatherd scope manager (trace store unavailable)")
	}
	if rt.RootScopeID == "" {
		return rt, nil, fmt.Errorf("delegate: retained mode needs a goatherd root scope to fork from")
	}
	// The registry is required, not defaulted: a process-wide fallback would
	// let one session list, show, or settle another's proposal. The runtime is
	// built by runner.NewDelegateTool, which mints one per session (yaah-yox).
	if rt.Proposals == nil {
		return rt, nil, fmt.Errorf("delegate: retained mode needs a proposal registry — runner.NewDelegateTool creates one per session")
	}
	parent, ok := rt.ScopeManager.Get(rt.RootScopeID)
	if !ok {
		return rt, nil, fmt.Errorf("delegate: root scope %s not found", rt.RootScopeID)
	}

	// A repo path defaults to the process working directory, as root-scope
	// creation does — so a session that never set retained_repo_path still gets a
	// real worktree repository.
	if rt.RepoPath == "" {
		wd, werr := os.Getwd()
		if werr != nil {
			return rt, nil, fmt.Errorf("delegate: resolve repo path: %w", werr)
		}
		rt.RepoPath = wd
	}
	return rt, parent, nil
}

// resolveRetainedWorld resolves the dispatch world before anything is
// provisioned. A refusal here fails the dispatch; a degradation is recorded
// and carried into the envelope. The world is decided once, before the body
// starts: switching worlds after work exists would change the basis of the
// sealed output.
//
// It returns handled=true when the attempt already ended — a refusal, or a
// report the session-container fallback took over — and the caller must
// return the result and error untouched. containerSession reports whether the
// session itself runs in a container sandbox, which the container lane and
// the worktree fallbacks both key on.
func resolveRetainedWorld(
	ctx context.Context,
	base context.Context,
	rt RetainedRuntime,
	prompt string,
	subParams jobs.SubAgentParams,
	remaining time.Duration,
	report bool,
) (subagent.WorldResolution, bool, retainedRunResult, error, bool) {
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
				return worldRes, containerSession, retainedRunResult{}, fmt.Errorf("delegate: container world unavailable, and the session container cannot preserve the dispatch authority: %w", werr), true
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
				return worldRes, containerSession, retainedRunResult{}, fmt.Errorf("delegate: base_ref %q cannot be honoured: no world is available to seed it in (the container world is unavailable and the session-container fallback would run this dispatch on the session's tree, not at the named ref); dispatch with a world that can be seeded, or omit base_ref: %w", subParams.BaseRef, werr), true
			}
			res, ferr := sessionContainerFallback(base, rt, prompt, subParams, remaining, requestedKind, werr.Error())
			return worldRes, containerSession, res, ferr, true
		}
		return worldRes, containerSession, retainedRunResult{}, fmt.Errorf("delegate: %w", werr), true
	}
	recordDispatchWorld(ctx, worldRes)
	return worldRes, containerSession, retainedRunResult{}, nil, false
}

// verbLaneRefusal returns the refusal for a lane-constrained dispatch verb, or
// nil when the combination may run: seed_from and continue_from are
// worktree-lane only (a report seals nothing to thread, and a container world
// ends at seal), continue_from is a report-lane verb with a conversation-only
// source, and base_ref names a workspace basis the container lane cannot
// seed. Every refusal here fires before a world exists, so none is retryable.
func verbLaneRefusal(subParams jobs.SubAgentParams, worldRes subagent.WorldResolution, report bool, roles *subagent.RoleRegistry) error {
	// Retained-result threading (seed_from) is worktree-only: a report dispatch
	// seals nothing to thread, and a container world ends at seal so it has no
	// live world to seed a new dispatch from.
	if subParams.SeedFrom != "" {
		if report {
			return fmt.Errorf("delegate: seed_from cannot seed a report dispatch")
		}
		if worldRes.Resolved == subagent.WorldContainer {
			return fmt.Errorf("delegate: seed_from is worktree-lane only; the container lane ends its world at seal")
		}
	}

	// continue_from (yaah-szyp) re-runs a stopped report dispatch's conversation
	// on a fresh world. It is a report-lane verb with a conversation-only source,
	// so every other combination is refused here — before a world exists — rather
	// than being resolved by a silent priority.
	if subParams.ContinueFrom != "" {
		if !report {
			return fmt.Errorf("delegate: continue_from cannot reseed a proposal dispatch; a proposal is continued through the proposal tool, by proposal id")
		}
		if subParams.SeedFrom != "" || subParams.BaseRef != "" {
			return fmt.Errorf("delegate: continue_from names a conversation and seed_from/base_ref name a workspace basis; pass one — a continuation starts from the parent's current tree")
		}
		if reason := continueFromRoleRefusal(roles, subParams.Role); reason != "" {
			return fmt.Errorf("delegate: %s", reason)
		}
		if worldRes.Resolved == subagent.WorldContainer {
			return fmt.Errorf("delegate: continue_from is worktree-lane only; the container lane destroys its world when the body ends, so a continuation reseeds in a worktree — dispatch without a container world to continue")
		}
	}

	// A caller-named basis (base_ref) is worktree-lane only; the rule and its
	// rationale live in baseRefWorldRefusal, which is pure so a table can pin it
	// across every world a resolution can produce.
	if reason := baseRefWorldRefusal(subParams.BaseRef, worldRes.Resolved); reason != "" {
		return fmt.Errorf("delegate: %s", reason)
	}
	return nil
}

// runRetainedContainerLane runs the container lane when the dispatch resolved
// to a container world, and ends the attempt there — handled=true, with the
// lane's result and error returned untouched — either by running the body in
// the container or by refusing every fallback a preflight failure leaves. A
// preflight failure that steps an auto request down to the worktree hands the
// attempt back instead: handled=false, with the stepped-down world, and the
// caller continues on the worktree lane. stage is the run's failure-stage
// tracker: the lane raises it as far as it got, through the pointer.
//
// A container world serves both lanes. A report never seals, so the container
// is simply destroyed. A proposal seals a GitDelta manifest before the
// container is destroyed: the manifest is the proposal, so no live world (and
// no kernel output) has to survive settlement.
func runRetainedContainerLane(
	ctx context.Context,
	base context.Context,
	rt RetainedRuntime,
	parent *goatherd.Scope,
	prompt string,
	subParams jobs.SubAgentParams,
	timeout time.Duration,
	remaining time.Duration,
	report bool,
	worldRes subagent.WorldResolution,
	containerSession bool,
	stage *RetainedFailureStage,
) (subagent.WorldResolution, retainedRunResult, error, bool) {
	if worldRes.Resolved != subagent.WorldContainer {
		return worldRes, retainedRunResult{}, nil, false
	}
	// Past this point a world is being built: a failure here left at most a
	// partially provisioned world behind, so it is retryable provisioning —
	// except for the declaration gates, which are refusals no re-run can
	// fix and say so at their own return.
	*stage = RetainedStageProvisioning
	var basis kerneltrace.WorkspaceState
	var basisDigest string
	if !report && !containerSession {
		// The select precondition is the host workspace state captured
		// before the copy-in. Proposal bookkeeping is excluded from git
		// first: the manifest lives in the host tree, and writing it after
		// the basis capture would otherwise move the very state select
		// compares against.
		if err := ensureProposalPathsExcluded(ctx, rt.RepoPath); err != nil {
			return worldRes, retainedRunResult{}, fmt.Errorf("delegate: container proposal: exclude proposal path: %w", err), true
		}
		var cerr error
		basis, cerr = parent.CaptureWorkspace(ctx)
		if cerr != nil {
			return worldRes, retainedRunResult{}, fmt.Errorf("delegate: container proposal: capture host basis: %w", cerr), true
		}
		digest, derr := basis.Digest()
		if derr != nil {
			return worldRes, retainedRunResult{}, fmt.Errorf("delegate: container proposal: digest host basis: %w", derr), true
		}
		basisDigest = digest
	}
	// Dispatch-scope cap (yaah-95ri.6): refuse BEFORE the dispatch world is
	// provisioned — openDispatchWorld below is the expensive, stateful
	// step, and a cap refusal after it would leave a world to tear down.
	if capErr := dispatchScopeCapExceeded(rt); capErr != nil {
		return worldRes, retainedRunResult{}, capErr, true
	}
	authority, aerr := resolveDispatchAuthority(rt, subParams.Role)
	if aerr != nil {
		// The declaration could not be compiled into a plan its monitors
		// cover: refuse before the world exists, so no unenforceable
		// posture is ever provisioned (Stage 2 fail-closed gate). A refusal
		// is permanent — re-running the same dispatch cannot compile it.
		return worldRes, retainedRunResult{Stage: RetainedStageRefused}, fmt.Errorf("delegate: %w", aerr), true
	}
	ss, seedBasis, seedDigest, perr := openDispatchWorld(ctx, rt, authority)
	if perr == nil {
		// The dispatch world exists; the child starts inside it, so the
		// stuck-child deadline may start counting (yaah-95ri.2). The body is
		// the stage from here on, so no container-lane failure after this
		// point reads as a preflight one (yaah-dgkh review).
		*stage = RetainedStageBody
		NotifySubAgentReady(ctx)
		if report {
			res, rerr := runDispatchContainer(ctx, rt, parent, prompt, subParams, timeout, worldRes, authority, ss)
			return worldRes, res, rerr, true
		}
		if containerSession {
			basis, basisDigest = seedBasis, seedDigest
		}
		res, rerr := runDispatchContainerProposal(ctx, rt, parent, prompt, subParams, timeout, worldRes, authority, ss, basis, basisDigest)
		return worldRes, res, rerr, true
	}
	// Preflight failed before any work exists: auto may step down to the
	// worktree (recording the degradation); an explicit container fails
	// closed. Nothing was provisioned, so the world can still change.
	worldRes, werr := dispatchWorldPreflightFailure(worldRes, perr)
	if werr != nil {
		return worldRes, retainedRunResult{}, werr, true
	}
	if containerSession {
		if !report {
			return worldRes, retainedRunResult{}, fmt.Errorf("delegate: sibling container unavailable in a container session: %w", perr), true
		}
		if !sessionContainerFallbackAllowed(rt, subParams.Role) {
			return worldRes, retainedRunResult{}, fmt.Errorf("delegate: sibling container unavailable, and the session container cannot preserve the dispatch authority: %w", perr), true
		}
		res, ferr := sessionContainerFallback(base, rt, prompt, subParams, remaining, worldRes.Requested, worldRes.Reason)
		return worldRes, res, ferr, true
	}
	if worldRes.Resolved == subagent.WorldWorktree && !worktreeFallbackAllowed(rt, subParams.Role, report) {
		return worldRes, retainedRunResult{}, fmt.Errorf("delegate: container world unavailable, and the worktree cannot preserve the dispatch authority: %w", perr), true
	}
	// The world changed (a preflight failure stepped auto down): the
	// event must carry the world the dispatch actually runs in.
	recordDispatchWorld(ctx, worldRes)
	return worldRes, retainedRunResult{}, nil, false
}

// retainedBasis is what a worktree dispatch's basis selection resolved: the
// fork seed (from exactly one of three mutually-exclusive sources), the
// seeded conversation, the basis caveats and their durable-fact shape, and
// the prompt the selected arm substituted. release is non-nil when a
// continue_from transcript was claimed: the claim must span the whole run, so
// the caller — whose lifetime is the run — defers the release rather than the
// selection owning it.
type retainedBasis struct {
	seed       threadSeed
	messages   []types.Message
	warnings   []string
	divergence map[string]any
	prompt     string
	release    func()
}

// selectRetainedBasis resolves the worktree lane's basis.
//
// The proposal's delta is everything the sub-agent changes relative to the
// basis; for a threaded dispatch it is therefore cumulative (the source's
// work plus this run's edits). A container report dispatch never needs it —
// it returns above, before the copy-in.
//
// The basis has exactly THREE sources, and they are mutually exclusive:
//
//  1. seed_from — a retained proposal's sealed workspace. The child starts
//     from that proposal's work and its delta is measured against that
//     proposal's recorded basis, which is what keeps a cumulative delta
//     stable across host drift (yaah-9m0c).
//  2. base_ref — a ref the caller named, resolved in the PARENT's
//     repository. The child starts at that commit and is measured against
//     it.
//  3. neither — the parent's workspace captured at dispatch: the default,
//     where seed and basis are the same capture.
//
// Exclusive by construction, not by priority. api.go refuses seed_from +
// base_ref and base_ref + seed_mode before a world is resolved, and it is
// the single enforcement point for every production caller (Run);
// StartRetainedRun is a test-only adapter. The switch below therefore is not
// a precedence order. That guarantee would be lost silently if a future
// in-package caller reached this function directly, so the exclusive claim
// is ALSO asserted here, right where the arms select — defence in depth for
// an invariant the docs and this comment assert.
func selectRetainedBasis(
	ctx context.Context,
	rt RetainedRuntime,
	parent *goatherd.Scope,
	subParams jobs.SubAgentParams,
	prompt string,
	stage *RetainedFailureStage,
) (retainedBasis, error) {
	var forkSeed threadSeed
	var seedMessages []types.Message
	// basisWarnings carries the dispatch-basis caveats this dispatch recorded,
	// onto whichever envelope or report path it returns through, and
	// basisDivergenceFact is the same finding in the shape the durable fact
	// takes (both empty when the basis and the repo agree).
	var basisWarnings []string
	var basisDivergenceFact map[string]any
	var release func()
	switch {
	case subParams.SeedFrom != "" && subParams.BaseRef != "":
		// Unreachable through Run (api.go refuses the pair first). A caller that
		// arrives here has skipped that gate, and the silent outcome would be
		// that the seed_from arm wins and the base_ref the caller asked for is
		// dropped without a word — so it is refused instead.
		return retainedBasis{}, fmt.Errorf("delegate: seed_from %q and base_ref %q both name a basis for this dispatch; pass one — seed_from continues a proposal's sealed work, base_ref starts from a ref", subParams.SeedFrom, subParams.BaseRef)
	case subParams.SeedFrom != "":
		fs, serr := resolveThreadSeed(rt, subParams.SeedFrom, subParams.SeedMode, subParams.Role)
		if serr != nil {
			return retainedBasis{}, fmt.Errorf("delegate: %w", serr)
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
			return retainedBasis{}, fmt.Errorf("delegate: continue_from %q has already been continued in this session; a transcript is consume-once — continue the new dispatch's own transcript, or dispatch the task again", subParams.ContinueFrom)
		}
		messages, lerr := loadContinueMessages(ctx, rt, subParams.ContinueFrom)
		if lerr != nil {
			return retainedBasis{}, fmt.Errorf("delegate: %w", lerr)
		}
		if !rt.Proposals.claimTranscript(subParams.ContinueFrom) {
			return retainedBasis{}, fmt.Errorf("delegate: continue_from %q: a continuation of this transcript is already in progress", subParams.ContinueFrom)
		}
		// The release rides the returned basis so the caller — whose lifetime
		// is the whole run — owns the claim's span, exactly as the in-function
		// defer did before the phase split.
		release = func() { rt.Proposals.releaseTranscript(subParams.ContinueFrom) }
		*stage = RetainedStageProvisioning
		state, cerr := parent.CaptureWorkspace(ctx)
		if cerr != nil {
			return retainedBasis{release: release}, fmt.Errorf("delegate: capture basis: %w", cerr)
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
			return retainedBasis{}, fmt.Errorf("delegate: %w", rerr)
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
		*stage = RetainedStageProvisioning
		state, cerr := parent.CaptureWorkspace(ctx)
		if cerr != nil {
			return retainedBasis{}, fmt.Errorf("delegate: capture basis: %w", cerr)
		}
		forkSeed = freshForkSeed(state)
		// The worktree is checked out from the repo path's HEAD while the basis
		// comes from the parent scope's sandbox; nothing but this check makes
		// the two name the same commit (yaah-witj increment A).
		//
		// A threaded dispatch (seed_from) is deliberately exempt: its fork is a
		// continuation, measured against the SOURCE's recorded basis rather
		// than the branch it is checked out from, so warning on every seed_from after
		// any commit would be noise about the intended semantics. The exemption
		// is the threaded case, not a general argument that divergence is rare.
		if w, fact := basisDivergence(ctx, rt.RepoPath, state); w != "" {
			basisWarnings = append(basisWarnings, w)
			basisDivergenceFact = fact
		}
	}
	return retainedBasis{
		seed:       forkSeed,
		messages:   seedMessages,
		warnings:   basisWarnings,
		divergence: basisDivergenceFact,
		prompt:     prompt,
		release:    release,
	}, nil
}

// finishRetainedReport finishes a report dispatch (yaah-7yf), which never
// seals: the deliverable is the result text. It surfaces any provisioning
// problem the proposal lane would have put in the envelope (seed/bootstrap
// failures return a scope AND an error), tears the worktree down — the
// scratch goes with it — and hands the report straight back.
func finishRetainedReport(
	ctx context.Context,
	rt RetainedRuntime,
	parent *goatherd.Scope,
	id string,
	scopeID string,
	wt string,
	subParams jobs.SubAgentParams,
	worldRes subagent.WorldResolution,
	basisWarnings []string,
	denials []jobs.SubAgentDenial,
	interventions []jobs.SubAgentIntervention,
	transcript []types.Message,
	result string,
	bodyErr error,
	provErr error,
	stopReason string,
) (retainedRunResult, error) {
	mgr := rt.ScopeManager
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
		return retainedRunResult{Report: result, Warnings: warnings, TranscriptID: transcriptID, TranscriptOmitted: transcriptOmitted, StopReason: stopReason}, &RetainedRunError{cause: bodyErr, note: caveat}
	}
	// A continuation that produced its report has spent its source transcript
	// (yaah-szyp), so a second continue_from of the same id is refused rather
	// than replaying the same conversation. In-process only: the mark is not
	// durable, which is what increment 2 exists to change.
	if subParams.ContinueFrom != "" {
		rt.Proposals.consumeTranscript(subParams.ContinueFrom)
	}
	return retainedRunResult{Report: retainedNote(result, caveat), Warnings: warnings, StopReason: stopReason}, nil
}

// sealRetainedProposal seals the worktree dispatch's delta into a proposal.
//
// The confinement scratch is scrubbed before sealing: the env redirect keeps
// the body's housekeeping writes (HOME/TMPDIR/caches) inside the worktree,
// and the scrub keeps them out of the proposal's delta.
//
// The seal happens even after a body error: the partial work is reviewable. A
// seal failure is surfaced, never dropped. The conversation and the proposal
// state ride in the sealed output, so no sidecar is written.
//
// The citation is resolved here, from the jail the runner reported for this
// body: a jailed run cites jail/refuse, an advisory run advisory/enforce, and
// a run that reported no confinement at all cites the declaration the config
// makes (see worktreeContainment). Compiling it can only fail on values the
// gate above already accepted, so a failure here is still surfaced rather
// than sealed away.
func sealRetainedProposal(
	ctx context.Context,
	base context.Context,
	rt RetainedRuntime,
	parent *goatherd.Scope,
	env *proposalEnvelope,
	forkSeed threadSeed,
	id string,
	scopeID string,
	wt string,
	subParams jobs.SubAgentParams,
	timeout time.Duration,
	result string,
	bodyErr error,
	source retainedFailureSource,
	transcript []types.Message,
	confinement jobs.SubAgentConfinement,
	provErr error,
) (retainedRunResult, error) {
	mgr := rt.ScopeManager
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
		bodyFailure = retainedBodyFailure(bodyErr, subParams.Role, timeout, source)
	}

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
		return retainedRunResult{Proposal: env}, nil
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
			markSealFailedEnvelope(env, sealErrTyped.Handle)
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
		return retainedRunResult{Proposal: env, FullReport: result}, nil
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
	return retainedRunResult{Proposal: env, FullReport: result}, nil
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

// runRetainedBody invokes the sub-agent runner with its workdir set to the
// worktree. The caller owns any dispatch timeout on ctx.
func runRetainedBody(ctx context.Context, rt RetainedRuntime, prompt string, sp jobs.SubAgentParams) (string, error) {
	return rt.Runner(ctx, prompt, sp)
}
