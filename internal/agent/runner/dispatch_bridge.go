package runner

// dispatch_bridge.go is the supervision bridge (adoption plans A2/A3): one
// dispatch's registration on the runs registry, shared by every generation
// of its run sequence. It owns the steering channel, the halt flag, the
// sequence-wide quiesce channel, and the generation counter; makeTaskRunner
// creates it once and cuts it once at the end of the sequence.

import (
	"context"
	"sync/atomic"
	"time"

	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/agent/subagent"
	"github.com/goatherdai/yaah/internal/agent/supervision"
)

// dispatchBridge carries the bridge state of ONE dispatch. A nil
// *dispatchBridge is the no-bridge posture (no scope or no runs registry):
// the accessor methods below are nil-safe and return the zero values the
// pre-bridge code read from its unset locals.
type dispatchBridge struct {
	runs    *supervision.Registry
	scopeID string
	steerCh chan string
	halted  atomic.Bool
	// quiesce is a property of the SEQUENCE (finding #2): one channel for
	// every generation, created here and closed ONCE at the end of the
	// sequence while the last registration is still live. Nothing ever
	// proceeds past it on a timeout.
	quiesce chan struct{}
	gen     uint64
	// baseCtx is the sequence's root context: every generation's
	// cancellable run context derives from THIS, captured before the first
	// one replaces it, so a redirect successor inherits a live context —
	// WithCancel, never WithoutCancel (finding #8) — and still answers to
	// halt, deadline, and interrupts.
	baseCtx context.Context
	live    bool
	role    string
	workdir string
	feature string
}

// newDispatchBridge returns the bridge for a dispatch that has both a scope
// and a runs registry, and nil otherwise — the guard the bridge block has
// always applied. baseCtx is the dispatch's own context, captured before
// any generation replaces it.
func newDispatchBridge(runs *supervision.Registry, subScope *goatherd.Scope, role subagent.SubAgentRole, workdir, feature string, baseCtx context.Context) *dispatchBridge {
	if subScope == nil || runs == nil {
		return nil
	}
	return &dispatchBridge{
		runs:    runs,
		scopeID: subScope.ID(),
		quiesce: make(chan struct{}),
		baseCtx: baseCtx,
		role:    string(role),
		workdir: workdir,
		feature: feature,
	}
}

// isLive reports whether the bridge is registered and not yet cut.
func (b *dispatchBridge) isLive() bool { return b != nil && b.live }

// haltedLoad reports whether a supervisor halted this sequence. Nil-safe:
// a dispatch with no bridge was never halted.
func (b *dispatchBridge) haltedLoad() bool { return b != nil && b.halted.Load() }

// id returns the bridge's scope ID, empty for a nil bridge.
func (b *dispatchBridge) id() string {
	if b == nil {
		return ""
	}
	return b.scopeID
}

// generation returns the current generation stamp, zero for a nil bridge.
func (b *dispatchBridge) generation() uint64 {
	if b == nil {
		return 0
	}
	return b.gen
}

// steer returns the current generation's steering channel, nil for a nil
// bridge.
func (b *dispatchBridge) steer() chan string {
	if b == nil {
		return nil
	}
	return b.steerCh
}

// register opens a fresh generation on the SAME scope: a fresh steering
// channel (finding #6 — the previous generation's buffered guidance must
// not leak into the successor), a fresh cancellable run context, and a
// registration whose Cancel stops THIS generation. It returns the run
// context of the generation it registered.
func (b *dispatchBridge) register() context.Context {
	ch := make(chan string, supervision.SteerBuffer)
	b.steerCh = ch
	runCtx, cancelRun := context.WithCancel(b.baseCtx)
	b.runs.Register(b.scopeID, supervision.Run{
		SteerCh: ch,
		// Handoff is the redirect's plain stop (finding #4):
		// CancelGeneration routes here, so a redirect handoff
		// never reads as a supervisor halt. Cancel below is
		// halt-only and deliberately marks the sequence.
		Handoff: cancelRun,
		Cancel: func() {
			b.halted.Store(true)
			cancelRun()
		},
		// Closed once at the end of the run sequence, while
		// the registration is still live (review finding #4):
		// the supervisor's bounded quiesce wait before
		// kernel-side sandbox teardown selects on this.
		Done: b.quiesce,
		// Snapshot metadata (yaah-1050.1.1): who is running, in
		// which workspace, since when. Advisory only — the
		// supervisor's `snapshot` action reads it and nothing else
		// does. Workdir is the dispatch's resolved workdir: the
		// isolated lanes set it to the sub-agent's own worktree,
		// and a shared-lane dispatch leaves it empty because it
		// runs in the session workspace the supervisor already
		// knows.
		Role:      b.role,
		Workdir:   b.workdir,
		StartedAt: time.Now(),
		// Feature and Redirectable (yaah-k0x1): the feature
		// description derived once above, and every sub-agent run
		// is redirectable (the root scope's registration sets
		// neither flag). Reversible is deliberately NOT set here:
		// the pre-run capture below runs after this registration,
		// so it lands through MarkReversible once it has actually
		// succeeded.
		Feature:      b.feature,
		Redirectable: true,
	})
	// Register stamps a fresh generation on this incarnation;
	// capture it now so the end-of-sequence teardown removes
	// exactly this run's registration (yaah-8gxg.1's
	// generation-swap model) and can never touch a successor's.
	b.gen, _ = b.runs.Generation(b.scopeID)
	return runCtx
}

// markReversible fixes reversibility once the capture succeeds (yaah-k0x1):
// the registry's mark is generation-checked, so a capture that lands after
// a successor registered cannot mark the replacement, and a capture on a
// shared sandbox marks nothing — the same predicate the adoption path's
// rollback gates on (revertCanRollBack).
func (b *dispatchBridge) markReversible(subScope *goatherd.Scope, captured bool) {
	if revertCanRollBack(subScope, captured) {
		b.runs.MarkReversible(b.scopeID, b.gen)
	}
}

// closeClaim closes the CURRENT generation's claimability. The
// end-of-sequence cut performs it before the capture write widens the gap:
// a redirect claimed between a terminal break and the removal would be
// reported as starting a successor and then silently dropped — the srl6
// shape (yaah-v7ce). The halt-wins breaks close at the break itself, before
// their stop capture; the failed-revert break still reaches the cut open —
// its generation is the adopted one, whose single-winner mark already
// refuses claims, and zero statements run between that break and the cut.
// On every other exit the generation is already closed and this is a no-op.
func (b *dispatchBridge) closeClaim() {
	b.runs.CloseGeneration(b.scopeID, b.gen)
}

// cut is the end-of-sequence teardown's second half, in the order review
// finding #4 requires: Done closes while the registration is still live,
// so a redirect waiter that observes Done can still find the run — then
// the generation-guarded removal, so this run's teardown can never remove
// a successor's registration.
func (b *dispatchBridge) cut() {
	close(b.quiesce)
	b.runs.UnregisterGeneration(b.scopeID, b.gen)
	b.live = false
}

// panicGuard is the deferred panic safety net only, mirroring the
// end-of-sequence order (Done first, then the removal). The real teardown
// is the explicit cut after the run sequence; on the happy path live is
// already false and this never fires.
func (b *dispatchBridge) panicGuard() {
	if b.live {
		// The claimability close the end-of-sequence cut performs
		// (PR #516 review finding): a redirect claimed in the panic
		// window must be refused, not accepted and silently dropped
		// by the removal.
		b.runs.CloseGeneration(b.scopeID, b.gen)
		close(b.quiesce)
		b.runs.Unregister(b.scopeID)
	}
}
