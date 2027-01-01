// batch.go runs the supervisor policy loop's tick (yaah-3l34): one Batch.Next
// call is one tick — apply the decisions the caller's decider returned for the
// last snapshot, wait the interval with zero model turns, ingest, and report
// what became of every decision.
//
// Design: docs/supervisor-policy-design.md §4.1 (one step function, three
// callers), §4.4 (trigger), §4.5 (decider binding), §4.6 (one arbiter for
// rules and decisions).
//
// Batch is the SHARED ARBITER, not the caller's decider. It owns no model and
// forms no opinion: the caller renders the snapshot (SnapshotText), has its
// decider act on that text, and hands the decision list back to Next. The same
// arbiter serves three callers — the `supervise` tool (agent mode, yaah-fy28),
// the headless one-shot decider (HeadlessDecider + RunHeadlessLoop in
// headless.go, yaah-0nbb), and (phase 2) a `fanout` workflow node — which is
// what makes the two measured modes comparable at all.
//
// A revert is only as good as the registration says (Registration.Reversible,
// backed since yaah-ugtl by the runner's pre-run capture): a revert on a scope
// with no capture is dropped, never downgraded.
//
// What it DOES do with its records, since yaah-vaxv: every tick hands its
// results to the session's intervention log (recordInterventions), which is
// where the dispatch envelope finds them when the supervised run settles. See
// records.go.
package supervision

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/goatherdai/yaah/internal/supervisionapi"
	renderer "github.com/goatherdai/yaah/internal/supervisionrender"
)

// Batch cadence and tuning defaults. They are the config defaults the design
// fixes (§4.4, §4.6); a zero BatchConfig field selects them rather than
// meaning "off", so an unconfigured batch still behaves like the paper's loop.
const (
	// DefaultBatchInterval is the tick cadence (supervisor.interval's 5s).
	DefaultBatchInterval = 5 * time.Second
	// DefaultCooldownTicks is the default cooldown: a scope acted on in tick
	// N ignores a new action in tick N+1. Zero in BatchConfig.CooldownTicks
	// disables the cooldown outright, which is why the default is applied
	// only to a NEGATIVE value.
	DefaultCooldownTicks = 1
)

// maxQueuedRules bounds the rule queue. QueueRuleSteer and QueueRuleStop are
// called by the Service's drain goroutine, which queues as fast as the rules
// engine sees events, while the queue is drained only by Next: a composition
// that sets the arbiter but stops ticking (the batch reached Done, the supervise
// loop ended) would otherwise accumulate firings for the session's life. Past
// the cap the NEWEST firing is dropped and counted (Batch.RulesDropped) — a
// queued firing that never drains is stale anyway, and a queue full of them has
// already lost its point. The cap follows the shape the codebase uses for the
// other unbounded-in-principle surfaces (Registry.maxFinishedRuns,
// Service.maxFiringKeys).
const maxQueuedRules = 64

// ErrBatchBusy reports a Next call while another Next is still running. One
// batch drives one tick at a time: the caller's decider is a per-tick
// conversation with a tick counter and a claim table behind it, so a second
// concurrent tick would interleave two deciders' decisions against the same
// state. The refused caller (design §5: "a second caller is refused") gets
// this error and retries on its next turn.
//
// It is an ALIAS of supervisionapi.ErrBatchBusy, not a separate sentinel: the
// tool that drives a batch must not import this package (tools reach the
// engine through the supervisionapi seam), so the sentinel lives in the shared
// vocabulary and errors.Is holds against either name.
var ErrBatchBusy = supervisionapi.ErrBatchBusy

// ruleSteerReason is the reason a queued rules steer carries. The kernel's
// Intervention (supervisor.Intervention) names its type, scope and payload but
// not the rule that fired, so the queue cannot restate the rule here; the
// Service's Firings view (adoption plan B4) keeps the rule name beside the
// count, and that is where it is read.
const ruleSteerReason = "advisory rule fired"

// ageJustActed is the cooldown age recorded at the moment an intervention
// lands. Ages are bumped once at the end of every tick, so an intervention
// made in tick N is age 0 by the end of tick N, 1 in tick N+1, and so on; a
// scope is inside a cooldown of K ticks while age < K, which is exactly "the
// K ticks after the one that acted". The rendered ticks_ago is age+1.
const ageJustActed = -1

// Trigger selects when the caller's decider should run (design §4.4).
//
// It is a CALLER hint, and Batch never silently discards decisions because of
// it: the design ties the trigger to the DECIDER INVOCATION, and the caller
// owns the decider. A caller asks ShouldDecide and skips its model call when
// the answer is false; decisions it supplies anyway are validated and applied
// normally, so a decision is never dropped for a reason the caller cannot see.
//
// The design's third value, `never`, is `policy: none`: no batch is
// constructed at all, so there is no Trigger for it here.
type Trigger string

const (
	// TriggerAlways ticks every interval that has a live agent — the
	// Appendix E protocol, and the default.
	TriggerAlways Trigger = "always"
	// TriggerOnChange ticks only when the ingest that ended the previous tick
	// saw a change (Batch.Changed): a scope advanced its Through cursor,
	// errored, or named a file another scope in the batch also named.
	TriggerOnChange Trigger = "on-change"
)

// StopFunc delivers a rules stop — the Service's deliverHalt path, injected so
// this bead does not rewire Service internals. delivered reports whether the
// stop actually landed; false is a REFUSAL the delivery side made on purpose (a
// root scope without supervisor.halt_root, a merged scope, a run that
// registered no cancellation), which the arbiter records as
// DropReasonStopRefused instead of claiming a stop that never happened. err is
// a delivery failure. A nil StopFunc means there is no delivery side at all
// (DropReasonNoStopFunc); the composition root that owns both the Service and
// the batch supplies the real one.
//
// record is the stop's own record and MUST be called — exactly once, and only
// if the halt is actually issued — BEFORE the cancel that delivers it. The
// cancel is what makes the halted run settle, and a settling run drains its own
// scope's records for the dispatch envelope (Registry.DrainInterventions), so a
// stop recorded after the cancel is a stop the halted dispatch never reports —
// inverting the one case the record exists for (PR #415 review finding 2). A
// refusal or a failure must NOT call it. An adapter that reports delivery
// without calling it (a test double, a thin wrapper) leaves the arbiter to
// append the record itself after the fact: present, but too late for the
// halted run's own envelope.
type StopFunc func(ctx context.Context, scopeID, reason string, record func()) (delivered bool, err error)

// RuleArbiter is what the Service needs from the batch to route its rule
// firings through the shared arbiter instead of delivering them directly: two
// queue operations, nothing else. Keeping it narrow is what lets the Service
// stay unaware of ticks, snapshots, cooldowns and claims.
type RuleArbiter interface {
	// QueueRuleSteer queues an advisory rule's steering guidance for the
	// next tick's gauntlet.
	QueueRuleSteer(scopeID, reason, guidance string)
	// QueueRuleStop queues an advisory rule's stop of a scope.
	QueueRuleStop(scopeID, reason string)
}

// BatchConfig is the batch's tuning. Every field has a documented default, so
// the zero value is a working batch: 5s ticks, a one-tick cooldown, no cap,
// all three policy actions, and the always trigger.
type BatchConfig struct {
	// Interval is the tick cadence; <= 0 means DefaultBatchInterval.
	Interval time.Duration
	// CooldownTicks is how many ticks after an intervention the scope ignores
	// further ones. A negative value means DefaultCooldownTicks; zero
	// disables the cooldown.
	CooldownTicks int
	// MaxInterventions caps the batch's applied+claimed interventions over
	// its whole life. 0 means unlimited. A rules stop is EXEMPT in both
	// directions: the cap never blocks it and it never spends the cap — a
	// stop is the safety valve, and the design puts it above the policy
	// (design §4.6). A rules steer is an ordinary intervention: it respects
	// the cap and spends it, exactly as a policy steer does.
	MaxInterventions int
	// Actions is the policy's action mask: a decision whose action is not in
	// it is dropped (DropReasonMaskedAction). Nil means steer, redirect and
	// revert; an EMPTY (non-nil) slice masks every action, which is how a
	// configuration turns policy actions off without turning the batch off.
	Actions []supervisionapi.Action
	// Trigger selects when the caller should call its decider. "" means
	// TriggerAlways.
	Trigger Trigger
	// RootScopeID is the session's root scope: with it set, the root is never
	// part of the batch's membership (so it neither keeps the batch alive nor
	// counts toward Done) and a policy STEER naming it is dropped
	// (DropReasonRootScope).
	//
	// It is NOT what protects the root from a redirect or a revert. That
	// boundary is AgentSnapshot.Redirectable, false for a root registration by
	// construction (the root registers no handoff) and enforced by the arbiter
	// for both actions — and re-checked against the live registration at claim
	// time. An EMPTY value therefore does not make the root a safe redirect
	// target; it only leaves the membership and steer guards unset. Set it
	// whenever the root's scope ID is known.
	RootScopeID string
	// RootScopes additionally protects work-unit root scopes. They are
	// anchors like the session root: never batch members, never steer
	// targets. Nil leaves the pre-work-unit behavior unchanged.
	RootScopes *RootScopes
	// Now is the clock used for record timestamps; nil means time.Now.
	Now func() time.Time
	// Wait sleeps one interval, cancellable by ctx; nil means a real timer
	// selecting on ctx.Done(). Tests inject a no-op, which is what makes a
	// tick instant without a sleep.
	Wait func(ctx context.Context, d time.Duration) error
	// Stop delivers a rules stop (see StopFunc).
	Stop StopFunc
}

// normalized applies the documented defaults. Batch keeps the normalized copy,
// so a caller may keep zero-valued fields and every later read is total.
func (c BatchConfig) normalized() BatchConfig {
	if c.Interval <= 0 {
		c.Interval = DefaultBatchInterval
	}
	if c.CooldownTicks < 0 {
		c.CooldownTicks = DefaultCooldownTicks
	}
	if c.Actions == nil {
		c.Actions = []supervisionapi.Action{
			supervisionapi.ActionSteer,
			supervisionapi.ActionRedirect,
			supervisionapi.ActionRevert,
		}
	}
	if c.Trigger == "" {
		c.Trigger = TriggerAlways
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Wait == nil {
		c.Wait = waitInterval
	}
	return c
}

// waitInterval is the default Wait: one interval, or a context cancellation
// first.
func waitInterval(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// scopeTick is the batch's per-scope bookkeeping: the last intervention the
// meta-agent (or a rule) made on the scope and how many ticks have passed
// since. It is not the scope's own activity — that is the snapshot's
// LastAction — and renderer.TickState is what it projects into.
type scopeTick struct {
	// last is the action of the last applied or claimed intervention, ""
	// when there was none.
	last supervisionapi.Action
	// age is ticks since that intervention, counted at tick boundaries (see
	// ageJustActed).
	age int
}

// pendingClaim is a redirect or revert claim that has been made but whose
// adoption the runner has not completed. It is a CLAIM, not a decision: the
// decision was applied and reported in the tick that made it, and this record
// exists only so a later rules stop can void the claim honestly (and so the
// envelope can say a successor never launched). It is pruned as soon as the
// scope's registration generation moves on — a successor registering IS the
// adoption, and a scope disappearing IS the run ending without one.
type pendingClaim struct {
	generation uint64
	action     supervisionapi.Action
	guidance   string
	// tick is the tick that made the claim. It carries no other state, so the
	// void record a later rules stop writes can say WHEN the claim it killed
	// was made — provenance the claim's own "claimed" record cannot restate
	// for a reader looking at the void line alone.
	tick int
}

// queuedRule is one rule firing waiting for the next tick's arbiter pass.
type queuedRule struct {
	stop     bool
	scopeID  string
	reason   string
	guidance string
}

// Batch is one supervision policy loop's tick engine (design §4.1): it holds
// the tick counter, the per-scope intervention ages, the label→scope map of
// the last render, the claim table and the queue of rule firings the arbiter
// shares with the rules engine.
//
// It is safe for concurrent use by one tick caller plus the Service's drain
// goroutine (the queue) and a SnapshotText renderer. Unsupported: two
// concurrent Next calls, refused with ErrBatchBusy.
type Batch struct {
	runs *Registry
	snap supervisionapi.SnapshotSource
	// cfg is normalized at construction and never written again, so it is
	// read without the lock.
	cfg BatchConfig

	// mu guards everything below. Lock ordering: Batch.mu may be taken before
	// Registry.mu (the claim prune reads a generation through it), never the
	// other way round — no registry path calls into a Batch.
	mu   sync.Mutex
	tick int // the tick the NEXT call runs; starts at 1, +1 per Next
	// inTick is the single-flight guard behind ErrBatchBusy.
	inTick bool
	state  map[string]*scopeTick
	// known and labels are the label assignment of the last SnapshotText
	// render: known is threaded back into the next render (label stability
	// across ticks), labels is what Decision.Scope resolves against.
	known  map[string]string
	labels []renderer.Labeled
	// interventions counts applied+claimed records over the batch's life,
	// the MaxInterventions budget.
	interventions int
	claims        map[string]pendingClaim
	rules         []queuedRule
	// rulesDropped counts rule firings discarded because rules was full
	// (maxQueuedRules). It is a count and not an error: the queue's callers are
	// the rules engine's drain and cannot act on a refusal.
	rulesDropped int
	// noStopOnce makes the no_stop_func warning fire once per batch instead of
	// once per tick: a batch wired without BatchConfig.Stop drops every rule
	// stop it ever sees, and repeating that line every tick would bury it.
	noStopOnce sync.Once
	// snapshot is the last ingested snapshot and members its live, non-root
	// agents: the only scopes a decision may target.
	snapshot supervisionapi.Snapshot
	members  map[string]supervisionapi.AgentSnapshot
	// ingested records whether the first snapshot has been taken at all, so
	// the bootstrap read happens once — on whichever comes first, the first
	// render or the first tick.
	ingested bool
	// changed is the last ingest's change verdict (TriggerOnChange).
	changed bool
}

// NewBatch builds a batch. No snapshot is read here: the first one is taken
// on demand (ensureIngested) by whichever comes first — the first
// SnapshotText render or the first Next call — so constructing a batch costs
// nothing and a caller that renders before its first tick (the natural
// agent-mode loop) renders real scopes instead of an empty universe.
//
// runs is the session's run registry (nil makes every claim drop no_run);
// snap is the snapshot source (nil yields an empty snapshot, which makes the
// batch report Done immediately — the conservative failure for a caller
// waiting on it).
func NewBatch(runs *Registry, snap supervisionapi.SnapshotSource, cfg BatchConfig) *Batch {
	return &Batch{
		runs:   runs,
		snap:   snap,
		cfg:    cfg.normalized(),
		tick:   1,
		state:  make(map[string]*scopeTick),
		known:  make(map[string]string),
		claims: make(map[string]pendingClaim),
	}
}

// ensureIngested takes the batch's first snapshot, once. It is the bootstrap
// read: without it the first render would describe nothing and the first tick
// would validate every decision against an empty membership.
func (b *Batch) ensureIngested() {
	b.mu.Lock()
	done := b.ingested
	b.mu.Unlock()
	if done {
		return
	}
	fresh := b.takeSnapshot()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ingested {
		// Another caller won the race: keep its snapshot, not this one.
		return
	}
	b.ingested = true
	b.snapshot = fresh
	b.members = membersOf(fresh, b.cfg.rootScopes())
	b.changed = changedSince(supervisionapi.Snapshot{}, b.members)
}

// Tick reports the tick number the next Next call will run. The counter starts
// at 1 and advances once per Next, whether that tick completed or its wait was
// cancelled.
func (b *Batch) Tick() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tick
}

// Changed reports whether the ingest that ended the last tick saw a change
// (see TriggerOnChange). A caller under TriggerOnChange reads it to decide
// whether to spend a model call at all.
func (b *Batch) Changed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.changed
}

// ShouldDecide reports whether the configured trigger wants the caller's
// decider invoked before the next Next call: yes under
// TriggerAlways/TriggerOnChange-and-changed, no under TriggerOnChange after a
// quiet tick — and never for a tick with no live worker, whatever the trigger
// (design §4.4: `always` means every tick that has a live agent, and the
// glossary's "a tick with no live worker is skipped" is the same rule). There
// is nothing for a decider to decide about a batch whose every worker has
// finished.
//
// The first call takes the batch's bootstrap snapshot (ensureIngested), so the
// answer before the first render is about real scopes rather than an empty
// universe.
func (b *Batch) ShouldDecide() bool {
	b.ensureIngested()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.members) == 0 {
		return false
	}
	return b.cfg.Trigger != TriggerOnChange || b.changed
}

// Live reports whether the batch has any live member, WITHOUT the trigger
// fold ShouldDecide applies. It is the liveness question a loop-lifecycle
// caller asks (HeadlessHost.Settle): under TriggerOnChange a quiet tick makes
// ShouldDecide false while workers are still running, so settling a dispatch
// by that answer would stop supervision with siblings mid-flight (PR #417
// review finding 1). Same bootstrap guarantee as ShouldDecide: the first call
// ingests, so the answer is about real scopes, not the pre-first-render empty
// universe.
func (b *Batch) Live() bool {
	b.ensureIngested()
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.members) > 0
}

// RefreshLive polls a FRESH snapshot, updates the batch's membership (and its
// changed flag, so the trigger stays coherent), and reports whether any member
// is live. It is the liveness question a loop-lifecycle caller asks AT SETTLE
// (HeadlessHost.Settle): Live reads the cache the last ingest left, and at
// settle time that cache still contains the scope that just settled — the run
// unregisters only after the hook returns — so answering from the cache would
// keep the loop running to its own next Done tick: one more interval of model
// calls the measurement would count and an arbiter left armed after the last
// supervised dispatch is over (PR #417 review round 2, finding 1).
//
// Callers may hold the HOST's lock while calling this (Settle does): the lock
// order is host-mu before batch-mu, and nothing in this package takes them the
// other way round.
func (b *Batch) RefreshLive() bool {
	fresh := b.takeSnapshot()
	b.mu.Lock()
	defer b.mu.Unlock()
	prev := b.snapshot
	b.ingested = true
	b.snapshot = fresh
	b.members = membersOf(fresh, b.cfg.rootScopes())
	b.pruneClaimsLocked()
	b.bumpAgesLocked()
	b.changed = changedSince(prev, b.members)
	return len(b.members) > 0
}

// Settled reports whether every scope this batch was driving has FINISHED —
// Done answered from a fresh read instead of the cache the last ingest left
// (yaah-e5ef).
//
// It exists for the auto-release trigger, and only for it: a bound batch routes
// the session's advisory-rule firings into itself, and the routing has to go
// back to direct delivery when the last worker finishes even if the caller never
// ticks again. The trigger is the run registry's finish hook (see
// Registry.SetFinishHook), which fires on the unregistering goroutine — so this
// must be safe to call from there, concurrently with a tick, and it must not be
// the question "is the batch Done" that a tick asks: Done is about the snapshot
// the LAST tick ingested, and that cache is exactly what stops being refreshed
// once the caller walks away.
//
// Two reads, cheapest first, and the second one is the verdict:
//
//   - the cached membership is filtered through the registry, so a worker still
//     live in it short-circuits to false without touching the snapshot source;
//   - the surviving answer is confirmed against a FRESH LIVE read, because the
//     cache is only as fresh as the last ingest: a worker dispatched after it is
//     not in the cache at all, and releasing on the cached answer alone would
//     hand the rules engine back to direct delivery with a live worker still
//     running (the semantics this trigger must not change, yaah-e5ef criterion
//     4). The confirmation is the same membership rule (live, non-root) split
//     across the two stores that own its halves: the snapshot source names the
//     scopes in play (ScopeSetSource) and the run registry names which of them
//     are still running. The registry half is read FIRST and the scope set
//     second — the order is load-bearing, and the read seam argues it. Both
//     reads are in memory, which is what keeps this inside the finish hook's
//     "must be cheap" contract — a full snapshot joins every agent in the
//     session to its trace prefix, on the worker's own teardown goroutine. A
//     source that cannot name its scopes without building the snapshot reports
//     so, and the read falls back to one; "settled" here and "Done" there still
//     cannot disagree, because both answer the same membership rule.
//
// It never mutates the batch: a caller that ticks again afterwards finds its own
// state exactly as it left it. A batch with no ingest yet reports false — with
// no membership read it cannot claim the workers it was bound for are finished,
// and the conservative answer is the one that leaves routing armed while a call
// still owns it.
func (b *Batch) Settled() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	ingested := b.ingested
	cachedLive := false
	for scopeID := range b.members {
		// Lock order: Batch.mu before Registry.mu, never the other way round
		// (see the Batch struct comment) — and no registry path calls a
		// batch, so this cannot cycle back.
		if b.runs == nil || b.runs.Has(scopeID) {
			cachedLive = true
			break
		}
	}
	b.mu.Unlock()
	if !ingested || cachedLive {
		return false
	}
	roots := b.cfg.rootScopes()
	// The two reads are NOT interchangeable, and the registry one comes FIRST.
	// The dispatch path inserts the scope-tree entry before it registers the
	// run — createSubAgentScope's ScopeManager.Fork runs before the bridge's
	// runs.Register (runner/task_runner.go) — and the finish path removes the
	// registration before the scope (bridge.cut, then the deferred mgr.Discard).
	// Reading the registry first therefore makes every live ID this verdict
	// considers one the LATER set read must still hold: it was tree-inserted
	// strictly before it registered, hence before this set read; and if it left
	// the tree in between it also unregistered first, so it is gone from both. A
	// live ID the set does not hold is then provably not a descendant at read
	// time — never a worker this read pair merely straddled.
	//
	// Swapped, the pair carries no such implication: the set would be the
	// EARLIER read, so a worker that forked and registered inside the window
	// between them sits in the registry and absent from the set — both stores
	// hold it, neither half matches it, and the verdict releases the routing
	// over a live supervised worker (criterion 4). The residual window of THIS
	// order is narrower and of a different kind: a worker that REGISTERS after
	// the registry read holds the guarantee vacuously, which is exactly the
	// position of a dispatch landing a moment after Settled returns — a window
	// no read pair can close, because arming and disarming are not atomic with a
	// dispatch either.
	liveIDs := b.liveScopeIDs()
	if set, ok := b.scopeSet(); ok {
		// The descendant relation is the SNAPSHOT SOURCE's knowledge, not the
		// registry's: the registry knows scope IDs and run metadata, never who
		// forked whom (supervise_scope.go's header). So the source names the
		// scopes and the registry says which are live — the same two halves the
		// membership rule reads, one lock each and no trace store.
		for _, scopeID := range liveIDs {
			if set[scopeID] && !roots.Contains(scopeID) {
				return false
			}
		}
		return true
	}
	// Fallback for a source without the cheap ScopeSetSource read (or with no
	// registry): one full snapshot, taken once per batch completion — only
	// when the cached filter above already says settled, never per unregister —
	// on the worker's teardown goroutine. Kept deliberately: skipping the
	// release would strand routing exactly as before yaah-e5ef. A source that
	// implements ScopeSetSource avoids this snapshot entirely, which is how the
	// finish hook stays cheap.
	return len(membersOf(b.takeSnapshot(), roots)) == 0
}

// liveScopeIDs is the registry half of the membership rule, read BEFORE the
// snapshot source's half (see Settled for why that order, and not the other, is
// fail-closed). A batch with no registry names no live runs — the same case
// scopeSet reports "cannot say" for, so the pair stays consistent.
func (b *Batch) liveScopeIDs() []string {
	if b.runs == nil {
		return nil
	}
	return b.runs.ScopeIDs()
}

// scopeSet asks the snapshot source to name the scopes it would describe. ok is
// false when it cannot — no registry to judge liveness against, or a source
// without the optional ScopeSetSource read — and the caller then pays for one
// snapshot instead. An empty set is a real answer ("nothing here is mine"), not
// a fallback: a batch whose only scope is the caller's root releases with it.
func (b *Batch) scopeSet() (map[string]bool, bool) {
	if b.runs == nil {
		return nil, false
	}
	src, ok := b.snap.(supervisionapi.ScopeSetSource)
	if !ok {
		return nil, false
	}
	return src.ScopeSet()
}

// SnapshotText renders the LAST INGESTED snapshot as meta-agent prompt text
// (design §4.3), threading the batch's own per-scope ages and the previous
// render's labels so a worker keeps its name across ticks. It stores the
// returned labels, which is what Next resolves a Decision.Scope against.
//
// It renders the last ingested snapshot rather than polling a fresh one on
// purpose: the decision the caller's decider returns must be validated against
// the exact text it read, and a fresh poll between the render and the Next call
// would be a second, unvalidated view. A caller therefore renders once per
// tick, after the previous Next returned.
//
// budgetTokens bounds the rendered text; <= 0 selects the renderer's default.
func (b *Batch) SnapshotText(budgetTokens int) string {
	if budgetTokens <= 0 {
		budgetTokens = renderer.DefaultRenderBudgetTokens
	}
	b.ensureIngested()
	b.mu.Lock()
	defer b.mu.Unlock()
	text, labels := renderer.Render(b.snapshot, renderer.RenderOptions{
		Tick:         b.tick,
		BudgetTokens: budgetTokens,
		State:        b.renderStateLocked(),
		Known:        b.known,
	})
	b.labels = labels
	known := make(map[string]string, len(labels))
	for _, l := range labels {
		known[l.ScopeID] = l.Label
	}
	b.known = known
	return text
}

// renderStateLocked projects the batch's ages into the renderer's view. The
// rendered ticks_ago is age+1: an intervention made in tick N reads
// ticks_ago=1 when the next tick renders, which is "one tick since" as a
// reader counts it.
func (b *Batch) renderStateLocked() map[string]renderer.TickState {
	if len(b.state) == 0 {
		return nil
	}
	out := make(map[string]renderer.TickState, len(b.state))
	for scopeID, st := range b.state {
		if st.last == "" {
			continue
		}
		out[scopeID] = renderer.TickState{
			LastIntervention: string(st.last),
			TicksAgo:         st.age + 1,
		}
	}
	return out
}

// QueueRuleSteer queues an advisory rule's steering for the next tick. The
// Service's drain goroutine is the caller; one rule action per scope per tick is
// applied — the highest-ranked one, so a stop queued after a steer still wins —
// and the others are recorded as duplicates.
func (b *Batch) QueueRuleSteer(scopeID, reason, guidance string) {
	if scopeID == "" {
		return
	}
	b.queueRule(queuedRule{scopeID: scopeID, reason: reason, guidance: guidance})
}

// QueueRuleStop queues an advisory rule's stop of a scope for the next tick.
// A queued stop voids a pending policy claim on the scope — but only once it has
// actually been DELIVERED, and only when the claim's generation is still the
// live one (see applyRuleStop and voidClaim): the runner's adoption loop lets an
// existing stop win over a pending redirect, so a claim this stop really ends
// must be reported as voided, while one whose successor already launched must
// not be.
func (b *Batch) QueueRuleStop(scopeID, reason string) {
	if scopeID == "" {
		return
	}
	b.queueRule(queuedRule{stop: true, scopeID: scopeID, reason: reason})
}

// queueRule queues one firing and records the ones the full queue discards.
//
// The record is made AFTER the lock is released (recording can reach the trace
// through the log's sink) and it carries Tick 0: this refusal happens on the
// rules engine's goroutine, between ticks, so there is no tick to name. Without
// it a discarded firing would be a drop nobody can see — the count RulesDropped
// reports names no scope and no action.
func (b *Batch) queueRule(q queuedRule) {
	b.mu.Lock()
	queued := b.queueRuleLocked(q)
	b.mu.Unlock()
	if queued {
		return
	}
	gen, _ := b.generation(q.scopeID)
	b.recordInterventions([]supervisionapi.InterventionRecord{b.dropRecord(0,
		supervisionapi.SourceRules, q.scopeID, q.action(), q.reason, q.guidance,
		supervisionapi.DropReasonQueueFull, gen)})
}

// queueRuleLocked appends a firing unless the queue is full, in which case the
// NEWEST is dropped and counted. Never blocks, never returns an error: the
// Service's drain queues and moves on, and a full queue is a caller that stopped
// ticking, not a delivery failure.
func (b *Batch) queueRuleLocked(q queuedRule) bool {
	if len(b.rules) >= maxQueuedRules {
		b.rulesDropped++
		slog.Debug("supervision: rule queue full, dropping the newest firing",
			"scope", q.scopeID, "queued", len(b.rules), "dropped", b.rulesDropped)
		return false
	}
	b.rules = append(b.rules, q)
	return true
}

// Labels returns the label map of the last SnapshotText render — the labels the
// rendered text called scopes by, paired with the scope IDs they name.
//
// It exists for the headless decider (yaah-0nbb): a decision names a LABEL, and
// the decider has to answer "did the text I sent actually assign this scope
// name?" before handing the list to Next. Deriving labels a second time (by
// re-rendering the snapshot) would be a second assignment that could disagree
// with the one Next resolves against, which is exactly the failure that would
// steer the wrong worker.
func (b *Batch) Labels() []renderer.Labeled {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]renderer.Labeled(nil), b.labels...)
}

// RulesDropped reports how many rule firings were discarded because the queue
// was full (maxQueuedRules). A non-zero count means the batch is not ticking
// often enough for the rules engine, which a status surface can say out loud.
func (b *Batch) RulesDropped() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rulesDropped
}

// Next executes exactly one tick (design §4.1): drain the queued rule firings
// through the arbiter, validate and apply the caller's decisions against the
// last ingested snapshot, wait one interval with zero model turns, ingest a
// fresh snapshot, bump the intervention ages, evaluate the trigger, and return
// the result.
//
// The caller's convention is RENDER ONCE PER TICK — SnapshotText, then the
// decider, then Next — so "the snapshot the decider read" and "the snapshot the
// arbiter validated against" are the same text.
//
// decisions are validated against the last ingested snapshot and the last
// SnapshotText label map, never stored: the labels a decision names are the ones
// the batch reserved, and membership is that snapshot's, so a label cannot be
// re-pointed at another scope between the render and the tick. That pins LABELS
// AND MEMBERSHIP to the last render/ingest — it is not a freshness promise, and
// this function does not make one: a decision made from tick N's render is still
// applicable at tick N+3 when the scope stayed live and no render replaced the
// labels, because nothing in the batch ages a decision. The label map is what a
// caller refreshes, by rendering again.
//
// What the tick DOES guarantee against a replaced incarnation is narrower and
// exact: the incarnation-dependent facts a claim rests on (a live registration
// exists, it may be redirected, and for a revert its pre-run capture landed) are
// re-read from the LIVE registration at claim time, not taken from the snapshot
// the decider read — which can be an interval plus a decider's latency old. So a
// decision can never be applied to an incarnation that did not exist when the
// decider read the snapshot, and a scope whose capture landed after the ingest
// is claimed on the strength of the live mark, not the stale one. A disagreement
// between the snapshot and the live registration drops the decision with the
// reason the live fact gives (not_live / not_redirectable / not_reversible).
//
// Decision.Scope accepts the rendered label ("w2") or a raw scope ID
// ("scope:sub-a") — deliberately, because the supervise tool's caller may name
// either; see resolveScope.
//
// A cancelled wait returns the records this tick already made plus Done as it
// stands, together with ctx's error: the interventions in the returned result
// really happened and must not be lost. The cancelled tick skips the ingest, so
// the next tick validates against the same membership — it does not skip the
// clock: the tick number advances and the intervention ages are bumped, because
// an intervention made in this tick is one tick old when the next one runs.
func (b *Batch) Next(ctx context.Context, decisions []supervisionapi.Decision) (supervisionapi.TickResult, error) {
	if err := b.beginTick(); err != nil {
		return supervisionapi.TickResult{}, err
	}
	defer b.endTick()
	b.ensureIngested()

	b.mu.Lock()
	tick := b.tick
	queued := b.rules
	b.rules = nil
	// The cooldown set is captured BEFORE the rules pass runs. A rule action
	// that lands in this tick resets the scope's age (noteApplied), and the
	// policy half must not read that as "acted on in an earlier tick": the two
	// halves are one arbiter pass, and a same-tick rules steer must not cool out
	// a higher-precedence policy revert or redirect on the same scope (design
	// §4.6 stop > revert > redirect > steer). Ages bump at tick END, so the next
	// tick's set does see this tick's rule action — which is why the policy half
	// reads this pre-rules snapshot while the rules half keeps using live state.
	cooling := b.coolingSetLocked()
	b.mu.Unlock()

	results := make([]supervisionapi.InterventionRecord, 0, len(queued)+len(decisions))
	// The rules half of the tick. One rule action per scope, chosen by ACTION
	// RANK and not by arrival order: the Service's drain queues each firing as
	// it fires, so a stop queued behind a steer on the same scope must still
	// win (design §4.6: stop > revert > redirect > steer). The losers are
	// recorded as duplicates, and rulesOn carries what the rules actually
	// accomplished on each scope for the policy half to read.
	ruleWon := ruleWinners(queued)
	rulesOn := make(map[string]rulesOutcome, len(queued))
	for i, q := range queued {
		if ruleWon[q.scopeID] != i {
			results = append(results, b.dropRecord(tick, supervisionapi.SourceRules, q.scopeID,
				q.action(), q.reason, q.guidance, supervisionapi.DropReasonDuplicate, 0))
			continue
		}
		applied := b.applyRule(ctx, q, tick)
		results = append(results, applied...)
		if o := ruleOutcomeOf(applied); o.stopped || o.steered {
			rulesOn[q.scopeID] = o
		}
	}
	results = append(results, b.applyDecisions(ctx, tick, decisions, rulesOn, cooling)...)

	if err := b.cfg.Wait(ctx, b.cfg.Interval); err != nil {
		b.mu.Lock()
		last := b.snapshot
		// The cancelled tick skips the ingest but not the clock: the tick
		// number advances below (endTick), so the ages must advance with it.
		b.bumpAgesLocked()
		done := len(b.members) == 0
		b.mu.Unlock()
		// A cancelled tick's interventions really happened, so they are
		// recorded like any other tick's: the caller sees them in the
		// returned result AND the envelope sees them at settle.
		res := supervisionapi.TickResult{
			Snapshot: last,
			Applied:  appliedOf(results),
			Results:  results,
			Done:     done,
		}
		b.recordInterventions(res.Results)
		return res, err
	}
	fresh := b.takeSnapshot()
	b.mu.Lock()
	prev := b.snapshot
	b.snapshot = fresh
	b.members = membersOf(fresh, b.cfg.rootScopes())
	b.pruneClaimsLocked()
	b.bumpAgesLocked()
	b.changed = changedSince(prev, b.members)
	done := len(b.members) == 0
	b.mu.Unlock()

	// Done is "no live non-root scope is left". A batch that never saw a scope
	// is vacuously done — deliberately, because the caller waiting on it
	// (fy28's wait:settled) must not hang on a dispatch universe that never
	// had a worker in it.
	res := supervisionapi.TickResult{
		Snapshot: fresh,
		Applied:  appliedOf(results),
		Results:  results,
		Done:     done,
	}
	b.recordInterventions(res.Results)
	return res, nil
}

// action is the record action a queued rule names.
func (q queuedRule) action() supervisionapi.Action {
	if q.stop {
		return supervisionapi.ActionStop
	}
	return supervisionapi.ActionSteer
}

// beginTick takes the single-flight guard.
func (b *Batch) beginTick() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.inTick {
		return ErrBatchBusy
	}
	b.inTick = true
	return nil
}

// endTick releases the guard and advances the tick counter exactly once per
// Next — including a tick whose wait was cancelled, so two Next calls can never
// report records under the same tick number.
func (b *Batch) endTick() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.inTick = false
	b.tick++
}

// takeSnapshot reads the source. A nil source yields the empty snapshot: the
// honest "nothing is running that I can see", which makes Done true.
func (b *Batch) takeSnapshot() supervisionapi.Snapshot {
	if b.snap == nil {
		return supervisionapi.Snapshot{At: b.cfg.Now()}
	}
	return b.snap.Snapshot()
}

// isRootScope reports whether id is any protected anchor: the session root
// or a work-unit root. Both are live registrations but neither is a target.
func (c BatchConfig) isRootScope(id string) bool {
	return (c.RootScopeID != "" && id == c.RootScopeID) || c.RootScopes.Contains(id)
}

// rootScopes returns the full anchor set, including the legacy single-root
// field, for membership filtering.
func (c BatchConfig) rootScopes() *RootScopes {
	merged := NewRootScopes()
	if c.RootScopeID != "" {
		merged.Add(c.RootScopeID)
	}
	if c.RootScopes != nil {
		merged.Add(c.RootScopes.IDs()...)
	}
	return merged
}

// membersOf is the batch's membership: the LIVE, non-root agents. A finished
// agent stays in the snapshot (its facts are the last thing a supervisor
// reads) but is not a target — the run it named is gone.
func membersOf(snap supervisionapi.Snapshot, roots *RootScopes) map[string]supervisionapi.AgentSnapshot {
	out := make(map[string]supervisionapi.AgentSnapshot, len(snap.Agents))
	for _, a := range snap.Agents {
		if !a.StillRunning {
			continue
		}
		if roots.Contains(a.ScopeID) {
			continue
		}
		out[a.ScopeID] = a
	}
	return out
}

// bumpAgesLocked advances every acted scope's cooldown age by one tick.
func (b *Batch) bumpAgesLocked() {
	for _, st := range b.state {
		if st.last == "" {
			continue
		}
		st.age++
	}
}

// pruneClaimsLocked drops claims whose scope moved on: a successor
// registration (the adoption happened) or no live run at all (the run ended
// without one). A claim that outlives both would be a claim nobody can void.
func (b *Batch) pruneClaimsLocked() {
	for scopeID, claim := range b.claims {
		gen, ok := b.generationLocked(scopeID)
		if !ok || gen != claim.generation {
			delete(b.claims, scopeID)
		}
	}
}

// generationLocked reads a scope's live registration generation. It takes the
// registry lock under Batch.mu — safe by the lock ordering documented on mu.
func (b *Batch) generationLocked(scopeID string) (uint64, bool) {
	if b.runs == nil {
		return 0, false
	}
	return b.runs.Generation(scopeID)
}

// changedSince reports whether the ingest that produced members saw a change
// since prev (design §4.4, TriggerOnChange). Three things count:
//
//   - a live worker prev did not have. This is the BOOTSTRAP case as well as a
//     new dispatch, and it must count: a loop that never asks the model about a
//     worker it has just discovered is not supervising it. (The bootstrap ingest
//     compares against the zero Snapshot, so every first tick with a live worker
//     is a change — which is what makes `trigger: on-change` decide at least
//     once per discovered scope.)
//   - a scope whose cursor advanced (Through) or whose consecutive-error streak
//     grew;
//   - two scopes naming the same modified file, which the meta-agent reads as a
//     collision.
func changedSince(prev supervisionapi.Snapshot, members map[string]supervisionapi.AgentSnapshot) bool {
	prevBy := make(map[string]supervisionapi.AgentSnapshot, len(prev.Agents))
	for _, a := range prev.Agents {
		prevBy[a.ScopeID] = a
	}
	owners := make(map[string]string, 8)
	for scopeID, a := range members {
		p, known := prevBy[scopeID]
		if !known {
			return true
		}
		if a.Through > p.Through || a.ConsecutiveErrors > p.ConsecutiveErrors {
			return true
		}
		for _, f := range a.ModifiedFiles {
			if owner, ok := owners[f]; ok && owner != scopeID {
				return true
			}
			owners[f] = scopeID
		}
	}
	return false
}

// policyPass is the per-tick state the policy half of the arbiter reads, in one
// value: the tick number, the resolution tables of the last render/ingest, the
// per-scope winner map, what the rules half accomplished this tick, and the
// PRE-RULES cooldown set (see Next). Bundling it keeps applyDecision about the
// gauntlet rather than about its inputs.
type policyPass struct {
	tick    int
	labels  map[string]string
	known   map[string]bool
	winners map[string]int
	rulesOn map[string]rulesOutcome
	cooling map[string]bool
}

// applyDecisions runs the policy half of the arbiter: resolve, then per-scope
// precedence, then the gauntlet, then the claim (design §4.6 steps 1-6). rulesOn
// is what the rules half already accomplished on each scope this tick, and
// cooling is the cooldown set captured before that half ran.
func (b *Batch) applyDecisions(ctx context.Context, tick int, decisions []supervisionapi.Decision, rulesOn map[string]rulesOutcome, cooling map[string]bool) []supervisionapi.InterventionRecord {
	if len(decisions) == 0 {
		return nil
	}
	labels, resolved := b.resolutionTables()
	p := policyPass{
		tick:    tick,
		labels:  labels,
		known:   resolved,
		winners: winnersOf(decisions, labels, resolved, b.actionAllowed),
		rulesOn: rulesOn,
		cooling: cooling,
	}
	out := make([]supervisionapi.InterventionRecord, 0, len(decisions))
	for i, d := range decisions {
		rec, keep := b.applyDecision(ctx, p, i, d)
		if keep {
			out = append(out, rec)
		}
	}
	return out
}

// winnersOf picks, per scope, the decision the tick will consider: the highest
// precedence one, earliest on a tie. One decision per scope per tick is the
// decider's contract (a scope named twice is a decider bug), so the arbiter
// keeps the strongest and drops the rest as duplicates rather than applying
// two interventions to one worker.
//
// An action outside the mask never wins: the mask says the arbiter may not take
// it, and letting it hold the scope would drop an allowed lower-precedence
// decision on the strength of an action that was never executable. A masked
// decision is still recorded on its own (masked_action, not duplicate).
func winnersOf(decisions []supervisionapi.Decision, labels map[string]string, resolved map[string]bool, allowed func(supervisionapi.Action) bool) map[string]int {
	winners := make(map[string]int, len(decisions))
	for i, d := range decisions {
		if policyRank(d.Action) == 0 || !allowed(d.Action) {
			continue
		}
		scopeID, ok := resolveScope(d.Scope, labels, resolved)
		if !ok {
			continue
		}
		cur, seen := winners[scopeID]
		if !seen || policyRank(d.Action) > policyRank(decisions[cur].Action) {
			winners[scopeID] = i
		}
	}
	return winners
}

// policyRank orders the policy's actions by the design's precedence (revert >
// redirect > steer > none/unknown).
func policyRank(a supervisionapi.Action) int {
	switch a {
	case supervisionapi.ActionRevert:
		return 3
	case supervisionapi.ActionRedirect:
		return 2
	case supervisionapi.ActionSteer:
		return 1
	}
	return 0
}

// needsHandoff reports whether an action ends the run and starts a successor,
// which is what a registration must be Redirectable for.
func needsHandoff(a supervisionapi.Action) bool {
	return a == supervisionapi.ActionRedirect || a == supervisionapi.ActionRevert
}

// ruleWinners picks, per scope, the queued rule action this tick applies: the
// highest-precedence one, earliest on a tie. The queue's own order is arrival
// order — the Service's drain emits one entry per firing — and arrival order is
// not precedence, so a stop queued behind a steer on the same scope still wins.
// One rule action per scope per tick, exactly as one decision per scope per tick.
func ruleWinners(queued []queuedRule) map[string]int {
	winners := make(map[string]int, len(queued))
	for i, q := range queued {
		cur, seen := winners[q.scopeID]
		if !seen || ruleRank(q) > ruleRank(queued[cur]) {
			winners[q.scopeID] = i
		}
	}
	return winners
}

// ruleRank is the rules half's precedence (design §4.6). The numbers sit on the
// same scale policyRank uses, with the policy-only slots skipped: a stop above
// everything the policy can do, a steer below everything.
func ruleRank(q queuedRule) int {
	if q.stop {
		return 4
	}
	return 1
}

// rulesOutcome is what the rules half of the tick accomplished on one scope, as
// the policy half reads it (design §4.6 precedence, applied BETWEEN the halves).
//
// The bar is deliberately high, because a rule that accomplished nothing must
// not silence the model's decision: only a stop that was actually DELIVERED, and
// a steer the tick actually attempted, count as the rules having acted.
type rulesOutcome struct {
	// stopped reports a rules stop delivered on the scope this tick. A stop
	// outranks every policy action.
	stopped bool
	// steered reports a rules steer the tick ATTEMPTED on the scope — applied,
	// or dropped on the cooldown, which is the pinned suppression: the rules
	// engine's steer and the policy's are the same intervention, so cooldown
	// having eaten the first does not earn the second a try. A rules steer
	// outranks only a policy steer; a policy revert or redirect on the same
	// scope still goes ahead.
	steered bool
}

// ruleOutcomeOf reads what a scope's rules pass accomplished from the records
// the arbiter produced — the records are the report, so the precedence decision
// and the operator read the same account. A rule dropped for any other reason
// (no stop delivery function, a refused or failed stop, empty guidance, no live
// run, the cap) leaves the scope to the policy's gauntlet.
func ruleOutcomeOf(recs []supervisionapi.InterventionRecord) rulesOutcome {
	var out rulesOutcome
	for _, r := range recs {
		if r.Source != supervisionapi.SourceRules {
			// A stop's void record is a policy-sourced fact about an earlier
			// tick's claim, not an action this tick.
			continue
		}
		switch {
		case r.Action == supervisionapi.ActionStop && r.Outcome == supervisionapi.OutcomeApplied:
			out.stopped = true
		case r.Action == supervisionapi.ActionSteer &&
			(r.Outcome == supervisionapi.OutcomeApplied ||
				(r.Outcome == supervisionapi.OutcomeDropped && r.DropReason == supervisionapi.DropReasonCooldown)):
			out.steered = true
		}
	}
	return out
}

// resolutionTables reads the label map of the last render and the set of scope
// IDs the last snapshot knows about (live or finished).
func (b *Batch) resolutionTables() (map[string]string, map[string]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	labels := make(map[string]string, len(b.labels))
	for _, l := range b.labels {
		labels[l.Label] = l.ScopeID
	}
	known := make(map[string]bool, len(b.snapshot.Agents))
	for _, a := range b.snapshot.Agents {
		known[a.ScopeID] = true
	}
	return labels, known
}

// resolveScope maps a Decision.Scope onto a scope ID. BOTH forms are accepted:
// the rendered label ("w2") and the bare scope ID ("scope:sub-a"), because the
// supervise tool's caller may name either, and a label always wins when a
// string is somehow both. An unresolvable name is not a scope at all — it is a
// label from a render the batch no longer remembers.
func resolveScope(name string, labels map[string]string, known map[string]bool) (string, bool) {
	if id, ok := labels[name]; ok {
		return id, true
	}
	if known[name] {
		return name, true
	}
	return "", false
}

// applyDecision runs one policy decision through the whole gauntlet and returns
// its record, or keep=false for the one silent case (action none, which is what
// an unlisted scope means and is not an outcome worth a record).
func (b *Batch) applyDecision(ctx context.Context, p policyPass, i int, d supervisionapi.Decision) (supervisionapi.InterventionRecord, bool) {
	source := supervisionapi.SourcePolicy
	tick := p.tick

	// "none" is the absence of a decision, not a dropped one.
	if d.Action == supervisionapi.ActionNone {
		return supervisionapi.InterventionRecord{}, false
	}
	// Target validation, step 1. The vocabulary check comes first: an action
	// the arbiter cannot execute says nothing about any scope.
	if policyRank(d.Action) == 0 {
		return b.dropRecord(tick, source, d.Scope, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonUnknownAction, 0), true
	}
	// The root scope first: it is a live registration, so the membership check
	// below would otherwise report it as merely "not live" and leave
	// root_scope unreachable.
	if b.cfg.isRootScope(d.Scope) {
		return b.dropRecord(tick, source, d.Scope, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonRootScope, 0), true
	}
	scopeID, ok := resolveScope(d.Scope, p.labels, p.known)
	if !ok {
		return b.dropRecord(tick, source, d.Scope, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonStale, 0), true
	}
	if b.cfg.isRootScope(scopeID) {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonRootScope, 0), true
	}
	member, live := b.member(scopeID)
	if !live {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonNotLive, 0), true
	}
	if !b.actionAllowed(d.Action) {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonMaskedAction, 0), true
	}
	// Target validation, step 2: an action that needs a HANDOFF needs a
	// registration that can be claimed for one. Redirectable is the enforced
	// boundary around the session root (design §4.2): the root's registration
	// carries no handoff and is not redirectable, so a claim on it would succeed
	// in the registry — Redirect does not check this — and promise a successor
	// the runner can never launch (RootScopeID empty is the configuration this
	// protects against: the root would otherwise be an ordinary member).
	//
	// Asked here, with the other TARGET-validation questions and before the
	// precedence, cooldown and precondition steps, because it is a fact about the
	// target and not about this tick: a rules stop that also lands this tick does
	// not make a claimable registration out of an unclaimable one, and the honest
	// reason is the target's. Reversible is a separate question, asked later at
	// the precondition step — a revert needs both, and reports whichever failed.
	if needsHandoff(d.Action) && !member.Redirectable {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonNotRedirectable, 0), true
	}
	// Precedence between the tick's two halves, then inside the policy's. A
	// delivered rules stop outranks everything on the scope; a rules steer
	// outranks only a policy steer, so the policy's stronger actions still
	// reach their gauntlet (see rulesOutcome).
	if r := p.rulesOn[scopeID]; r.stopped || (r.steered && d.Action == supervisionapi.ActionSteer) {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonSuperseded, 0), true
	}
	if w, seen := p.winners[scopeID]; seen && w != i {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonDuplicate, 0), true
	}
	// Step 2: cooldown — against the PRE-RULES set, so a rule action applied
	// earlier in this same tick cannot cool out this decision (see Next).
	if p.cooling[scopeID] {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonCooldown, 0), true
	}
	// Step 3: preconditions.
	guidance := truncateWords(d.Guidance, supervisionapi.MaxGuidanceWords)
	if guidance == "" {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonEmptyGuidance, 0), true
	}
	if d.Action == supervisionapi.ActionRevert && !member.Reversible {
		// Never downgraded to a redirect: the decider asked to undo the run's
		// damage, and a redirect would keep it.
		gen, _ := b.generation(scopeID)
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonNotReversible, gen), true
	}
	// Step 4: cap.
	if b.capReached() {
		return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.DropReasonCapReached, 0), true
	}

	// Step 5: claim. Every delivery call happens without the batch lock held:
	// Inject, Redirect and CancelGeneration take the registry's lock, and a
	// StopFunc may block for a bounded quiesce wait.
	switch d.Action {
	case supervisionapi.ActionSteer:
		if err := b.inject(scopeID, guidance); err != nil {
			return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
				steerDropReason(err), 0), true
		}
		// TOCTOU, accepted and documented: Inject is SCOPE-keyed, not
		// generation-keyed. A steer validated against generation G can land in
		// G+1's steering buffer when a handoff adopted between the validation
		// and the send. The guidance is still about this scope and still
		// useful — the successor is working the same task — so this is a
		// bounded, honest imprecision rather than a correctness hole.
		b.noteApplied(scopeID, d.Action)
		return b.newRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.OutcomeApplied, "", 0), true
	default: // redirect, revert
		// Claim-time re-validation (design §4.5's incarnation guarantee). The
		// gauntlet's target facts came from the last ingested snapshot, which can
		// be an interval plus a decider's latency old, while the claim is made
		// against whatever is registered NOW. So the incarnation-dependent facts
		// are read again from the LIVE registration and the live value wins: a
		// claim is never made — still less recorded as "claimed" — against an
		// incarnation the snapshot described but the registry no longer has, or
		// against a successor whose pre-run capture never landed (MarkReversible
		// is generation-checked, so a capture finishing after a successor
		// registered never marked it).
		reg, ok := b.registration(scopeID)
		if !ok || !reg.StillRunning {
			// No live registration: the member the gauntlet saw has since ended.
			return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
				supervisionapi.DropReasonNoRun, 0), true
		}
		if !reg.Redirectable {
			return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
				supervisionapi.DropReasonNotRedirectable, reg.Generation), true
		}
		if d.Action == supervisionapi.ActionRevert && !reg.Reversible {
			return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
				supervisionapi.DropReasonNotReversible, reg.Generation), true
		}
		gen := reg.Generation
		handle, err := b.redirect(scopeID, gen, supervisionapi.RedirectRequest{
			Guidance: guidance,
			Revert:   d.Action == supervisionapi.ActionRevert,
		})
		if err != nil {
			reason := supervisionapi.DropReasonNoRun
			if errors.Is(err, supervisionapi.ErrAlreadyClaimed) {
				reason = supervisionapi.DropReasonAlreadyClaimed
			}
			return b.dropRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance, reason, gen), true
		}
		// The claim is recorded BEFORE the stop is requested: the runner's
		// adoption loop is asynchronous, and a rules stop on a later tick has
		// to be able to void it.
		b.addClaim(scopeID, pendingClaim{
			generation: handle.Gen,
			action:     d.Action,
			guidance:   guidance,
			tick:       tick,
		})
		// The stop is what lets the runner's adoption loop start the successor.
		// ErrNoRun here is NORMAL, not a failure: the run finished between the
		// claim and the cancel, which is exactly the state the adoption loop
		// wants. Anything else (no cancellation registered) does not fail the
		// record either — the claim is real, and the runner owns the rest.
		if _, cerr := b.cancelGeneration(scopeID, handle.Gen); cerr != nil && !cancelNotFatal(cerr) {
			slog.Warn("supervision: redirect claimed but the run could not be stopped; the adoption loop owns the outcome",
				"scope", scopeID, "generation", handle.Gen, "err", cerr)
		}
		b.noteApplied(scopeID, d.Action)
		// TOCTOU, accepted and documented: a claimed redirect may still be
		// voided by a supervisor stop in the runner's adoption loop — the
		// runner checks haltedBySupervisor before launching a successor. The
		// record therefore says "claimed", never "redirected": only the
		// adoption can say a successor exists.
		return b.newRecord(tick, source, scopeID, d.Action, d.Reason, d.Guidance,
			supervisionapi.OutcomeClaimed, "", handle.Gen), true
	}
}

// applyRule runs one queued rule firing through the same arbiter. A rule
// addresses a scope ID it read from the trace, so there is no label to resolve;
// the mask is not applied either (supervisor.actions governs the POLICY's
// actions, and the rules engine has its own thresholds), but the cooldown and
// the cap are, because a rule intervention costs a worker's context the same
// way a policy one does.
func (b *Batch) applyRule(ctx context.Context, q queuedRule, tick int) []supervisionapi.InterventionRecord {
	source := supervisionapi.SourceRules
	if q.stop {
		return b.applyRuleStop(ctx, q, tick)
	}
	if b.cfg.isRootScope(q.scopeID) {
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionSteer, q.reason, q.guidance, supervisionapi.DropReasonRootScope, 0)}
	}
	if _, live := b.member(q.scopeID); !live {
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionSteer, q.reason, q.guidance, supervisionapi.DropReasonNotLive, 0)}
	}
	if b.coolingDown(q.scopeID) {
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionSteer, q.reason, q.guidance, supervisionapi.DropReasonCooldown, 0)}
	}
	guidance := truncateWords(q.guidance, supervisionapi.MaxGuidanceWords)
	if guidance == "" {
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionSteer, q.reason, q.guidance, supervisionapi.DropReasonEmptyGuidance, 0)}
	}
	if b.capReached() {
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionSteer, q.reason, q.guidance, supervisionapi.DropReasonCapReached, 0)}
	}
	if err := b.inject(q.scopeID, guidance); err != nil {
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionSteer, q.reason, q.guidance, steerDropReason(err), 0)}
	}
	b.noteApplied(q.scopeID, supervisionapi.ActionSteer)
	return []supervisionapi.InterventionRecord{b.newRecord(tick, source, q.scopeID,
		supervisionapi.ActionSteer, q.reason, q.guidance, supervisionapi.OutcomeApplied, "", 0)}
}

// applyRuleStop delivers a rules stop and, when it was actually DELIVERED,
// voids the scope's pending policy claim. The stop record comes first (rules
// records lead their tick), then the voided claim's: that claim was reported as
// "claimed" in the tick that made it and will never reach adoption, so the
// history must say so.
//
// The order inside is deliberate — deliver first, then void — because the record
// follows the effect and not the intent. A refusal (the halt_root gate, a merged
// scope, a run with no cancellation) or a delivery failure leaves the claim in
// the table, where the runner will still adopt it: voiding a claim nobody
// stopped would report a successor that never launched.
//
// A stop is exempt from the cap in both directions (never blocked, never
// spending) and is not gated on membership — the delivery function reports
// honestly about a scope with no run, and the halt_root gate that decides
// whether a root stop may be queued at all lives in the Service.
func (b *Batch) applyRuleStop(ctx context.Context, q queuedRule, tick int) []supervisionapi.InterventionRecord {
	source := supervisionapi.SourceRules
	if b.cfg.Stop == nil {
		// A batch built without BatchConfig.Stop turns EVERY rule stop into this
		// drop, which reads from the records like a per-tick condition rather
		// than the wiring mistake it is (the composition root forgot
		// BatchConfig.Stop = svc.StopFunc()). Warned once per batch so the
		// mispairing is observable without flooding a ticking loop.
		b.noStopOnce.Do(func() {
			slog.Warn("supervision: rule stop queued into a batch with no StopFunc configured; rule stops will be dropped",
				"drop_reason", supervisionapi.DropReasonNoStopFunc)
		})
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionStop, q.reason, "", supervisionapi.DropReasonNoStopFunc, 0)}
	}
	// The applied stop's record is appended AT THE CANCEL, not here: the cancel is
	// what makes the halted run settle, and a settling run drains its own scope's
	// records, so the record has to be in the log before the delivery side issues
	// it (see StopFunc). The tick result still carries the same record value; the
	// log's per-record idempotence absorbs the second hand.
	var applied supervisionapi.InterventionRecord
	recorded := false
	record := func() {
		if recorded {
			return
		}
		recorded = true
		applied = b.newRecord(tick, source, q.scopeID,
			supervisionapi.ActionStop, q.reason, "", supervisionapi.OutcomeApplied, "", 0)
		b.recordInterventions([]supervisionapi.InterventionRecord{applied})
	}
	delivered, err := b.cfg.Stop(ctx, q.scopeID, q.reason, record)
	if err != nil {
		slog.Warn("supervision: rule stop delivery failed", "scope", q.scopeID, "err", err)
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionStop, q.reason, "", supervisionapi.DropReasonStopFailed, 0)}
	}
	if !delivered {
		// A refusal, not a failure: the delivery side decided this scope may
		// not be stopped. Nothing happened, so nothing is claimed stopped and
		// no claim is voided.
		return []supervisionapi.InterventionRecord{b.dropRecord(tick, source, q.scopeID,
			supervisionapi.ActionStop, q.reason, "", supervisionapi.DropReasonStopRefused, 0)}
	}
	if !recorded {
		// A delivery side that reported success without claiming the record (a
		// test double, a thin adapter): append it here so the tick still accounts
		// for the stop. The run it stopped has already settled by now, so this is
		// the too-late case the real adapter avoids, not an equivalent one.
		record()
	}
	b.noteApplied(q.scopeID, supervisionapi.ActionStop)
	out := []supervisionapi.InterventionRecord{applied}
	if void, ok := b.voidClaim(q.scopeID, tick); ok {
		out = append(out, void)
	}
	return out
}

// voidClaim removes the scope's pending policy claim and reports the record for
// it — but only when the claim is still about the incarnation the stop ended. A
// claim made in tick N can outlive its run: the runner may have adopted it
// (registering a successor generation) or the run may have finished before this
// tick's stop landed, and voiding it then would report a false supersede beside
// a stop that halted the SUCCESSOR. So the claim's generation is compared with
// the live registration's before any record is made; a claim that no longer
// matches is pruned silently, which is what the tick-end prune
// (pruneClaimsLocked) would have done anyway.
func (b *Batch) voidClaim(scopeID string, tick int) (supervisionapi.InterventionRecord, bool) {
	b.mu.Lock()
	claim, ok := b.claims[scopeID]
	if ok {
		delete(b.claims, scopeID)
	}
	// The generation read happens under Batch.mu, the documented lock order.
	gen, live := b.generationLocked(scopeID)
	b.mu.Unlock()
	if !ok || !live || gen != claim.generation {
		return supervisionapi.InterventionRecord{}, false
	}
	return b.dropRecord(tick, supervisionapi.SourcePolicy, scopeID, claim.action,
		fmt.Sprintf("claim from tick %d superseded by rules stop", claim.tick),
		claim.guidance, supervisionapi.DropReasonSupersededByStop, claim.generation), true
}

// cancelNotFatal reports whether a CancelGeneration failure leaves the claim
// record intact. ErrNoRun is the NORMAL race — the run finished between the
// claim and the cancel, which is exactly the state the adoption loop wants —
// and ErrNotHaltable means the run registered no cancellation, which the runner
// owns. The claim is real either way: it is a fact about the registration, not
// about whether the stop landed, and only the adoption loop can say a successor
// exists.
func cancelNotFatal(err error) bool {
	return errors.Is(err, supervisionapi.ErrNoRun) || errors.Is(err, supervisionapi.ErrNotHaltable)
}

// steerDropReason classifies an Inject failure. Anything the registry did not
// classify is reported as no_run: the guidance did not arrive, and "no run to
// steer" is the honest summary of that.
func steerDropReason(err error) string {
	if errors.Is(err, supervisionapi.ErrSteerBusy) {
		return supervisionapi.DropReasonSteerBusy
	}
	return supervisionapi.DropReasonNoRun
}

// inject delivers guidance, tolerating a nil registry (every claim drops).
func (b *Batch) inject(scopeID, guidance string) error {
	if b.runs == nil {
		return supervisionapi.ErrNoRun
	}
	return b.runs.Inject(scopeID, guidance)
}

// redirect claims a handoff, tolerating a nil registry.
func (b *Batch) redirect(scopeID string, gen uint64, req supervisionapi.RedirectRequest) (RedirectHandle, error) {
	if b.runs == nil {
		return RedirectHandle{}, supervisionapi.ErrNoRun
	}
	return b.runs.Redirect(scopeID, gen, req)
}

// generation reads the live registration generation, tolerating a nil registry.
func (b *Batch) generation(scopeID string) (uint64, bool) {
	if b.runs == nil {
		return 0, false
	}
	return b.runs.Generation(scopeID)
}

// cancelGeneration asks the runner to stop the claimed generation.
func (b *Batch) cancelGeneration(scopeID string, gen uint64) (<-chan struct{}, error) {
	if b.runs == nil {
		return nil, supervisionapi.ErrNoRun
	}
	return b.runs.CancelGeneration(scopeID, gen)
}

// member reports the scope's membership entry from the last ingest.
func (b *Batch) member(scopeID string) (supervisionapi.AgentSnapshot, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.members[scopeID]
	return m, ok
}

// registration reads the scope's LIVE registration, tolerating a nil registry.
// It is the claim-time re-validation read (see applyDecision): the registry lock
// is taken without Batch.mu held, so the documented order (Batch.mu before
// Registry.mu, never the reverse) is kept.
func (b *Batch) registration(scopeID string) (Registration, bool) {
	if b.runs == nil {
		return Registration{}, false
	}
	return b.runs.LiveRegistration(scopeID)
}

// coolingSetLocked reports which scopes are inside their cooldown window at this
// instant. Next captures it BEFORE the rules pass runs (see there): the POLICY
// half reads this set, so a rule action taken in the same tick cannot cool out a
// policy decision taken the same tick. Nil when the cooldown is disabled or
// nothing has been acted on yet.
func (b *Batch) coolingSetLocked() map[string]bool {
	if b.cfg.CooldownTicks <= 0 || len(b.state) == 0 {
		return nil
	}
	out := make(map[string]bool, len(b.state))
	for scopeID, st := range b.state {
		if st.last == "" {
			continue
		}
		if st.age < b.cfg.CooldownTicks {
			out[scopeID] = true
		}
	}
	return out
}

// coolingDown reports whether the scope is inside its cooldown window, read LIVE
// from the current ages. The RULES half uses this — a rules steer must still
// respect a cooldown set by an earlier tick — while the POLICY half reads the
// pre-rules set from Next instead, so the rules half's own action this tick
// cannot cool out a policy decision this tick.
func (b *Batch) coolingDown(scopeID string) bool {
	if b.cfg.CooldownTicks <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.state[scopeID]
	if !ok || st.last == "" {
		return false
	}
	return st.age < b.cfg.CooldownTicks
}

// capReached reports whether the batch's intervention budget is spent.
func (b *Batch) capReached() bool {
	if b.cfg.MaxInterventions <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.interventions >= b.cfg.MaxInterventions
}

// actionAllowed reports whether the action is inside the configured mask. cfg is
// immutable after construction, so this needs no lock.
func (b *Batch) actionAllowed(a supervisionapi.Action) bool {
	for _, m := range b.cfg.Actions {
		if m == a {
			return true
		}
	}
	return false
}

// noteApplied records an intervention: the scope's age resets (it was acted on
// this tick) and the batch's budget is spent by one — except for a stop, which
// is exempt in both directions: the cap never blocks it and it never spends the
// cap (see BatchConfig.MaxInterventions).
func (b *Batch) noteApplied(scopeID string, action supervisionapi.Action) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state[scopeID] = &scopeTick{last: action, age: ageJustActed}
	if action == supervisionapi.ActionStop {
		return
	}
	b.interventions++
}

// addClaim registers a claim awaiting adoption.
func (b *Batch) addClaim(scopeID string, c pendingClaim) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.claims[scopeID] = c
}

// newRecord builds a record whose model-authored text is already inside the
// decision's word limits.
func (b *Batch) newRecord(tick int, source, scopeID string, action supervisionapi.Action, reason, guidance, outcome, dropReason string, gen uint64) supervisionapi.InterventionRecord {
	return supervisionapi.InterventionRecord{
		At:         b.cfg.Now(),
		Tick:       tick,
		Scope:      scopeID,
		Source:     source,
		Action:     action,
		Reason:     truncateWords(reason, supervisionapi.MaxReasonWords),
		Guidance:   truncateWords(guidance, supervisionapi.MaxGuidanceWords),
		Outcome:    outcome,
		DropReason: dropReason,
		Generation: gen,
	}
}

// dropRecord builds a dropped record. It is the arbiter's single exit for a
// decision that took no effect, which is what keeps every drop named.
func (b *Batch) dropRecord(tick int, source, scopeID string, action supervisionapi.Action, reason, guidance, dropReason string, gen uint64) supervisionapi.InterventionRecord {
	return b.newRecord(tick, source, scopeID, action, reason, guidance,
		supervisionapi.OutcomeDropped, dropReason, gen)
}

// appliedOf filters a tick's results down to the interventions that took
// effect, preserving order (TickResult.Applied is a subset of Results in the
// same order).
func appliedOf(results []supervisionapi.InterventionRecord) []supervisionapi.InterventionRecord {
	var out []supervisionapi.InterventionRecord
	for _, r := range results {
		if r.Outcome == supervisionapi.OutcomeApplied || r.Outcome == supervisionapi.OutcomeClaimed {
			out = append(out, r)
		}
	}
	return out
}

// recordInterventions hands records to the session's intervention log (yaah-vaxv,
// design §4.10): the half the dispatch envelope reads when the supervised run
// settles. A tick's records are appended once its own bookkeeping for them is
// done, so a record never observes a half-applied action; the ONE exception is
// an applied stop, which the delivery side appends at the cancel (see StopFunc)
// because a stop recorded later than the run it stopped cannot reach that run's
// envelope. A batch built without a registry (every claim drops no_run) records
// nothing.
func (b *Batch) recordInterventions(results []supervisionapi.InterventionRecord) {
	if b.runs == nil || len(results) == 0 {
		return
	}
	b.runs.RecordInterventions(results...)
}

// truncateWords delegates to the shared rule: the arbiter, the Service's direct
// deliveries and the scope_ops tool's root actions must bound model-authored
// text identically, or the same guidance reads differently depending on which
// producer recorded it.
func truncateWords(s string, max int) string {
	return supervisionapi.TruncateWords(s, max)
}
