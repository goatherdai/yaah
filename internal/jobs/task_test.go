package jobs

// Tests for the task entry point on the background job registry (bead
// yaah-w0bd): a job whose work is one function call rather than a sub-agent
// dispatch, which is what workflow_run's background mode launches. The task
// tests pin the parts that must NOT be weaker than a dispatch job — root-derived
// cancellation, terminal status, the durable record, the wake, the paged result
// — and the parts that must be different: no dispatch-only bookkeeping.

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/types"
)

// staticTask is the common fixture: a task that returns a fixed report.
func staticTask(kind, desc, report string) Task {
	return Task{
		Kind:        kind,
		Description: desc,
		Run:         func(context.Context) (string, error) { return report, nil },
	}
}

// TestLaunchTask_CompletesWithoutDispatchBookkeeping pins the shared lifecycle
// (terminal status, wake, paged retained result) and the deliberate omissions: a
// task is not a sub-agent dispatch, so it fires no sub-agent end event, hands
// over no usage, and is never delivered as a dispatch attempt.
func TestLaunchTask_CompletesWithoutDispatchBookkeeping(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var (
		mu        sync.Mutex
		delivered int
		ended     int
		woke      int
		wokeRes   string
		usage     int
	)
	m.Deliver = func(BackgroundJobStatus, string, error) {
		mu.Lock()
		delivered++
		mu.Unlock()
	}
	m.SetLoopHooks(
		func(string, string, string, string, SubAgentWorld) {},
		func(string, string, string, string, string, time.Duration, string, SubAgentWorld) {
			mu.Lock()
			ended++
			mu.Unlock()
		},
	)
	m.OnUsage = func(types.Usage) { usage++ }
	m.SetWakeHook(func(job BackgroundJobStatus, result string, err error) bool {
		mu.Lock()
		woke++
		wokeRes = result
		mu.Unlock()
		return true
	})

	const report = "status: succeeded\nreason: -\noutputs: 3\n"
	id, err := m.LaunchTask(context.Background(), staticTask(TaskKindWorkflow, "workflow seq.yaml", report), 0)
	if err != nil {
		t.Fatalf("LaunchTask: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	// The wake fires from the job goroutine after the terminal flip; drain it.
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		done := woke > 0
		mu.Unlock()
		if done || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	mu.Lock()
	gotDelivered, gotEnded, gotWoke, gotRes, gotUsage := delivered, ended, woke, wokeRes, usage
	mu.Unlock()

	st, ok := m.Status(id)
	if !ok {
		t.Fatalf("task job %s is unknown to status", id)
	}
	if st.Status != BGStatusCompleted || st.StillRunning {
		t.Errorf("status = %+v, want a terminal completed job", st)
	}
	// The kind travels in the role field, which is what the durable record and
	// the completion envelope carry too.
	if st.Role != TaskKindWorkflow {
		t.Errorf("role = %q, want the task kind %q", st.Role, TaskKindWorkflow)
	}
	if !st.ResultAvailable || st.Result != report || st.ResultTotalBytes != len(report) {
		t.Errorf("result = %q (available=%v total=%d), want the whole report", st.Result, st.ResultAvailable, st.ResultTotalBytes)
	}
	if gotWoke != 1 || gotRes != report {
		t.Errorf("wake = %d with result %q, want exactly 1 carrying the report", gotWoke, gotRes)
	}
	if gotDelivered != 0 {
		t.Errorf("Deliver ran %d times for a task job; it records dispatch attempts", gotDelivered)
	}
	if gotEnded != 0 {
		t.Errorf("sub-agent end hook ran %d times for a task job, which published no start", gotEnded)
	}
	if gotUsage != 0 {
		t.Errorf("usage attribution ran %d times for a task job, which spends no sub-agent tokens", gotUsage)
	}

	// The full report stays pageable, exactly as a dispatch job's does.
	page, ok := m.ResultPage(id, len("status: "), 9)
	if !ok || page.Text != "succeeded" {
		t.Errorf("ResultPage = %q (ok=%v), want the page inside the retained report", page.Text, ok)
	}
}

// TestLaunchTask_SurvivesCallContextCancellation pins the registry's core
// promise for tasks too: the job's cancellation comes from the session root, not
// from the tool call that started it, or the work would die the instant the call
// returned — which for a background run is the entire point.
func TestLaunchTask_SurvivesCallContextCancellation(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	var completed atomic.Bool
	m.SetWakeHook(func(job BackgroundJobStatus, result string, err error) bool {
		completed.Store(result == "survived")
		return true
	})
	callCtx, callCancel := context.WithCancel(context.Background())
	task := Task{Kind: TaskKindWorkflow, Description: "slow run", Run: func(ctx context.Context) (string, error) {
		select {
		case <-time.After(150 * time.Millisecond):
			return "survived", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}}
	id, err := m.LaunchTask(callCtx, task, 0)
	if err != nil {
		t.Fatalf("LaunchTask: %v", err)
	}
	// The dispatching call is over; the run must not be.
	callCancel()
	waitForJob(t, m, id, 2*time.Second)

	if st, ok := m.Status(id); !ok || st.Status != BGStatusCompleted {
		t.Fatalf("status = %+v (ok=%v), want completed despite the call context dying", st, ok)
	}
	deadline := time.Now().Add(time.Second)
	for !completed.Load() && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if !completed.Load() {
		t.Error("the completed run was never woken with its result")
	}
}

// TestLaunchTask_CancelIsHonest pins cancel's two honest answers: it reaches a
// running task (which then reports cancelled, not failed), and it does nothing
// to a task that already finished rather than claiming a stop.
func TestLaunchTask_CancelIsHonest(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	started := make(chan struct{})
	task := Task{Kind: TaskKindWorkflow, Description: "cancellable run", Run: func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}}
	id, err := m.LaunchTask(context.Background(), task, 0)
	if err != nil {
		t.Fatalf("LaunchTask: %v", err)
	}
	<-started
	if !m.Cancel(id) {
		t.Fatal("Cancel reported false for a running task")
	}
	waitForJob(t, m, id, 2*time.Second)
	st, _ := m.Status(id)
	if st.Status != BGStatusCancelled {
		t.Errorf("status after cancel = %q, want %q", st.Status, BGStatusCancelled)
	}
	if m.Cancel(id) {
		t.Error("Cancel reported true for a task that had already stopped")
	}
}

// TestLaunchTask_WaitReportsStillRunning pins the honesty the management tool
// depends on: a wait that gives up leaves the job described as running, and the
// terminal state arrives later.
func TestLaunchTask_WaitReportsStillRunning(t *testing.T) {
	m := newTestManager()
	defer m.Close()

	release := make(chan struct{})
	task := Task{Kind: TaskKindWorkflow, Description: "long run", Run: func(context.Context) (string, error) {
		<-release
		return "late report", nil
	}}
	id, err := m.LaunchTask(context.Background(), task, 0)
	if err != nil {
		t.Fatalf("LaunchTask: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	st, ok := m.Wait(ctx, id)
	if !ok {
		t.Fatalf("task job %s is unknown to wait", id)
	}
	if !st.StillRunning || st.Status != BGStatusRunning {
		t.Errorf("wait on a running task = %+v, want still_running with running status", st)
	}
	close(release)
	waitForJob(t, m, id, 2*time.Second)
	if st, _ = m.Wait(context.Background(), id); st.Status != BGStatusCompleted || st.Result != "late report" {
		t.Errorf("wait after completion = %+v, want the completed report", st)
	}
}

// TestLaunchTask_SharesTheConcurrencyBoundAndIDSpace pins that a task job is a
// peer of a dispatch job, not a parallel universe: it counts against
// MaxConcurrent, its refusal names the work kind, and the two entry points mint
// ids from one sequence so bg-N always names one job.
func TestLaunchTask_SharesTheConcurrencyBoundAndIDSpace(t *testing.T) {
	m := newTestManager()
	defer m.Close()
	m.MaxConcurrent = 1

	release := make(chan struct{})
	first, err := m.LaunchTask(context.Background(), Task{
		Kind: TaskKindWorkflow, Description: "holding the slot",
		Run: func(context.Context) (string, error) { <-release; return "ok", nil },
	}, 0)
	if err != nil {
		t.Fatalf("LaunchTask: %v", err)
	}
	if first != "bg-1" {
		t.Errorf("first task id = %q, want bg-1", first)
	}
	// A second task job waits behind it...
	if _, err := m.LaunchTask(context.Background(), staticTask(TaskKindWorkflow, "second", "ok"), 0); err == nil {
		t.Fatal("a second task job was accepted while at the concurrency bound")
	} else if !strings.Contains(err.Error(), TaskKindWorkflow) || !strings.Contains(err.Error(), "concurrency limit") {
		t.Errorf("refusal = %q, want it to name the work kind and the limit", err)
	}
	// ...and so does a dispatch, which shares the same bound.
	runner := func(context.Context, SubAgentRun, string, SubAgentParams) (SubAgentResult, error) {
		return SubAgentResult{Text: "ok"}, nil
	}
	if _, err := m.Launch(context.Background(), runner, "developer", "second", "x", SubAgentParams{}, 0, SubAgentWorld{}); err == nil {
		t.Fatal("a dispatch was accepted while a task job held the only slot")
	}

	close(release)
	waitForJob(t, m, first, 2*time.Second)
	next, err := m.LaunchTask(context.Background(), staticTask(TaskKindWorkflow, "third", "ok"), 0)
	if err != nil {
		t.Fatalf("LaunchTask after the slot freed: %v", err)
	}
	if next != "bg-2" {
		t.Errorf("id after a task job = %q, want bg-2 from the shared sequence", next)
	}
}

// TestLaunchTask_RefusesNilWork pins the shape a caller with no work cannot
// get: an error, and no job minted behind it.
func TestLaunchTask_RefusesNilWork(t *testing.T) {
	m := newTestManager()
	defer m.Close()
	if _, err := m.LaunchTask(context.Background(), Task{Kind: TaskKindWorkflow}, 0); err == nil {
		t.Fatal("LaunchTask accepted a task with no Run")
	}
	if _, ok := m.Status("bg-1"); ok {
		t.Error("a refused task still minted a job")
	}
}

// TestLaunchTask_PersistAndRehydrate pins that a task job's terminal record is
// as durable as a dispatch job's: the kind survives in the stored role, the
// whole report stays readable, and a resumed manager answers status/wait/page
// for a run it never executed.
func TestLaunchTask_PersistAndRehydrate(t *testing.T) {
	store := newMemoryJobStore()
	m := NewSessionBackgroundJobs("sess-1", store)
	defer m.Close()

	const report = "status: succeeded\nreason: -\nnodes: 3\n"
	id, err := m.LaunchTask(context.Background(), staticTask(TaskKindWorkflow, "workflow seq.yaml", report), 0)
	if err != nil {
		t.Fatalf("LaunchTask: %v", err)
	}
	waitForJob(t, m, id, 2*time.Second)

	stored := store.waitForDelivered(t, id)
	if stored.Role != TaskKindWorkflow {
		t.Errorf("stored role = %q, want the kind %q to survive", stored.Role, TaskKindWorkflow)
	}
	if stored.Result != report || !stored.ResultAvailable || stored.Status != BGStatusCompleted {
		t.Fatalf("stored record = %+v, want the whole completed report", stored)
	}

	resumed := NewSessionBackgroundJobs("sess-1", store)
	defer resumed.Close()
	if err := resumed.Rehydrate(context.Background()); err != nil {
		t.Fatalf("Rehydrate: %v", err)
	}
	st, ok := resumed.Status(id)
	if !ok || st.StillRunning || st.Status != BGStatusCompleted {
		t.Fatalf("rehydrated status = %+v (ok=%v), want a terminal completed run", st, ok)
	}
	if st.Role != TaskKindWorkflow {
		t.Errorf("rehydrated role = %q, want %q", st.Role, TaskKindWorkflow)
	}
	start := time.Now()
	if st, ok := resumed.Wait(context.Background(), id); !ok || st.Status != BGStatusCompleted {
		t.Fatalf("wait on a rehydrated run = %+v (ok=%v)", st, ok)
	}
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Errorf("Wait on a rehydrated terminal task took %v; it has no goroutine to join", elapsed)
	}
	page, ok := resumed.ResultPage(id, 0, len("status: succeeded"))
	if !ok || page.Text != "status: succeeded" || page.Total != len(report) {
		t.Errorf("rehydrated page = %q (total=%d, ok=%v), want the head of the whole report", page.Text, page.Total, ok)
	}
}
