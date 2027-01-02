package jobs

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/types"
)

// jobResult captures a delivery for test inspection.
type jobResult struct {
	role string
	desc string
	res  string
	err  error
}

func newTestManager() *BackgroundJobs {
	m := NewBackgroundJobs()
	m.maxKept = 0 // disable reaping so tests can inspect history
	return m
}

// TestBackgroundJobs_LaunchAndDeliver verifies a launched job runs to
// completion and its result is delivered.
func TestBackgroundJobs_LaunchAndDeliver(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var got jobResult
	var mu sync.Mutex
	m.Deliver = func(job BackgroundJobStatus, res string, err error) {
		mu.Lock()
		got = jobResult{job.Role, job.Description, res, err}
		mu.Unlock()
	}

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		run.ReportModel("test-model")
		run.AddUsage(types.Usage{TotalTokens: 42})
		return SubAgentResult{Text: "done: " + prompt}, nil
	}

	id, err := m.Launch(context.Background(), runner, "analyst", "summarize", "read the file", SubAgentParams{Role: "analyst"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if id == "" {
		t.Fatal("expected non-empty job id")
	}

	waitForJob(t, m, id, 2*time.Second)

	// Deliver runs after the finished flag flips; drain it before asserting.
	deadline := time.Now().Add(2 * time.Second)
	mu.Lock()
	for got.res == "" && time.Now().Before(deadline) {
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		mu.Lock()
	}
	defer mu.Unlock()
	if got.res != "done: read the file" {
		t.Errorf("delivered result = %q, want %q", got.res, "done: read the file")
	}
	if got.err != nil {
		t.Errorf("delivered err = %v, want nil", got.err)
	}
	if got.role != "analyst" {
		t.Errorf("delivered role = %q, want analyst", got.role)
	}

	st, ok := m.Status(id)
	if !ok {
		t.Fatal("job not found after completion")
	}
	if st.Status != BGStatusCompleted {
		t.Errorf("status = %q, want completed", st.Status)
	}
	if st.Model != "test-model" {
		t.Errorf("model = %q, want test-model", st.Model)
	}
}

// TestBackgroundJobs_SurvivesCallContextCancellation is the core
// regression test: the background job must NOT be cancelled when the
// dispatching (foreground) context is cancelled. This is the exact bug
// that made background sub-agents die almost immediately.
func TestBackgroundJobs_SurvivesCallContextCancellation(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var completed atomic.Bool
	m.Deliver = func(job BackgroundJobStatus, res string, err error) {
		completed.Store(true)
	}

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		// Simulate work that takes longer than the call context lives.
		select {
		case <-time.After(150 * time.Millisecond):
			return SubAgentResult{Text: "survived"}, nil
		case <-ctx.Done():
			return SubAgentResult{Text: ""}, ctx.Err()
		}
	}

	callCtx, callCancel := context.WithCancel(context.Background())
	id, err := m.Launch(callCtx, runner, "worker", "slow task", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	// Cancel the foreground/call context immediately — the job must
	// keep running.
	callCancel()

	waitForJob(t, m, id, 2*time.Second)

	// Deliver fires after the job's status flips, so completion does
	// not imply delivery — poll briefly (the same race the usage test
	// fixed; a slow Windows runner exposed this one too).
	deadline := time.Now().Add(2 * time.Second)
	for !completed.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !completed.Load() {
		t.Fatal("background job did not complete; it was likely cancelled by the call context")
	}
	st, _ := m.Status(id)
	if st.Status != BGStatusCompleted {
		t.Errorf("status = %q, want completed (job should survive call-context cancellation)", st.Status)
	}
	if st.Error != "" {
		t.Errorf("unexpected error: %s", st.Error)
	}
}

// TestBackgroundJobs_TimeoutBounds verifies the job's own timeout still
// applies and is independent of the call context.
func TestBackgroundJobs_TimeoutBounds(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var errMu sync.Mutex
	var gotErr error
	m.Deliver = func(job BackgroundJobStatus, res string, err error) {
		errMu.Lock()
		gotErr = err
		errMu.Unlock()
	}

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		<-ctx.Done()
		return SubAgentResult{Text: ""}, ctx.Err()
	}

	id, err := m.Launch(context.Background(), runner, "worker", "hang", "x", SubAgentParams{Role: "worker"}, 80*time.Millisecond, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	// Deliver runs after the finished flag flips; drain it before asserting.
	deadline := time.Now().Add(2 * time.Second)
	errMu.Lock()
	for gotErr == nil && time.Now().Before(deadline) {
		errMu.Unlock()
		time.Sleep(2 * time.Millisecond)
		errMu.Lock()
	}
	stillNil := gotErr == nil
	errMu.Unlock()
	if stillNil {
		t.Error("expected a timeout error, got nil")
	}

	// The status must read failed, not just "some error happened" —
	// snapshot may run before or after Deliver, so poll briefly for the
	// terminal state rather than asserting immediately.
	deadlineStatus := time.Now().Add(2 * time.Second)
	for {
		st, _ := m.Status(id)
		if st.Status == BGStatusFailed {
			break
		}
		if !time.Now().Before(deadlineStatus) {
			t.Errorf("status = %q, want failed (timeout)", st.Status)
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestBackgroundJobs_Cancel verifies explicit cancellation via Cancel.
func TestBackgroundJobs_Cancel(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		<-ctx.Done()
		return SubAgentResult{Text: ""}, ctx.Err()
	}

	id, err := m.Launch(context.Background(), runner, "worker", "long", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}

	if !m.Cancel(id) {
		t.Fatal("Cancel returned false for known job")
	}
	waitForJob(t, m, id, 2*time.Second)

	st, _ := m.Status(id)
	if st.Status != BGStatusCancelled {
		t.Errorf("status = %q, want cancelled", st.Status)
	}
}

// TestBackgroundJobs_OnUsage verifies usage is attributed on completion.
func TestBackgroundJobs_OnUsage(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var attributed types.Usage
	var mu sync.Mutex
	m.OnUsage = func(u types.Usage) {
		mu.Lock()
		attributed.PromptTokens += u.PromptTokens
		attributed.CompletionTokens += u.CompletionTokens
		attributed.TotalTokens += u.TotalTokens
		mu.Unlock()
	}

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		run.AddUsage(types.Usage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150})
		return SubAgentResult{Text: "ok"}, nil
	}

	id, err := m.Launch(context.Background(), runner, "worker", "u", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	// OnUsage fires after the job's status flips, so completion does
	// not imply attribution — poll briefly for it (a slow Windows
	// runner exposed this race).
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		total := attributed.TotalTokens
		mu.Unlock()
		if total == 150 || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if attributed.TotalTokens != 150 {
		t.Errorf("attributed total tokens = %d, want 150", attributed.TotalTokens)
	}
}

// TestBackgroundJobs_OnUsageDeltaLiveAttribution pins live background usage:
// deltas reported while the job runs reach OnUsageDelta as they happen, and
// completion does not report the same usage a second time through OnUsage.
func TestBackgroundJobs_OnUsageDeltaLiveAttribution(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var mu sync.Mutex
	var deltas []types.Usage
	var completedUsage []types.Usage
	m.OnUsageDelta = func(u types.Usage) {
		mu.Lock()
		deltas = append(deltas, u)
		mu.Unlock()
	}
	m.OnUsage = func(u types.Usage) {
		mu.Lock()
		completedUsage = append(completedUsage, u)
		mu.Unlock()
	}
	completed := make(chan struct{})
	m.Deliver = func(job BackgroundJobStatus, res string, err error) {
		close(completed)
	}

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		run.AddUsage(types.Usage{PromptTokens: 40, CompletionTokens: 60, TotalTokens: 100})
		run.AddUsage(types.Usage{TotalTokens: 50})
		return SubAgentResult{Text: "ok"}, nil
	}

	id, err := m.Launch(context.Background(), runner, "worker", "u", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	// Deliver runs after the completion usage hook, so waiting for it proves
	// OnUsage had its chance and stayed silent.
	select {
	case <-completed:
	case <-time.After(2 * time.Second):
		t.Fatal("job was not delivered within 2s")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(deltas) != 2 {
		t.Fatalf("OnUsageDelta received %d deltas, want 2: %+v", len(deltas), deltas)
	}
	var sum types.Usage
	for _, d := range deltas {
		sum.Accumulate(d)
	}
	if sum.TotalTokens != 150 || sum.PromptTokens != 40 || sum.CompletionTokens != 60 {
		t.Errorf("summed deltas = %+v, want prompt 40 completion 60 total 150", sum)
	}
	if len(completedUsage) != 0 {
		t.Errorf("OnUsage fired %d times at completion, want 0 (usage already reported live): %+v", len(completedUsage), completedUsage)
	}
}

// TestBackgroundJobs_MaxConcurrent verifies the concurrency cap rejects
// excess launches.
func TestBackgroundJobs_MaxConcurrent(t *testing.T) {
	m := newTestManager()
	defer m.Close()
	m.MaxConcurrent = 1

	block := make(chan struct{})
	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		<-block
		return SubAgentResult{Text: "ok"}, nil
	}

	if _, err := m.Launch(context.Background(), runner, "worker", "a", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{}); err != nil {
		t.Fatalf("first Launch: %v", err)
	}
	_, err := m.Launch(context.Background(), runner, "worker", "b", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err == nil {
		t.Fatal("expected concurrency-limit error on second launch, got nil")
	}
	close(block)
}

// TestBackgroundJobs_CloseCancels verifies Close cancels in-flight jobs.
func TestBackgroundJobs_CloseCancels(t *testing.T) {
	m := newTestManager()

	cancelled := make(chan struct{})
	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		<-ctx.Done()
		close(cancelled)
		return SubAgentResult{Text: ""}, ctx.Err()
	}

	if _, err := m.Launch(context.Background(), runner, "worker", "long", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{}); err != nil {
		t.Fatalf("Launch: %v", err)
	}

	m.Close()

	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight job was not cancelled by Close")
	}
}

// TestBackgroundJobs_RunnerError verifies a runner error is reported as
// failed and delivered.
func TestBackgroundJobs_RunnerError(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var got jobResult
	var delivered bool
	var mu sync.Mutex
	m.Deliver = func(job BackgroundJobStatus, res string, err error) {
		mu.Lock()
		got = jobResult{job.Role, job.Description, res, err}
		delivered = true
		mu.Unlock()
	}

	boom := errors.New("boom")
	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		return SubAgentResult{Text: ""}, boom
	}

	id, err := m.Launch(context.Background(), runner, "worker", "fail", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	// Terminal status is set before Deliver is called (status is what
	// waitForJob observes), so waiting for the status alone races the
	// delivery on a slow runner: poll for the delivery itself.
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		done := delivered
		mu.Unlock()
		if done {
			break
		}
		if !time.Now().Before(deadline) {
			t.Fatalf("job %s was not delivered within 2s", id)
		}
		time.Sleep(time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if !errors.Is(got.err, boom) {
		t.Errorf("delivered err = %v, want boom", got.err)
	}
	st, _ := m.Status(id)
	if st.Status != BGStatusFailed {
		t.Errorf("status = %q, want failed", st.Status)
	}
}

// TestBackgroundJobs_SessionHooksFireOutsideLoop covers the between-runs
// completion path: with no loop hook installed, the session-scoped fallback
// must still announce start and end so the UI can clear the pane row.
func TestBackgroundJobs_SessionHooksFireOutsideLoop(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	startCh := make(chan worldEvent, 1)
	endCh := make(chan worldEvent, 1)
	m.SetSessionHooks(
		func(id, role, model, prompt string, world SubAgentWorld) {
			startCh <- worldEvent{id: id, world: world}
		},
		func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld) {
			endCh <- worldEvent{id: id, world: world}
		},
	)

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		run.ReportWorld(SubAgentWorld{Resolved: "worktree"})
		run.NotifyStart("test-model")
		return SubAgentResult{Text: "done"}, nil
	}
	id, err := m.Launch(context.Background(), runner, "worker", "task", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}

	select {
	case got := <-startCh:
		if got.id != id {
			t.Errorf("start id = %q, want %q", got.id, id)
		}
		if got.world.Resolved != "worktree" {
			t.Errorf("start world = %+v, want worktree", got.world)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session start hook did not fire")
	}
	select {
	case got := <-endCh:
		if got.id != id {
			t.Errorf("end id = %q, want %q", got.id, id)
		}
		if got.world.Resolved != "worktree" {
			t.Errorf("end world = %+v, want worktree", got.world)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session end hook did not fire")
	}
}

// worldEvent carries a hook id plus the resolved world a test asserted on.
type worldEvent struct {
	id    string
	world SubAgentWorld
}

// TestBackgroundJobs_LoopHooksTakePrecedence pins the no-duplicate guarantee:
// while a loop is live, only its broker hooks fire; session fallbacks stay
// silent.
func TestBackgroundJobs_LoopHooksTakePrecedence(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	loopEnd := make(chan string, 1)
	m.SetLoopHooks(nil, func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld) {
		loopEnd <- id
	})

	var sessionEnd atomic.Int32
	m.SetSessionHooks(nil, func(id, role, model, prompt, result string, dur time.Duration, err string, world SubAgentWorld) {
		sessionEnd.Add(1)
	})

	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		return SubAgentResult{Text: "done"}, nil
	}
	id, err := m.Launch(context.Background(), runner, "worker", "task", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}

	select {
	case got := <-loopEnd:
		if got != id {
			t.Errorf("loop end id = %q, want %q", got, id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("loop end hook did not fire")
	}
	if got := sessionEnd.Load(); got != 0 {
		t.Errorf("session end hook fired %d times while a loop hook was live", got)
	}
}

// TestBackgroundJobs_List verifies List returns snapshots for multiple
// jobs.
func TestBackgroundJobs_List(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var wg sync.WaitGroup
	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		defer wg.Done()
		return SubAgentResult{Text: prompt}, nil
	}
	for i := 0; i < 3; i++ {
		wg.Add(1)
		if _, err := m.Launch(context.Background(), runner, "worker", "t", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{}); err != nil {
			t.Fatalf("Launch %d: %v", i, err)
		}
	}
	wg.Wait()

	// The runner returning does not imply the status flipped — the
	// manager's post-run bookkeeping trails the runner (status, then
	// Deliver/usage). Poll until the statuses settle; a slow Windows
	// runner exposed the race.
	deadline := time.Now().Add(2 * time.Second)
	var list []BackgroundJobStatus
	for {
		list = m.List()
		settled := len(list) == 3
		for _, st := range list {
			if st.Status == BGStatusRunning {
				settled = false
			}
		}
		if settled || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(list) != 3 {
		t.Errorf("List returned %d jobs, want 3", len(list))
	}
	for _, st := range list {
		if st.Status != BGStatusCompleted {
			t.Errorf("job %s status = %q, want completed", st.ID, st.Status)
		}
	}
}

func waitForJob(t *testing.T, m *BackgroundJobs, id string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st, ok := m.Status(id)
		if ok && st.Status != BGStatusRunning {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish within %v", id, timeout)
}

func TestBackgroundJobs_CloseAndWaitJoinsRunningJobs(t *testing.T) {
	m := newTestManager()

	// The runner stays mid-flight after cancellation until released:
	// CloseAndWait must not report done while it is still running.
	release := make(chan struct{})
	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		<-ctx.Done()
		<-release
		return SubAgentResult{Text: ""}, ctx.Err()
	}

	if _, err := m.Launch(context.Background(), runner, "worker", "long", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{}); err != nil {
		t.Fatalf("Launch: %v", err)
	}

	waited := make(chan bool, 1)
	go func() { waited <- m.CloseAndWait(2 * time.Second) }()

	// Cancelled but still in flight: no result yet.
	select {
	case got := <-waited:
		t.Fatalf("CloseAndWait returned %v while the job goroutine was still running", got)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	if got := <-waited; !got {
		t.Error("CloseAndWait = false after the job finished, want true")
	}
}

func TestBackgroundJobs_CloseAndWaitReturnsTrueWhenJobsFinish(t *testing.T) {
	m := newTestManager()

	done := make(chan struct{})
	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		<-ctx.Done()
		close(done)
		return SubAgentResult{Text: ""}, ctx.Err()
	}

	if _, err := m.Launch(context.Background(), runner, "worker", "long", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{}); err != nil {
		t.Fatalf("Launch: %v", err)
	}

	// Cancel first so the runner unblocks, then wait: the job's goroutine
	// must have finished before CloseAndWait reports true.
	m.Close()
	<-done
	if !m.CloseAndWait(2 * time.Second) {
		t.Error("CloseAndWait = false with no running jobs, want true")
	}
}

// TestBackgroundJobs_CloseAndWaitIgnoresRehydratedTerminalJobs pins that a
// rehydrated terminal record (finished, no done channel — there is no
// goroutine to join) is not counted as running: a timeout of 0 skips the
// wait and reports done.
func TestBackgroundJobs_CloseAndWaitIgnoresRehydratedTerminalJobs(t *testing.T) {
	m := newTestManager()
	defer m.Close()
	m.mu.Lock()
	m.jobs["bg-1"] = &backgroundJob{id: "bg-1", finished: true, status: BGStatusCompleted}
	m.mu.Unlock()
	if !m.CloseAndWait(0) {
		t.Error("CloseAndWait(0) = false with only rehydrated terminal jobs, want true")
	}
}

func TestBackgroundJobs_CloseAndWaitTimesOut(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	blocked := make(chan struct{})
	runner := func(ctx context.Context, run SubAgentRun, prompt string, p SubAgentParams) (SubAgentResult, error) {
		close(blocked)
		// Ignores cancellation: a wedged sub-agent the bound exists for.
		<-make(chan struct{})
		return SubAgentResult{Text: ""}, nil
	}

	if _, err := m.Launch(context.Background(), runner, "worker", "wedged", "x", SubAgentParams{Role: "worker"}, 0, SubAgentWorld{}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	<-blocked

	if m.CloseAndWait(10 * time.Millisecond) {
		t.Error("CloseAndWait = true with a wedged job, want false (the bound expired)")
	}
}

func TestBackgroundJobs_CloseAndWaitNoJobs(t *testing.T) {
	m := newTestManager()
	if !m.CloseAndWait(2 * time.Second) {
		t.Error("CloseAndWait = false with no jobs at all, want true")
	}
}

// TestBackgroundJobs_SeedsWorldFromCallContext pins the shared direct lane's
// background path: a world the caller already resolved (no retained body will
// overwrite it) reaches the job's start event instead of staying empty.
func TestBackgroundJobs_SeedsWorldFromCallContext(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	startCh := make(chan SubAgentWorld, 1)
	m.SetSessionHooks(
		func(id, role, model, prompt string, world SubAgentWorld) { startCh <- world },
		nil,
	)

	callWorld := SubAgentWorld{Resolved: "shared"}

	runner := func(_ context.Context, run SubAgentRun, _ string, _ SubAgentParams) (SubAgentResult, error) {
		run.NotifyStart("test-model")
		return SubAgentResult{Text: "done"}, nil
	}
	if _, err := m.Launch(context.Background(), runner, "worker", "task", "x", SubAgentParams{Role: "worker"}, 0, callWorld); err != nil {
		t.Fatalf("Launch: %v", err)
	}

	select {
	case got := <-startCh:
		if got.Resolved != "shared" {
			t.Fatalf("start world = %+v, want shared", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session start hook did not fire")
	}
}

// TestBackgroundJobs_CompletionWakeHook pins yaah-ul4w: a terminal job
// invokes the session's wake callback with its result and a short summary,
// independently of the Deliver follow-up contract.
func TestBackgroundJobs_CompletionWakeHook(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	type wakeCall struct {
		job    BackgroundJobStatus
		result string
		err    error
	}
	calls := make(chan wakeCall, 1)
	m.SetWakeHook(func(job BackgroundJobStatus, result string, err error) bool {
		calls <- wakeCall{job, result, err}
		return true
	})

	runner := func(context.Context, SubAgentRun, string, SubAgentParams) (SubAgentResult, error) {
		return SubAgentResult{Text: "the report"}, nil
	}
	id, err := m.Launch(context.Background(), runner, "reviewer", "task", "x", SubAgentParams{}, 0, SubAgentWorld{})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	select {
	case got := <-calls:
		if got.result != "the report" || got.err != nil {
			t.Errorf("wake got result %q err %v", got.result, got.err)
		}
		if got.job.ID != id || got.job.Status != BGStatusCompleted {
			t.Errorf("wake job = %+v, want terminal %s", got.job, id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("completion wake hook did not fire")
	}
}
