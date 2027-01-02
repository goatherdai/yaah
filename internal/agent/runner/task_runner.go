package runner

// task_runner.go builds the per-dispatch task runner: makeTaskRunner
// resolves one dispatch's routing, registry, budget, scope, and supervision
// bridge, then hands the run sequence to dispatchRun. The concern-named
// files beside it hold the pieces: task_runner_opts.go the shared option
// state, dispatch_route.go the provider/model chain, dispatch_acp.go the
// external backend path, dispatch_id.go the dispatch identity,
// supervised_start.go the start gate, revert.go the rollback substrate,
// dispatch_bridge.go the supervision bridge, dispatch_run.go the loop
// sequence, retained_context.go the trace binding.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/tools"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// makeTaskRunner creates a sub-agent runner that honours roles, timeouts,
// iteration caps, and nesting depth.
//
// remainingDepth bounds how many levels of nested task calls the
// returned runner may itself issue. When it reaches zero the task tool
// is omitted from the sub-loop's registry, so nesting is bounded
// structurally without relying on middleware alone. Depth is hardcoded to 1.
func makeTaskRunner(opts taskRunnerOpts, remainingDepth int) tools.TaskRunner {
	return func(ctx context.Context, run jobs.SubAgentRun, prompt string, params tools.SubAgentParams) (jobs.SubAgentResult, error) {
		// A per-dispatch world overrides the session's substrate for this
		// dispatch only (yaah-ihfh.3). The shadow copy keeps the captured
		// closure state immutable, so a container dispatch cannot leak its
		// workspace into the next one. The workspace and the host path
		// validator are mutually exclusive by construction: the workspace is
		// the substrate, and a validator rooted on the host would gate paths
		// in a tree this dispatch never sees.
		opts := dispatchOpts(opts, ctx)
		role := subagent.SubAgentRole(params.Role)
		// The role profile comes from THIS session's registry (opts.roles,
		// threaded from the composition root); the process-wide default
		// registry is never read on the dispatch path (yaah-1000).
		profile := roleProfileFrom(opts.roles, role)

		// Resolve routing and the output cap before any in-process preflight.
		// An external ACP agent does not use yaah's tool registry, permission
		// rules, or confinement, so those checks must not gate it.
		outLimit := resolveOutputLimit(params.OutputLimit, opts.subCfg, role, opts.outputLimit)
		route := resolveDispatchRoute(opts, role, params, profile)

		// An ACP-backed role hands the entire turn to the external agent.
		// The runner owns model/start/usage/transcript reporting, so none of
		// the in-process loop, scope, or settlement machinery applies here.
		if route.backend == "acp" {
			return runACPDispatch(ctx, run, prompt, opts, role, params, route, outLimit)
		}

		// The coop relay (yaah-cny5). A dispatch whose role opted in joins the
		// session's relay bus and carries its own address from here on, so
		// the registry can bind the tool to it and the prompt can name it —
		// one address, one source. Joining before the scope exists is
		// deliberate: the address is the dispatch's, not its scope's, and a
		// dispatch that never gets a scope (tracing off) must still be
		// addressable. Leave retires the address when the run ends, so a
		// finished worker is not a send target. relayID is cleared first: the
		// shadow copy this closure holds is the PARENT's options, and a nested
		// delegate must not inherit its parent's address as its own.
		opts.relayID = ""
		if opts.coop != nil && profileWantsRelay(profile) {
			opts.relayID = opts.coop.Join(string(role))
			defer opts.coop.Leave(opts.relayID)
		}

		// Is THIS dispatch supervised? (design §4.2, yaah-ugtl) The
		// dispatching tool resolves it — the per-call revertable override over
		// the session posture — and carries the answer on the dispatch
		// context, because SubAgentParams has no supervision field and a
		// dispatch parameter is not a caller decision. Read before the bridge
		// derives its own context, so the answer is the caller's.
		//
		// The RESOLVED answer also goes into opts, which is the per-dispatch
		// shadow copy (see dispatchOpts), so the nested delegate tool this
		// run registers resolves the way this dispatch did instead of falling
		// back to a zero posture (review M1).
		supervisedDispatch := tools.SupervisedDispatch(ctx)
		opts.supervised = supervisedDispatch

		// Permission rulesets (parity W5.7): the role's own rules apply
		// first, the parent's inherited ceiling appended AFTER so an
		// inherited deny wins over any role-file rule for the same tool
		// and resource — a ceiling narrows, never widens. The parent
		// carries the ceiling on the dispatch context (it recomputes the
		// filter from its live config per dispatch); a dispatch with no
		// ceiling inherits nothing, exactly the pre-W5.7 behavior.
		rolePermissions := withInheritedCeiling(profile.Permissions, permissions.Inherited(ctx))

		// Shell-command allowlist for this dispatch's blocking guard
		// (supervisor.rules.destructive_guard): config role entry > role
		// file > nil, and nil inherits the global default the guard
		// check already carries — the same precedence shape as
		// provider/model, with the global default in the config-default
		// seat. An explicit empty list stays deny-all. Resolved HERE
		// because the sub-agent loop's owner ID is its trace session,
		// not the role: the guard cannot look the role up when it
		// denies.
		guardAllow := opts.subCfg.Roles[string(role)].AllowCommands
		if guardAllow == nil {
			guardAllow = profile.AllowCommands
		}

		// A tool-less profile is valid — some roles (e.g. grump) are
		// designed to respond without calling any tools.

		subReg, subConf, rerr := buildSubAgentRegistry(opts, profile, role, remainingDepth, params.Workdir)
		if rerr != nil {
			return jobs.SubAgentResult{}, fmt.Errorf("sub-agent %s: %w", role, rerr)
		}

		b := resolveSubAgentBudget(params.MaxLoopCycles, params.MaxToolTurns, profile, opts.subCfg, role)

		// Record the effective budget and its provenance on the
		// sub-agent span (subagent-turn-budget-floors §4.7) so a trace
		// answers "who set this budget to N?" directly.
		if span := trace.SpanFromContext(ctx); span.IsRecording() {
			span.SetAttributes(
				attribute.Int("subagent.budget.iterations", b.Iterations),
				attribute.String("subagent.budget.iterations_source", b.IterationsSource.String()),
				attribute.Int("subagent.budget.turns", b.Turns),
				attribute.String("subagent.budget.turns_source", b.TurnsSource.String()),
			)
		}

		effectiveCW := opts.subContextWindow
		if rc, ok := opts.subCfg.Roles[string(role)]; ok && rc.ContextWindow > 0 {
			effectiveCW = rc.ContextWindow
		}

		jsonMode := params.JSONMode
		if !jsonMode && opts.subCfg.Roles[string(role)].JSONMode {
			jsonMode = true
		}
		if !jsonMode && profile.JSONMode {
			jsonMode = true
		}
		if !jsonMode && opts.subCfg.JSONMode {
			jsonMode = true
		}

		sysPrompt := buildSubAgentSysPrompt(opts, role, profile, jsonMode, params.Workdir, subConf)

		// Record the role's directives on the sub-agent span so traces
		// show which policy statements this child received (if any).
		if ds := opts.subCfg.Roles[string(role)].Directives; len(ds) > 0 {
			if span := trace.SpanFromContext(ctx); span.IsRecording() {
				span.SetAttributes(attribute.String("subagent.directives", strings.Join(ds, " | ")))
			}
		}

		// Announce the resolved model before the loop runs so the parent
		// emits its sub-agent start event with the role/model pairing,
		// and the model pointer carries the final value even when the
		// loop errors early.
		run.ReportModel(route.model)
		run.NotifyStart(route.model)

		subTraceID := subAgentTraceID(role, opts.parentSession, dispatchClock(opts))
		traceContext := subAgentRetainedContext(ctx, opts, role, params.Workdir, subConf, subReg)
		traceCWD := subAgentTraceCWD(opts, params.Workdir)

		// Persist the trace-owner mapping so Goatherd facts recorded under
		// the synthetic sub-ID remain joinable to the parent session
		// (consolidate-persistence Phase 0 / finding F4).
		if opts.db != nil {
			if err := opts.db.RecordTraceOwner(subTraceID, opts.parentSession, string(role)); err != nil {
				slog.Debug("trace_owner: record failed", "owner", subTraceID, "err", err)
			}
		}

		// Create a scope for this sub-agent so the supervisor can
		// inject guidance or halt it during execution. The scope is a
		// fork of the session's root scope (adoption plan D1), so the
		// supervisor sees the true dispatch tree; the fork's sandbox is
		// the sub-agent's workspace: its own worktree when the dispatch
		// isolated one, otherwise the root's shared sandbox (nil for an
		// isolated session — the container is the substrate, isolation
		// plan D2).
		var subScope *goatherd.Scope
		if mgr := opts.scopeManager; mgr != nil {
			dispatchOpts := opts
			if opts.workUnitRuntime != nil {
				if unitRoot, unitDefaults, ok := opts.workUnitRuntime(params.WorkUnitID); ok {
					dispatchOpts.rootScopeID = unitRoot
					dispatchOpts.defaults = unitDefaults
				}
			}
			var cerr error
			subScope, cerr = createSubAgentScope(pipeline.ScopeSourceOf(mgr), dispatchOpts, subTraceID, params.Workdir)
			if cerr != nil {
				// A scope-creation failure fails the dispatch (R1
				// review): the durable worktree record is part of the
				// supervision contract, and a sub-agent that runs
				// unsupervised against a worktree the trace cannot
				// find is exactly the orphan this exists to prevent.
				return jobs.SubAgentResult{}, fmt.Errorf("sub-agent scope: %w", cerr)
			}
			// The run's scope dies with the run (yaah-95ri.4): every
			// dispatch body — report or proposal, container, worktree or
			// direct — leaves its runner-side supervision scope discarded.
			// The retained proposal's own scope is a separate fork that
			// survives until settlement; this one bridges THIS body only.
			defer func() {
				if derr := mgr.Discard(subScope.ID()); derr != nil {
					slog.Debug("dispatch scope discard at run end", "scope", subScope.ID(), "err", derr)
				}
			}()
		}

		// Record the resolved jail placement on the sub-agent's trace (Plan 7
		// Phase 3): requested vs resolved, the backend, and the sole writable
		// root — so an advisory run is never read as jailed.
		recordConfinementFact(ctx, subScope, subConf)

		// The pre-run workspace snapshot of the CURRENT generation
		// (yaah-1050.1.3); see preRunCapture in revert.go for the capture
		// and clear semantics the start gate and the rollback read.
		capture := preRunCapture{scope: subScope}
		var captureErr error

		// The snapshot's feature description (yaah-k0x1): the dispatch
		// label when one was supplied, otherwise the dispatch prompt
		// trimmed, whitespace-collapsed, and clipped. Computed ONCE, before
		// the bridge, from the ORIGINAL prompt — a redirect successor's
		// first message is the supervisor's guidance, and the feature must
		// keep describing the task the scope was dispatched for — so the
		// registry never holds a full prompt. SubAgentParams carries no
		// label today; when one lands, it takes the label seat.
		feature := supervision.DeriveFeature("", prompt)

		// Supervision bridge (adoption plans A2/A3): the run registers
		// its steering channel and its cancellation under the scope ID,
		// so the scope_ops tool's inject and halt reach this loop
		// instead of only recording trace facts. The loop runs under a
		// context derived from the dispatch's, so cancelling it stops
		// the run without touching the caller's context. The bridge —
		// steer channel, quiesce/Done, registration — is created ONCE
		// for the whole run sequence and torn down once at its end (the
		// explicit cut after the sequence, which closes Done before it
		// removes the registration — review finding #4). The deferred
		// teardown is panic safety only.
		//
		// The host-supervision hook's context: the dispatch's own, captured
		// before any generation replaces it, so a halt or a redirect handoff
		// (both of which cancel the CURRENT generation's context) never stops
		// host-side supervision for the workers still running. Captured
		// unconditionally at its declaration (PR #417 review finding 7): the
		// bridge guard below decides WHETHER supervision happens, not what its
		// context is, and the hook call site has its own bridge.isLive() check.
		superviseCtx := ctx
		bridge := newDispatchBridge(opts.runs, subScope, role, params.Workdir, feature, ctx)
		if bridge != nil {
			ctx = bridge.register()
			// Snapshot the workspace this generation starts from, so a
			// revert claimed against THIS generation can restore it.
			captureErr = capture.capture(ctx)
			bridge.markReversible(subScope, capture.ok)
			bridge.live = true
			defer bridge.panicGuard()
		}

		// Supervised start gate (design §4.2, yaah-ugtl): a supervised
		// dispatch either owns a rollback substrate or it does not start. The
		// capture above is the reversible half — fatal here, because running
		// on would leave the supervisor's snapshot advertising a revert whose
		// snapshot never landed — and require_reversible turns a scope that
		// can never roll back (a container session, a shared root) into a
		// refusal instead of an unrevertable run. An unsupervised dispatch
		// returns nil here without reading either flag.
		if gaterr := supervisedStartRefusal(supervisedStart{
			supervised:        supervisedDispatch,
			requireReversible: opts.requireReversible,
			role:              role,
			subScope:          subScope,
			runsAvailable:     opts.runs != nil,
			captureAttempted:  capture.attempted,
			captured:          capture.ok,
			captureErr:        captureErr,
		}); gaterr != nil {
			if bridge.isLive() {
				// The end-of-sequence cut's order, so a redirect waiter that
				// observes Done can still find the run: Done closes while the
				// registration is live, then the generation-guarded removal.
				// The claimability close comes first for the same reason as
				// the sequence teardown's (PR #516 review finding): the
				// capture and gate window above left the generation open,
				// and a redirect claimed there must be refused at the
				// removal, not accepted and silently dropped.
				bridge.closeClaim()
				bridge.cut()
			}
			return jobs.SubAgentResult{}, gaterr
		}

		// Host-side supervision hook (yaah-0nbb, design §4.8): headless mode's
		// start seam. It is called ONCE per dispatch — after the bridge has
		// registered (so the scope is a member of the batch) and after the
		// supervised start gate has passed (so a refused dispatch never starts a
		// loop that would watch a run which does not exist).
		//
		// The returned stop is DEFERRED rather than called at the
		// end-of-sequence cut below: the defer runs at this body's return, i.e.
		// after that teardown, so the loop's last tick sees the same membership
		// the dispatch envelope does — and a panic anywhere in the gauntlet still
		// joins the loop instead of leaking it.
		if bridge.isLive() && opts.superviseRun != nil {
			if stop := opts.superviseRun(superviseCtx, bridge.id()); stop != nil {
				defer stop()
			}
		}

		// Per-turn checkpointing is enabled per role (subagent.roles.<name>.
		// turn_checkpoints). When active, the checkpointer lives on this
		// sub-agent's own scope so turn rewinds never touch the supervised
		// tool's attempt-level checkpoints.
		var turnCk agent.TurnCheckpointer
		if opts.subCfg.Roles[string(role)].TurnCheckpoints && subScope != nil && subScope.Sandbox() != nil {
			turnCk = NewGoatherdTurnCheckpointer(pipeline.ScopeSourceOf(opts.scopeManager), subScope.ID(), subScope.Sandbox())
		}

		// The guard refusals THIS run records, reported after the loop so the
		// dispatch envelope can carry them (yaah-938). Both deny paths are
		// wrapped here, per run: the check and the recorder are created once at
		// wiring and shared with the parent loop, so wrapping them at the
		// service would attribute the parent's refusals to this child.
		denials := newDenialLog()
		guardCheck, guardDenyRec := denials.wrap(opts.guardCheck, opts.guardDenyRec)

		d := &dispatchRun{
			opts:            opts,
			role:            role,
			profile:         profile,
			params:          params,
			route:           route,
			run:             run,
			outLimit:        outLimit,
			rolePermissions: rolePermissions,
			guardAllow:      guardAllow,
			subReg:          subReg,
			subConf:         subConf,
			budget:          b,
			effectiveCW:     effectiveCW,
			jsonMode:        jsonMode,
			sysPrompt:       sysPrompt,
			subTraceID:      subTraceID,
			traceCWD:        traceCWD,
			traceContext:    traceContext,
			subScope:        subScope,
			turnCk:          turnCk,
			denials:         denials,
			guardCheck:      guardCheck,
			guardDenyRec:    guardDenyRec,
			bridge:          bridge,
			capture:         &capture,
		}
		result, runErr := d.runSequence(ctx, prompt)

		// End-of-sequence bridge teardown, in the order review finding
		// #4 requires: Done closes while the registration is still
		// live, so a redirect waiter that observes Done can still find
		// the run — then the generation-guarded removal, so this run's
		// teardown can never remove a successor's registration.
		if bridge.isLive() {
			bridge.closeClaim()
			bridge.cut()
		}

		// The typed outcome: the final generation's text, transcript, stop,
		// denials and confinement, plus every generation's accumulated
		// supervision interventions (the sequence-level account).
		out := jobs.SubAgentResult{
			Text:        result,
			Transcript:  d.outTranscript,
			Stop:        d.outStop,
			Denials:     d.outDenials,
			Confinement: d.outConfinement,
		}
		out.Interventions = d.captured
		return out, runErr
	}
}
