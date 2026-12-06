package jobs

import (
	"context"
	"fmt"
	"sync"

	"github.com/goatherdai/yaah/internal/agent/events"
)

// runner_events.go — sub-agent lifecycle reporting for direct runner calls.
//
// A TaskRunner is one function with many callers, and they do not all report
// the sub-agent's lifecycle the same way: the loop's dispatch machinery
// (setupSubAgent) publishes sa-N start/end events through its broker, and the
// background manager publishes bg-N events through its loop/session hooks.
// Callers that take the runner directly — review_panel's per-pass dispatches,
// a proposal continue/fork — historically reported nothing, so the Subagents
// pane went dark for exactly the sub-agents those tools spawn.
//
// Two pieces close that gap without duplicating the reporters above:
//
//   - WithRunnerLifecycleReported is a context marker installed by the
//     callers that already report (setupSubAgent, Launch). The runner-side
//     decorator checks it and stays silent — the existing richer events win.
//   - RunnerEventSink is a late-bound delivery point for everyone else. The
//     composition root sets it once the session view exists, which is after
//     the runner closure is built, so the decorator reads it per call.

// runnerLifecycleKey marks a context whose sub-agent lifecycle is reported by
// the caller's own machinery.
type runnerLifecycleKey struct{}

// WithRunnerLifecycleReported marks ctx as already reported: the caller owns
// this dispatch's SubAgentStart/End events, so the runner-side decorator must
// not emit a second pair. Install it wherever lifecycle reporting is set up —
// the loop's setupSubAgent and the background manager's Launch.
func WithRunnerLifecycleReported(ctx context.Context) context.Context {
	return context.WithValue(ctx, runnerLifecycleKey{}, true)
}

// RunnerLifecycleReported reports whether ctx carries the marker.
func RunnerLifecycleReported(ctx context.Context) bool {
	v, _ := ctx.Value(runnerLifecycleKey{}).(bool)
	return v
}

// RunnerEventSink delivers sub-agent lifecycle events for runner calls whose
// caller does not report them. Safe for concurrent Emit; a nil sink (or one
// with no delivery point set yet) drops events, so a runner built before its
// session's view exists stays correct by construction.
type RunnerEventSink struct {
	mu  sync.Mutex
	fn  func(events.Event)
	seq int64 // guarded by mu; drawn alongside fn so ids emit in draw order
}

// Set wires the delivery point. Called once during session assembly; the
// holder tolerates a later re-set (a new view replacing a stale one) at the
// cost of a benign race window between the old and new sink — the same
// window the session's own view swap has.
func (s *RunnerEventSink) Set(fn func(events.Event)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fn = fn
}

// Emit delivers one event to the delivery point, if one is set.
func (s *RunnerEventSink) Emit(e events.Event) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fn == nil {
		return
	}
	s.fn(e)
}

// NextID returns the next runner-task sub-agent id ("rt-N"), matching the
// "sa-N"/"bg-N" conventions on the event type. Mutex-guarded so concurrent
// dispatches cannot draw the same id. Each dispatch holds the id it drew and
// pairs its own start and end with it, so pairing is exact even though emit
// order across concurrent dispatches follows completion, not draw order.
func (s *RunnerEventSink) NextID() string {
	if s == nil {
		return "rt-0"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return fmt.Sprintf("rt-%d", s.seq)
}
