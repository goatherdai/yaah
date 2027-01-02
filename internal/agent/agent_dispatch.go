package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/permissions"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// toolDispatch owns the full lifecycle of exactly one tool call:
// concurrency gating, events, watchdog, execution, truncation, and
// result delivery. Extracted from the former ~270-line closure in
// executeAndCollect so each branch is individually testable and
// quality gates can reuse the same supervised path (review A1/B8).
type toolDispatch struct {
	loop *runState
	idx  int
	call types.ToolCall

	toolID      int64
	abbreviated string

	isDelegate   bool
	taskRole     string
	taskPrompt   string
	isBackground bool

	subAgentID    string
	subAgentModel string
	// world is the resolved dispatch world, written by the retained runtime
	// (or seeded as "shared" by the direct lane) through the context pointer
	// installed in setupSubAgent.
	world    jobs.SubAgentWorld
	subUsage types.Usage
	// subRun is the explicit run contract setupSubAgent built for this
	// dispatch, handed to a run-scoped tool (delegate) through the registry's
	// ExecuteWithRun seam. Nil outside a foreground sub-agent dispatch.
	subRun     *jobs.SubAgentRun
	startOnce  sync.Once
	finishOnce sync.Once

	watchdogActive bool
	// watch holds the liveness evidence the stuck-child watchdog needs to
	// classify a kill (world readiness, heartbeats, the resolved world).
	watch watchdogState
	// watchDone ends the watchdog goroutine when the dispatch returns,
	// so a body that exits without ever signalling readiness cannot leak
	// the goroutine for the rest of the parent's context lifetime.
	watchDone       chan struct{}
	releaseSubAgent func()
	releaseTool     func()
}

// newDispatch prepares the per-call state for one tool call.
func (l *runState) newDispatch(idx int, call types.ToolCall) *toolDispatch {
	d := &toolDispatch{loop: l, idx: idx, call: call}
	d.toolID = l.toolIDGen.Add(1)
	d.abbreviated = abbreviateArgs(call.Function.Arguments, 80)
	d.isDelegate = call.Function.Name == "delegate"
	if d.isDelegate {
		d.taskRole, d.taskPrompt, d.isBackground = parseTaskArgs(call.Function.Arguments)
		d.subAgentID = fmt.Sprintf("sa-%d", l.subAgentIDGen.Add(1))
	}
	return d
}

// executionCallID returns the provider id, or the same dispatch fallback used
// for the tool-execution context. Approval grants are normalized to this id
// before the call goroutine starts.
func (d *toolDispatch) executionCallID() string {
	if d.call.ID != "" {
		return d.call.ID
	}
	return fmt.Sprintf("t%d", d.toolID)
}

// run executes the call end-to-end and delivers the result on results.
func (d *toolDispatch) run(ctx context.Context, results chan<- toolExecResult) {
	l := d.loop
	// The call's session-unique identity, shared by the start and the end
	// event below so a view can pair them and no later run's call can ever
	// settle this one's block (yaah-77f1).
	key := toolCallKey(ctx, d.toolID)
	// The run's turn id, carried on both events: the same value the run's
	// persisted message rows carry as turn_id.
	turnID := toolCallScope(ctx)
	observability.RecordToolGoroutine(ctx, d.call.Function.Name, "spawned")

	if err := d.acquire(ctx); err != nil {
		// The call never started: it was queued for a concurrency slot and the
		// run ended first. Its result row is still persisted (the model's batch
		// needs an answer for the call id), so the live view must see the call
		// too — without this pair the transcript shows nothing while a resume
		// shows a block. Cancelled, not error: nothing ran and nothing failed.
		d.publishNeverStarted(turnID, key, err)
		results <- toolExecResult{idx: d.idx, callID: d.call.ID, name: d.call.Function.Name, args: d.call.Function.Arguments, content: "cancelled", err: err, outcome: types.ToolOutcomeCancelled}
		return
	}
	defer d.release()

	// The trace declaration is written here — at the moment the call starts —
	// so a call that crashes, times out, or is killed by the watchdog still
	// leaves a fact naming what it attempted (yaah-4nsi). Nil means tracing is
	// off or the append failed; PostTool then writes the declaration and the
	// capture together, so nothing about the call depends on the trace
	// succeeding.
	decl := d.declareTrace(ctx)

	if l.broker != nil {
		observability.RecordToolGoroutine(ctx, d.call.Function.Name, "publish_start")
		l.broker.PublishMustDeliver(&events.ToolStartEvent{Key: key, ID: d.toolID, CallID: d.call.ID, Name: d.call.Function.Name, Args: d.abbreviated, RawArgs: d.call.Function.Arguments, TurnID: turnID})
		observability.RecordToolGoroutine(ctx, d.call.Function.Name, "published")
	}

	// The sub-agent start event is emitted by the runner (via the start
	// notifier set up in setupSubAgent) once the child's model is
	// resolved, so views learn the role and model together. startOnce
	// guards a post-execution fallback for runners that never announce.
	publishStart := d.publishStartFn()

	l.Hooks.Emit(HookEvent{
		Event:    events.ToolStart,
		ToolName: d.call.Function.Name,
		ToolArgs: d.call.Function.Arguments,
	})

	start := time.Now()
	// One admission decision for the whole dispatch: the advertised tool
	// level plus plan mode's per-call danger check. The approval middleware
	// asks the same questions on the orchestrator, but it is absent from
	// sub-agent loops, so dispatch stays the enforcement point for every
	// terminal verdict.
	callID := d.executionCallID()
	granted := toolcontract.ApprovedCallMatches(ctx, callID, d.call.Function.Name, d.call.Function.Arguments)
	allowed, refusal := l.admitToolGrant(d.call.Function.Name, d.call.Function.Arguments, granted)

	runCtx := ctx
	// Delegate inheritance (parity W5.7): foreground and background
	// dispatches carry the loop's inherited ceiling — its ruleset filtered
	// to deny rules on mutating file tools — so the sub-agent's gates
	// enforce what the parent denied regardless of which role runs. The
	// Ceiling is computed per dispatch from this loop's live config, so a
	// persona switch that rewrote the ruleset is honored by the next
	// dispatch without rebuilding the delegate tool. Background jobs
	// inherit too: a deferred dispatch must not become the loophole.
	if d.isDelegate {
		runCtx = permissions.WithInherited(runCtx, l.inheritedCeiling())
	}
	var toolSpan trace.Span
	if l.Config.OtelEnabled {
		if allowed && d.isDelegate && !d.isBackground {
			runCtx, toolSpan = observability.StartSubAgent(ctx, d.taskRole, d.taskPrompt)
		} else if allowed && d.isDelegate && d.isBackground {
			// A short span for the dispatch only; the background job
			// owns its own long-lived sub-agent span (created by the
			// BackgroundJobs manager as a child of this).
			runCtx, toolSpan = observability.StartTool(ctx, "delegate:dispatch", d.call.Function.Arguments)
		} else {
			runCtx, toolSpan = observability.StartTool(ctx, d.call.Function.Name, d.call.Function.Arguments)
		}
	}

	runCtx = toolcontract.WithToolCallID(runCtx, callID)

	if allowed && d.isDelegate && !d.isBackground {
		var subRun jobs.SubAgentRun
		runCtx, subRun = d.setupSubAgent(runCtx)
		d.subRun = &subRun
		// The child accumulates usage on runCtx; the observer installed in
		// setupSubAgent folds every reported delta into the loop's totals
		// and the session's sub-agent share live, as it is reported.
		// Without this, foreground delegate spend is silently dropped from
		// state.db (sub_tokens_*) and OnSubUsage never fires. The explicit
		// finish below closes the watchdog before the result is published;
		// the defer covers only early returns and is idempotent.
		defer d.finishSubAgent()
	}

	var supervisionMeta map[string]any
	runCtx = toolcontract.WithSupervisionMeta(runCtx, &supervisionMeta)
	var res string
	var err error
	if allowed {
		res, err = d.executeTool(runCtx)
	} else {
		err = refusal
	}

	if allowed && d.isDelegate && !d.isBackground {
		// Fallback for runners that never fired the start notifier: emit
		// the start event with the final model so views still see the
		// role/model pairing (arrives late but complete). Background
		// sub-agents are announced by the BackgroundJobs manager.
		d.startOnce.Do(func() {
			model := d.subAgentModel
			if model == "" {
				model = l.ActiveModel()
			}
			publishStart(model)
		})
	}

	// Parse structured escalation from raw sub-agent output before the
	// result is truncated for display. Background dispatch returns a
	// {"status":"running"} placeholder with no payload to parse.
	var escalation *jobs.Escalation
	if allowed && d.isDelegate && !d.isBackground && l.broker != nil {
		if output := jobs.ParseSubAgentOutput(res, err); output.Escalation != nil {
			escalation = output.Escalation
		}
	}

	// Watchdog kill: delegate already converted the cancellation into a
	// structured {"status":"error","stop_reason":"canceled",...} envelope. Keep that
	// payload so the child's partial output survives and surface the kill
	// classification alongside it (yaah-1ep). The verdict distinguishes a
	// child that went silent mid-run (stuck) from one that never started
	// after its world was ready (dispatch startup, yaah-95ri.3).
	killPartial := ""
	killTruncated := false
	killBytes := 0
	if allowed && d.isDelegate && !d.isBackground && d.watchdogActive && ctx.Err() == nil && runCtx.Err() == context.Canceled {
		err = d.killVerdict()
		killBytes = len(res)
		// The kill's spill path is deliberately not carried onto the event: the
		// end is an ERROR, and a view renders failure text as published rather
		// than as full-result content (see events.ToolEndEvent.SpillPath).
		killPartial, killTruncated, _ = l.truncateToolResultSpill(res)
	}
	if l.Config.OtelEnabled && toolSpan != nil {
		if allowed && d.isDelegate && !d.isBackground {
			observability.FinishSubAgent(toolSpan, err)
		} else {
			observability.FinishTool(toolSpan, res, err)
		}
		toolSpan.End()
	}
	duration := time.Since(start)

	errStr := ""
	// resultBytes is the untruncated size of what this call reports, measured
	// here because the full text is still in hand. truncated is the cutter's
	// own verdict and is never inferred from these lengths: the notice that
	// replaces the cut text is itself bytes, so a cut result can be LONGER
	// than the original (a result just over the line cap), and the error
	// text carries a kill's partial output already cut.
	var resultBytes int
	truncated := false
	// spillPath is the spilled location of the FULL result, reported so a view
	// can show what the cap dropped (yaah-zstk). It stays empty for an error
	// end on purpose: failure text is rendered as published.
	spillPath := ""
	if err != nil {
		errStr = err.Error()
		res = fmt.Sprintf("error: %v", err)
		resultBytes = len(res)
		if killPartial != "" {
			res += "\n" + killPartial
			resultBytes += 1 + killBytes
			truncated = killTruncated
		}
	} else {
		resultBytes = len(res)
		res, truncated, spillPath = l.truncateToolResultSpill(res)
	}
	outcome := toolOutcomeFromErr(err)

	observability.RecordToolCall(runCtx, d.call.Function.Name, duration, err != nil)

	if l.broker != nil {
		evt := &events.ToolEndEvent{
			Key:         key,
			ID:          d.toolID,
			CallID:      d.call.ID,
			Name:        d.call.Function.Name,
			Args:        d.abbreviated,
			RawArgs:     d.call.Function.Arguments,
			Result:      res,
			Duration:    duration,
			Outcome:     outcome,
			Truncated:   truncated,
			ResultBytes: resultBytes,
			SpillPath:   spillPath,
			TurnID:      turnID,
		}
		if err != nil {
			evt.Error = err.Error()
		}
		l.broker.PublishMustDeliver(evt)
	}

	if allowed && d.isDelegate && !d.isBackground && l.broker != nil {
		d.emitSubAgentEnd(res, errStr, duration)
		if escalation != nil {
			l.broker.PublishMustDeliver(&EscalationEvent{
				SubAgentRole:   d.taskRole,
				SubAgentPrompt: d.taskPrompt,
				Severity:       string(escalation.Severity),
				Summary:        escalation.Summary,
				Detail:         escalation.Detail,
				Suggestion:     escalation.Suggestion,
			})
		}
		// Gates run even when an escalation was parsed: escalation and
		// gate verdict are recorded independently (review B8).
		if note := d.runQualityGates(ctx, res); note != "" {
			res += note
		}
	}

	l.Hooks.Emit(HookEvent{
		Event:      events.ToolEnd,
		ToolName:   d.call.Function.Name,
		ToolArgs:   d.call.Function.Arguments,
		ToolResult: res,
		DurationMs: duration.Milliseconds(),
		ToolError:  errStr,
	})

	// Publish usage before the result: executeAndCollect proceeds as soon as
	// it receives this value, so a deferred fold would race the parent's next
	// turn (and its final usage flush).
	d.finishSubAgent()
	results <- toolExecResult{idx: d.idx, callID: d.call.ID, name: d.call.Function.Name, args: d.call.Function.Arguments, content: res, dur: duration, err: err, meta: supervisionMeta, outcome: outcome, truncated: truncated, decl: decl}
}

// declareTrace writes this call's trace declaration as the call starts and
// returns the token PostTool parents the capture to. Nil when tracing is off or
// the declaration could not be written: the call runs either way, and PostTool
// then writes the declaration and capture together. A trace failure never
// fails a tool call.
func (d *toolDispatch) declareTrace(ctx context.Context) *pipeline.ToolDecl {
	mw := d.loop.traceMw
	if mw == nil {
		return nil
	}
	return mw.DeclareTool(ctx, d.call.Function.Name, d.call.Function.Arguments, d.call.ID)
}

// executeTool runs the registered tool, converting a panic inside it into a
// returned error.
//
// This is the ONE recover on the tool path, and it sits where it has to: on
// the dispatch goroutine, wrapping the single call that runs third-party code
// (a tool implementation, an MCP client, a sub-agent runner). Before it, a
// panicking tool unwound this goroutine and took the process with it, losing
// the debounced rows the run had not flushed yet. Converted this way, a panic
// is indistinguishable to the rest of the dispatch from a tool that returned
// an error: the loop publishes ToolEndEvent{Outcome: error}, persists the row
// with status error, records the trace capture, and carries on to the next
// turn.
//
// Nothing broader is recovered here: a panic in the loop's own goroutine, or
// in a view's HandleEvent, is a defect in yaah rather than in a tool, and it
// must not be laundered into a tool error.
func (d *toolDispatch) executeTool(ctx context.Context) (res string, err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("tool panicked; reported as a tool error",
				"tool", d.call.Function.Name, "panic", r)
			res = ""
			err = fmt.Errorf("tool panicked: %v", r)
		}
	}()
	// Hand a run-scoped tool the caller's explicit run contract. A foreground
	// delegate dispatch has the full run setupSubAgent built; every other tool
	// carries the loop's approval bridge so a nested dispatch (a proposal
	// continue/fork, the review panel) keeps routing ACP permission requests
	// to the user instead of falling back to deny.
	run := jobs.SubAgentRun{Approve: d.loop.SubAgentApprove}
	if d.subRun != nil {
		run = *d.subRun
	}
	if rs, ok := d.loop.Registry.(runScopedRegistry); ok {
		return rs.ExecuteWithRun(ctx, d.call.Function.Name, d.call.Function.Arguments, run)
	}
	return d.loop.Registry.Execute(ctx, d.call.Function.Name, d.call.Function.Arguments)
}

// publishNeverStarted publishes the start/end pair for a call the run
// cancelled while it waited for a concurrency slot. Both events use the same
// key the executed path would have used, so a view creates and settles exactly
// one block, and the end carries the cancelled status the persisted row does.
func (d *toolDispatch) publishNeverStarted(turnID, key string, err error) {
	l := d.loop
	if l.broker == nil {
		return
	}
	l.broker.PublishMustDeliver(&events.ToolStartEvent{Key: key, ID: d.toolID, CallID: d.call.ID, Name: d.call.Function.Name, Args: d.abbreviated, RawArgs: d.call.Function.Arguments, TurnID: turnID})
	l.broker.PublishMustDeliver(&events.ToolEndEvent{
		Key:         key,
		ID:          d.toolID,
		CallID:      d.call.ID,
		Name:        d.call.Function.Name,
		Args:        d.abbreviated,
		RawArgs:     d.call.Function.Arguments,
		Result:      "cancelled",
		Outcome:     types.ToolOutcomeCancelled,
		ResultBytes: len("cancelled"),
		Error:       err.Error(),
		TurnID:      turnID,
	})
}

// acquire gates the call on the sub-agent semaphore (foreground tasks)
// and the tool concurrency middleware, blocking until both admit the
// call or ctx ends.
func (d *toolDispatch) acquire(ctx context.Context) error {
	l := d.loop
	if d.isDelegate && l.subAgentSem != nil {
		select {
		case l.subAgentSem <- struct{}{}:
			d.releaseSubAgent = func() { <-l.subAgentSem }
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if l.toolConcurrency != nil {
		observability.RecordToolGoroutine(ctx, d.call.Function.Name, "acquire_concurrency")
		if err := l.toolConcurrency.Acquire(ctx); err != nil {
			// Release the sub-agent slot already taken above — run()'s
			// deferred release is not registered yet when acquire fails
			// (review: semaphore leak).
			d.release()
			return err
		}
		d.releaseTool = l.toolConcurrency.Release
	}
	return nil
}

// release frees the concurrency slots held by the dispatch. Idempotent
// so the acquire-failure path and the deferred cleanup can both call it.
func (d *toolDispatch) release() {
	if d.releaseTool != nil {
		d.releaseTool()
		d.releaseTool = nil
	}
	if d.releaseSubAgent != nil {
		d.releaseSubAgent()
		d.releaseSubAgent = nil
	}
}

// publishStartFn returns the closure that publishes this dispatch's
// SubAgentStartEvent once the child's model is known.
func (d *toolDispatch) publishStartFn() func(model string) {
	l := d.loop
	return func(model string) {
		if l.broker != nil {
			l.broker.PublishMustDeliver(&SubAgentStartEvent{
				SubAgentID:    d.subAgentID,
				Role:          d.taskRole,
				Model:         model,
				Prompt:        d.taskPrompt,
				World:         d.world.Resolved,
				WorldDegraded: d.world.Degraded,
				WorldReason:   d.world.Reason,
			})
		}
	}
}

// watchdogState is the liveness evidence a kill verdict depends on: whether
// the dispatch world became ready, how many heartbeats arrived afterwards, and
// which world was stood up. The watchdog goroutine writes it and the dispatch
// goroutine reads it, so every field is guarded.
type watchdogState struct {
	mu      sync.Mutex
	ready   bool
	fired   bool
	beats   int
	world   jobs.SubAgentWorld
	timeout time.Duration
}

// markReady records that the dispatch world exists and the child's run is
// about to begin, capturing the world so a startup verdict can name what was
// stood up when the child never beat.
func (w *watchdogState) markReady(world jobs.SubAgentWorld) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ready = true
	w.world = world
}

// beat records one liveness heartbeat from the child.
func (w *watchdogState) beat() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.beats++
}

// markFired records that the deadline elapsed and the watchdog cancelled the
// dispatch.
func (w *watchdogState) markFired() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fired = true
}

// snapshot returns the recorded state. Callers must hold no lock.
func (w *watchdogState) snapshot() (ready, fired bool, beats int, world jobs.SubAgentWorld, timeout time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ready, w.fired, w.beats, w.world, w.timeout
}

// setupSubAgent wires model/usage capture, the start notifier, the run's
// explicit collaborators, and the stuck-child watchdog for a foreground
// sub-agent dispatch, returning the context the child should run under plus
// the SubAgentRun contract the run-scoped tool (delegate) consumes.
func (d *toolDispatch) setupSubAgent(runCtx context.Context) (context.Context, jobs.SubAgentRun) {
	l := d.loop
	publishStart := d.publishStartFn()

	run := jobs.SubAgentRun{
		Approve:     l.SubAgentApprove,
		ModelWriter: func(model string) { d.subAgentModel = model },
		World:       &d.world,
		StartNotifier: func(model string) {
			d.startOnce.Do(func() { publishStart(model) })
		},
		Usage:         &d.subUsage,
		UsageObserver: d.loop.addSubAgentUsage,
	}
	// This dispatch reports its own lifecycle — the sa-N start above once
	// the model is known, the end from finishOnce — so mark the context and
	// keep the runner-side decorator (internal/jobs/runner_events.go) from
	// emitting a second pair into the pane.
	runCtx = jobs.WithRunnerLifecycleReported(runCtx)

	childTimeout := l.Config.StuckChildTimeout
	if l.Config.StuckChildTimeouts != nil {
		if t, ok := l.Config.StuckChildTimeouts[d.taskRole]; ok && t > 0 {
			childTimeout = t
		}
	}
	if childTimeout > 0 {
		d.watchdogActive = true
		d.watch.mu.Lock()
		d.watch.timeout = childTimeout
		d.watch.mu.Unlock()

		hb := make(chan struct{}, 1)
		ready := make(chan struct{})
		d.watchDone = make(chan struct{})
		run.Heartbeat = hb
		// The dispatch body reports its world ready once provisioning is
		// done; that — not arming — is when the stuck-child deadline starts
		// counting (yaah-95ri.2).
		var readyOnce sync.Once
		run.Ready = func() {
			readyOnce.Do(func() {
				d.watch.markReady(d.world)
				close(ready)
			})
		}
		watchCtx, watchCancel := context.WithCancel(runCtx)
		runCtx = watchCtx
		go d.armStuckChildWatchdog(watchCtx, watchCancel, ready, d.watchDone, hb, childTimeout)
	}
	return runCtx, run
}

// armStuckChildWatchdog supervises one child dispatch.
//
// It waits for the dispatch world to become ready before it starts the
// deadline at all: creating a worktree or starting a container cannot
// heartbeat, so counting that window against the child killed healthy
// dispatches as "stuck" (yaah-95ri.2). Only after readiness — the point at
// which the child's loop is expected to beat — does the deadline run, and it
// is reset by every heartbeat.
//
// When the deadline elapses the kill is classified from the evidence
// collected in d.watch: a child that never beat after its world was ready
// never started (ErrDispatchStartup), while a child that beat and then went
// silent is stuck (ErrStuckChild) (yaah-95ri.3).
func (d *toolDispatch) armStuckChildWatchdog(ctx context.Context, cancel context.CancelFunc, ready <-chan struct{}, done <-chan struct{}, hb <-chan struct{}, timeout time.Duration) {
	defer cancel()
	select {
	case <-ready:
	case <-done:
		return
	case <-ctx.Done():
		return
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-hb:
			d.watch.beat()
			if !timer.Stop() {
				<-timer.C
			}
			timer.Reset(timeout)
		case <-timer.C:
			// The select may pick the timer over a heartbeat that is
			// already buffered; give a pending beat precedence so an
			// in-flight heartbeat is not read as zero heartbeats (which
			// would misreport a mid-run stall as a dispatch-startup
			// failure, yaah-95ri.3).
			select {
			case <-hb:
				d.watch.beat()
				timer.Reset(timeout)
				continue
			default:
			}
			d.watch.markFired()
			cancel()
			return
		case <-done:
			return
		case <-ctx.Done():
			return
		}
	}
}

// killVerdict classifies a cancelled sub-agent dispatch.
//
// ErrDispatchStartup is the verdict only when the watchdog itself fired and
// the child had not produced a single heartbeat since its world became ready:
// the dispatch never started, so the world/provisioning phase is what failed,
// not the child's run. A child that beat and then stopped mid-run is stuck,
// and a cancellation the watchdog did not cause keeps the historical stuck
// classification (yaah-95ri.3).
func (d *toolDispatch) killVerdict() error {
	_, fired, beats, world, timeout := d.watch.snapshot()
	if !fired || beats > 0 {
		return jobs.ErrStuckChild
	}
	detail := fmt.Sprintf("no heartbeat within %s of world readiness", timeout)
	if world.Resolved != "" {
		detail += fmt.Sprintf(" (world: %s)", world.Resolved)
	}
	if world.Degraded {
		if world.Reason != "" {
			detail += fmt.Sprintf(" (degraded: %s)", world.Reason)
		} else {
			detail += " (degraded)"
		}
	}
	return fmt.Errorf("%w — %s", jobs.ErrDispatchStartup, detail)
}

// finishSubAgent ends a foreground dispatch's watchdog. Child usage is folded
// into the loop live by the observer installed in setupSubAgent, so there is
// no end-of-run fold here to duplicate it. Called by owners of a foreground
// dispatch once execution ends.
func (d *toolDispatch) finishSubAgent() {
	d.finishOnce.Do(func() {
		if d.watchDone != nil {
			close(d.watchDone)
			d.watchDone = nil
		}
	})
}

// emitSubAgentEnd publishes the SubAgentEndEvent for a foreground
// dispatch.
func (d *toolDispatch) emitSubAgentEnd(res, errStr string, duration time.Duration) {
	l := d.loop
	model := d.subAgentModel
	if model == "" {
		model = l.ActiveModel()
	}
	endEvt := &SubAgentEndEvent{
		SubAgentID:    d.subAgentID,
		Role:          d.taskRole,
		Model:         model,
		Prompt:        d.taskPrompt,
		Duration:      duration,
		Error:         errStr,
		World:         d.world.Resolved,
		WorldDegraded: d.world.Degraded,
		WorldReason:   d.world.Reason,
	}
	if errStr == "" {
		endEvt.Result = res
	}
	l.broker.PublishMustDeliver(endEvt)
}

// runQualityGates dispatches each configured validator for the role and
// returns the note to append to the sub-agent result when a gate fails.
// Unlike the previous bare Registry.Execute, gates run through the same
// supervised dispatch path as foreground sub-agents — sub-agent
// semaphore, model/usage capture, per-role watchdog, SubAgentStart/End
// events, and an OTel sub-agent span (review B8).
func (d *toolDispatch) runQualityGates(ctx context.Context, result string) string {
	l := d.loop
	var note strings.Builder
	for _, validatorRole := range l.Config.QualityGates[d.taskRole] {
		gatePrompt := fmt.Sprintf(
			"Validate the following sub-agent output. Run relevant tests, "+
				"check for errors, and report PASS or FAIL with details.\n\n"+
				"## Sub-agent output (role: %s)\n\n%.8000s",
			d.taskRole, result,
		)
		gateRes, gateErr := l.runGateDispatch(ctx, validatorRole, gatePrompt)
		if gateErr != nil {
			// A dispatch error is infrastructure, not a verdict; the
			// original behavior skips the gate rather than failing the
			// parent on it.
			slog.Debug("quality gate dispatch failed", "validator", validatorRole, "err", gateErr)
			continue
		}
		if gateVerdictFailed(l.roles, validatorRole, gateRes) {
			if len(gateRes) > 2000 {
				// Display-only cut on a failure verdict. The validator's full
				// report is not stored anywhere, so the marker says so rather
				// than implying a spill exists.
				gateRes = gateRes[:2000] + "\n...[truncated — the rest of the validator report was not stored]"
			}
			note.WriteString("\n\n[quality-gate:FAIL] Validator " + validatorRole + " found issues:\n" + gateRes)
		}
	}
	return note.String()
}

// acquireGateSlot takes a sub-agent slot for a quality-gate dispatch if one
// is free. It must never block: the parent sub-agent dispatch already holds
// a slot that accounts for this work, so a blocking acquire would deadlock
// at MaxSubAgentConcurrency == 1.
//
// The price of that non-blocking acquire is that a validator can run
// unslotted — outside the configured cap — and oversubscribe a slow
// provider. The trade itself stays (deadlock avoidance is worth more than a
// transient overrun), but it is no longer invisible: each unslotted dispatch
// is counted on the loop and reported at warn level with the running total,
// so the orchestrator can see the cap being exceeded (yaah-eyh).
func (d *toolDispatch) acquireGateSlot(validatorRole string) {
	l := d.loop
	if !d.isDelegate || l.subAgentSem == nil {
		return
	}
	select {
	case l.subAgentSem <- struct{}{}:
		d.releaseSubAgent = func() { <-l.subAgentSem }
	default:
		total := l.unslottedGates.Add(1)
		slog.Warn("quality gate dispatch ran without a sub-agent slot — validator work can exceed the configured concurrency cap (kept to avoid deadlock at max_concurrency=1)",
			"validator", validatorRole,
			"max_concurrency", cap(l.subAgentSem),
			"unslotted_total", total,
		)
	}
}

// UnslottedGateDispatches reports how many quality-gate validator dispatches
// this loop has run without taking a sub-agent slot — the oversubscription
// the non-blocking gate acquire trades for deadlock avoidance (yaah-eyh).
// Reporters that summarise a run can include it; zero means every gate ran
// inside the configured cap.
func (l *runState) UnslottedGateDispatches() int64 { return l.unslottedGates.Load() }

// runGateDispatch executes one validator sub-agent through the
// supervised dispatch path. It publishes no ToolStart/ToolEnd events:
// the gate is not a conversation tool call; only SubAgentStart/End
// events reach views.
func (l *runState) runGateDispatch(ctx context.Context, validatorRole, gatePrompt string) (string, error) {
	gateArgs := fmt.Sprintf(`{"prompt":%q,"role":%q,"description":"quality gate: %s"}`,
		gatePrompt, validatorRole, validatorRole)
	gd := l.newDispatch(-1, types.ToolCall{
		ID:   fmt.Sprintf("gate-%s", validatorRole),
		Type: "function",
		Function: types.ToolCallFn{
			Name:      "delegate",
			Arguments: gateArgs,
		},
	})

	// Non-blocking semaphore acquire: the parent sub-agent dispatch
	// already holds a slot that accounts for this work, and a blocking
	// acquire could deadlock when MaxSubAgentConcurrency == 1. The
	// consequence — an unslotted validator run — is counted and reported
	// rather than silently ignored (yaah-eyh).
	gd.acquireGateSlot(validatorRole)
	if l.toolConcurrency != nil {
		if err := l.toolConcurrency.Acquire(ctx); err != nil {
			gd.release()
			return "", err
		}
		gd.releaseTool = l.toolConcurrency.Release
	}
	defer gd.release()
	defer gd.finishSubAgent()

	runCtx := ctx
	var span trace.Span
	if l.Config.OtelEnabled {
		runCtx, span = observability.StartSubAgent(ctx, validatorRole, gatePrompt)
	}
	runCtx, gateRun := gd.setupSubAgent(runCtx)
	gd.subRun = &gateRun

	start := time.Now()
	var res string
	var err error
	if rs, ok := l.Registry.(runScopedRegistry); ok {
		res, err = rs.ExecuteWithRun(runCtx, "delegate", gateArgs, gateRun)
	} else {
		res, err = l.Registry.Execute(runCtx, "delegate", gateArgs)
	}

	// Fallback start announce for runners that never notified.
	gd.startOnce.Do(func() {
		model := gd.subAgentModel
		if model == "" {
			model = l.ActiveModel()
		}
		gd.publishStartFn()(model)
	})

	if gd.watchdogActive && ctx.Err() == nil && runCtx.Err() == context.Canceled {
		// Gate callers only log dispatch errors; wrap the structured
		// result so the child's partial output reaches that log instead
		// of being dropped (yaah-1ep). The verdict separates a stuck child
		// from a dispatch that never started (yaah-95ri.3).
		verdict := gd.killVerdict()
		if res != "" {
			err = fmt.Errorf("%w: %s", verdict, l.truncateToolResult(res))
		} else {
			err = verdict
		}
		res = ""
	}
	if l.Config.OtelEnabled && span != nil {
		observability.FinishSubAgent(span, err)
		span.End()
	}
	duration := time.Since(start)

	errStr := ""
	if err != nil {
		errStr = err.Error()
	} else {
		res = l.truncateToolResult(res)
	}
	if l.broker != nil {
		gd.emitSubAgentEnd(res, errStr, duration)
	}
	if err != nil {
		return "", err
	}
	return res, nil
}
