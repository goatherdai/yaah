package runner

import (
	"context"
	"time"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/tools"
)

// runner_events.go — lifecycle events for direct runner calls (yaah-waxn.10).
//
// makeTaskRunner's closure reports model/usage/world through context-installed
// sinks, but it publishes no SubAgentStart/End events itself: the events come
// from whichever caller set those sinks up. Two callers do — the loop's
// setupSubAgent (foreground delegate, quality gates) and the background
// manager's Launch — and both mark their contexts with
// jobs.WithRunnerLifecycleReported. Callers that take the runner directly
// (review_panel's per-pass dispatches, a proposal continue/fork, anything
// future that skips the dispatch machinery) set nothing up and historically
// surfaced nowhere.
//
// decorateRunnerEvents closes that gap once, at the single point every
// runner flows through (NewDelegateTool hands the decorated closure to the
// delegate tool, the retained runtime the proposal tool uses, and the
// review tool alike): unmarked calls emit one rt-N start/end pair through
// the late-bound session sink; marked calls keep their richer reporter.

const (
	// eventPromptClip bounds the start event's prompt: a review_panel pass
	// prompt carries the sealed diff, and the pane wants a label, not a
	// payload.
	eventPromptClip = 200
	// eventResultClip bounds the end event's result, matching the event
	// doc's "truncated final result" contract.
	eventResultClip = 2048
)

// decorateRunnerEvents wraps base so unmarked calls emit a paired
// SubAgentStart/End through sink. The sink may be nil or unbound; events
// before the session view binds it are dropped, which matches the loop's
// own nil-broker tolerance.
func decorateRunnerEvents(base tools.TaskRunner, sink *jobs.RunnerEventSink) tools.TaskRunner {
	return func(ctx context.Context, prompt string, params jobs.SubAgentParams) (string, error) {
		if jobs.RunnerLifecycleReported(ctx) {
			return base(ctx, prompt, params)
		}
		id := sink.NextID()
		sink.Emit(&events.SubAgentStartEvent{
			SubAgentID: id,
			Role:       params.Role,
			Prompt:     textclip.Head(prompt, eventPromptClip, "…"),
		})
		started := time.Now()
		res, err := base(ctx, prompt, params)
		end := &events.SubAgentEndEvent{
			SubAgentID: id,
			Role:       params.Role,
			Duration:   time.Since(started),
		}
		if err != nil {
			end.Error = err.Error()
		} else {
			end.Result = textclip.Head(res, eventResultClip, "…")
		}
		sink.Emit(end)
		return res, err
	}
}
