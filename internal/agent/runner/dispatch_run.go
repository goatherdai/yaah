package runner

// dispatch_run.go runs one dispatch's loop sequence. dispatchRun carries the
// resolved per-dispatch state makeTaskRunner builds; runOnce is ONE
// generation's complete run plus its post-run accounting gauntlet;
// runSequence is the outer redirect/revert adoption loop that re-enters
// runOnce on the same bridge.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/agent/llm"
	"github.com/goatherdai/yaah/internal/budget"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/supervision"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// dispatchRun is one dispatch's resolved loop inputs and mutable run-sequence
// state, built once by makeTaskRunner after the supervised start gate passes.
// The immutable fields are the dispatch's resolved routing, registry, budget,
// prompt, and trace identity; bridge, capture, denials, and captured are the
// mutable state the run sequence shares across generations.
type dispatchRun struct {
	opts    taskRunnerOpts
	role    subagent.SubAgentRole
	profile subagent.RoleProfile
	params  tools.SubAgentParams
	route   dispatchRoute
	// run is the caller's explicit run contract (approval, model/world/usage
	// reporting, heartbeat).
	run             jobs.SubAgentRun
	outLimit        int
	rolePermissions permissions.Rules
	guardAllow      []string
	subReg          *tools.Registry
	subConf         *subAgentConfinement
	budget          budget.Budget
	effectiveCW     int
	jsonMode        bool
	sysPrompt       string
	subTraceID      string
	traceCWD        string
	traceContext    *kerneltrace.RetainedContext
	subScope        *goatherd.Scope
	turnCk          agent.TurnCheckpointer
	denials         *denialLog
	guardCheck      func(ownerID, toolName, argsJSON string) string
	guardDenyRec    supervision.DenyRecorder
	bridge          *dispatchBridge
	capture         *preRunCapture
	// captured accumulates every generation's supervision records, because
	// the envelope carries ONE account of the whole sequence and a drain is
	// destructive: a redirect successor that recorded its own (or nothing)
	// must add to its predecessor's records, never replace them
	// (PR #415 review finding 1). The single capture happens after the
	// sequence loop, in makeTaskRunner's end-of-sequence cut.
	captured []tools.SubAgentIntervention

	// The post-run facts of the FINAL generation, returned in the typed
	// SubAgentResult: the transcript, the typed stop, the guard denials and
	// the confinement the body actually had.
	outTranscript  []types.Message
	outStop        tools.SubAgentStop
	outDenials     []tools.SubAgentDenial
	outConfinement tools.SubAgentConfinement
}

// runOnce builds ONE loop on the shared bridge, runs it, and performs that
// run's complete post-run accounting gauntlet — transcript/stop/denials
// capture, usage and confinement facts, the integrity gates, output
// budgeting, and span attributes. runSequence calls it exactly once today;
// it is the seam yaah-8gxg.3 re-enters on the SAME scope and steerCh after a
// live redirect.
func (d *dispatchRun) runOnce(ctx context.Context, prompt string) (string, error) {
	// The feed seam (yaah-k0x1): THIS generation's in-flight table,
	// fetched after bridge.register stamped bridge.generation. The observer
	// closure forwards the loop's tool start/end events into it; the
	// per-run closure is what supplies the scope, since events carry
	// none. A nil table — no bridge — leaves the observer nil and
	// the loop exactly as before.
	var eventObserver func(agent.Event)
	if d.bridge.isLive() {
		if tbl := d.opts.runs.InFlightTable(d.bridge.id(), d.bridge.generation()); tbl != nil {
			eventObserver = func(ev agent.Event) {
				switch e := ev.(type) {
				case *agent.ToolStartEvent:
					tbl.ObserveStart(e.Key, e.ID, e.Name, e.Args)
				case *agent.ToolEndEvent:
					tbl.ObserveEnd(e.Key, e.ID)
				}
			}
		}
	}
	// Report the child's usage to the parent live: the loop's OnUsage
	// fires with its cumulative total after every model call, and the
	// reporter turns those snapshots into additive deltas. The final
	// flush covers any remainder the loop did not observe, so the parent
	// total stays exact without reporting the full spend twice. The
	// reporter is wired at assembly (SubAgentConfig.OnUsage) so the returned
	// Loop is immutable after construction.
	reporter := newSubAgentUsageReporter(d.run.Usage, d.run.UsageObserver)
	subLoop := agent.NewSubAgentLoop(d.route.provider, d.subReg, d.route.model, d.sysPrompt, agent.SubAgentConfig{
		Permissions:            d.rolePermissions,
		Approve:                d.run.Approve,
		Breaker:                d.opts.breaker,
		ProviderName:           d.route.providerName,
		Temperature:            d.profile.Temperature,
		TopP:                   d.profile.TopP,
		MaxLoopCycles:          d.budget.Iterations,
		MaxToolTurns:           d.budget.Turns,
		BudgetIterationsSource: d.budget.IterationsSource.String(),
		BudgetTurnsSource:      d.budget.TurnsSource.String(),
		MaxRetries:             d.opts.defaults.MaxRetries,
		RetryBackoffSecs:       d.opts.defaults.RetryBackoffSecs,
		MaxToolConcurrency:     d.opts.defaults.MaxToolConcurrency,
		EvidenceGuardNudge:     d.opts.defaults.EvidenceGuardNudge,
		EvidenceGuardHalt:      d.opts.defaults.EvidenceGuardHalt,
		JSONMode:               d.jsonMode,
		SeedMessages:           d.params.SeedMessages,
		ToolResultMaxLines:     d.opts.defaults.ToolResultMaxLines,
		ToolResultMaxBytes:     d.opts.defaults.ToolResultMaxBytes,
		ToolSpillDir:           d.opts.toolSpillDir,
		PruneProtectTokens:     d.opts.defaults.PruneProtectTokens,
		PruneMinReclaim:        d.opts.defaults.PruneMinReclaim,
		PruneMinTurns:          d.opts.defaults.PruneMinTurns,
		PrunePressureFraction:  d.opts.defaults.PrunePressureFraction,
		ContextWindow:          d.effectiveCW,
		OtelEnabled:            d.opts.OtelEnabled,
		OtelVerbose:            d.opts.OtelVerbose,
		SessionID:              d.subTraceID,
		TraceStore:             d.opts.traceStore,
		TraceCWD:               d.traceCWD,
		RetainedContext:        d.traceContext,
		SteerCh:                d.bridge.steer(),
		EventObserver:          eventObserver,
		DestructiveGuard:       d.guardCheck,
		ShellGuardAllow:        d.guardAllow,
		ShellGuardDenyRec:      d.guardDenyRec,
		CaptureLost:            d.opts.captureLost,

		TurnCheckpointer:      d.turnCk,
		TurnCheckpointEnabled: d.turnCk != nil,
		TurnCheckpointMax:     d.opts.defaults.TurnCheckpointMax,
		MaxTurnRestores:       d.opts.defaults.MaxTurnRestores,
		OnUsage:               reporter.observe,
		Heartbeat:             func(context.Context) { d.run.Beat() },
	})

	result, runErr := subLoop.Run(ctx, prompt)
	reporter.flush(subLoop.RunningUsage())
	// The loop has returned: nothing is executing inside the
	// scope's sandbox anymore, so steering must stop claiming
	// delivery — a buffered injection the returned loop will never
	// drain is a false "delivered" (PR #398 review finding 10).
	if d.bridge.isLive() {
		d.opts.runs.MarkReturned(d.bridge.id(), d.bridge.generation())
	}
	// Capture the final conversation so a turn-exhausted dispatch can be
	// continued from its context instead of restarted cold. The facts ride
	// the typed result back to the caller (the caller's own context may
	// already be cancelled by a timeout; the result carries them regardless).
	d.outTranscript = subLoop.State.Messages
	var maxIterErr agent.MaxIterationsError
	iterExhausted := errors.As(runErr, &maxIterErr)
	d.outStop = tools.SubAgentStop{
		// The loop sets TurnBudgetExhausted on the hard iteration stop too;
		// only the soft tool-turn cap means tools were stripped.
		TurnBudgetExhausted:      subLoop.State.TurnBudgetExhausted && !iterExhausted,
		IterationBudgetExhausted: iterExhausted,
		HaltedBySupervisor:       d.bridge.haltedLoad(),
		FinishReason:             subLoop.State.LastFinishReason,
	}
	// The run's guard refusals ride the result: the trace already records
	// them for an operator, but the orchestrator only sees what the result
	// carries (yaah-938).
	d.outDenials = d.denials.list()
	// Hand this run the supervisor's account of it: every decision and
	// rules action that named this scope, in tick order (yaah-vaxv,
	// design §4.10). The trace already holds each record as a fact
	// (supervision.ScopeRecordSink writes it where it is made); this is
	// the envelope half, the only half the orchestrator reads. Drained
	// rather than read: the run that just returned is the run those
	// records were about, and a redirect successor opens its own
	// account on the same scope. ACCUMULATED, not assigned — the
	// capture itself is once per sequence, below, because a
	// destructive drain whose result is overwritten loses those
	// records from the log and the envelope alike. WithoutCancel keeps
	// the drain alive when a timeout ended the run: a halted dispatch
	// is exactly the one whose interventions matter, and a halt's own
	// record is appended BEFORE the cancel that settled this run.
	d.captured = append(d.captured, d.opts.runs.DrainInterventions(d.bridge.id())...)
	recordSubAgentUsage(context.WithoutCancel(ctx), d.opts.traceStore, d.subTraceID, d.opts.parentSession, string(d.role), d.route.model, d.params.Lane, d.bridge.generation(), subLoop.OwnUsage())
	// Record the jail the body actually ran under, not just the one the
	// previous fact resolved: a backend can pass its availability check and
	// still fail to establish containment at exec time.
	recordConfinementDegradedFact(context.WithoutCancel(ctx), d.subScope, d.subConf)
	// Hand that same post-run truth back to the caller: the proposal a
	// worktree run seals cites the enforcement the run had, and the dispatch
	// cannot see this record any other way.
	d.outConfinement = d.subConf.report()

	// The bridge cut is deliberately NOT here: review finding #4
	// requires Done to close while the registration is still live,
	// so the teardown is the outer sequence's end-of-sequence cut
	// (close(quiesce) then UnregisterGeneration), never a
	// mid-gauntlet Unregister that left a Done waiter finding
	// ErrNoRun.

	result, runErr = d.classifyResult(ctx, d.bridge.haltedLoad(), result, runErr)
	result = capSubAgentOutput(result, d.outLimit, d.effectiveCW)

	if span := trace.SpanFromContext(ctx); span.IsRecording() {
		span.SetAttributes(
			attribute.Int("subagent.prompt_tokens", subLoop.State.TotalTokens.PromptTokens),
			attribute.Int("subagent.completion_tokens", subLoop.State.TotalTokens.CompletionTokens),
			attribute.String("subagent.model", d.route.model),
		)
	}

	return result, runErr
}

// classifyResult turns the loop's raw outcome into the dispatch's honest
// report: a supervisor halt is a deliberate stop, silent pseudo-successes
// (empty output, unexecuted markup, fabricated transcripts) become explicit
// errors, and a failure carries the sub-agent's trace.
func (d *dispatchRun) classifyResult(ctx context.Context, halted bool, result string, runErr error) (string, error) {
	// A supervisor halt is a deliberate stop, not a failure to
	// retry: report it as such instead of surfacing the raw
	// context-canceled noise from the cancelled run.
	if halted && runErr != nil {
		runErr = fmt.Errorf("sub-agent %s halted by supervisor", d.role)
	}

	// Whitespace-only output is a silent failure (observed when a
	// forced final turn degenerates after tools are stripped). Turn
	// it into an explicit error so the orchestrator can retry with
	// a narrower task instead of seeing an empty result.
	if runErr == nil && strings.TrimSpace(result) == "" {
		runErr = fmt.Errorf("sub-agent %s produced no output — its final turn returned empty content (likely hit its turn cap mid-task; consider raising max_turns)", d.role)
	}

	// Markup-only output is a silent pseudo-success (issue #314):
	// the model emitted a tool call in a nonstandard text dialect,
	// the call never executed, and the raw markup became the report.
	// Turn it into an explicit error so the orchestrator never
	// accepts an unexecuted tool call as a completed task.
	if runErr == nil && llm.LooksLikeUnexecutedToolCalls(result) {
		runErr = fmt.Errorf("sub-agent %s returned unexecuted tool-call markup as its final report — the model emitted a tool call in a nonstandard text dialect that was never executed; treat this dispatch as failed (consider raising max_turns or reducing the role's toolset)", d.role)
	}

	// A zero-tool role cannot have executed anything, so a command
	// transcript with output evidence in its final report is
	// fabricated (issue #329 — the same pseudo-success class without
	// the markup). Scoped to tool-less dispatches: a role with a
	// shell quoting a transcript it really produced is legitimate.
	if runErr == nil && len(d.profile.Tools) == 0 && llm.LooksLikeFabricatedTranscript(result) {
		runErr = fmt.Errorf("sub-agent %s has no tools but returned a command transcript with invented output — the report is fabricated, nothing was executed; treat this dispatch as failed", d.role)
	}

	// Enrich errors with the sub-agent's trace so the orchestrator can see
	// exactly which tool calls led to the failure. The profile reader is
	// injected by the composition root, which owns the trace store: the
	// runner opens no store of its own, and a nil reader (no composition
	// root, or tracing off) leaves the error untouched.
	if runErr != nil && d.opts.traceProfile != nil {
		if profile := d.opts.traceProfile(ctx, d.subTraceID); profile != "" {
			runErr = fmt.Errorf("%w\n\nSubagent trace:\n%s", runErr, profile)
		}
	}
	return result, runErr
}

// runSequence is the outer sequence: a dispatch runs one loop per generation
// of its bridge. Each iteration performs the inner run's complete gauntlet,
// then checks for a claimed live redirect (yaah-8gxg.4): when the supervisor
// claimed this generation, consume its guidance, open a fresh generation on
// the SAME scope, and loop back into runOnce. Only an unclaimed return ends
// the sequence, and the one result the envelope carries is the FINAL run's
// (finding #1) — a cancelled predecessor's report never leaks out.
func (d *dispatchRun) runSequence(ctx context.Context, prompt string) (string, error) {
	var result string
	var runErr error
	// A supervisor halt that lands after runOnce captured its stop
	// fact — between the capture and a redirect-adoption check —
	// would otherwise surface as the predecessor's own outcome: a
	// successful result reported as completion, or the Handoff
	// cancellation and trace dump read as an ordinary, retryable
	// failure, while the recorded stop fact still denies the halt
	// (PR #400 review finding 5). Re-capture the stop honestly and
	// report the deliberate stop; never hand back the stale result.
	lateHalt := func() {
		result = ""
		runErr = fmt.Errorf("sub-agent %s halted by supervisor", d.role)
		d.outStop = tools.SubAgentStop{HaltedBySupervisor: true}
	}
	for {
		result, runErr = d.runOnce(ctx, prompt)
		if !d.bridge.isLive() {
			break
		}
		req, adopted := d.opts.runs.ConsumeRedirectOrClose(d.bridge.id(), d.bridge.generation())
		if !adopted {
			break
		}
		// The cancelled run's return is the redirect's confirmed
		// handoff signal (finding #2): adoption happens only after
		// the current run has actually returned — never on a
		// quiesce timeout with the old Done still open.
		//
		// A supervisor halt wins over a pending redirect: the halt
		// landed while the cancelled generation was ending, so no
		// successor may start — the sequence ends and the claim is
		// dropped with it (PR #398 review finding: the flag was reset
		// below instead, erasing a real halt and running a successor
		// under it). Redirect stops no longer set the flag at all:
		// they hand off through Run.Handoff, so the flag now means
		// exactly "a supervisor halted this sequence".
		if d.bridge.haltedLoad() {
			// The sequence has decided to end. The adopted generation
			// already refuses second claims — the single-winner mark
			// outlives its payload — but ErrAlreadyClaimed implies a
			// live handoff; the close converts the refusal to ErrNoRun,
			// the sequence's terminal answer, before the stop capture
			// write runs against a registration that still reads
			// claimable (PR #516 review finding).
			d.bridge.closeClaim()
			lateHalt()
			break
		}
		// The successor gets a fresh steerCh (the old generation's
		// buffered guidance is drained away) and a fresh
		// registration, so snapshot/inject/halt reach the new loop,
		// under a fresh cancellable context derived from baseCtx.
		// The guidance becomes the successor's FIRST user message —
		// an empty deposit re-runs the original prompt rather than
		// starting a promptless loop.
		for len(d.bridge.steerCh) > 0 {
			<-d.bridge.steerCh
		}
		d.denials.denials = nil
		// Live revert (yaah-1050.1.3): roll the workspace back to the
		// PREVIOUS generation's pre-run snapshot BEFORE the successor
		// generation registers — the rollback that separates revert
		// from plain redirect (the LLM-side handoff above is
		// identical). The ordering is claim-safety, not convenience:
		// a registration is born Redirectable, so a successor
		// registered first would be claimable for the whole rollback,
		// and a redirect accepted there would be reported as
		// starting a successor and then silently dropped when a
		// failed rollback ends the sequence — the srl6 shape (PR #516
		// review finding). Registered after, the only claimable
		// generation during the rollback is the adopted one, whose
		// single-winner mark already refuses second claims with
		// ErrAlreadyClaimed. A missing substrate or snapshot skips
		// the rollback with a note: the successor starts on the
		// workspace as it is. A FAILED rollback is different: it
		// leaves the workspace possibly half-reset, so the dispatch
		// ends without a successor for explicit inspection before
		// retrying. Then re-capture, so the successor's own pre-run
		// snapshot is the rolled-back workspace.
		if req.Revert {
			if err := rollbackForRedirect(d.bridge.baseCtx, d.subScope, d.capture, d.bridge.id()); err != nil {
				runErr = fmt.Errorf("live revert failed; the workspace may be partially reset — inspect it before retrying: %w", err)
				break
			}
		}
		ctx = d.bridge.register()
		// The halt may have raced the adoption above (its cancel
		// targeted the superseded generation): re-check once the
		// fresh registration is live and end the sequence if so.
		if d.bridge.haltedLoad() {
			// The fresh generation is claimable from the moment it
			// registers: close it BEFORE the stop capture write
			// below widens the window in which a claim could be
			// accepted and then dropped with the removal (PR #516
			// review finding).
			d.bridge.closeClaim()
			lateHalt()
			break
		}
		// The successor generation's own pre-run snapshot. Deliberately
		// NOT fatal under supervision: the dispatch's start was already
		// gated, and a redirect/revert claimed THIS generation and
		// deposited its guidance — failing here would destroy the
		// supervisor's decision. The successor simply reads Reversible
		// false, which is the honest report; capture.capture() has already
		// warned.
		//
		// The error is discarded on purpose, and nothing is lost:
		// capture.capture() maintains capture.ok itself (cleared on entry,
		// set only on success), so the call REPLACES the first run's
		// outcome — a stale failure cannot veto the mark below when this
		// capture succeeded (review finding L5) — and the start gate that
		// reads captureErr already ran, before the sequence. A second
		// writer of capture.ok here would be two owners for one invariant.
		_ = d.capture.capture(ctx)
		// The successor's own mark (yaah-k0x1): the same predicate the
		// first run's mark used, so the flag stays honest across the
		// handoff.
		d.bridge.markReversible(d.subScope, d.capture.ok)
		if req.Guidance != "" {
			prompt = req.Guidance
		}
	}
	return result, runErr
}
