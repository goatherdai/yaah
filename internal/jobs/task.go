package jobs

// task.go is the second launch entry point on the background job registry: a
// job whose work is ONE function call rather than a sub-agent dispatch. The
// workflow_run tool's background mode is its caller (bead yaah-w0bd).
//
// Why a task job shares this registry instead of owning a sibling one: every
// fact a background run needs in order to be honest is already owned here — one
// id space, the MaxConcurrent bound, cancellation derived from the session root
// so the work outlives the tool call and the turn, a terminal record persisted
// through the session store and rehydrated after a restart, the completion wake
// that reaches the orchestrator, and the paged result. A second registry would
// either duplicate that lifecycle or reach into these same internals, and it
// would split the orchestrator's management surface in two. So the orchestrator
// learns ONE lifecycle tool — subagent_jobs — for both kinds of background work;
// the job's Role field says which kind it is.

import (
	"context"
	"fmt"
	"time"

	"github.com/goatherdai/yaah/internal/observability"
)

// TaskKindWorkflow labels a background job whose work is a workflow run. A task
// job's kind travels in the job's Role field — the one label every surface
// already carries (list rows, status snapshots, the durable record, the
// completion envelope) — so a workflow job stays identifiable in subagent_jobs
// before and after a restart without a new persisted column.
const TaskKindWorkflow = "workflow"

// Task is one unit of non-dispatch background work.
type Task struct {
	// Kind names the work. It becomes the job's Role (what list and status
	// report) and names the span the job's work runs under, so pass the work
	// kind ("workflow"), not the tool name. Empty means "task".
	Kind string
	// Description is the human label carried by list/status and by the
	// completion envelope.
	Description string
	// Run performs the work and returns the text a later status read, and the
	// completion wake, carry. It must return promptly once ctx is cancelled:
	// that context is cancelled by subagent_jobs cancel, by the session root
	// at teardown, and by timeout when one is given.
	Run func(ctx context.Context) (string, error)
}

// LaunchTask starts a background job whose work is not a sub-agent dispatch and
// returns its job id. Everything except what runs is Launch's behaviour: one id
// space, the concurrency bound, cancellation from the session root (callCtx
// supplies only the trace parent), a terminal record in the session store, the
// same wake on completion, and the same paged result.
//
// A task job deliberately skips the dispatch-only bookkeeping: no model, world,
// usage or start-notifier writers are installed (a task reports none of those),
// no sub-agent lifecycle events fire, and the completion is delivered through
// the wake hook rather than Deliver — Deliver's production consumer records a
// dispatch-attempt fact, and a task is not a dispatch.
func (m *BackgroundJobs) LaunchTask(callCtx context.Context, task Task, timeout time.Duration) (string, error) {
	if task.Run == nil {
		return "", fmt.Errorf("background task: nothing to run")
	}
	kind := task.Kind
	if kind == "" {
		kind = "task"
	}
	id, err := m.reserveJobID(kind)
	if err != nil {
		return "", err
	}
	// The job's span is named after the kind, not as a sub-agent: a task is not
	// one, and a trace must not claim it is. The span is created here, while
	// the dispatching call's own span is still alive, and travels on the job
	// context so spans created inside the work stay parented to this trace.
	_, span := observability.StartTool(callCtx, kind, "")
	jobCtx, jobCancel := m.newJobContext(span, timeout)

	job := &backgroundJob{
		id:          id,
		role:        kind,
		description: task.Description,
		startedAt:   time.Now(),
		cancel:      jobCancel,
		done:        make(chan struct{}),
	}
	m.publish(job)
	go m.run(job, jobCtx, jobCancel, span, task.Run)

	return id, nil
}
