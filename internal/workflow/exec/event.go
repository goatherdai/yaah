package exec

import (
	"fmt"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/workflow/ir"
)

// EventKind names one lifecycle fact. The vocabulary is fixed: a scheduler
// that needs a new word has found a new state, and states are the contract
// the trace surface, the persistence bead, and the CLI read.
type EventKind string

// Event kinds.
const (
	EventRunStarted EventKind = "run_started"
	// EventRunResumed records that a process picked a run up from its durable
	// checkpoint (yaah-0u0v.16). It is an ordinary input event — folded by the
	// reducer and persisted like every other fact — because the run id, the
	// status, and the log are all the run's own, and a resume that wrote them
	// out of band would be a second state owner.
	EventRunResumed       EventKind = "run_resumed"
	EventNodeReady        EventKind = "node_ready"
	EventDispatchStarted  EventKind = "dispatch_started"
	EventAttemptCompleted EventKind = "attempt_completed"
	EventRetryScheduled   EventKind = "retry_scheduled"
	EventNodeSucceeded    EventKind = "node_succeeded"
	EventNodeFailed       EventKind = "node_failed"
	EventNodeSkipped      EventKind = "node_skipped"
	EventNodeCancelled    EventKind = "node_cancelled"
	EventBudgetExceeded   EventKind = "budget_exceeded"
	EventRunFinished      EventKind = "run_finished"
	// EventAttemptTimedOut records a timeout the RUN concluded: an attempt was
	// still in flight when its node's declared timeout_seconds elapsed, so the
	// run cancelled it through the door and folded the failure itself. It is a
	// report from the driver — which samples the run clock at cycle boundaries
	// and arms no timers — and NOT a door envelope: an attempt_completed is the
	// envelope's assertion, and a timeout with no envelope is the scheduler's own
	// conclusion about the clock.
	EventAttemptTimedOut EventKind = "attempt_timed_out"
	// EventSettlementPlanned reports the handle set one settle node resolved
	// from recorded run state; EventProposalSettled reports one disposition the
	// door's settlement path returned. Both are inputs: the driver reads the
	// graph's own facts and the world's own answers, and the reducer decides
	// what either means for the node and the run.
	EventSettlementPlanned EventKind = "settlement_planned"
	// EventSettlementAsked records that the run is about to ask the door for one
	// disposition (yaah-0u0v.16). It is the settlement write-ahead record: the
	// reducer commits it — and the store persists it — BEFORE the door is
	// called, so a run resumed after a crash can tell "asked, outcome unknown"
	// from "never asked". It carries no outcome and changes no disposition.
	EventSettlementAsked EventKind = "settlement_asked"
	EventProposalSettled EventKind = "proposal_settled"
	// EventAbortAsked and EventAbortSettled are the abort-time disposition
	// pass's half of the settlement discipline (yaah-0u0v.24). The run asks
	// through the SAME door — Runtime.Settle with release or discard — for
	// every proposal it has not disposed of when it ends without succeeding,
	// and the two events mirror settlement_asked / proposal_settled without
	// owning a node: the pass's subject is the run as a whole. The asked
	// record is permanent in one respect a settle node's is not: a proposal
	// the run asked for once is never asked for again, whatever became of
	// the first answer.
	EventAbortAsked   EventKind = "abort_asked"
	EventAbortSettled EventKind = "abort_settled"
	// EventFanoutExpanded reports the item list one fan-out node resolved from
	// its declared `over` source (yaah-0u0v.14). It is the fan-out's answer to
	// the same question a settlement plan answers — what work does this node own
	// — and like the plan it is an input: the reducer instantiates the item
	// instances, and owns everything that follows.
	EventFanoutExpanded EventKind = "fanout_expanded"
	// EventLoopIterationStarted asks the reducer to instantiate one loop
	// iteration's body (yaah-0u0v.15); EventLoopCompleted reports what ended the
	// loop — its declared terminator, its declared bound, or a terminator the run
	// could not evaluate. Both are inputs: the driver decides WHEN, the reducer
	// decides what it means, and the instances a loop creates are ordinary nodes
	// from there on.
	EventLoopIterationStarted EventKind = "loop_iteration_started"
	EventLoopCompleted        EventKind = "loop_completed"
	// EventBranchRouted reports the arm a branch's selector resolved to
	// (yaah-0u0v.15). It is the branch's whole decision as an input, so the
	// reducer applies it — record the arm, skip the rest — inside Apply.
	EventBranchRouted EventKind = "branch_routed"
	// EventAggregateInputs reports the values an aggregate's inputs resolved to
	// (yaah-0u0v.15). A deterministic strategy combines them in the reducer; a
	// summarize instantiates its body.
	EventAggregateInputs EventKind = "aggregate_inputs"
	// EventSelectResolved reports the candidate set one select node resolved from
	// its `candidates` selector (yaah-0u0v.20). It is the selection's answer to the
	// same question a fan-out expansion answers — what work does this node choose
	// among — and like the expansion it is an input: the reducer reads every
	// candidate into its ledger and decides what that means for the node.
	EventSelectResolved EventKind = "select_resolved"
	// EventSelectChosen reports the decision itself: which candidate won, by which
	// policy (yaah-0u0v.20). Only the reducer emits it — a deterministic policy
	// derives it from the candidate ledger, and a judge policy derives it from the
	// verdict its attempt delivered — so the decision lands in the log once, in the
	// one place a selection becomes a node's outcome.
	EventSelectChosen EventKind = "select_chosen"
	// EventGateEvaluated reports one gate's decision (yaah-0u0v.21): the
	// disposition a registry assert reached, or the verdict a judge delegate
	// delivered. It is the gate's whole condition as an input — the driver reports
	// what the check said, or the reducer reports what the judge's attempt said —
	// so the reducer applies it: record the value, route to the arm the gate
	// selected, skip the other, or end the node failed so the author's on_failure
	// disposition raises the failure. One event, both halves: a gate has one
	// decision and one place it becomes state.
	EventGateEvaluated EventKind = "gate_evaluated"
)

// derived reports whether only the reducer may emit a kind. The split is the
// reason Apply can be the sole mutator: the driver reports what the world did
// (a completion, a cancel, a budget breach), and the reducer decides what that
// means for the graph.
func (k EventKind) derived() bool {
	switch k {
	case EventNodeReady, EventRetryScheduled, EventNodeSucceeded, EventNodeFailed, EventNodeSkipped, EventSelectChosen:
		return true
	}
	return false
}

// orDash renders an optional log field: empty becomes "-" so event lines
// never show bare "model=" noise while column positions stay grep-stable.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Event is one fact about a run. The marker method seals the interface: a
// caller outside this package cannot invent an event kind the reducer has
// never heard of, which is what makes the exhaustive switch in Apply total.
type Event interface {
	Kind() EventKind
	target() string
}

// ProgressEvent is the live-progress projection of one committed external
// event (workflow-in-session Scope B). It carries only what a view renders:
// which node, what happened to it, and, for terminal facts, why. A finished
// run carries its disposition too, because a run-level failure need not be any
// node's failure — and it can arrive with no reason to render. Run-level facts
// (run_started, budget_exceeded, run_finished) carry an empty NodePath.
//
// It is deliberately narrower than Event: the scheduler's full vocabulary
// includes settlement, fanout, loop, branch, aggregate, select, and gate
// mechanics that a progress view does not render. projectProgress is the
// single place that reduces an event to that view's vocabulary, so the
// projection cannot drift from the events it is derived from.
type ProgressEvent struct {
	// Kind is the EventKind of the event this projection came from.
	Kind EventKind
	// RunID identifies the run that emitted the fact. It is filled by emitProgress
	// rather than projectProgress because the run id can be minted at start.
	RunID string
	// NodePath is the node the fact is about; empty for run-level facts.
	NodePath string
	// NodeID, NodeKind, ScopeID, and Lane are the immutable identity facts a
	// host-side observer needs to attribute a node span. They are filled by
	// emitProgress from the graph and instance ledger, never by the reducer's
	// event fixtures.
	NodeID   string
	NodeKind string
	ScopeID  string
	Lane     string
	// Attempt is the 1-based attempt ordinal for dispatch_started; zero
	// otherwise.
	Attempt int
	// DispatchID names the attempt whose start was projected, when any.
	DispatchID string
	// Reason is the terminal fact's cause (node_failed, node_skipped,
	// node_cancelled, run_finished); empty otherwise.
	Reason string
	// RunStatus is the finished run's disposition (RunStatus vocabulary:
	// succeeded, failed, aborted, cancelled, budget_exceeded) on run_finished;
	// empty otherwise. A view needs it because the run-level linearity guard
	// and the abort residue fail a run whose nodes all ended cleanly, and the
	// projection is what carries that fact out of the scheduler.
	RunStatus RunStatus
}

// projectProgress reduces one committed event to a ProgressEvent.
func projectProgress(ev Event) ProgressEvent {
	p := ProgressEvent{Kind: ev.Kind(), NodePath: ev.target()}
	switch e := ev.(type) {
	case DispatchStartedEvent:
		if e.Attempt != nil {
			p.Attempt = e.Attempt.Number
			p.DispatchID = e.Attempt.DispatchID
		}
	case NodeFailedEvent:
		p.Reason = e.Reason
	case NodeSkippedEvent:
		p.Reason = e.Reason
	case NodeCancelledEvent:
		p.Reason = e.Reason
	case RunFinishedEvent:
		p.Reason = e.Reason
		p.RunStatus = e.Status
	}
	return p
}

// RunStartedEvent opens a run. The reducer takes the run clock here, so
// elapsed time and the event log start from the same instant.
type RunStartedEvent struct{ RunID string }

func (RunStartedEvent) Kind() EventKind  { return EventRunStarted }
func (e RunStartedEvent) target() string { return "" }

// NodeReadyEvent records that a node passed its join-all test and is in the
// ready queue. It is derived: readiness is a consequence of a need
// terminating, never an assertion from outside.
type NodeReadyEvent struct{ NodePath string }

func (NodeReadyEvent) Kind() EventKind  { return EventNodeReady }
func (e NodeReadyEvent) target() string { return e.NodePath }

// DispatchStartedEvent records that the run handed one attempt to the
// Runtime door and the door accepted it. The driver mints the attempt before
// calling Start, because the attempt's dispatch id is part of the request; the
// state transition still happens here.
type DispatchStartedEvent struct{ Attempt *Attempt }

func (DispatchStartedEvent) Kind() EventKind { return EventDispatchStarted }
func (e DispatchStartedEvent) target() string {
	if e.Attempt == nil {
		return ""
	}
	return e.Attempt.NodePath
}

// AttemptCompletedEvent carries one completion envelope back from the door.
// It is the only way a run learns that an attempt's work ended, and the only
// place failure semantics are decided.
type AttemptCompletedEvent struct {
	NodePath   string
	DispatchID string
	Attempt    int
	Completion Completion
	// RuntimeError reports that the door itself malfunctioned — Start failed,
	// or a completion arrived that the reducer cannot act on. There is no
	// envelope behind it, so it asserts nothing about retryability and is
	// terminal.
	RuntimeError string
	// CancelErr records a Runtime.Cancel door error from the abandon path
	// (yaah-wcem): the run could not get news about the attempt and asked the
	// door to stop it. An attempt it could not stop may still be running in
	// the world, which the node's state carries the same way the timeout and
	// cancellation paths do.
	CancelErr string
}

func (AttemptCompletedEvent) Kind() EventKind  { return EventAttemptCompleted }
func (e AttemptCompletedEvent) target() string { return e.NodePath }

// AttemptTimedOutEvent records one node timeout the scheduler enforced. The
// driver reports it from its cycle boundary (see Run.timedOut): the deadline is
// a fact of the attempt's start plus the node's declared bound, and the boundary
// is where the run reads it — never a timer.
//
// The reducer folds it as a retryable timeout failure, which is the same
// envelope shape a lane-reported timeout carries (status=error,
// stop_reason=timeout, recovery.retryable=true), so retry accounting, the
// node's failure reason, and the trace cannot tell which side of the door
// enforced the deadline. The log line is the one place the two are
// distinguishable, and it says so with its own kind.
type AttemptTimedOutEvent struct {
	NodePath   string
	DispatchID string
	Attempt    int
	// Timeout is the node's declared bound and Elapsed the span the attempt had
	// been in flight when the boundary sampled the clock. Both are evidence, and
	// both are rendered: they are durations, so the log line stays free of
	// timestamps.
	Timeout time.Duration
	Elapsed time.Duration
	// Deadline is the instant the attempt had to stop at — its start plus
	// Timeout — carried so a consumer can state the deadline without
	// recomputing it. It is evidence for the trace and the views, never a log
	// field: an absolute instant would put a clock reading in the log.
	Deadline time.Time
	// CancelErr records a Runtime.Cancel door error. The run's state does not
	// wait for the world to agree, but an attempt it could not stop is worth
	// stating.
	CancelErr string
}

func (AttemptTimedOutEvent) Kind() EventKind  { return EventAttemptTimedOut }
func (e AttemptTimedOutEvent) target() string { return e.NodePath }

// RetryScheduledEvent records that a retryable failure will be retried, and
// how long the run must wait first. The delay is honored through the door
// (Runtime.Backoff), so a test's virtual clock moves without any goroutine
// sleeping.
type RetryScheduledEvent struct {
	NodePath string
	Attempt  int
	Backoff  time.Duration
}

func (RetryScheduledEvent) Kind() EventKind  { return EventRetryScheduled }
func (e RetryScheduledEvent) target() string { return e.NodePath }

// NodeSucceededEvent closes a node that completed its work. Outputs names the
// output bindings the reducer recorded for it — the delegate report or the
// emitted value — so the event log says which node produced what without
// quoting any of the values themselves.
type NodeSucceededEvent struct {
	NodePath string
	Outputs  []string
}

func (NodeSucceededEvent) Kind() EventKind  { return EventNodeSucceeded }
func (e NodeSucceededEvent) target() string { return e.NodePath }

// NodeFailedEvent closes a node whose failure is final for this run: retries
// were exhausted, the envelope asserted no retry, or the kind or the door
// refused the work. Reason always names the cause.
type NodeFailedEvent struct {
	NodePath  string
	Reason    string
	Retryable bool
}

func (NodeFailedEvent) Kind() EventKind  { return EventNodeFailed }
func (e NodeFailedEvent) target() string { return e.NodePath }

// NodeSkippedEvent closes a node that was not run: its own on_failure: skip
// absorbed a failure, a need of it was skipped, or its guard did not pass.
type NodeSkippedEvent struct {
	NodePath string
	Reason   string
}

func (NodeSkippedEvent) Kind() EventKind  { return EventNodeSkipped }
func (e NodeSkippedEvent) target() string { return e.NodePath }

// NodeCancelledEvent closes a running, ready, or pending node because the run
// stopped. CancelErr carries a Runtime.Cancel door error when the attempt may
// still be running in the world; the state transition is the run's own
// decision either way.
type NodeCancelledEvent struct {
	NodePath   string
	DispatchID string
	Reason     string
	CancelErr  string
}

func (NodeCancelledEvent) Kind() EventKind  { return EventNodeCancelled }
func (e NodeCancelledEvent) target() string { return e.NodePath }

// SettlementPlannedEvent reports the proposal handles a settle node resolved
// from recorded run state, before any settlement is asked for. Refusal
// carries a reason the reducer turns into the node's terminal state — a
// handle set this bead cannot resolve, or a proposal another node already
// disposed of — so even a refusal changes state only inside Apply.
type SettlementPlannedEvent struct {
	NodePath string
	Refs     []ProposalRef
	Action   ir.SettleAction
	Policy   ir.SettlePolicy
	Order    ir.SettleOrder
	// OnConflict and Empty are the node's declared dispositions, carried so
	// the reducer's decisions read one event and not the graph behind it.
	OnConflict ir.ConflictPolicy
	Empty      ir.EmptyPolicy
	Refusal    string
}

func (SettlementPlannedEvent) Kind() EventKind  { return EventSettlementPlanned }
func (e SettlementPlannedEvent) target() string { return e.NodePath }

// SettlementAskedEvent records the disposition the run is about to ask the door
// for. The driver emits it immediately before Runtime.Settle, and the reducer
// commits it so the checkpoint states the intent durably before the world effect
// can happen (yaah-0u0v.16). Action is the door's verb, carried for the log line
// and for the reason a resumed run states when it refuses to ask twice.
type SettlementAskedEvent struct {
	NodePath   string
	ProposalID string
	Action     string
}

func (SettlementAskedEvent) Kind() EventKind  { return EventSettlementAsked }
func (e SettlementAskedEvent) target() string { return e.NodePath }

// ProposalSettledEvent carries one settlement's outcome back from the door.
// DoorError reports that the door itself malfunctioned: there is no
// settlement envelope behind it, the proposal keeps whatever state it had, and
// the node ends failed rather than retrying a world effect that may already
// have landed.
type ProposalSettledEvent struct {
	NodePath  string
	Settled   Settled
	DoorError string
	// Refused marks a settlement the scheduler declined to ask for at all —
	// an action outside the four settlement verbs — as distinct from one the
	// door attempted and could not complete.
	Refused string
}

func (ProposalSettledEvent) Kind() EventKind  { return EventProposalSettled }
func (e ProposalSettledEvent) target() string { return e.NodePath }

// AbortAskedEvent records the abort-time disposition the run is about to ask
// the door for, in settlement_asked's write-ahead shape (yaah-0u0v.24): the
// reducer commits it — and the store persists it — BEFORE the door is called.
// Action carries the door's verb for the log line. The ask it records is
// permanent for the proposal it names: the door's one-disposition invariant is
// what a resumed run leans on refusing to ask a second time.
type AbortAskedEvent struct {
	ProposalID string
	Action     string
}

func (AbortAskedEvent) Kind() EventKind  { return EventAbortAsked }
func (e AbortAskedEvent) target() string { return e.ProposalID }

// AbortSettledEvent carries one abort-time disposition's outcome back from
// the door. DoorError reports that the door itself malfunctioned: there is
// no settlement envelope behind it, the proposal keeps whatever state it
// had, and the run's close is the report of what that left open.
type AbortSettledEvent struct {
	Settled   Settled
	DoorError string
}

func (AbortSettledEvent) Kind() EventKind  { return EventAbortSettled }
func (e AbortSettledEvent) target() string { return e.Settled.ProposalID }

// FanoutExpandedEvent reports the items a fan-out node resolved from its
// declared `over` source. The reducer instantiates one body instance per item
// and owns what follows: which instance may start, the fan-out's nested
// max_parallel, the join, and the collected value. Refusal carries a reason the
// reducer turns into the node's terminal state — an `over` source this run
// cannot read, or a body with nothing to run — so even a refusal changes state
// only inside Apply.
type FanoutExpandedEvent struct {
	NodePath string
	// Items are the resolved `over` elements in input order. The reducer mints
	// one item per element, in this order, and the collected value is assembled
	// in the same order however the dispatches interleave.
	Items   []any
	Refusal string
}

func (FanoutExpandedEvent) Kind() EventKind  { return EventFanoutExpanded }
func (e FanoutExpandedEvent) target() string { return e.NodePath }

// LoopIterationStartedEvent asks the reducer to instantiate one loop iteration.
// Iteration is the 0-based index the reducer must find next in its own ledger: a
// driver asking for any other index is a bug in this package, not a declaration an
// author can fix.
type LoopIterationStartedEvent struct {
	NodePath  string
	Iteration int
}

func (LoopIterationStartedEvent) Kind() EventKind  { return EventLoopIterationStarted }
func (e LoopIterationStartedEvent) target() string { return e.NodePath }

// LoopCompletedEvent reports what ended a loop. Terminated names the declaration
// that fired — until, or the bound — and Exhausted marks the one case that is not
// a success when a terminator WAS declared: the bound reached without the
// condition ever matching. Refusal carries a terminator the run could not
// evaluate, which the reducer turns into the node's terminal state.
type LoopCompletedEvent struct {
	NodePath string
	// Iterations is how many iterations ran, for the log line: the reducer's own
	// ledger is the authority, and the driver states what it read.
	Iterations int
	Terminated string
	Exhausted  bool
	Refusal    string
}

func (LoopCompletedEvent) Kind() EventKind  { return EventLoopCompleted }
func (e LoopCompletedEvent) target() string { return e.NodePath }

// BranchRoutedEvent reports a branch's decision: the step id of the arm the
// resolved value selected, empty when no case matched and no default was declared,
// and Refusal for a value the run could not route on. Value is the resolved value
// rendered as one log field, so the log line says what was matched as well as what
// was chosen.
type BranchRoutedEvent struct {
	NodePath string
	Value    string
	Selected string
	Refusal  string
}

func (BranchRoutedEvent) Kind() EventKind  { return EventBranchRouted }
func (e BranchRoutedEvent) target() string { return e.NodePath }

// AggregateInputsEvent carries the values one aggregate's inputs resolved to, in
// declaration order. Refusal carries an input the run could not read, which the
// reducer turns into the aggregate's terminal state rather than combining a
// shorter list than the author declared.
type AggregateInputsEvent struct {
	NodePath string
	Inputs   []any
	Refusal  string
}

func (AggregateInputsEvent) Kind() EventKind  { return EventAggregateInputs }
func (e AggregateInputsEvent) target() string { return e.NodePath }

// SelectResolvedEvent carries the candidate values one select node's
// `candidates` selector resolved, in resolved order. Refusal carries a set this
// run could not read or that resolved to nothing, which the reducer turns into
// the node's terminal state rather than deciding over a shorter list than the
// author declared.
type SelectResolvedEvent struct {
	NodePath   string
	Candidates []any
	Refusal    string
}

func (SelectResolvedEvent) Kind() EventKind  { return EventSelectResolved }
func (e SelectResolvedEvent) target() string { return e.NodePath }

// SelectChosenEvent carries one selection's decision: the winning candidate's
// index in the node's resolved candidate ledger, its ref, and the policy that
// decided. Reason quotes what the judge said, when a judge decided.
type SelectChosenEvent struct {
	NodePath string
	Policy   ir.SelectPolicy
	Chosen   int
	Ref      string
	Reason   string
}

func (SelectChosenEvent) Kind() EventKind  { return EventSelectChosen }
func (e SelectChosenEvent) target() string { return e.NodePath }

// GateEvaluatedEvent carries one gate's decision. Pass, Escalate, and Reason are
// what the check or the judge said; Assert and Verdict record WHICH half decided
// and what it delivered, so a trace can quote the decision and not only its
// outcome. Refusal carries a subject this run could not read, which the reducer
// turns into the node's terminal state instead of evaluating a check against a
// value that does not exist.
type GateEvaluatedEvent struct {
	NodePath string
	// Assert is the registry check that decided, empty under a judge.
	Assert string
	// Value is the subject the check read, rendered as one log field.
	Value string
	// Verdict is the judge's delivered verdict body, empty under an assert.
	Verdict string
	// Pass is the check's or the verdict's answer; Escalate marks a judge that
	// declined to decide, which is terminal whatever on_fail says.
	Pass     bool
	Escalate bool
	Reason   string
	Refusal  string
}

func (GateEvaluatedEvent) Kind() EventKind  { return EventGateEvaluated }
func (e GateEvaluatedEvent) target() string { return e.NodePath }

// BudgetExceededEvent records that a declared ceiling was reached. Axis and
// Limit are the same strings Limits documents, so a reader never has to map
// an enum to find out what ran out.
type BudgetExceededEvent struct {
	Axis  string
	Limit string
}

func (BudgetExceededEvent) Kind() EventKind { return EventBudgetExceeded }
func (BudgetExceededEvent) target() string  { return "" }

// RunFinishedEvent closes the run. The reducer derives the cancellation of
// every node that never terminated before recording the line, so run_finished
// is always the last event and the log never claims a finished run with live
// nodes in it.
type RunFinishedEvent struct {
	Status RunStatus
	Reason string
}

func (RunFinishedEvent) Kind() EventKind { return EventRunFinished }
func (RunFinishedEvent) target() string  { return "" }

// describe renders one event as its canonical log line: a monotonic sequence
// number, the kind, and the facts. The log is the byte-identical artifact the
// determinism test compares and the shape trace records (yaah-0u0v.17) are
// built from, so the rendering is a fixed switch, not reflection, and it never
// embeds a map iteration or a timestamp.
func describe(seq int, ev Event) string {
	return fmt.Sprintf("%04d %s %s", seq, ev.Kind(), detail(ev))
}

func detail(ev Event) string {
	switch e := ev.(type) {
	case RunStartedEvent:
		return "run=" + e.RunID
	case RunResumedEvent:
		return fmt.Sprintf("run=%s nodes=%d instances=%d", e.RunID, e.Nodes, e.Instances)
	case NodeReadyEvent:
		return e.NodePath
	case DispatchStartedEvent:
		a := e.Attempt
		if a == nil {
			return "nil attempt"
		}
		return fmt.Sprintf("%s role=%s lane=%s attempt=%d backoff=%s",
			a.DispatchID, a.Role, a.Lane, a.Number, a.Backoff)
	case AttemptCompletedEvent:
		c := e.Completion
		out := fmt.Sprintf("%s attempt=%d status=%s stop_reason=%s duration_ms=%d model=%s world=%s retry_asserted=%t retryable=%t",
			e.DispatchID, e.Attempt, orDash(c.Status), orDash(c.StopReason), c.DurationMs, orDash(c.Model), orDash(c.World), c.Recovery != nil, c.Retryable())
		if c.ProposalID != "" {
			out += " proposal_id=" + c.ProposalID
		}
		if e.RuntimeError != "" {
			out += " runtime_error=" + e.RuntimeError
		}
		if e.CancelErr != "" {
			out += " cancel_error=" + flatten(e.CancelErr)
		}
		return out
	case AttemptTimedOutEvent:
		out := fmt.Sprintf("%s attempt=%d elapsed=%s timeout=%s",
			e.DispatchID, e.Attempt, e.Elapsed, e.Timeout)
		if e.CancelErr != "" {
			out += " cancel_error=" + flatten(e.CancelErr)
		}
		return out
	case RetryScheduledEvent:
		return fmt.Sprintf("%s attempt=%d backoff=%s", e.NodePath, e.Attempt, e.Backoff)
	case NodeSucceededEvent:
		out := e.NodePath
		if len(e.Outputs) > 0 {
			out += " outputs=" + strings.Join(e.Outputs, ",")
		}
		return out
	case NodeFailedEvent:
		return fmt.Sprintf("%s retryable=%t reason=%s", e.NodePath, e.Retryable, e.Reason)
	case NodeSkippedEvent:
		return e.NodePath + " reason=" + e.Reason
	case NodeCancelledEvent:
		out := e.NodePath + " reason=" + e.Reason
		if e.CancelErr != "" {
			out += " cancel_error=" + e.CancelErr
		}
		return out
	case SettlementPlannedEvent:
		ids := make([]string, 0, len(e.Refs))
		for _, ref := range e.Refs {
			ids = append(ids, ref.ProposalID)
		}
		out := fmt.Sprintf("%s action=%s policy=%s count=%d proposals=%s",
			e.NodePath, orDash(string(e.Action)), orDash(string(e.Policy)), len(e.Refs), orDash(strings.Join(ids, ",")))
		if e.Refusal != "" {
			out += " refusal=" + flatten(e.Refusal)
		}
		return out
	case SettlementAskedEvent:
		return fmt.Sprintf("%s proposal_id=%s action=%s", e.NodePath, orDash(e.ProposalID), orDash(e.Action))
	case AbortAskedEvent:
		return fmt.Sprintf("proposal_id=%s action=%s", orDash(e.ProposalID), orDash(e.Action))
	case AbortSettledEvent:
		s := e.Settled
		out := fmt.Sprintf("proposal_id=%s action=%s status=%s left_open=%t",
			orDash(s.ProposalID), orDash(s.Action), orDash(s.Status), s.LeftOpen)
		if s.Error != "" {
			out += " error=" + flatten(s.Error)
		}
		if e.DoorError != "" {
			out += " door_error=" + flatten(e.DoorError)
		}
		return out
	case ProposalSettledEvent:
		s := e.Settled
		out := fmt.Sprintf("%s proposal_id=%s action=%s status=%s left_open=%t",
			e.NodePath, orDash(s.ProposalID), orDash(s.Action), orDash(s.Status), s.LeftOpen)
		if len(s.Conflicts) > 0 {
			out += " conflicts=" + strings.Join(s.Conflicts, ",")
		}
		if s.Error != "" {
			out += " error=" + flatten(s.Error)
		}
		if e.DoorError != "" {
			out += " door_error=" + flatten(e.DoorError)
		}
		if e.Refused != "" {
			out += " refused=" + flatten(e.Refused)
		}
		return out
	case FanoutExpandedEvent:
		out := fmt.Sprintf("%s count=%d", e.NodePath, len(e.Items))
		if e.Refusal != "" {
			out += " refusal=" + flatten(e.Refusal)
		}
		return out
	case LoopIterationStartedEvent:
		return fmt.Sprintf("%s iteration=%d", e.NodePath, e.Iteration)
	case LoopCompletedEvent:
		out := fmt.Sprintf("%s iterations=%d terminated=%s", e.NodePath, e.Iterations, orDash(e.Terminated))
		if e.Exhausted {
			out += " exhausted=true"
		}
		if e.Refusal != "" {
			out += " refusal=" + flatten(e.Refusal)
		}
		return out
	case BranchRoutedEvent:
		out := fmt.Sprintf("%s route=%s value=%s", e.NodePath, orDash(e.Selected), orDash(flatten(e.Value)))
		if e.Refusal != "" {
			out += " refusal=" + flatten(e.Refusal)
		}
		return out
	case AggregateInputsEvent:
		out := fmt.Sprintf("%s inputs=%d", e.NodePath, len(e.Inputs))
		if e.Refusal != "" {
			out += " refusal=" + flatten(e.Refusal)
		}
		return out
	case SelectResolvedEvent:
		out := fmt.Sprintf("%s candidates=%d", e.NodePath, len(e.Candidates))
		if e.Refusal != "" {
			out += " refusal=" + flatten(e.Refusal)
		}
		return out
	case SelectChosenEvent:
		out := fmt.Sprintf("%s chosen=%d ref=%s policy=%s", e.NodePath, e.Chosen, orDash(e.Ref), orDash(string(e.Policy)))
		if e.Reason != "" {
			out += " reason=" + flatten(e.Reason)
		}
		return out
	case GateEvaluatedEvent:
		disposition := DispositionFail
		switch {
		case e.Pass:
			disposition = DispositionPass
		case e.Escalate:
			disposition = DispositionEscalate
		}
		out := fmt.Sprintf("%s disposition=%s assert=%s value=%s", e.NodePath, disposition,
			orDash(e.Assert), orDash(e.Value))
		if e.Reason != "" {
			out += " reason=" + flatten(e.Reason)
		}
		if e.Refusal != "" {
			out += " refusal=" + flatten(e.Refusal)
		}
		return out
	case BudgetExceededEvent:
		return fmt.Sprintf("axis=%s limit=%s", e.Axis, e.Limit)
	case RunFinishedEvent:
		return fmt.Sprintf("status=%s reason=%s", e.Status, e.Reason)
	}
	return "unknown"
}
