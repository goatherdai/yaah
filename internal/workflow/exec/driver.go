package exec

import (
	"context"
	"fmt"
	"time"

	"github.com/goatherdai/yaah/internal/workflow/ir"
)

// Execute drives the run to a terminal state and returns its result. It is the
// ordinary entry point: New, Execute, read the Result. Each cycle is one
// Advance, so a caller that needs to interleave with the door — a test moving a
// virtual clock, a host observing progress between dispatches — can drive
// Advance itself and read State at any point.
func (r *Run) Execute(ctx context.Context) (Result, error) {
	r.ctx = ctx
	for !r.finished {
		progressed, err := r.Advance(ctx)
		if err != nil {
			return Result{}, err
		}
		if !progressed {
			// Defensive: Advance closes the run whenever it has nothing left
			// to do, so reaching here means the reducer was handed a graph it
			// cannot finish. Refuse rather than spin or hang.
			return Result{}, fmt.Errorf("workflow/exec: run %s made no progress with %d node(s) unresolved",
				r.runID, r.unresolved())
		}
	}
	res := r.Result()
	if res.Status == RunRunning {
		return Result{}, fmt.Errorf("workflow/exec: run %s finished without a disposition", r.runID)
	}
	return res, nil
}

// Advance performs one scheduler cycle: sample the budgets, start what the
// ready queue and the concurrency cap allow, then commit the oldest outstanding
// attempt's completion — sampling the outstanding deadlines in that commit loop,
// so the cycle also ends the attempts whose nodes ran out of time. It reports
// whether the cycle did anything; a cycle that does nothing means the run is
// finished.
//
// The driver never mutates lifecycle state. It reads the reducer, calls the
// door, and submits the resulting event — which is why the same sequence comes
// out of a real adapter and a scripted fake.
func (r *Run) Advance(ctx context.Context) (bool, error) {
	// Every event Apply folds is persisted under this context: the driver is the
	// only entry point into the reducer, and a checkpoint must be cancellable
	// with the run it belongs to (yaah-0u0v.16).
	if ctx != nil {
		r.ctx = ctx
	}
	if r.finished {
		return false, nil
	}
	if !r.started {
		return true, r.Apply(RunStartedEvent{RunID: r.runID})
	}
	if err := ctx.Err(); err != nil {
		return true, r.stop(RunCancelled, "context ended: "+err.Error())
	}
	if r.stopping {
		// An abort, a budget breach, or a cancel: the run stops scheduling,
		// and what is still in flight is cancelled through the door rather
		// than abandoned.
		return true, r.stop(r.status, r.reason)
	}
	if axis, limit, ok := r.breach(); ok {
		return true, r.Apply(BudgetExceededEvent{Axis: axis, Limit: limit})
	}
	// A join:any|quorum container that has already decided leaves items nobody will
	// collect. They are drained or cancelled HERE, before the ready queue is
	// consulted, so cancelling work and then starting more of it in the same cycle
	// cannot happen (yaah-0u0v.19).
	if clearing, cerr := r.clearOrphanItems(); clearing {
		return true, cerr
	}
	started, err := r.startReady(ctx)
	if err != nil {
		return true, err
	}
	if started {
		return true, nil
	}
	// Then the settlement door: one plan report or one disposition per cycle,
	// so a settle node's work gets its own place in the log and its own
	// scheduler cycle. This runs before the "nothing left to do" test, because
	// a ready settle node is progress the run has not made yet — and a
	// settlement starts no attempt, so it appears nowhere in the dispatch
	// tally this cycle would otherwise consult.
	if settling, serr := r.settleStepOnce(ctx); settling {
		return true, serr
	}
	// Then the residue of a decided join: a proposal a NON-winning item sealed is
	// discarded through the same settlement door, one per cycle, so the disposal
	// gets its own place in the log instead of happening off the record inside the
	// cancellation.
	if discarding, derr := r.discardStepOnce(ctx); discarding {
		return true, derr
	}
	// Then the call door (yaah-0u0v.23): one nested workflow per cycle, after
	// the settlements for the same reason a settlement outranks it — a call
	// blocks this cycle for the length of the child run, and world work with
	// one answer waits fine while a ready settle does not. A call starts no
	// attempt, so it appears nowhere in the dispatch tally this cycle would
	// otherwise consult.
	if calling, cerr := r.callStepOnce(ctx); calling {
		return true, cerr
	}
	// Then the fan-out door: one expansion per cycle, after the settle cycle so
	// a ready settlement still gets its own place in the log. An expansion
	// dispatches nothing itself, so it appears nowhere in the dispatch tally
	// this cycle would otherwise consult.
	if expanding, eerr := r.fanoutStepOnce(); expanding {
		return true, eerr
	}
	// Then the routing, combining, and iterating doors (yaah-0u0v.15), in that
	// fixed order so a graph holding all three yields one sequence: one routed
	// value, one resolved aggregate input list, and one loop step per cycle. None
	// of them dispatches anything itself, so none appears in the dispatch tally
	// this cycle would otherwise consult — and a branch decision or an aggregate
	// combine still gets its own place in the log.
	if routing, rerr := r.branchStepOnce(); routing {
		return true, rerr
	}
	if combining, cerr := r.aggregateStepOnce(); combining {
		return true, cerr
	}
	if iterating, ierr := r.loopStepOnce(); iterating {
		return true, ierr
	}
	// Then the selection door (yaah-0u0v.20): one candidate set resolved per
	// cycle. A select dispatches nothing to resolve its set, so it appears
	// nowhere in the dispatch tally this cycle would otherwise consult — and a
	// judge policy dispatches only AFTER its candidates are resolved, so an
	// unreadable candidate source never costs a model call.
	if selecting, serr := r.selectStepOnce(); selecting {
		return true, serr
	}
	// Then the gate door (yaah-0u0v.21): one deterministic assert evaluated per
	// cycle. A gate under `assert` dispatches nothing, so it appears nowhere in
	// the dispatch tally this cycle would otherwise consult, and its decision
	// still gets its own place in the log. A gate under `judge` dispatches through
	// the ordinary start path above and folds its verdict when the attempt
	// completes, so it never reaches this door.
	if gating, gerr := r.gateStepOnce(); gating {
		return true, gerr
	}
	if len(r.outstanding) == 0 {
		// Nothing running and nothing startable: the part of the graph this run
		// can reach has terminated, and anything still pending is stranded
		// behind a need that never terminates — WF004's finding, which the
		// scheduler finalizes as cancelled instead of waiting for.
		return true, r.stop(r.disposition(), r.dispositionReason())
	}
	return r.commitHead(ctx)
}

// Cancel stops the run from the outside: every running attempt is cancelled
// through the door, every node that never ran is cancelled by the close, and
// the run finishes with RunCancelled. Cancel takes no context — teardown is
// unconditional, for the reason stop documents. Call Cancel from the same
// goroutine that drives Advance; it is not a signal to a concurrent loop.
func (r *Run) Cancel(reason string) error {
	if r.finished {
		return nil
	}
	if reason == "" {
		reason = "cancelled"
	}
	return r.stop(RunCancelled, reason)
}

// startReady hands attempts to the door while the cap has room, taking ready
// nodes in the queue's canonical order. It starts at most one attempt per call
// so that a cap saturation, a budget breach, and a completion commit each get
// their own cycle and their own place in the log.
func (r *Run) startReady(ctx context.Context) (bool, error) {
	if !r.slotFree() {
		return false, nil
	}
	path, ok := r.nextStartable()
	if !ok {
		return false, nil
	}
	n := r.byPath[path]
	st := r.state[path]
	number := len(st.Attempts) + 1
	if l := r.cfg.Limits; l.MaxDispatches > 0 && r.dispatches+1 > l.MaxDispatches {
		return true, r.Apply(BudgetExceededEvent{
			Axis:  AxisMaxDispatches,
			Limit: fmt.Sprintf("%d", l.MaxDispatches),
		})
	}
	a := &Attempt{
		Number:     number,
		NodePath:   path,
		DispatchID: dispatchID(path, number),
		Role:       dispatchRole(n),
		Lane:       string(n.Lane),
		StartedAt:  r.rt.Now(),
	}
	if wait := r.backoff[path]; wait > 0 {
		a.Backoff = wait
	}
	// Persist the intent before the door is asked. A crash after this
	// checkpoint but before Runtime.Start leaves the attempt recorded as
	// in-flight, so a resume re-dispatches it under a fresh number instead of
	// re-minting the id the door already saw. This is the write-ahead half of
	// resume idempotency: the record is the authority, and the door is a
	// side effect performed only after the record says it was intended.
	if err := r.Apply(DispatchStartedEvent{Attempt: a}); err != nil {
		return true, err
	}
	if a.Backoff > 0 {
		// The delay is honored through the door, so a fake advances a virtual
		// clock and a test never sleeps. A backoff that fails is a door
		// malfunction on an attempt the record already shows in-flight.
		if err := r.rt.Backoff(ctx, a.Backoff); err != nil {
			return true, r.Apply(AttemptCompletedEvent{
				NodePath:     path,
				DispatchID:   a.DispatchID,
				Attempt:      a.Number,
				RuntimeError: fmt.Sprintf("Runtime.Backoff: %v", err),
			})
		}
	}
	h, err := r.rt.Start(ctx, Dispatch{
		Node:       n,
		Attempt:    a.Number,
		DispatchID: a.DispatchID,
		Scope:      r.snapshot(path, a.Number),
		Timeout:    nodeTimeout(n),
		Deadline:   r.deadline(),
	})
	if err != nil {
		return true, r.Apply(AttemptCompletedEvent{
			NodePath:     path,
			DispatchID:   a.DispatchID,
			Attempt:      a.Number,
			RuntimeError: fmt.Sprintf("Runtime.Start: %v", err),
		})
	}
	a.Handle = h
	r.outstanding = append(r.outstanding, a)
	return true, nil
}

// commitHead blocks until the oldest outstanding attempt can be committed, and
// commits nothing else first. Waiting is bounded by the door: a Block that
// returns without anything becoming completable is reported, not retried,
// because a scheduler that spins on a malfunctioning door turns a bug into an
// outage.
func (r *Run) commitHead(ctx context.Context) (bool, error) {
	for {
		if len(r.outstanding) == 0 {
			return false, nil
		}
		head := r.outstanding[0]
		if committed, err := r.commitIfComplete(head); committed {
			return true, err
		}
		if err := ctx.Err(); err != nil {
			return true, r.stop(RunCancelled, "context ended: "+err.Error())
		}
		if a, timeout, ok := r.timedOut(); ok {
			return true, r.timeoutAttempt(a, timeout)
		}
		// The polls above read Completed, and the real door consumes a wake
		// generation on every stored read (uwgz): an envelope landing between
		// the head check and those polls retires its own wake, and nextDeadline
		// skips the head it completed, so Block would arm on a channel nothing
		// will ever close. Re-sample the head after the last poll and commit it
		// here — the re-sample is load-bearing, and only a head that is still
		// incomplete reaches Block (Robin r1 on PR #633).
		deadline := r.nextDeadline()
		if committed, err := r.commitIfComplete(head); committed {
			return true, err
		}
		if err := r.rt.Block(ctx, deadline); err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return true, r.stop(RunCancelled, "context ended: "+cerr.Error())
			}
			return true, r.abandonHead(head, fmt.Sprintf("Runtime.Block: %v", err))
		}
		// A completion and an elapsed deadline both wake Block with nil; the
		// clock decides which. Re-sample here so a deadline that elapsed during
		// the wait is enforced in this cycle, not a later one.
		if a, timeout, ok := r.timedOut(); ok {
			return true, r.timeoutAttempt(a, timeout)
		}
		if r.anyCompleted() {
			continue
		}
		return true, r.abandonHead(head, "Runtime.Block returned with no completable attempt")
	}
}

// commitIfComplete commits the head when the door holds its envelope. It is
// commitHead's completion-commit path — the top of the commit loop and the
// post-poll re-sample that keeps a wake consumed by a poll from stranding a
// completed head (uwgz); clearOrphanItem (join.go) is the driver's other
// Completed reader besides the polls, committing a decided join's drained
// item directly.
func (r *Run) commitIfComplete(head *Attempt) (bool, error) {
	c, ok := r.rt.Completed(head.Handle)
	if !ok {
		return false, nil
	}
	r.popOutstanding()
	return true, r.Apply(AttemptCompletedEvent{
		NodePath:   head.NodePath,
		DispatchID: head.DispatchID,
		Attempt:    head.Number,
		Completion: c,
	})
}

// abandonHead ends the attempt the run cannot get news about. The node's
// dispatch already counted against the budget, so the tally is not rolled back;
// what is reported is that the door stopped answering. The attempt's work may
// still be running out in the world: the door is asked to stop it, so the late
// envelope of a handle nobody polls anymore cannot wake a later head's Block
// and abort that head too with the same malfunction (yaah-wcem). A door that
// could not stop real work is carried the way the timeout and cancellation
// paths carry it: in the structured CancelErr, on the node.
func (r *Run) abandonHead(a *Attempt, msg string) error {
	r.popOutstanding()
	var cancelErr string
	if err := r.rt.Cancel(a.Handle); err != nil {
		cancelErr = err.Error()
	}
	// The run stopped this attempt through the door, and the recorded
	// attempt says so the way the timeout and cancellation paths do: its
	// envelope, if it ever arrives, is dropped.
	a.Cancelled = true
	return r.Apply(AttemptCompletedEvent{
		NodePath:     a.NodePath,
		DispatchID:   a.DispatchID,
		Attempt:      a.Number,
		RuntimeError: msg,
		CancelErr:    cancelErr,
	})
}

// popOutstanding drops a committed attempt from the driver's queue. A dropped
// attempt is never polled again, so an envelope that arrives after the run
// already cancelled or terminated the node cannot reach Apply out of order:
// the reducer's state is authoritative and the log stays canonical.
func (r *Run) popOutstanding() {
	r.outstanding = r.outstanding[1:]
}

// dropOutstanding removes one node's attempts from the driver's queue. It is how
// a decided join stops polling work it has stopped caring about: an attempt the
// driver commits itself (a drained result) or cancels through the door
// (yaah-0u0v.19) must not be polled again, or the next commitHead cycle would
// submit an envelope for a node that already terminated.
func (r *Run) dropOutstanding(path string) {
	kept := r.outstanding[:0]
	for _, a := range r.outstanding {
		if a.NodePath != path {
			kept = append(kept, a)
		}
	}
	r.outstanding = kept
}

func (r *Run) anyCompleted() bool {
	for _, a := range r.outstanding {
		if _, ok := r.rt.Completed(a.Handle); ok {
			return true
		}
	}
	return false
}

// stop cancels what is in flight through the door and closes the run. Order
// matters and is fixed: dispatch order for the cancels, canonical path order
// for everything the close has to terminate, so one graph yields one sequence.
// It takes no context by design: teardown is unconditional, and a caller whose
// context already ended still owes every open attempt its Cancel call —
// abandoning teardown halfway would orphan real dispatches. The abort-time
// dispositions keep the same order discipline: after the cancels, so nothing
// is settled while its producer is still in flight, and before the close, so
// the close's reason reports exactly what the policy left open.
func (r *Run) stop(status RunStatus, reason string) error {
	// The run is on its way out from here on: cancelling an item is not an
	// outcome its fan-out may fold into a success.
	r.closing = true
	for _, a := range append([]*Attempt(nil), r.outstanding...) {
		var cancelErr string
		if err := r.rt.Cancel(a.Handle); err != nil {
			cancelErr = err.Error()
		}
		if err := r.Apply(NodeCancelledEvent{
			NodePath:   a.NodePath,
			DispatchID: a.DispatchID,
			Reason:     ReasonCancelledByRun + ": " + reason,
			CancelErr:  cancelErr,
		}); err != nil {
			return err
		}
	}
	r.outstanding = nil
	if err := r.disposeOnAbort(status); err != nil {
		return err
	}
	return r.Apply(RunFinishedEvent{Status: status, Reason: reason})
}

// slotFree reports whether the concurrency ceiling has room. An undeclared
// ceiling is unbounded, and an in-flight count held by the reducer is the only
// number consulted — the driver cannot start a second attempt than the cap
// allows, and the reducer refuses one if it ever tried.
func (r *Run) slotFree() bool {
	cap := r.cfg.Limits.MaxConcurrentDispatches
	if cap <= 0 {
		return true
	}
	return r.inFlight < cap
}

// nextStartable returns the first ready node the kind switch dispatches AND
// whose fan-out has room under its own max_parallel. The ready queue is kept
// sorted by node path, so this is canonical rather than insertion-ordered: two
// runs of the same graph with the needs declared in a different order still
// start the same node first, and an item throttled by its fan-out's nested cap
// is skipped for the next startable node rather than blocking the run.
func (r *Run) nextStartable() (string, bool) {
	for _, p := range r.queue.ready {
		if !dispatched(r.byPath[p]) {
			continue
		}
		if !r.inst.itemSlotFree(p, r.byPath) {
			continue
		}
		// A branch arm is startable only once the branch that names it has
		// decided: the routing decision cannot be overtaken by the ready queue's
		// path order, which would otherwise start an arm named early in the
		// document before its branch ran at all.
		if _, undecided := r.inst.armRouting(p, r.state); undecided {
			continue
		}
		// A select that dispatches its judge is startable only once its candidate
		// set is resolved: the verdict names one of the candidates, so dispatching
		// a judge against an unresolved set would pay a model to choose among
		// nothing (yaah-0u0v.20).
		if selectDispatchesJudge(r.byPath[p]) && !r.state[p].selectCandidatesResolved() {
			continue
		}
		return p, true
	}
	return "", false
}

// breach reports the exhausted budget axis, if any, in a fixed order: the
// dispatch ceiling first, then the wall clock. A run that trips two axes in the
// same cycle therefore names the same one every time.
func (r *Run) breach() (string, string, bool) {
	l := r.cfg.Limits
	if l.MaxDispatches > 0 && r.dispatches >= l.MaxDispatches {
		return AxisMaxDispatches, fmt.Sprintf("%d", l.MaxDispatches), true
	}
	if l.MaxWallClock > 0 && !r.startedAt.IsZero() {
		if elapsed := r.rt.Now().Sub(r.startedAt); elapsed >= l.MaxWallClock {
			return AxisMaxWallClock, l.MaxWallClock.String(), true
		}
	}
	return "", "", false
}

// deadline converts the wall-clock ceiling into the instant the lane should
// stop at, for the adapter to enforce in flight. The scheduler has no timers, so
// it samples the clock at event boundaries (breach, timedOut) and hands the
// deadline to the component that can act on it mid-dispatch.
func (r *Run) deadline() time.Time {
	l := r.cfg.Limits
	if l.MaxWallClock <= 0 || r.startedAt.IsZero() {
		return time.Time{}
	}
	return r.startedAt.Add(l.MaxWallClock)
}

// timedOut reports the first outstanding attempt whose node's declared
// timeout_seconds has elapsed, in dispatch order, and the bound it breached.
//
// It is the per-node half of the clock discipline `breach` documents: the
// scheduler arms no timers, so a deadline is only ever SAMPLED, here in the
// commit loop — before the run waits on the door, and only once the head's own
// completion has been ruled out. That order is the rule: an envelope the door has
// already reported is the fact, and the deadline decides only what the door has
// not answered. A stalled head is therefore ended at the first boundary that
// reads the clock, and every door wake re-samples it.
//
// An attempt whose node declared no timeout has no deadline and never appears
// here, and backoff — honored before Start — is not part of the window, because
// the window starts at the attempt's own start. A retry therefore gets a fresh
// window: nothing carries over from the attempt that timed out.
//
// Dispatch order decides when two attempts are past their deadlines at once, so
// one graph yields one sequence: they time out in the order they started. The
// per-node bound is independent of the run's wall clock — a node timeout stops
// one attempt and leaves the node its retries, where a wall-clock breach stops
// the whole run.
func (r *Run) timedOut() (*Attempt, time.Duration, bool) {
	now := r.rt.Now()
	for _, a := range r.outstanding {
		if a.StartedAt.IsZero() {
			continue
		}
		timeout := nodeTimeout(r.byPath[a.NodePath])
		if timeout <= 0 {
			continue
		}
		// A completion the door already reported is a fact, not a stall: the
		// attempt is only waiting for its dispatch-order turn, so its deadline
		// must not discard the result.
		if _, done := r.rt.Completed(a.Handle); done {
			continue
		}
		// Backoff is waited out before the door is asked, so the window starts
		// after it: a retry's clock must not include its own backoff.
		if now.Sub(a.StartedAt.Add(a.Backoff)) >= timeout {
			return a, timeout, true
		}
	}
	return nil, 0, false
}

// nextDeadline returns the earliest node deadline among in-flight attempts
// that declare a timeout and have not already reported a completion. It is the
// bound commitHead passes to Block, so a door that never wakes is still
// returned to the scheduler at the moment a timeout must be sampled. Zero means
// no in-flight attempt has a deadline and Block waits on the door alone.
func (r *Run) nextDeadline() time.Time {
	var earliest time.Time
	for _, a := range r.outstanding {
		if a.StartedAt.IsZero() {
			continue
		}
		timeout := nodeTimeout(r.byPath[a.NodePath])
		if timeout <= 0 {
			continue
		}
		if _, done := r.rt.Completed(a.Handle); done {
			continue
		}
		dl := a.StartedAt.Add(a.Backoff).Add(timeout)
		if earliest.IsZero() || dl.Before(earliest) {
			earliest = dl
		}
	}
	return earliest
}

// timeoutAttempt enforces one node timeout. The order is fixed and is stop()'s,
// narrowed to one attempt: the attempt leaves the driver's queue first, so a
// cancelled attempt is never polled again and its late envelope can never be
// committed; then the door is asked to stop the work in the world; then the
// reducer folds the conclusion. A door that cannot stop the attempt does not
// change the outcome — the node is timed out either way — it is recorded so an
// attempt that may still be running is visible.
func (r *Run) timeoutAttempt(a *Attempt, timeout time.Duration) error {
	r.dropOutstanding(a.NodePath)
	var cancelErr string
	if err := r.rt.Cancel(a.Handle); err != nil {
		cancelErr = err.Error()
	}
	window := a.StartedAt.Add(a.Backoff)
	return r.Apply(AttemptTimedOutEvent{
		NodePath:   a.NodePath,
		DispatchID: a.DispatchID,
		Attempt:    a.Number,
		Timeout:    timeout,
		Elapsed:    r.rt.Now().Sub(window),
		Deadline:   window.Add(timeout),
		CancelErr:  cancelErr,
	})
}

// disposition computes the run's status once nothing is left to schedule. The
// scan is over canonical node order so the answer, and the reason naming it,
// never depend on map order. Fan-out items are scanned too: an item that ended
// failed under on_item_failure: continue is the same fact as a node that ended
// failed under on_failure: continue — work was lost and the run drains with the
// loss stated rather than reporting success over it.
func (r *Run) disposition() RunStatus {
	if r.stopping {
		return r.status
	}
	for _, p := range r.inst.allPaths(r.paths) {
		// An item of a decided join is not a run-level fact: the container answered
		// for the join, and whether this item delivered is recorded on its own item
		// record (yaah-0u0v.19). Without this, a failed item under join: any — the
		// normal shape of "try three, take the first that works" — would report the
		// whole run failed.
		if r.state[p].State == StateFailed && !r.join.inJoinResidue(joinViewOf(r), p) {
			return RunFailed
		}
	}
	for _, p := range r.inst.allPaths(r.paths) {
		if r.state[p].State == StateCancelled && !r.join.inJoinResidue(joinViewOf(r), p) {
			return RunCancelled
		}
	}
	return RunSucceeded
}

func (r *Run) dispositionReason() string {
	if r.stopping {
		return r.reason
	}
	for _, p := range r.inst.allPaths(r.paths) {
		if r.state[p].State == StateFailed {
			return r.exposedFailureReason(p)
		}
	}
	if stranded := r.unresolved(); stranded > 0 {
		return fmt.Sprintf("%d node(s) never became ready", stranded)
	}
	return "all nodes terminated"
}

// exposedFailureReason states why one failed node is a run-level failure rather
// than an abort. The two cases are different declarations, and the reason says
// which one was made.
func (r *Run) exposedFailureReason(path string) string {
	if inst := r.inst.instances[path]; inst != nil {
		return path + ": fan-out item failed under on_item_failure: " + itemFailureString(r.byPath[inst.owner]) +
			" — " + r.state[path].Reason
	}
	return path + ": on_failure: continue exposed the failure — " + r.state[path].Reason
}

// unresolved counts nodes that never reached a terminal state.
func (r *Run) unresolved() int {
	var n int
	for _, p := range r.inst.allPaths(r.paths) {
		if !r.state[p].State.Terminal() {
			n++
		}
	}
	return n
}

// snapshot builds the immutable run-state view one attempt is dispatched
// against. It reads the reducer and mutates nothing.
func (r *Run) snapshot(path string, attempt int) ir.Scope {
	s := &ScopeSnapshot{
		runID:   r.runID,
		attempt: attempt,
		params:  r.params,
		outputs: map[string]any{},
		collect: map[string]any{},
		ids:     map[string]string{},
	}
	for _, p := range r.inst.allPaths(r.paths) {
		st := r.state[p]
		n := r.byPath[p]
		if n == nil || st.State != StateSucceeded {
			continue
		}
		// The recorded value is the node's own typed value, not only its text:
		// a proposal-lane delegate answers for `steps.<id>.output.proposal_id`,
		// a structured Report for `steps.<id>.output.<field>`, a settle for
		// `steps.<id>.output.settled`, and a fan-out for its collected items.
		// Run.stepValue is the one place those readings are decided, so a
		// template and a settlement handle can never disagree about what the
		// same step produced.
		s.outputs[p] = r.stepValue(n, st)
		// Only a top-level step id is reachable by `steps.<id>`: an instance's
		// id is body-local, so two items can share one and only the item's own
		// scope may resolve it (locals, below).
		if n.ID != "" && r.inst.instances[p] == nil {
			s.ids[n.ID] = p
		}
		// A closed container's collect is part of the state a later node
		// renders against: fan-outs and loops both accumulate one, and a
		// template reading `{{ steps.<loop>.collect }}` must see the same
		// list a settle selector does (found by the bench spec corpus;
		// yaah-0u0v.27).
		if (n.Kind == ir.KindFanout || n.Kind == ir.KindLoop) && n.Collect != "" {
			s.collect[p] = st.Collect
		}
	}
	if inst := r.inst.instances[path]; inst != nil {
		s.locals = inst.locals
		s.items = r.itemBindings(path)
	}
	return s
}

func dispatchID(path string, attempt int) string {
	return fmt.Sprintf("%s#%d", path, attempt)
}

// settleStepOnce drives one settlement cycle: the driver finds the first
// ready settle node, calls the door (or reports the plan it resolved from run
// state), and submits the resulting event. It mutates nothing itself, which is
// why a scripted fake and the real dispatch lane produce the same sequence.
//
// A cycle that reports no progress is a node still waiting on a producer that
// has not terminated: the run then falls through to whatever else it can do,
// and a node whose producer never terminates is terminated by the close as
// cancelled rather than settled against an input that does not exist.
func (r *Run) settleStepOnce(ctx context.Context) (bool, error) {
	path, ok := r.nextSettlePath()
	if !ok {
		return false, nil
	}
	return r.settleStep(ctx, path)
}
