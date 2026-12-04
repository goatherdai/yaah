package dispatch

import (
	"context"
	"errors"
	"fmt"
	"github.com/goatherdai/yaah/internal/tools/substrate"
	"strings"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/jobs"
)

// dispatch_container.go implements per-dispatch container worlds (yaah-ihfh.3).
// A report dispatch never seals, so its container is created, used, and
// destroyed. A proposal dispatch seals its work as a GitDelta manifest before
// the container is destroyed (docs/goatherd-parity.md §Container settlement:
// GitDelta), so settlement needs no live world: the manifest is the proposal.
// Both lanes obtain the world from the same DispatchWorlds setup.

const (
	// dispatchWorldStartTimeout bounds a per-dispatch container's preflight:
	// the image-contract probe (its own throwaway sandbox), Create, and the
	// copy-in bootstrap. It matches the session container's bound, large
	// enough for a first-run image pull but finite so a wedged daemon cannot
	// hang a dispatch forever.
	dispatchWorldStartTimeout = 15 * time.Minute

	// dispatchWorldDestroyTimeout bounds the container's teardown so a
	// finished (or failed) dispatch cannot hang on a wedged daemon on its way
	// out. It matches the session sandbox's teardown bound.
	dispatchWorldDestroyTimeout = 30 * time.Second
)

// dispatchWorldPreflightFailure decides what a failed container preflight means
// for the dispatch. An explicit `container` request fails closed: the operator
// asked for a world this host could not provide, and running elsewhere would
// silently disobey the config. `auto` steps down to the worktree, recording the
// failure as a degradation so the envelope and the trace say the dispatch ran
// in a different world than the ladder chose.
//
// It is pure, so the decision is testable without a daemon or a repository.
func dispatchWorldPreflightFailure(res subagent.WorldResolution, cause error) (subagent.WorldResolution, error) {
	if res.Requested == subagent.WorldContainer {
		return res, fmt.Errorf("delegate: per-dispatch container world: %w", cause)
	}
	res.Resolved = subagent.WorldWorktree
	res.Degraded = true
	res.Reason = "per-dispatch container world unavailable: " + substrate.TruncateAtDropped(cause.Error(), noteBudget)
	return res, nil
}

// openDispatchWorld runs the container preflight for one dispatch: probe the
// image contract, create the sandbox, and seed it. In a host session the
// source is the host repository; in a container session it is the session
// container's captured state, so a sibling sees the session's current world
// rather than a stale host copy. It returns a live sandbox on success; every
// failure path destroys whatever was opened.
func openDispatchWorld(ctx context.Context, rt RetainedRuntime, authority dispatchAuthority) (*substrate.SessionSandbox, kerneltrace.WorkspaceState, string, error) {
	var noBasis kerneltrace.WorkspaceState
	dw := rt.DispatchWorlds
	if dw == nil || dw.Opener == nil {
		return nil, noBasis, "", fmt.Errorf("no per-dispatch container setup is wired for this session")
	}
	startCtx, cancel := context.WithTimeout(ctx, dispatchWorldStartTimeout)
	defer cancel()
	dispatchCfg := authority.apply(dw.Config)

	if dw.SessionSandbox != nil {
		if dw.SessionSandbox.Sandbox() == nil {
			return nil, noBasis, "", fmt.Errorf("the container session has no sandbox to seed from")
		}
		// A sibling is seeded from the session's snapshot, not the host tree:
		// edits made in the session container are part of the dispatch's
		// world, and the host copy may be stale.
		//
		// Probe releasability *before* Capture: Capture commits and pins a
		// layer, so a guard afterwards would refuse after the pin already
		// exists. The croft adapter implements ReleaseState; the fake does so
		// as a no-op; any other isolated backend must provide one.
		hasRelease := dw.SessionSandbox.Releasable()
		if !hasRelease && dw.SessionSandbox.Sandbox().Capabilities().Isolated {
			return nil, noBasis, "", fmt.Errorf("session backend %q captures state but does not expose ReleaseState", dw.SessionSandbox.Sandbox().Backend())
		}
		state, err := dw.SessionSandbox.Capture(startCtx)
		if err != nil {
			return nil, noBasis, "", fmt.Errorf("capture the session container state: %w", err)
		}
		digest, derr := state.Digest()
		if derr != nil {
			return nil, noBasis, "", fmt.Errorf("digest the session container state: %w", derr)
		}
		release := func() error {
			// Capture pins a state. The sibling's active layer keeps its own
			// lease; drop this transient pin once the state has been applied.
			if !hasRelease {
				return nil
			}
			return dw.SessionSandbox.ReleaseCapture(context.WithoutCancel(startCtx), state)
		}
		ss, err := substrate.StartSessionSandbox(startCtx, dispatchCfg, dw.Opener, "", dw.Deny)
		if err != nil {
			return nil, noBasis, "", errors.Join(err, release())
		}
		if err := ss.Sandbox().Apply(startCtx, state); err != nil {
			dctx, dcancel := context.WithTimeout(context.WithoutCancel(ctx), dispatchWorldDestroyTimeout)
			defer dcancel()
			destroyErr := ss.Destroy(dctx)
			releaseErr := release()
			return nil, noBasis, "", errors.Join(fmt.Errorf("seed the sibling container from the session state: %w", err), destroyErr, releaseErr)
		}
		// The applied state is the sibling's baseline: the proposal's manifest
		// is the difference between it and the workspace at seal, so the seal
		// needs no second capture and no in-container git. The sibling's active
		// snapshot is prepared from this committed state, so dropping the
		// session capture's transient lease below does not remove the state
		// while the sibling exists; the live container-session proposal test
		// covers this path.
		ss.SetBaseline(&state)
		if err := release(); err != nil {
			dctx, dcancel := context.WithTimeout(context.WithoutCancel(ctx), dispatchWorldDestroyTimeout)
			defer dcancel()
			_ = ss.Destroy(dctx)
			return nil, noBasis, "", fmt.Errorf("release the session capture: %w", err)
		}
		return ss, state, digest, nil
	}

	if rt.RepoPath == "" {
		return nil, noBasis, "", fmt.Errorf("no repository to seed the dispatch container from")
	}
	if !authority.shaped() {
		ss, err := substrate.StartSessionSandbox(startCtx, dispatchCfg, dw.Opener, rt.RepoPath, dw.Deny)
		return ss, noBasis, "", err
	}
	return openShapedHostWorld(startCtx, ctx, rt, dw, dispatchCfg)
}

// openShapedHostWorld seeds a grant-shaped host-session container. The shaping
// init makes the workspace read-only before any user process can write, so the
// copy-in cannot run in the final sandbox: a bootstrap write to a non-granted
// path would fail with EROFS. Copy-in therefore runs in an unshaped staging
// sandbox (which is never exposed to the sub-agent), its captured state is
// applied to the shaped sandbox, and the staging world is destroyed. The
// shaped sandbox's baseline is the applied state, so the snapshot-native seal
// measures exactly the body's delta.
func openShapedHostWorld(startCtx, parentCtx context.Context, rt RetainedRuntime, dw *DispatchWorlds, shaped config.WorkspaceConfig) (*substrate.SessionSandbox, kerneltrace.WorkspaceState, string, error) {
	var noBasis kerneltrace.WorkspaceState

	stagingCfg := shaped
	stagingCfg.WritableRoots = nil
	stagingCfg.MaskWorkspace = false
	// Copy-in needs no egress; keeping the staging container loopback-only
	// also avoids starting the shaped container's broker twice.
	stagingCfg.Network = "none"
	stagingCfg.BrokerHosts = nil

	staging, err := substrate.StartSessionSandbox(startCtx, stagingCfg, dw.Opener, rt.RepoPath, dw.Deny)
	if err != nil {
		return nil, noBasis, "", fmt.Errorf("seed the shaped dispatch container: %w", err)
	}
	// Probe before Capture: Capture pins a layer, and a guard after it would
	// refuse only after the pin already exists (the sibling path has the same
	// ordering rule).
	if !staging.Releasable() && staging.Sandbox().Capabilities().Isolated {
		return nil, noBasis, "", errors.Join(
			fmt.Errorf("staging backend %q captures state but does not expose ReleaseState", staging.Sandbox().Backend()),
			destroySessionSandbox(parentCtx, staging),
		)
	}
	state, err := staging.Capture(startCtx)
	if err != nil {
		return nil, noBasis, "", errors.Join(
			fmt.Errorf("capture the seeded dispatch state: %w", err),
			destroySessionSandbox(parentCtx, staging),
		)
	}

	// Create runs the shaping init, which creates absent grant roots before
	// masking the workspace. Apply then seeds their contents from the captured
	// state; the roots need not exist in the base image.
	ss, err := substrate.StartSessionSandbox(startCtx, shaped, dw.Opener, "", dw.Deny)
	if err != nil {
		return nil, noBasis, "", errors.Join(
			err,
			releaseStaging(parentCtx, staging, state),
			destroySessionSandbox(parentCtx, staging),
		)
	}
	if err := ss.Sandbox().Apply(startCtx, state); err != nil {
		return nil, noBasis, "", errors.Join(
			fmt.Errorf("apply the seeded state to the shaped dispatch container: %w", err),
			destroySessionSandbox(parentCtx, ss),
			releaseStaging(parentCtx, staging, state),
			destroySessionSandbox(parentCtx, staging),
		)
	}
	ss.SetBaseline(&state)
	if err := releaseStaging(parentCtx, staging, state); err != nil {
		return nil, noBasis, "", errors.Join(
			err,
			destroySessionSandbox(parentCtx, ss),
			destroySessionSandbox(parentCtx, staging),
		)
	}
	if err := destroySessionSandbox(parentCtx, staging); err != nil {
		return nil, noBasis, "", errors.Join(
			fmt.Errorf("destroy the shaped dispatch staging container: %w", err),
			destroySessionSandbox(parentCtx, ss),
		)
	}
	return ss, noBasis, "", nil
}

func releaseStaging(ctx context.Context, staging *substrate.SessionSandbox, state kerneltrace.WorkspaceState) error {
	if !staging.Releasable() {
		return nil
	}
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dispatchWorldDestroyTimeout)
	defer cancel()
	if err := staging.ReleaseCapture(releaseCtx, state); err != nil {
		return fmt.Errorf("release the seeded dispatch capture: %w", err)
	}
	return nil
}

func destroySessionSandbox(ctx context.Context, ss *substrate.SessionSandbox) error {
	if ss == nil {
		return nil
	}
	destroyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dispatchWorldDestroyTimeout)
	defer cancel()
	return ss.Destroy(destroyCtx)
}

// runDispatchContainer runs one report dispatch inside its own container world.
// The child scope is pure-causal (no worktree sandbox): the container is the
// substrate, and it is owned by this call. A report registers no proposal, so
// there is nothing to settle and the container is destroyed on every path.
//
// The body runs with the sandbox's workspace in its context so the runner builds
// the sub-agent's registry against the container; teardown discards the scope
// and destroys the container however the body ends. Teardown problems travel as
// a report caveat rather than a log line: a report registers no proposal, so the
// result is the only channel the orchestrator reads.
func runDispatchContainer(
	ctx context.Context,
	rt RetainedRuntime,
	parent *goatherd.Scope,
	prompt string,
	subParams jobs.SubAgentParams,
	timeout time.Duration,
	res subagent.WorldResolution,
	authority dispatchAuthority,
	sandbox *substrate.SessionSandbox,
) (out retainedRunResult, runErr error) {
	recordDispatchWorld(ctx, res)
	id := fmt.Sprintf("proposal:%d:%d", time.Now().UnixNano(), proposalSeq.Add(1))
	rt.BeginDispatchScope(id)
	scope, err := rt.ScopeManager.Fork(rt.RootScopeID, id, nil)
	if err != nil {
		rt.EndDispatchScope(id)
		ferr := fmt.Errorf("delegate: fork container dispatch scope: %w", err)
		if note := teardownDispatchWorld(ctx, rt, nil, nil, sandbox); note != "" {
			ferr = fmt.Errorf("%w; %s", ferr, note)
		}
		return retainedRunResult{}, ferr
	}
	recordWorldFact(ctx, rt.ScopeManager, scope.ID(), res)
	recordAuthorityFact(ctx, rt.ScopeManager, scope.ID(), authority)

	// Deferred so no return path — a body error, a supervisor halt, a panic —
	// leaves the container running. Both steps are bounded and cancel-free:
	// the dispatch's context is usually over by the time this runs, and a
	// teardown that honoured it would leak the very thing it exists to remove.
	defer func() {
		note := teardownDispatchWorld(ctx, rt, parent, scope, sandbox)
		if note == "" {
			return
		}
		// The caveat is a typed warning as well as prose: a retry replaces the
		// result, so the structured channel is what survives one (yaah-dgkh).
		out.Warnings = append(out.Warnings, note)
		if runErr != nil {
			runErr = &RetainedRunError{cause: runErr, note: note}
			return
		}
		out.Report = retainedNote(out.Report, note)
	}()

	sp := subParams
	sp.Workdir = sandbox.Workspace().WorkDir()

	runCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	runCtx = substrate.WithDispatchWorkspace(runCtx, sandbox.Workspace())
	// The container is another world for the same child; its guard refusals
	// must reach the envelope just as the worktree lane's do (yaah-938), and so
	// must the supervisor's interventions on it (yaah-vaxv).
	var denials []jobs.SubAgentDenial
	var interventions []jobs.SubAgentIntervention
	runCtx = jobs.WithSubAgentDenials(runCtx, &denials)
	runCtx = jobs.WithSubAgentInterventions(runCtx, &interventions)

	report, err := rt.Runner(runCtx, prompt, sp)
	return retainedRunResult{Report: report, Warnings: append(denialWarnings(denials), interventionWarnings(interventions)...)}, err
}

// runDispatchContainerProposal runs one proposal dispatch inside its own
// container world and seals the result as a GitDelta manifest. The container is
// destroyed at seal on every path — success, body error, or seal failure — so
// no world outlives the proposal and no lease or recovery scan is needed.
//
// A body error still yields a sealed (partial) manifest, matching the worktree
// lane: the work is reviewable, and the envelope says why the run stopped. A
// seal or persistence failure has no proposal to settle and is reported in the
// envelope, never silently dropped.
func runDispatchContainerProposal(
	ctx context.Context,
	rt RetainedRuntime,
	parent *goatherd.Scope,
	prompt string,
	subParams jobs.SubAgentParams,
	timeout time.Duration,
	res subagent.WorldResolution,
	authority dispatchAuthority,
	sandbox *substrate.SessionSandbox,
	basisState kerneltrace.WorkspaceState,
	basisDigest string,
) (out retainedRunResult, runErr error) {
	recordDispatchWorld(ctx, res)
	target := "host"
	var session *substrate.SessionSandbox
	if rt.DispatchWorlds != nil && rt.DispatchWorlds.SessionSandbox != nil {
		target = "session"
		session = rt.DispatchWorlds.SessionSandbox
	}
	id := fmt.Sprintf("proposal:%d:%d", time.Now().UnixNano(), proposalSeq.Add(1))
	rt.BeginDispatchScope(id)
	env := proposalEnvelope{ProposalID: id, Next: proposalVerbs(), World: string(res.Resolved), Target: target}
	env.setBasis(basisRecord(basisState))
	addDispatchWarnings(&env, res, nil)
	var scope *goatherd.Scope
	// The container must be gone by the time the envelope is returned. Both
	// teardown steps are bounded and cancel-free: the dispatch's context is
	// usually over by now, and a teardown that honoured it would leak the very
	// thing it exists to remove.
	defer func() {
		if note := teardownDispatchWorld(ctx, rt, parent, scope, sandbox); note != "" {
			env.Notes = appendSettleNote(env.Notes, note)
		}
		out.Proposal = &env
	}()

	scope, err := rt.ScopeManager.Fork(rt.RootScopeID, id, nil)
	if err != nil {
		rt.EndDispatchScope(id)
		env.Status = "error"
		env.Error = "fork container dispatch scope: " + err.Error()
		return retainedRunResult{}, nil
	}
	recordWorldFact(ctx, rt.ScopeManager, scope.ID(), res)
	recordAuthorityFact(ctx, rt.ScopeManager, scope.ID(), authority)

	root := sandbox.Workspace().WorkDir()

	sp := subParams
	sp.Workdir = root

	budgetDeadline := time.Now().Add(timeout)
	parentDeadline, parentHasDeadline := ctx.Deadline()
	budgetGoverns := timeout > 0 && (!parentHasDeadline || parentDeadline.After(budgetDeadline))

	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	runCtx = substrate.WithDispatchWorkspace(runCtx, sandbox.Workspace())
	var denials []jobs.SubAgentDenial
	var interventions []jobs.SubAgentIntervention
	runCtx = jobs.WithSubAgentDenials(runCtx, &denials)
	runCtx = jobs.WithSubAgentInterventions(runCtx, &interventions)
	result, bodyErr := rt.Runner(runCtx, prompt, sp)
	// The same funnel the worktree lane uses: the refusals this body recorded
	// and the interventions made on it keep the scalar `warning` in step with
	// the list, instead of appending past it (yaah-witj increment A review).
	// The degraded-world and basis caveats were already stamped at construction,
	// so a reader of either channel sees the same ordered set.
	addRunWarnings(&env, denials, interventions)
	runErrState := runCtx.Err()
	parentErr := ctx.Err()
	if cancel != nil {
		cancel()
	}

	var notes []string
	bodyFailure := ""
	if bodyErr != nil {
		source := classifyRetainedBodyFailure(bodyErr, timeout, runErrState, parentErr, budgetGoverns)
		bodyFailure = retainedBodyFailure(bodyErr, sp.Role, timeout, source)
		notes = append(notes, bodyFailure)
	}

	// The durable copy (meta.json) gets the only bound this path applies (see
	// maxDurableReportBytes): the manifest, the in-session proposal, and the
	// envelope's paging totals all see the same capped text.
	result = capDurableReport(result)

	// Seal on the dispatch context, not the (possibly expired) run context: a
	// timed-out body's partial work is still worth sealing.
	delta, review, sealErr := captureContainerDelta(ctx, sandbox)
	if sealErr != nil {
		notes = append(notes, "seal: "+sealErr.Error())
		env.Status = "error"
		// The manifest was never written, so nothing was retained to page:
		// the marker says so instead of naming a route that does not exist.
		env.setReport(result, retrieveProposalReport(""))
		env.Error = trimResult(strings.Join(notes, "; "))
		return retainedRunResult{}, nil
	}
	dir, manifestDigest, perr := persistGitDelta(ctx, rt.RepoPath, id, delta, review, result, bodyFailure, rt.SessionID, rt.RootScopeID, target, basisState, basisDigest, authority.planDigest)
	if perr != nil {
		notes = append(notes, "seal: persist delta: "+perr.Error())
		env.Status = "error"
		env.setReport(result, retrieveProposalReport(""))
		env.Error = trimResult(strings.Join(notes, "; "))
		return retainedRunResult{}, nil
	}
	sealPayload := map[string]any{
		"proposal_id":           id,
		"world":                 string(subagent.WorldContainer),
		"target":                target,
		"manifest_digest":       manifestDigest,
		"files":                 delta.Paths(),
		"basis_digest":          basisDigest,
		"artifact_dir":          dir,
		"authority_plan_digest": authority.planDigest,
	}
	// The basis identity beside its digest (yaah-witj increment A): the digest
	// proves the state, the identity says which commit it was.
	for k, v := range basisRecord(basisState).factFields() {
		sealPayload[k] = v
	}
	if _, ferr := parent.AppendFact(ctx, SchemaProposalSealed, "proposal", sealPayload); ferr != nil {
		// The manifest is durable; a missing seal fact is a record gap, not a
		// reason to throw the work away. Carry it to the caller visibly.
		notes = append(notes, "trace: seal fact: "+ferr.Error())
	}

	proposal := &retainedProposal{
		id:     id,
		delta:  delta,
		review: review,
		// The manifest's meta.json keeps the report verbatim (persistGitDelta
		// writes the raw text); this in-session copy must be the same text, or
		// paging would answer differently before and after a restart.
		result:      result,
		runErr:      bodyFailure,
		parentID:    rt.RootScopeID,
		mgr:         rt.ScopeManager,
		repoPath:    rt.RepoPath,
		workUnitID:  rt.WorkUnitID,
		basisState:  basisState,
		basisDigest: basisDigest,
		artifactDir: dir,
		deltaDigest: manifestDigest,
		// The declaration this settlement will cite: the jail lane's compiled
		// plan, carried into the proposal instead of re-derived at commit.
		authorityPlanDigest: authority.planDigest,
		world:               string(subagent.WorldContainer),
		target:              target,
		session:             session,
	}
	rt.Proposals.add(proposal)
	rt.Proposals.recordSealConflictFacts(ctx, proposal)
	env.markSelectableByConstruction(proposal)

	env.Status = "proposal"
	env.setReport(result, retrieveProposalReport(id))
	env.Files = delta.Paths()
	reviewText := review
	if reviewText == "" {
		reviewText = delta.RenderDiff()
	}
	env.setDiff(reviewText, retrieveProposalDiff(id))
	if len(notes) > 0 {
		env.Error = trimResult(strings.Join(notes, "; "))
	}
	return retainedRunResult{}, nil
}

// dispatchScopeCapExceeded reports whether the runtime's scope tree is at
// its active-dispatch cap (yaah-95ri.4). Checked before every container or
// worktree fork so a saturated substrate refuses the dispatch fast with
// ErrScopeExhausted — before any world is provisioned and before the
// watchdog arms — instead of hanging into a watchdog kill later.
//
// Resumed scopes are excluded (yaah-95ri.7): startup recovery re-admitted
// them from the trace, and nothing runs under them in this process, so
// counting them would refuse every dispatch after a crash — exactly the
// state a restart is supposed to clear.
func dispatchScopeCapExceeded(rt RetainedRuntime) error {
	if rt.ScopeManager == nil {
		return nil
	}
	active := jobs.DispatchScopeCount(rt.ScopeManager.ActiveScopes(), rt.ResumedScopes)
	cap := jobs.ResolveDispatchScopeCap(rt.MaxDispatchScopes)
	if active < cap {
		return nil
	}
	return fmt.Errorf("%w: %d active scopes at cap %d", jobs.ErrScopeExhausted, active, cap)
}

// teardownDispatchWorld discards the dispatch's pure-causal scope and destroys
// its container. It returns a caveat naming what it could not remove, or "".
func teardownDispatchWorld(ctx context.Context, rt RetainedRuntime, parent, scope *goatherd.Scope, sandbox *substrate.SessionSandbox) string {
	var notes []string
	if scope != nil {
		// In-flight bookkeeping ends with the scope, whichever lane owned it
		// (yaah-95ri.6): the reaper's live-set must forget it exactly when
		// the scope dies.
		rt.EndDispatchScope(scope.ID())
		var err error
		switch {
		case parent != nil:
			err = parent.Discard(scope)
		case rt.ScopeManager != nil:
			// Parent-handle fallback (yaah-95ri.4): a nil parent must not
			// silently strand a forked scope — the manager-level discard
			// reaches the same child by ID.
			err = rt.ScopeManager.Discard(scope.ID())
		}
		if err != nil {
			notes = append(notes, "dispatch scope discard failed: "+err.Error())
		}
	}
	if sandbox != nil {
		destroyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dispatchWorldDestroyTimeout)
		defer cancel()
		if err := sandbox.Destroy(destroyCtx); err != nil {
			notes = append(notes, "dispatch container teardown failed: "+err.Error())
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return strings.Join(notes, "; ")
}
