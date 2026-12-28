// context.go defines the context-key contract between the task tool,
// the sub-agent runner, and the agent loop: model writeback, start
// notification, usage accumulation, and stuck-child heartbeats. These
// keys are set by the spawner and read/written by the runner and loop.
package jobs

import (
	"context"
	"errors"

	"github.com/goatherdai/yaah/internal/supervisionapi"
	"github.com/goatherdai/yaah/internal/types"
)

// contextKey is the package-local context key type for string keys.
type contextKey string

// subAgentModelWriterKey is a context key for the closure the runner
// calls to report the sub-agent's model name. Background jobs install a
// mutex-guarded writer; foreground callers may adapt a *string.
type subAgentModelWriterKey struct{}

// fullResultWriterKey carries the writeback a background runner uses to
// retain the FULL report when its returned string is a bounded envelope
// (yaah-qqx9). The manager installs the writer before calling the runner;
// runners that return raw text need not use it.
type fullResultWriterKey struct{}

// WriteFullResult retains text as the job's full, pageable result when the
// runner's return value is a rendered envelope whose own result is bounded.
// It is a no-op outside a background job or when the runner does not call it.
func WriteFullResult(ctx context.Context, text string) {
	if write, ok := ctx.Value(fullResultWriterKey{}).(func(string)); ok && write != nil {
		write(text)
	}
}

func withFullResultWriter(ctx context.Context, write func(string)) context.Context {
	return context.WithValue(ctx, fullResultWriterKey{}, write)
}

// WithSubAgentModelWriter stores write in ctx so the sub-agent runner
// can report the model name through it. The writer must be safe for the
// runner's goroutine only — synchronization with concurrent readers is
// the installer's responsibility.
func WithSubAgentModelWriter(ctx context.Context, write func(string)) context.Context {
	return context.WithValue(ctx, subAgentModelWriterKey{}, write)
}

// WithSubAgentModelPtr stores ptr in ctx so the sub-agent runner can write
// the model name into it. Call after runner returns to read the value.
// Only safe when the caller reads *ptr after joining the runner (e.g. a
// foreground dispatch collected via a channel); use
// WithSubAgentModelWriter for shared targets.
func WithSubAgentModelPtr(ctx context.Context, ptr *string) context.Context {
	return WithSubAgentModelWriter(ctx, func(model string) { *ptr = model })
}

// WriteSubAgentModel reports model through the writer stored in ctx, if
// present.
func WriteSubAgentModel(ctx context.Context, model string) {
	if write, ok := ctx.Value(subAgentModelWriterKey{}).(func(string)); ok && write != nil {
		write(model)
	}
}

// WithSubAgentModelTap observes the sub-agent's resolved model WITHOUT
// displacing the writeback already installed on ctx. A dispatch body that needs
// the model for its result envelope must not simply install a pointer: the
// agent loop's start event reads the same writeback, and shadowing it would
// leave that event with no model. Wrapping the writer keeps both readers.
func WithSubAgentModelTap(ctx context.Context, tap func(string)) context.Context {
	prev, _ := ctx.Value(subAgentModelWriterKey{}).(func(string))
	return WithSubAgentModelWriter(ctx, func(model string) {
		if tap != nil {
			tap(model)
		}
		if prev != nil {
			prev(model)
		}
	})
}

// dispatchIDKey stores the per-dispatch identifier minted by the conflict
// tracker (label#n) so the result envelope names the same dispatch the conflict
// evidence does.
const dispatchIDKey contextKey = "yaah-dispatch-id"

// WithDispatchID records the per-dispatch identity on ctx. It lives in this
// package rather than with the conflict tracker because the background job
// manager must read it back when it builds a completion delivery, and jobs
// cannot import its callers.
func WithDispatchID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, dispatchIDKey, id)
}

// DispatchIDFrom returns the dispatch identity recorded by WithDispatchID, or
// "" when none was.
func DispatchIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(dispatchIDKey).(string); ok {
		return v
	}
	return ""
}

// subAgentStartKey is a context key for the start notifier the runner
// fires once the sub-agent's provider and model are resolved, just
// before its loop begins.
type subAgentStartKey struct{}

// SubAgentWorld is the resolved dispatch world carried from the dispatch
// body (the retained runtime or the shared lane) to the event publishers.
// The zero value means no world was resolved, which every surface renders as
// nothing. It is a plain struct so events can carry it without importing
// internal/agent/subagent.
type SubAgentWorld struct {
	// Resolved is the world kind: "worktree", "container", or "shared".
	Resolved string
	// Degraded reports that the request could not get its world.
	Degraded bool
	// Reason explains a degraded resolution.
	Reason string
}

// subAgentWorldWriterKey is a context key for the closure a dispatch body
// calls to report its resolved world.
type subAgentWorldWriterKey struct{}

// subAgentWorldValueKey stores the *SubAgentWorld the pointer writer targets,
// so a reader (the background manager seeding a job) can observe it without
// knowing the writer closure.
type subAgentWorldValueKey struct{}

// WithSubAgentWorldWriter stores write in ctx so a dispatch body can report
// its resolved world. Synchronization with concurrent readers is the
// installer's responsibility.
func WithSubAgentWorldWriter(ctx context.Context, write func(SubAgentWorld)) context.Context {
	return context.WithValue(ctx, subAgentWorldWriterKey{}, write)
}

// WithSubAgentWorldPtr stores ptr in ctx so a dispatch body can write the
// resolved world into it. Only safe when the caller reads *ptr after joining
// the body (e.g. a foreground dispatch collected via a channel); use
// WithSubAgentWorldWriter for shared targets.
func WithSubAgentWorldPtr(ctx context.Context, ptr *SubAgentWorld) context.Context {
	ctx = context.WithValue(ctx, subAgentWorldValueKey{}, ptr)
	return WithSubAgentWorldWriter(ctx, func(w SubAgentWorld) { *ptr = w })
}

// WriteSubAgentWorld reports w through the writer stored in ctx, if present.
func WriteSubAgentWorld(ctx context.Context, w SubAgentWorld) {
	if write, ok := ctx.Value(subAgentWorldWriterKey{}).(func(SubAgentWorld)); ok && write != nil {
		write(w)
	}
}

// WithSubAgentWorldTap observes the resolved dispatch world without displacing
// the writeback already installed on ctx, for the same reason
// WithSubAgentModelTap wraps rather than replaces.
func WithSubAgentWorldTap(ctx context.Context, tap func(SubAgentWorld)) context.Context {
	prev, _ := ctx.Value(subAgentWorldWriterKey{}).(func(SubAgentWorld))
	return WithSubAgentWorldWriter(ctx, func(w SubAgentWorld) {
		if tap != nil {
			tap(w)
		}
		if prev != nil {
			prev(w)
		}
	})
}

// SubAgentWorldFromContext returns the world last written through a pointer
// installed by WithSubAgentWorldPtr, or the zero value when none was.
func SubAgentWorldFromContext(ctx context.Context) SubAgentWorld {
	if ptr, ok := ctx.Value(subAgentWorldValueKey{}).(*SubAgentWorld); ok && ptr != nil {
		return *ptr
	}
	return SubAgentWorld{}
}

// WithSubAgentStartNotifier stores fn in ctx so the sub-agent runner can
// announce the resolved model at start time. The caller uses this to
// emit a start event that already knows which model the child runs on.
func WithSubAgentStartNotifier(ctx context.Context, fn func(model string)) context.Context {
	return context.WithValue(ctx, subAgentStartKey{}, fn)
}

// NotifySubAgentStart invokes the start notifier stored in ctx, if
// present. Call from the runner after the sub-agent model is resolved.
func NotifySubAgentStart(ctx context.Context, model string) {
	if fn, ok := ctx.Value(subAgentStartKey{}).(func(string)); ok {
		fn(model)
	}
}

// subAgentUsageKey stores a *types.Usage pointer for accumulating
// sub-agent token usage in the caller.
type subAgentUsageKey struct{}

// WithSubAgentUsage sets a usage accumulator in ctx so the caller can
// collect sub-agent token counts.
func WithSubAgentUsage(ctx context.Context, usage *types.Usage) context.Context {
	return context.WithValue(ctx, subAgentUsageKey{}, usage)
}

// subAgentUsageObserverKey stores a func(types.Usage) observer invoked with
// every delta reported through AddSubAgentUsage, so a parent can attribute
// sub-agent spend live instead of waiting for the run to finish.
type subAgentUsageObserverKey struct{}

// WithSubAgentUsageObserver stores fn in ctx so each AddSubAgentUsage delta
// is also delivered to fn. A nil fn installs nothing.
func WithSubAgentUsageObserver(ctx context.Context, fn func(types.Usage)) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, subAgentUsageObserverKey{}, fn)
}

// AddSubAgentUsage adds delta to the usage accumulator in ctx, if present,
// then delivers the same delta to the observer installed by
// WithSubAgentUsageObserver, if any. Usage.Accumulate owns the fold, including
// the CacheTokens normalization (nested details on raw provider usage,
// top-level on aggregates — adding both fields separately would double-count).
func AddSubAgentUsage(ctx context.Context, delta types.Usage) {
	if acc, ok := ctx.Value(subAgentUsageKey{}).(*types.Usage); ok {
		acc.Accumulate(delta)
	}
	if fn, ok := ctx.Value(subAgentUsageObserverKey{}).(func(types.Usage)); ok && fn != nil {
		fn(delta)
	}
}

// subAgentHeartbeatKey is a context key for the per-sub-agent heartbeat
// channel. The sub-agent loop non-blocking-sends on this channel each
// iteration so a parent watchdog can detect stuck children.
type subAgentHeartbeatKey struct{}

// WithSubAgentHeartbeat stores hb in ctx so the sub-agent loop can emit
// heartbeats. The caller should create a buffered channel (cap 1) so the
// sub-agent never blocks on send.
func WithSubAgentHeartbeat(ctx context.Context, hb chan struct{}) context.Context {
	return context.WithValue(ctx, subAgentHeartbeatKey{}, hb)
}

// SendHeartbeat non-blocking-sends on the heartbeat channel stored in ctx,
// if present. Designed to be called at the top of each agent loop iteration.
func SendHeartbeat(ctx context.Context) {
	if hb, ok := ctx.Value(subAgentHeartbeatKey{}).(chan struct{}); ok {
		select {
		case hb <- struct{}{}:
		default:
		}
	}
}

// subAgentReadyKey is a context key for the closure a dispatch body calls
// once its dispatch world exists and the child's run is about to begin.
type subAgentReadyKey struct{}

// WithSubAgentReadyNotifier stores fn in ctx so the dispatching body can
// report that its dispatch world is ready.
//
// The stuck-child watchdog arms its deadline on this signal. A world that
// is still being provisioned — a worktree being created, a container being
// started — cannot heartbeat, so charging that window against the child's
// deadline reported healthy dispatches as stuck (yaah-95ri.2). The notifier
// is fired at most once per dispatch; the watchdog ignores repeats.
func WithSubAgentReadyNotifier(ctx context.Context, fn func()) context.Context {
	return context.WithValue(ctx, subAgentReadyKey{}, fn)
}

// NotifySubAgentReady invokes the ready notifier stored in ctx, if present.
// Call it from a dispatch body once the dispatch world exists and the
// child's run is about to start.
func NotifySubAgentReady(ctx context.Context) {
	if fn, ok := ctx.Value(subAgentReadyKey{}).(func()); ok && fn != nil {
		fn()
	}
}

// ErrStuckChild is returned when a sub-agent is cancelled by the parent
// watchdog after StuckChildTimeout elapses with no heartbeat from a child
// that had already reported at least one.
var ErrStuckChild = errors.New("sub-agent stuck: no heartbeat received within deadline")

// ErrDispatchStartup is returned when a dispatched sub-agent never started:
// its dispatch world became ready, but the child produced no heartbeat
// before the startup deadline.
//
// It is deliberately distinct from ErrStuckChild. A world that never got the
// child going is a dispatch/setup failure and its message names the world
// that was stood up; only a child that was beating and then went silent is
// stuck (yaah-95ri.3).
var ErrDispatchStartup = errors.New("sub-agent dispatch failed to start: the child never produced a heartbeat after its dispatch world became ready")

// ErrScopeExhausted reports a dispatch refused because the session's
// dispatch-scope budget is spent (yaah-95ri.4): the substrate refuses
// the new dispatch instead of provisioning a world into a scope tree
// already holding the maximum of concurrently active scopes, where
// exhaustion would otherwise hang into the watchdog. Unlike
// ErrStuckChild/ErrDispatchStartup this fires before any world is
// provisioned and before the watchdog arms, so it is never a
// reclassification of a hang.
var ErrScopeExhausted = errors.New("dispatch scope capacity exceeded: too many concurrently active dispatch scopes")

// subAgentTranscriptKey stores a *[]types.Message the sub-agent runner writes
// its final conversation into after the loop returns. A dispatch body installs
// it before invoking the runner so a turn-exhausted sub-agent's context survives
// the run and can seed a continuation instead of being thrown away.
type subAgentTranscriptKey struct{}

// WithSubAgentTranscript stores ptr in ctx so the sub-agent runner can report
// the final conversation it ended with. Only safe when the caller reads *ptr
// after joining the runner (the foreground retained lane does).
func WithSubAgentTranscript(ctx context.Context, ptr *[]types.Message) context.Context {
	return context.WithValue(ctx, subAgentTranscriptKey{}, ptr)
}

// CaptureSubAgentTranscript writes messages through the transcript sink stored
// in ctx, if present. The runner calls it once, after its loop returns.
func CaptureSubAgentTranscript(ctx context.Context, messages []types.Message) {
	if ptr, ok := ctx.Value(subAgentTranscriptKey{}).(*[]types.Message); ok && ptr != nil {
		*ptr = messages
	}
}

// SubAgentStop is the typed outcome of one sub-agent run: why it ended, so a
// dispatch envelope can report a stop_reason instead of leaving the
// orchestrator to infer it from result prose.
type SubAgentStop struct {
	// TurnBudgetExhausted reports that the soft tool-turn cap stripped tools
	// and forced a text-only final turn.
	TurnBudgetExhausted bool
	// IterationBudgetExhausted reports a MaxIterationsError hard stop.
	IterationBudgetExhausted bool
	// HaltedBySupervisor reports a deliberate supervisor halt/cancel.
	HaltedBySupervisor bool
	// FinishReason is the provider's last finish reason, when known.
	FinishReason string
}

// subAgentStopKey stores a *SubAgentStop the runner writes after its loop
// returns. A dispatch body installs it before invoking the runner.
type subAgentStopKey struct{}

// WithSubAgentStop stores ptr in ctx so the runner can report the run's typed
// stop outcome. Only safe when the caller reads *ptr after joining the runner.
func WithSubAgentStop(ctx context.Context, ptr *SubAgentStop) context.Context {
	return context.WithValue(ctx, subAgentStopKey{}, ptr)
}

// CaptureSubAgentStop writes stop through the sink stored in ctx, if present.
func CaptureSubAgentStop(ctx context.Context, stop SubAgentStop) {
	if ptr, ok := ctx.Value(subAgentStopKey{}).(*SubAgentStop); ok && ptr != nil {
		*ptr = stop
	}
}

// SubAgentDenial is one supervisor-guard refusal a sub-agent run hit: the tool
// whose call was refused, the shell command it carried (empty for a call with
// no command), the reason the model was given, and the rule that refused it.
//
// It exists so a dispatch envelope can tell the orchestrator what its child was
// not allowed to do (yaah-938). The trace half — the guard's deny facts and the
// supervision status firings — is the operator's record of the same refusal; a
// model that only sees the child's report would read a task as unqualified when
// part of what the child attempted was refused.
type SubAgentDenial struct {
	// Tool is the tool name whose call the guard refused.
	Tool string
	// Command is the shell command the call carried, when it carried one.
	Command string
	// Reason is the refusal reason the model was given in the synthesized
	// tool result, so the envelope cites the same cause.
	Reason string
	// Rule names the rule that refused the call. It is empty on the global
	// destructive guard's path, whose refusal needs no role rule to explain.
	Rule string
}

// subAgentDenialsKey stores a *[]SubAgentDenial the runner writes after its
// loop returns, one entry per distinct refusal. A dispatch body installs it
// before invoking the runner.
type subAgentDenialsKey struct{}

// WithSubAgentDenials stores ptr in ctx so the runner can report the
// supervisor-guard refusals its run recorded. Only safe when the caller reads
// *ptr after joining the runner.
func WithSubAgentDenials(ctx context.Context, ptr *[]SubAgentDenial) context.Context {
	return context.WithValue(ctx, subAgentDenialsKey{}, ptr)
}

// CaptureSubAgentDenials writes denials through the sink stored in ctx, if
// present.
func CaptureSubAgentDenials(ctx context.Context, denials []SubAgentDenial) {
	if ptr, ok := ctx.Value(subAgentDenialsKey{}).(*[]SubAgentDenial); ok && ptr != nil {
		*ptr = denials
	}
}

// SubAgentApproveFn answers one permission request a sub-agent raised with
// its caller (today: an external ACP agent's session/request_permission).
// tool is the external agent's tool name and args its raw input; the answer
// is final for that one request. Absent hook means no approval bridge is
// attached, which the runner treats as deny — the fail-safe direction for a
// call yaah's tool layer never sees.
type SubAgentApproveFn func(ctx context.Context, tool, args string) bool

// subAgentApproveKey stores the approval hook a session installs when it
// runs in ask mode, so an external agent's permission request reaches the
// user through the same control-plane path as a yaah tool ask instead of
// being denied (yaah-mow8).
type subAgentApproveKey struct{}

// WithSubAgentApprove stores fn in ctx so the sub-agent runner can surface
// permission requests to the session's approval bridge. A nil fn installs
// nothing: the value's absence IS the deny posture, so a nil must never
// displace an installed hook up the context chain.
func WithSubAgentApprove(ctx context.Context, fn SubAgentApproveFn) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, subAgentApproveKey{}, fn)
}

// SubAgentApproveFrom returns the approval hook stored in ctx, or nil when
// the dispatch carries no bridge.
func SubAgentApproveFrom(ctx context.Context) SubAgentApproveFn {
	if ctx == nil {
		return nil
	}
	if fn, ok := ctx.Value(subAgentApproveKey{}).(SubAgentApproveFn); ok {
		return fn
	}
	return nil
}

// SubAgentConfinement is the confinement a sub-agent run actually had: the jail
// the runner resolved, whether it was established, and whether it survived the
// run. It exists so a caller outside the runner can cite the enforcement a run
// had rather than the one its config asked for — the dispatch lane seals a
// worktree run into a proposal whose settlement records the declaration the
// world enforced, and an advisory run cited as a jail (or a jailed run cited as
// advisory) is a false statement in the causal record.
//
// The zero value is "nothing was resolved": a run that never reached the
// confinement seam (a shared-host dispatch, an isolated container lane) reports
// it, and a caller must read that as no evidence rather than as advisory.
type SubAgentConfinement struct {
	// Requested is the configured agents.subagent.containment value.
	Requested string
	// Resolved is "paddock" when the run entered a syscall jail and "advisory"
	// when it ran on host paths. Empty means nothing was resolved.
	Resolved string
	// Backend and Tier name the enforcing backend when one was established.
	Backend string
	Tier    string
	// Enforced reports that a usable backend actually established the jail.
	Enforced bool
	// Degraded, when non-empty, says why a jail that resolved was lost at run
	// time — the reason the body ran unconfined anyway.
	Degraded string
}

// Jailed reports whether the run actually ran under a syscall jail.
func (c SubAgentConfinement) Jailed() bool {
	return c.Resolved == "paddock" && c.Enforced && c.Degraded == ""
}

// Refused reports that the run demanded a jail (containment: paddock) this host
// could not establish, so it refused to run rather than run unconfined. That is
// a jail posture, not an advisory one: no unconfined body ever ran, and
// describing it as advisory would name a lane the dispatch never entered.
func (c SubAgentConfinement) Refused() bool {
	return c.Resolved == "paddock" && !c.Enforced && c.Degraded == ""
}

// Reported reports whether the run resolved a confinement at all. False means
// the dispatch learned nothing about this run's jail, so a citation must fall
// back to what the config declared instead of claiming an observation.
func (c SubAgentConfinement) Reported() bool { return c.Resolved != "" }

// subAgentConfinementKey stores a *SubAgentConfinement the runner writes once it
// has resolved (and, after the loop, has finished accounting for) the jail.
type subAgentConfinementKey struct{}

// WithSubAgentConfinement stores ptr in ctx so the runner can report the
// confinement the run had. Only safe when the caller reads *ptr after joining
// the runner (the foreground retained lane does).
func WithSubAgentConfinement(ctx context.Context, ptr *SubAgentConfinement) context.Context {
	return context.WithValue(ctx, subAgentConfinementKey{}, ptr)
}

// CaptureSubAgentConfinement writes conf through the sink stored in ctx, if
// present.
func CaptureSubAgentConfinement(ctx context.Context, conf SubAgentConfinement) {
	if ptr, ok := ctx.Value(subAgentConfinementKey{}).(*SubAgentConfinement); ok && ptr != nil {
		*ptr = conf
	}
}

// subAgentInterventionsKey stores a *[]supervisionapi.InterventionRecord the
// runner writes after its loop returns: every supervision decision and rules
// action that named the run's scope, in tick order (yaah-vaxv, design §4.10).
// A dispatch body installs it before invoking the runner.
type subAgentInterventionsKey struct{}

// WithSubAgentInterventions stores ptr in ctx so the runner can report the
// supervision interventions its run was subject to. Only safe when the caller
// reads *ptr after joining the runner.
func WithSubAgentInterventions(ctx context.Context, ptr *[]supervisionapi.InterventionRecord) context.Context {
	return context.WithValue(ctx, subAgentInterventionsKey{}, ptr)
}

// CaptureSubAgentInterventions writes records through the intervention sink
// stored in ctx, if present.
//
// This is the same route SubAgentDenial takes, and for the same reason: the
// trace already holds the record (ScopeRecordSink writes a fact as each
// intervention is made), but the orchestrator reads the dispatch envelope and
// never the trace. A run whose supervisor steered, redirected or dropped an
// action against it must say so before its proposal is settled.
func CaptureSubAgentInterventions(ctx context.Context, records []supervisionapi.InterventionRecord) {
	if ptr, ok := ctx.Value(subAgentInterventionsKey{}).(*[]supervisionapi.InterventionRecord); ok && ptr != nil {
		*ptr = records
	}
}

// SubAgentIntervention is one supervision intervention the settling run was
// subject to — a policy decision, a rules action, or the dispatching agent's own
// root action, taken or dropped, in tick order (yaah-vaxv, design §4.10). It is
// the record type itself, not a copy: the batch, the trace fact, and the
// envelope cite one shape.
type SubAgentIntervention = supervisionapi.InterventionRecord
