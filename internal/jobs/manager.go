package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/joinwait"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/reportpage"
	"github.com/goatherdai/yaah/internal/types"
)

// Background job lifecycle states reported by BackgroundJobStatus.Status.
const (
	BGStatusRunning   = "running"
	BGStatusCompleted = "completed"
	BGStatusFailed    = "failed"
	BGStatusCancelled = "cancelled"
)

// BackgroundJobStatus is a serializable snapshot of one background
// sub-agent job, used by the subagent_jobs lifecycle tool.
type BackgroundJobStatus struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	Description string `json:"description"`
	Model       string `json:"model,omitempty"`
	Status      string `json:"status"`
	// StillRunning is true when the job has not reached a terminal state.
	// It lets lifecycle callers distinguish "wait timed out, job still
	// running" from a terminal status — status alone cannot do that.
	StillRunning bool   `json:"still_running,omitempty"`
	DurationMs   int64  `json:"duration_ms,omitempty"`
	Error        string `json:"error,omitempty"`
	// World is the resolved dispatch world ("worktree", "container", or
	// "shared") once the runner has reported it; empty while unresolved.
	World string `json:"world,omitempty"`
	// Result is the head of a terminal job's runner output (yaah-was9.1): the
	// whole text when it fits the status window, otherwise that head plus a
	// marker naming the total and the route that pages the rest (yaah-okcl).
	// The FULL text is retained on the job record; ResultPage reads it back a
	// page at a time. ResultAvailable is true when a terminal job produced a
	// non-empty result, so a caller can tell "empty output" from "no result
	// yet".
	Result          string `json:"result,omitempty"`
	ResultAvailable bool   `json:"result_available,omitempty"`
	// ResultTotalBytes is the full length of the retained result in bytes.
	ResultTotalBytes int `json:"result_total_bytes,omitempty"`
	// ResultOffset is the byte offset Result starts at (absent means 0).
	ResultOffset int `json:"result_offset,omitempty"`
	// ResultLimit is the page window applied to this snapshot.
	ResultLimit int `json:"result_limit,omitempty"`
	// ResultNextOffset is where the next page starts, present when the
	// snapshot does not reach the end. Passing it back as result_offset
	// continues the read.
	ResultNextOffset int `json:"result_next_offset,omitempty"`
}

// fullText returns the pageable text for a job: the untruncated report when
// the runner supplied one through WriteFullResult, otherwise the runner's
// return value. The caller holds j.mu. A running job exposes nothing — the
// writer fires before run marks the job finished, and Result()/ResultPage()
// promise an empty result until then (yaah-qqx9 review).
func (j *backgroundJob) fullText() string {
	if !j.finished {
		return ""
	}
	if j.fullResult != "" {
		return j.fullResult
	}
	return j.result
}

// ResultPage returns one page of a terminal job's FULL result. Unlike the
// status snapshot's bounded head, a page carries no marker: the caller asked
// for exact bytes, so consecutive pages concatenate to the original output.
// The second value is false when no such job is known.
func (m *BackgroundJobs) ResultPage(id string, offset, limit int) (reportpage.Page, bool) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return reportpage.Page{}, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return reportpage.At(j.fullText(), offset, limit), true
}

// backgroundJob is the live, mutable tracking record for one background
// sub-agent (or, for a task job, one non-dispatch unit of background work).
// Callers interact with it only through BackgroundJobs methods.
type backgroundJob struct {
	id          string
	role        string
	description string
	startedAt   time.Time

	// dispatch marks a job that runs a sub-agent dispatch (Launch), as opposed
	// to a task job (LaunchTask: one function call, e.g. a workflow run).
	// Only a dispatch has the dispatch-only bookkeeping — sub-agent lifecycle
	// hooks, usage attribution and the Deliver completion envelope. A task job
	// must not be recorded as a dispatch it is not (bead yaah-w0bd). A
	// rehydrated record is neither until it runs again, and a finished row
	// takes no hook path at all.
	dispatch bool

	// model, world, and usage are written by the runner through the explicit
	// run contract (run.ModelWriter / run.World / run.Usage), so the runner
	// closure does not need to know it is running in the background. world is
	// guarded by mu like model because the event hooks read it from this job's
	// goroutine while Status may touch the job.
	model string
	world SubAgentWorld
	usage types.Usage
	// liveUsage marks a dispatch whose usage is attributed incrementally
	// through OnUsageDelta while it runs. It is set before the job is
	// published, so the completion path can read it without a lock.
	// reportedUsage is the total already delivered to that hook (guarded by
	// mu), so completion attributes only the unreported remainder.
	liveUsage     bool
	reportedUsage types.Usage

	cancel context.CancelFunc
	done   chan struct{}

	mu       sync.Mutex
	finished bool
	status   string
	err      error
	duration time.Duration
	// result is the runner's final text, retained so a wait/watch predicate
	// can return the sub-agent's output as evidence instead of only a
	// status label.
	result string
	// fullResult is the untruncated report when the runner returned a
	// rendered envelope whose own result was already bounded (yaah-qqx9).
	// Snapshot heads and ResultPage read this when present, so a marker's
	// result_offset route reaches the report tail rather than cycling
	// through slices of the envelope JSON.
	fullResult string
}

// worldSnapshot reads the job's resolved dispatch world under the same lock
// the writer uses. Event hooks and the completion path call it.
func (j *backgroundJob) worldSnapshot() SubAgentWorld {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.world
}

func (j *backgroundJob) snapshot() BackgroundJobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := j.status
	dur := j.duration
	if !j.finished {
		st = BGStatusRunning
		dur = time.Since(j.startedAt)
	}
	s := BackgroundJobStatus{
		ID:           j.id,
		Role:         j.role,
		Description:  j.description,
		Model:        j.model,
		Status:       st,
		StillRunning: !j.finished,
		DurationMs:   dur.Milliseconds(),
	}
	if j.finished && j.err != nil {
		s.Error = j.err.Error()
	}
	s.World = j.world.Resolved
	if j.finished && j.fullText() != "" {
		// The snapshot is a signal, not the payload: it carries a page of the
		// retained result plus the facts needed to ask for the next one
		// (yaah-okcl). A job's result is never discarded — Result(id) and
		// ResultPage read the full text back.
		page := reportpage.Head(j.fullText(), reportpage.DefaultBytes)
		s.Result = page.Text
		s.ResultTotalBytes = page.Total
		s.ResultLimit = page.Limit
		if page.Truncated() {
			s.ResultNextOffset = page.Next()
			s.Result += reportpage.Marker(page, fmt.Sprintf(
				`retrieve more with subagent_jobs status {"job_id":%q,"result_offset":%d,"result_limit":%d}`,
				j.id, page.Next(), reportpage.DefaultBytes))
		}
		s.ResultAvailable = true
	}
	return s
}

// BackgroundJobs manages in-flight background sub-agents for a session.
//
// It owns a root context (cancelled on Close) that every background job
// derives its cancellation from. This decouples a background sub-agent's
// lifetime from the tool call and turn that dispatched it — the fix for
// the prior bug where the foreground tool-call context was cancelled the
// instant Execute returned, killing the "detached" job almost
// immediately.
//
// The agent controls background job lifecycle via the subagent_jobs tool
// (list, status, cancel, wait). Jobs that finish between turns publish
// no UI event (the loop's broker is closed), but their state is preserved
// for status lookups. CancelPending() is available for callers that need
// explicit bulk cancellation.
//
// Trace parentage is preserved: each job's sub-agent span is created as a
// child of the dispatching call's span (while that span is still alive),
// then carried on the job's context via trace.ContextWithSpan, so the
// job's work appears correctly in the originating trace even though it
// outlives the dispatch span.
//
// Safe for concurrent use.
type BackgroundJobs struct {
	rootCtx    context.Context
	rootCancel context.CancelFunc
	done       chan struct{} // closed on Close

	mu     sync.Mutex
	nextID int
	jobs   map[string]*backgroundJob

	// sessionID and store persist completed job records so a restarted
	// session can still answer status/wait for a job it dispatched earlier.
	// Both are empty in tests and in process-local managers (yaah-1559).
	sessionID string
	store     Store
	// pruneMu serializes durable cap enforcement: two jobs finishing at
	// once must not list the same over-cap set and delete different rows.
	pruneMu sync.Mutex

	// MaxConcurrent bounds the number of simultaneously running
	// background jobs. Zero disables the limit. When at capacity, Launch
	// returns an error so the orchestrator can wait or cancel.
	MaxConcurrent int

	// maxKept bounds the number of finished jobs retained for status
	// lookups. Older finished jobs are reaped. Zero keeps them all (the
	// caller may set a bound).
	maxKept int

	// Deliver is called (in the completing job's goroutine) once a job
	// reaches a terminal state, with its full snapshot and raw result text,
	// so the caller can render the one completion envelope (yaah-was9.1).
	// Implementations MUST be safe to call after Close (e.g. select on
	// Done()) so a job completing during shutdown does not block forever.
	Deliver func(job BackgroundJobStatus, result string, err error)

	// OnWake is called once a job reaches a terminal state with its snapshot,
	// raw result and error. It is the session's wake path: unlike Deliver's
	// follow-up channel, it can start an idle turn and emits a typed
	// WakeEvent the views render (yaah-ul4w). The session renders the
	// completion envelope from these inputs. Guarded by hookMu; set via
	// SetWakeHook. Nil means only Deliver runs.
	OnWake func(job BackgroundJobStatus, result string, err error) bool

	// OnUsage attributes a completed job's token usage to a persistent
	// accumulator (typically the session total). Session-scoped: always
	// on, so usage is never lost across turns. When OnUsageDelta is set,
	// OnUsage receives only any unreported remainder at completion.
	OnUsage func(types.Usage)

	// OnUsageDelta receives incremental usage deltas while a background
	// dispatch runs, so the session can attribute and display spend live.
	// When set, OnUsage receives only any unreported remainder at
	// completion; when nil, OnUsage receives the full usage as before.
	OnUsageDelta func(types.Usage)

	// OnStart / OnEnd are optional event hooks (e.g. publishing
	// SubAgentStartEvent / SubAgentEndEvent to the live loop broker).
	// The id is the background job's sub-agent identifier ("bg-N").
	// Loop-scoped: the loop registers them at Run start and clears them
	// at Run end via SetLoopHooks, so events only fire while a loop is
	// live. Nil between runs is fine — the job keeps running; only the
	// UI event is skipped. Guarded by hookMu; read via loopHooks().
	OnStart func(id, role, model, prompt string, world SubAgentWorld)
	OnEnd   func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld)

	// OnStartSession / OnEndSession are session-scoped fallbacks for jobs
	// that start or finish outside a live loop (most commonly a job that
	// completes between turns after the loop cleared its hooks). They fire
	// when no loop hook is installed, and the loop may also invoke them
	// explicitly via NotifySession* when its broker closed during teardown,
	// so the live broker path is never duplicated. Guarded by hookMu; set via
	// SetSessionHooks.
	OnStartSession func(id, role, model, prompt string, world SubAgentWorld)
	OnEndSession   func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld)

	// hookMu guards OnStart/OnEnd/OnStartSession/OnEndSession against
	// Run-boundary writes racing with reads from completing job goroutines
	// (finding D3).
	hookMu sync.RWMutex
}

// SetWakeHook installs the session's completion-wake callback. Safe to call
// while jobs are running.
func (m *BackgroundJobs) SetWakeHook(onWake func(job BackgroundJobStatus, result string, err error) bool) {
	m.hookMu.Lock()
	m.OnWake = onWake
	m.hookMu.Unlock()
}

// WakeHook returns the installed completion-wake callback, if any.
func (m *BackgroundJobs) WakeHook() func(job BackgroundJobStatus, result string, err error) bool {
	m.hookMu.RLock()
	defer m.hookMu.RUnlock()
	return m.OnWake
}

// SetLoopHooks installs (or clears, when both nil) the loop-scoped
// OnStart/OnEnd hooks. Safe to call while jobs are running.
func (m *BackgroundJobs) SetLoopHooks(
	onStart func(id, role, model, prompt string, world SubAgentWorld),
	onEnd func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld),
) {
	m.hookMu.Lock()
	m.OnStart = onStart
	m.OnEnd = onEnd
	m.hookMu.Unlock()
}

// loopHooks snapshots the current loop-scoped hooks.
func (m *BackgroundJobs) loopHooks() (onStart func(id, role, model, prompt string, world SubAgentWorld), onEnd func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld)) {
	m.hookMu.RLock()
	defer m.hookMu.RUnlock()
	return m.OnStart, m.OnEnd
}

// SetSessionHooks installs (or clears, when both nil) the session-scoped
// fallbacks used when no loop hook is live. Unlike SetLoopHooks, these are
// not cleared at turn boundaries.
func (m *BackgroundJobs) SetSessionHooks(
	onStart func(id, role, model, prompt string, world SubAgentWorld),
	onEnd func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld),
) {
	m.hookMu.Lock()
	m.OnStartSession = onStart
	m.OnEndSession = onEnd
	m.hookMu.Unlock()
}

// sessionHooks snapshots the current session-scoped hooks.
func (m *BackgroundJobs) sessionHooks() (onStart func(id, role, model, prompt string, world SubAgentWorld), onEnd func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld)) {
	m.hookMu.RLock()
	defer m.hookMu.RUnlock()
	return m.OnStartSession, m.OnEndSession
}

// NotifySessionStart invokes the session-scoped start fallback, if any. The
// loop uses it when its broker is already closed (teardown race), so the
// event still reaches the session view instead of being dropped.
func (m *BackgroundJobs) NotifySessionStart(id, role, model, prompt string, world SubAgentWorld) {
	if onStart, _ := m.sessionHooks(); onStart != nil {
		onStart(id, role, model, prompt, world)
	}
}

// NotifySessionEnd invokes the session-scoped end fallback, if any.
func (m *BackgroundJobs) NotifySessionEnd(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld) {
	if _, onEnd := m.sessionHooks(); onEnd != nil {
		onEnd(id, role, model, prompt, result, dur, err, world)
	}
}

// startHook returns the loop hook when one is installed, otherwise the
// session fallback. Exactly one path fires, so live views never see a
// duplicate start event.
func (m *BackgroundJobs) startHook() func(id, role, model, prompt string, world SubAgentWorld) {
	if onStart, _ := m.loopHooks(); onStart != nil {
		return onStart
	}
	onStart, _ := m.sessionHooks()
	return onStart
}

// endHook returns the loop hook when one is installed, otherwise the
// session fallback. Exactly one path fires, so live views never see a
// duplicate end event.
func (m *BackgroundJobs) endHook() func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld) {
	if _, onEnd := m.loopHooks(); onEnd != nil {
		return onEnd
	}
	_, onEnd := m.sessionHooks()
	return onEnd
}

// NewBackgroundJobs creates a manager backed by context.Background().
// The caller must Close it (typically at session end) to cancel any
// still-running jobs.
func NewBackgroundJobs() *BackgroundJobs {
	ctx, cancel := context.WithCancel(context.Background())
	return &BackgroundJobs{
		rootCtx:    ctx,
		rootCancel: cancel,
		done:       make(chan struct{}),
		jobs:       make(map[string]*backgroundJob),
		maxKept:    256,
	}
}

// pruneStored bounds durable job records with the same per-session cap as the
// in-memory set. Without it a long session would accumulate finished rows
// forever even though status only needs the newest maxKept (yaah-1559).
func (m *BackgroundJobs) pruneStored() {
	if m.store == nil || m.sessionID == "" || m.maxKept <= 0 {
		return
	}
	m.pruneMu.Lock()
	defer m.pruneMu.Unlock()
	rows, err := m.store.ListFinished(m.sessionID)
	if err != nil {
		slog.Warn("background job: could not list stored records for pruning", "err", err)
		return
	}
	if len(rows) <= m.maxKept {
		return
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].StartedAt == rows[j].StartedAt {
			return jobIDNumber(rows[i].ID) < jobIDNumber(rows[j].ID)
		}
		return rows[i].StartedAt < rows[j].StartedAt
	})
	for _, row := range rows[:len(rows)-m.maxKept] {
		if err := m.store.DeleteFinished(m.sessionID, row.ID); err != nil {
			slog.Warn("background job: could not prune stored record", "id", row.ID, "err", err)
		}
	}
}

// markDelivered records that a terminal job's completion reached the session.
// It shares pruneMu with the cap enforcement so a list/update cannot race
// another job's prune.
func (m *BackgroundJobs) markDelivered(id string) {
	if m.store == nil || m.sessionID == "" {
		return
	}
	m.pruneMu.Lock()
	defer m.pruneMu.Unlock()
	if err := m.store.MarkDelivered(m.sessionID, id); err != nil {
		slog.Warn("background job: could not mark record delivered", "id", id, "err", err)
	}
}

// NewSessionBackgroundJobs creates a manager whose terminal records are
// persisted for the given session. Call Rehydrate after the views are
// installed (from agentSession.Start), not during construction.
func NewSessionBackgroundJobs(sessionID string, store Store) *BackgroundJobs {
	m := NewBackgroundJobs()
	m.sessionID = sessionID
	m.store = store
	return m
}

// Rehydrate restores persisted terminal jobs for the session. Running jobs
// are never restored, and the id counter is seeded above the highest stored
// bg-N so a resumed session cannot mint a colliding id.
func (m *BackgroundJobs) Rehydrate(ctx context.Context) error {
	if m.store == nil || m.sessionID == "" {
		return nil
	}
	stored, err := m.store.ListFinished(m.sessionID)
	if err != nil {
		return fmt.Errorf("rehydrate background jobs: %w", err)
	}
	sort.Slice(stored, func(i, j int) bool {
		if stored[i].StartedAt == stored[j].StartedAt {
			return jobIDNumber(stored[i].ID) > jobIDNumber(stored[j].ID)
		}
		return stored[i].StartedAt > stored[j].StartedAt
	})

	type pendingWake struct {
		id     string
		status BackgroundJobStatus
		result string
		err    error
	}
	var (
		pending []pendingWake
		errOut  error
	)
	m.mu.Lock()
	kept := 0
	for _, row := range stored {
		if ctx.Err() != nil {
			errOut = ctx.Err()
			break
		}
		if m.maxKept > 0 && kept >= m.maxKept {
			// The in-memory cap and the durable cap are the same policy:
			// drop the oldest excess records rather than accumulating forever.
			if err := m.store.DeleteFinished(m.sessionID, row.ID); err != nil {
				errOut = fmt.Errorf("prune background job %s: %w", row.ID, err)
				break
			}
			continue
		}
		if id := jobIDNumber(row.ID); id > m.nextID {
			m.nextID = id
		}
		var jobErr error
		if row.Error != "" {
			jobErr = errors.New(row.Error)
		}
		job := &backgroundJob{
			id:          row.ID,
			role:        row.Role,
			description: row.Description,
			startedAt:   time.UnixMilli(row.StartedAt),
			model:       row.Model,
			world:       SubAgentWorld{Resolved: row.World},
			finished:    true,
			status:      row.Status,
			err:         jobErr,
			duration:    time.Duration(row.DurationMs) * time.Millisecond,
			result:      row.Result,
		}
		m.jobs[row.ID] = job
		if !row.Delivered {
			pending = append(pending, pendingWake{row.ID, job.snapshot(), row.Result, jobErr})
		}
		kept++
	}
	m.mu.Unlock()
	if errOut != nil {
		return errOut
	}

	// A terminal row whose completion never reached the session is woken on
	// resume: status alone would leave the model unaware the delegate finished.
	if wake := m.WakeHook(); wake != nil {
		for _, p := range pending {
			if wake(p.status, p.result, p.err) {
				m.markDelivered(p.id)
			}
		}
	} else {
		for _, p := range pending {
			m.markDelivered(p.id)
		}
	}
	return nil
}

func jobIDNumber(id string) int {
	var n int
	if _, err := fmt.Sscanf(id, "bg-%d", &n); err != nil {
		return 0
	}
	return n
}

// Done returns a channel closed when Close is called. Delivery loops
// select on it to avoid blocking forever after the session ends.
func (m *BackgroundJobs) Done() <-chan struct{} { return m.done }

// Close cancels the root context (stopping in-flight jobs) and unblocks
// any blocked Deliver calls. Idempotent. It does NOT wait for the job
// goroutines — use CloseAndWait when what happens next must not race a
// still-running job (destroying a sandbox the job is executing in).
func (m *BackgroundJobs) Close() {
	m.rootCancel()
	m.mu.Lock()
	select {
	case <-m.done:
	default:
		close(m.done)
	}
	m.mu.Unlock()
}

// CloseAndWait cancels like Close, then waits — bounded by timeout — for
// every still-running job's goroutine to finish. It returns false when the
// bound expires with a job still in flight; the caller decides whether to
// proceed anyway. The wait is what makes teardown ordering sound: a
// sub-agent mid-Exec must not still hold the workspace substrate when its
// owner destroys it. A timeout <= 0 skips the wait entirely.
func (m *BackgroundJobs) CloseAndWait(timeout time.Duration) bool {
	m.Close()
	m.mu.Lock()
	var running []*backgroundJob
	for _, j := range m.jobs {
		// A rehydrated terminal record has no done channel and nothing
		// to join. The finished flag cannot be the filter: it flips
		// before finalization (status, store, hooks, span) and before
		// done closes, so a job still finalizing must still be joined.
		if j.done == nil {
			continue
		}
		select {
		case <-j.done:
		default:
			running = append(running, j)
		}
	}
	m.mu.Unlock()
	if len(running) == 0 || timeout <= 0 {
		return len(running) == 0
	}
	// One deadline across every target: each join gets the residual, so a
	// wedged job consumes the bound instead of extending the total wait.
	deadline := time.Now().Add(timeout)
	for _, j := range running {
		if !joinwait.JoinBounded(nil, j.done, time.Until(deadline), nil) {
			return false
		}
	}
	return true
}

// Launch starts a background sub-agent and returns its job id.
//
// callCtx supplies the trace parent (its span must still be alive) and is
// NOT used for cancellation — the job derives cancellation from the
// session root so it survives the dispatching tool call and turn. The
// runner closure receives an explicit SubAgentRun whose collaborators write
// the resolved model (ModelWriter/StartNotifier), world (WorldWriter),
// usage (Usage/UsageObserver), and start hook (StartNotifier) back into the
// job. seedWorld is the world the caller already resolved, if any; a retained
// body overwrites it with its real resolution.
func (m *BackgroundJobs) Launch(callCtx context.Context, runner TaskRunner, role, description, prompt string, params SubAgentParams, timeout time.Duration, seedWorld SubAgentWorld) (string, error) {
	id, err := m.reserveJobID("delegate")
	if err != nil {
		return "", err
	}

	// Create the sub-agent span as a child of the dispatching call's
	// span while it is still alive. We keep this span object and carry
	// it on the job context below so the job's work is parented to the
	// originating trace even after the dispatch span ends.
	_, span := observability.StartSubAgent(callCtx, role, description)

	// Cancellation comes from the session root (survives the call/turn),
	// optionally bounded by the job timeout; the span travels on it so child
	// spans created inside the runner are parented to it.
	jobCtx, jobCancel := m.newJobContext(span, timeout)
	// The job reports its own lifecycle — bg-N start/end through the loop
	// and session hooks below — so mark the context and keep the runner-side
	// decorator (internal/jobs/runner_events.go) from emitting a second pair.
	jobCtx = WithRunnerLifecycleReported(jobCtx)

	job := &backgroundJob{
		id:          id,
		role:        role,
		description: description,
		startedAt:   time.Now(),
		cancel:      jobCancel,
		done:        make(chan struct{}),
		dispatch:    true,
	}
	// Let the runner closure report its model and usage back into the job.
	// The model writer is mutex-guarded because snapshot() may read
	// job.model concurrently from Status calls (finding D3).
	setJobModel := func(model string) {
		job.mu.Lock()
		job.model = model
		job.mu.Unlock()
	}
	// Carry a world the caller already resolved (the shared direct lane sets
	// it before launching); a retained body overwrites it with the real
	// resolution below. The job is not published or started yet, but take the
	// lock anyway so the field's guard is unconditional.
	job.mu.Lock()
	job.world = seedWorld
	job.mu.Unlock()

	run := SubAgentRun{
		ModelWriter: setJobModel,
		WorldWriter: func(w SubAgentWorld) {
			job.mu.Lock()
			job.world = w
			job.mu.Unlock()
		},
		Usage: &job.usage,
		StartNotifier: func(model string) {
			setJobModel(model)
			if onStart := m.startHook(); onStart != nil {
				onStart(job.id, role, model, description, job.worldSnapshot())
			}
		},
	}
	if onUsageDelta := m.OnUsageDelta; onUsageDelta != nil {
		job.liveUsage = true
		run.UsageObserver = func(delta types.Usage) {
			job.mu.Lock()
			job.reportedUsage.Accumulate(delta)
			job.mu.Unlock()
			onUsageDelta(delta)
		}
	}

	m.publish(job)

	jobCtx = seedBackgroundContext(callCtx, jobCtx)
	go m.run(job, jobCtx, jobCancel, span, func(ctx context.Context) (string, error) {
		res, err := runner(ctx, run, prompt, params)
		return res.Text, err
	})

	return id, nil
}

// reserveJobID applies the concurrency bound and mints the next job id. Both
// launch entry points pass through it, so a background task counts against
// MaxConcurrent exactly like a dispatch does and every job shares one id space:
// a bg-N id names one job whichever entry point minted it. label names the work
// kind in the refusal, which is the caller's own surface name.
func (m *BackgroundJobs) reserveJobID(label string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.MaxConcurrent > 0 {
		running := 0
		for _, j := range m.jobs {
			j.mu.Lock()
			if !j.finished {
				running++
			}
			j.mu.Unlock()
		}
		if running >= m.MaxConcurrent {
			return "", fmt.Errorf("%s: background concurrency limit (%d) reached; wait for a running job to finish or cancel one with subagent_jobs", label, m.MaxConcurrent)
		}
	}
	m.nextID++
	return fmt.Sprintf("bg-%d", m.nextID), nil
}

// newJobContext derives a job's context from the session root — never from the
// dispatching call — so the job survives the tool call and the turn that
// started it, optionally bounded by timeout. The caller's span is carried on it
// so spans created inside the job stay parented to the originating trace even
// after that trace's own dispatch span has ended.
func (m *BackgroundJobs) newJobContext(span trace.Span, timeout time.Duration) (context.Context, context.CancelFunc) {
	jobCtx, jobCancel := context.WithCancel(m.rootCtx)
	if timeout > 0 {
		jobCtx, jobCancel = context.WithTimeout(jobCtx, timeout)
	}
	return trace.ContextWithSpan(jobCtx, span), jobCancel
}

// publish makes a job visible to status/list/cancel before its goroutine
// starts, so a caller that immediately asks about the id it was handed always
// finds it.
func (m *BackgroundJobs) publish(job *backgroundJob) {
	m.mu.Lock()
	m.jobs[job.id] = job
	m.mu.Unlock()
}

// run executes the job's work to completion, then finalizes the job's state,
// tracing, usage, events, and result delivery. work is the runner call for a
// dispatch and the task's own function for a task job; everything after it is
// the one lifecycle both kinds share.
func (m *BackgroundJobs) run(job *backgroundJob, jobCtx context.Context, jobCancel context.CancelFunc, span trace.Span, work func(context.Context) (string, error)) {
	defer jobCancel()
	defer close(job.done)

	// A runner whose result is a rendered envelope can hand us the full
	// report separately; the marker it carries must remain pageable (yaah-qqx9).
	jobCtx = withFullResultWriter(jobCtx, func(text string) {
		job.mu.Lock()
		job.fullResult = text
		job.mu.Unlock()
	})
	result, runErr := work(jobCtx)
	if jobCtx.Err() != nil && runErr == nil {
		runErr = jobCtx.Err()
	}

	job.mu.Lock()
	job.finished = true
	job.duration = time.Since(job.startedAt)
	switch {
	case jobCtx.Err() == context.Canceled || errors.Is(runErr, context.Canceled):
		job.status = BGStatusCancelled
	case errors.Is(runErr, context.DeadlineExceeded):
		job.status = BGStatusFailed
	case runErr != nil:
		job.status = BGStatusFailed
	default:
		job.status = BGStatusCompleted
	}
	job.err = runErr
	job.result = result
	pageable := job.fullText()
	job.mu.Unlock()

	if m.store != nil && m.sessionID != "" {
		stored := StoredJob{
			ID:               job.id,
			Role:             job.role,
			Description:      job.description,
			Model:            job.model,
			Status:           job.status,
			World:            job.world.Resolved,
			StartedAt:        job.startedAt.UnixMilli(),
			DurationMs:       job.duration.Milliseconds(),
			Result:           pageable,
			ResultAvailable:  pageable != "",
			ResultTotalBytes: len(pageable),
		}
		if job.err != nil {
			stored.Error = job.err.Error()
		}
		if err := m.store.SaveFinished(m.sessionID, stored); err != nil {
			slog.Warn("background job: could not persist finished record", "id", job.id, "err", err)
		} else {
			m.pruneStored()
		}
	}

	if span != nil && span.IsRecording() {
		// The span's kind must match its start: a dispatch opens StartSubAgent,
		// a task job opens StartTool (LaunchTask), so finalizing a task span as
		// a sub-agent completion mislabels the trace (Robin on PR #590).
		if job.dispatch {
			observability.FinishSubAgent(span, runErr)
		} else {
			observability.FinishTool(span, result, runErr)
		}
	}
	if span != nil {
		span.End()
	}

	// Dispatch-only bookkeeping: a task job is not a sub-agent dispatch, so it
	// has no usage to attribute, publishes no sub-agent lifecycle end event
	// (there was no start event to pair with), and must not be delivered as a
	// dispatch attempt — Deliver's consumer records one dispatch-attempt fact
	// per envelope, which a workflow run is not (bead yaah-w0bd). The wake hook
	// below IS shared: it is the path that reaches the orchestrator.
	if job.dispatch {
		if m.OnUsage != nil {
			remaining := job.usage
			if job.liveUsage {
				// The live hook already attributed these deltas; attribute
				// only what it never saw, so nothing is counted twice.
				job.mu.Lock()
				reported := job.reportedUsage
				job.mu.Unlock()
				remaining = remaining.Subtract(reported)
			}
			if remaining.TotalTokens > 0 || remaining.PromptTokens > 0 || remaining.CompletionTokens > 0 {
				m.OnUsage(remaining)
			}
		}
		if onEnd := m.endHook(); onEnd != nil {
			errStr := ""
			if runErr != nil {
				errStr = runErr.Error()
			}
			onEnd(job.id, job.role, job.model, job.description, result, job.duration, errStr, job.worldSnapshot())
		}
	}
	snap := job.snapshot()
	if job.dispatch && m.Deliver != nil {
		// The delivery hook's own contract is the runner's final text: a
		// proposal lane hands a proposal envelope to the orchestrator. The
		// completion envelope built from it now reads its head from the
		// snapshot's full-report view (yaah-qqx9).
		m.Deliver(snap, result, runErr)
	}
	accepted := true
	if wake := m.WakeHook(); wake != nil {
		// A completion with a session hook is a wake: the session renders the
		// envelope and either starts an idle turn or queues a follow-up, and
		// the views get a typed event (yaah-ul4w). A dropped wake (session
		// closing) must stay undelivered so resume re-announces it.
		accepted = wake(snap, result, runErr)
	}
	if accepted {
		m.markDelivered(job.id)
	}

	m.reapFinished()
}

// reapFinished trims the retained set of finished jobs to maxKept so a
// long session does not grow the jobs map without bound.
func (m *BackgroundJobs) reapFinished() {
	if m.maxKept <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.jobs) <= m.maxKept {
		return
	}
	type entry struct {
		id string
		t  time.Time
	}
	var finished []entry
	for id, j := range m.jobs {
		j.mu.Lock()
		f := j.finished
		t := j.startedAt
		j.mu.Unlock()
		if f {
			finished = append(finished, entry{id, t})
		}
	}
	sort.Slice(finished, func(i, j int) bool { return finished[i].t.Before(finished[j].t) })
	excess := len(m.jobs) - m.maxKept
	for i := 0; i < excess && i < len(finished); i++ {
		delete(m.jobs, finished[i].id)
	}
}

// Status returns a snapshot of the job with the given id. The second
// value is false if no such job is known (never existed or was reaped).
func (m *BackgroundJobs) Status(id string) (BackgroundJobStatus, bool) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return BackgroundJobStatus{}, false
	}
	return j.snapshot(), true
}

// Result returns the job's final output text and whether the job is known.
// While the job is still running the result is empty. It is the evidence a
// wait/watch predicate reports on completion.
func (m *BackgroundJobs) Result(id string) (string, bool) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return "", false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.fullText(), true
}

// List returns snapshots of all known jobs, newest first.
func (m *BackgroundJobs) List() []BackgroundJobStatus {
	m.mu.Lock()
	jobs := make([]*backgroundJob, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, j)
	}
	m.mu.Unlock()
	out := make([]BackgroundJobStatus, len(jobs))
	for i, j := range jobs {
		out[i] = j.snapshot()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Status == out[j].Status {
			return out[i].ID > out[j].ID
		}
		// running jobs first
		return out[i].Status == BGStatusRunning && out[j].Status != BGStatusRunning
	})
	return out
}

// Cancel requests cancellation of the job with the given id. Returns
// false if no such job is known. The job's goroutine observes the
// cancellation through its context.
func (m *BackgroundJobs) Cancel(id string) bool {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return false
	}
	j.mu.Lock()
	finished := j.finished
	j.mu.Unlock()
	if finished || j.cancel == nil {
		// A rehydrated terminal job has nothing to cancel; reporting true
		// would claim a stop that never happened.
		return false
	}
	j.cancel()
	return true
}

// CancelPending cancels all currently running (unfinished) background
// jobs. Returns immediately — callers should not wait for job completion.
// Use this at turn boundaries to prevent orphaned background work from
// surviving the agent loop that dispatched it.
func (m *BackgroundJobs) CancelPending() {
	m.mu.Lock()
	for _, j := range m.jobs {
		j.mu.Lock()
		if !j.finished {
			j.cancel()
		}
		j.mu.Unlock()
	}
	m.mu.Unlock()
}

// Wait blocks until the job with the given id finishes or ctx is
// cancelled. Returns the job snapshot and false if the job is unknown.
func (m *BackgroundJobs) Wait(ctx context.Context, id string) (BackgroundJobStatus, bool) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return BackgroundJobStatus{}, false
	}
	// Rehydrated terminal jobs have no done channel; returning immediately
	// is both honest and keeps subagent_jobs wait from timing out on a job
	// that finished before the restart.
	j.mu.Lock()
	finished := j.finished
	j.mu.Unlock()
	if finished {
		return j.snapshot(), true
	}
	select {
	case <-j.done:
	case <-ctx.Done():
	}
	return j.snapshot(), true
}

// Pending returns the count of jobs that have not yet finished.
func (m *BackgroundJobs) Pending() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, j := range m.jobs {
		j.mu.Lock()
		if !j.finished {
			n++
		}
		j.mu.Unlock()
	}
	return n
}
