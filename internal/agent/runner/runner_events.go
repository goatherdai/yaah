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
	// eventPromptClip bounds the events' prompt: a review_panel pass prompt
	// carries the sealed diff, and the pane wants a label, not a payload.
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
	return func(ctx context.Context, run jobs.SubAgentRun, prompt string, params jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if jobs.RunnerLifecycleReported(ctx) {
			return base(ctx, run, prompt, params)
		}
		id := sink.NextID()
		clipped := textclip.Head(prompt, eventPromptClip, "…")
		sink.Emit(&events.SubAgentStartEvent{
			SubAgentID: id,
			Role:       params.Role,
			Prompt:     clipped,
		})
		// Capture what the dispatch resolves about itself as it runs: the
		// sub-loop reports the model through the run's tap (which observes
		// without displacing any writer the caller installed), and the world
		// through the pointer this decorator owns. Both stay zero when nothing
		// deeper resolves them — the same "empty renders nothing" contract the
		// sa-N/bg-N events carry. Start goes out before any of this exists —
		// the pane wants the pass visible now, not after provisioning — so the
		// model rides a later SubAgentModelEvent and the world rides the end
		// event, like they do on the loop's finishOnce fallback.
		var model string
		var world jobs.SubAgentWorld
		prevModelTap := run.ModelTap
		run.ModelTap = func(m string) {
			if prevModelTap != nil {
				prevModelTap(m)
			}
			model = m
			sink.Emit(&events.SubAgentModelEvent{SubAgentID: id, Model: m})
		}
		run.World = &world
		started := time.Now()
		res, err := base(ctx, run, prompt, params)
		end := &events.SubAgentEndEvent{
			SubAgentID:    id,
			Role:          params.Role,
			Model:         model,
			Prompt:        clipped,
			Duration:      time.Since(started),
			World:         world.Resolved,
			WorldDegraded: world.Degraded,
			WorldReason:   world.Reason,
		}
		if err != nil {
			end.Error = err.Error()
		} else {
			end.Result = textclip.Head(res.Text, eventResultClip, "…")
		}
		sink.Emit(end)
		return res, err
	}
}
