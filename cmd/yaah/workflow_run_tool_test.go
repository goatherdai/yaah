package yaah

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/jobs"
)

// Tests for the workflow_run tool (workflow-in-session Scope B, piece A). The
// runner seam is the same deterministic closure the run command's tests use
// (swapRunRunner), so a golden run makes no model calls and never sleeps.

func TestWorkflowRunToolNameAndDescription(t *testing.T) {
	var tool WorkflowRunTool
	if got := tool.Name(); got != "workflow_run" {
		t.Errorf("Name() = %q, want workflow_run", got)
	}
	if got := tool.Description(); strings.TrimSpace(got) == "" {
		t.Error("Description() is empty: prompts/tools/workflow_run.md is missing")
	}
}

// TestWorkflowRunToolSchema pins the advertised shape: spec is required and
// strict is optional, and both parse out of the raw schema.
func TestWorkflowRunToolSchema(t *testing.T) {
	var tool WorkflowRunTool
	var schema struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.Schema(), &schema); err != nil {
		t.Fatalf("Schema() is not valid JSON: %v", err)
	}
	if schema.Type != "object" {
		t.Errorf("schema type = %q, want object", schema.Type)
	}
	if got := schema.Properties["spec"].Type; got != "string" {
		t.Errorf("spec type = %q, want string", got)
	}
	if got := schema.Properties["strict"].Type; got != "boolean" {
		t.Errorf("strict type = %q, want boolean", got)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "spec" {
		t.Errorf("required = %v, want [spec]", schema.Required)
	}

	// The model's payload parses with strict present and absent.
	var p struct {
		Spec   string `json:"spec"`
		Strict bool   `json:"strict"`
	}
	if err := json.Unmarshal([]byte(`{"spec":"a.yaml","strict":true}`), &p); err != nil {
		t.Fatalf("payload with strict did not parse: %v", err)
	}
	if p.Spec != "a.yaml" || !p.Strict {
		t.Errorf("parsed payload = %+v, want {a.yaml true}", p)
	}
}

// TestWorkflowRunToolRunsGoldenSpec pins the happy path: a golden document
// runs and the tool returns the command's report rather than an error.
func TestWorkflowRunToolRunsGoldenSpec(t *testing.T) {
	calls := 0
	swapRunRunner(t, echoRunner("done: "), &calls)

	var tool WorkflowRunTool
	out, err := tool.Execute(context.Background(), `{"spec":"`+wfGoldens+`sequential.yaml","strict":false,"params":["task=verify"]}`)
	if err != nil {
		t.Fatalf("Execute returned an error for a golden spec: %v\nreport:\n%s", err, out)
	}
	if strings.TrimSpace(out) == "" {
		t.Fatal("Execute returned an empty report")
	}
	if !strings.Contains(out, "status") {
		t.Errorf("report does not name the run status:\n%s", out)
	}
}

// TestWorkflowRunToolRefusesMissingSpec pins the failure path: a spec path
// that does not exist surfaces to the caller instead of yielding a silent
// empty report.
func TestWorkflowRunToolRefusesMissingSpec(t *testing.T) {
	swapRunRunner(t, echoRunner(""), nil)

	var tool WorkflowRunTool
	out, err := tool.Execute(context.Background(), `{"spec":"testdata/does-not-exist.yaml"}`)
	if err == nil && strings.TrimSpace(out) == "" {
		t.Fatal("missing spec produced neither an error nor a report")
	}
}

// TestWorkflowRunToolRejectsUnknownArgs pins the strict-key contract every
// tool shares: a typo is refused, not ignored.
func TestWorkflowRunToolRejectsUnknownArgs(t *testing.T) {
	var tool WorkflowRunTool
	if _, err := tool.Execute(context.Background(), `{"spec":"a.yaml","strcit":true}`); err == nil {
		t.Fatal("expected a refusal for an unknown argument key")
	}
}

// TestWorkflowRunToolDoc_NamesEverySchemaProperty mirrors the internal/tools
// doc-parity standard for a tool that lives in cmd/yaah (and so cannot join
// allBuiltinTools): the model-facing doc must name every schema property so
// argument semantics stay in one place.
func TestWorkflowRunToolDoc_NamesEverySchemaProperty(t *testing.T) {
	var tool WorkflowRunTool
	doc := tool.Description()
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(tool.Schema(), &schema); err != nil {
		t.Fatalf("Schema() is not valid JSON: %v", err)
	}
	for prop := range schema.Properties {
		if !strings.Contains(doc, prop) {
			t.Errorf("doc does not name schema property %q", prop)
		}
	}
}

// Tests for background mode (bead yaah-w0bd). The registry is a real
// jobs.BackgroundJobs with no store — the same in-memory manager a session
// without a database runs — so these pin the wiring, not the registry's own
// lifecycle (internal/jobs/task_test.go owns that).

// blockingRunner returns a runner that starts the given number of runs and then
// holds until release is closed or the run's context ends. It makes "the call
// returned while the run was still going" an observable fact rather than a
// timing hope.
func blockingRunner(started chan<- struct{}, release <-chan struct{}) jobs.TaskRunner {
	return func(ctx context.Context, run jobs.SubAgentRun, _ string, _ jobs.SubAgentParams) (jobs.SubAgentResult, error) {
		if started != nil {
			select {
			case started <- struct{}{}:
			default:
			}
		}
		select {
		case <-release:
			return jobs.SubAgentResult{Text: "done"}, nil
		case <-ctx.Done():
			return jobs.SubAgentResult{}, ctx.Err()
		}
	}
}

// TestWorkflowRunToolBackgroundReturnsHandleImmediately pins the whole point of
// the bead: the run is still blocked when the call returns, the call hands back
// a job handle instead of the report, and the registry knows the job.
func TestWorkflowRunToolBackgroundReturnsHandleImmediately(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	swapRunRunner(t, blockingRunner(started, release), nil)

	mgr := jobs.NewBackgroundJobs()
	defer mgr.Close()
	tool := &WorkflowRunTool{Jobs: mgr}

	type execOut struct {
		out string
		err error
	}
	done := make(chan execOut, 1)
	go func() {
		out, err := tool.Execute(context.Background(), `{"spec":"`+wfGoldens+`sequential.yaml","params":["task=verify"],"background":true}`)
		done <- execOut{out, err}
	}()

	var got execOut
	select {
	case got = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("background Execute never returned while the run was blocked: the call held the turn")
	}
	if got.err != nil {
		t.Fatalf("Execute returned an error for a background run: %v\nresult:\n%s", got.err, got.out)
	}
	var handle struct {
		Status string `json:"status"`
		JobID  string `json:"job_id"`
		Label  string `json:"label"`
	}
	if err := json.Unmarshal([]byte(got.out), &handle); err != nil {
		t.Fatalf("background result is not a job handle: %v\n%s", err, got.out)
	}
	if handle.Status != "running" {
		t.Errorf("handle status = %q, want running", handle.Status)
	}
	if handle.JobID == "" {
		t.Fatalf("handle carries no job_id: %s", got.out)
	}
	if !strings.Contains(handle.Label, "sequential.yaml") || !strings.Contains(handle.Label, "workflow") {
		t.Errorf("handle label = %q, want it to name the workflow and its document", handle.Label)
	}

	// The run is genuinely in flight behind that handle.
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the background run never reached its first dispatch")
	}
	st, ok := mgr.Status(handle.JobID)
	if !ok || !st.StillRunning || st.Status != jobs.BGStatusRunning {
		t.Fatalf("job snapshot while the run is blocked = %+v (ok=%v), want a running job", st, ok)
	}
	if st.Role != jobs.TaskKindWorkflow {
		t.Errorf("job role = %q, want %q so subagent_jobs names the work kind", st.Role, jobs.TaskKindWorkflow)
	}

	// Let it finish: the terminal snapshot carries the run's report, and the
	// whole of it is still readable page by page after the fact.
	close(release)
	waitCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	terminal, ok := mgr.Wait(waitCtx, handle.JobID)
	if !ok {
		t.Fatalf("job %s vanished before completing", handle.JobID)
	}
	if terminal.StillRunning || terminal.Status != jobs.BGStatusCompleted {
		t.Fatalf("terminal snapshot = %+v, want completed", terminal)
	}
	if !terminal.ResultAvailable || !strings.Contains(terminal.Result, "status") {
		t.Fatalf("terminal result = %q, want the run report", terminal.Result)
	}
	page, ok := mgr.ResultPage(handle.JobID, 0, 10)
	if !ok || page.Total != terminal.ResultTotalBytes || page.Offset != 0 {
		t.Errorf("ResultPage head = %q (total=%d, ok=%v), want a page of the same %d-byte report", page.Text, page.Total, ok, terminal.ResultTotalBytes)
	}
}

// TestWorkflowRunToolBlockingIsStillTheDefault pins that background is opt-in:
// the same call without the flag returns the report in the same call, and no
// job is minted for it.
func TestWorkflowRunToolBlockingIsStillTheDefault(t *testing.T) {
	swapRunRunner(t, echoRunner("done: "), nil)
	mgr := jobs.NewBackgroundJobs()
	defer mgr.Close()
	tool := &WorkflowRunTool{Jobs: mgr}

	out, err := tool.Execute(context.Background(), `{"spec":"`+wfGoldens+`sequential.yaml","params":["task=verify"],"background":false}`)
	if err != nil {
		t.Fatalf("blocking Execute returned an error: %v\nreport:\n%s", err, out)
	}
	if !strings.Contains(out, "status") {
		t.Errorf("blocking result is not the run report:\n%s", out)
	}
	if list := mgr.List(); len(list) != 0 {
		t.Errorf("a blocking run minted %d background jobs", len(list))
	}
}

// TestWorkflowRunToolBackgroundRefusedWithoutRegistry pins the honest refusal:
// a caller that asked for a handle is told the composition has no registry
// rather than being silently handed a held turn, and nothing runs.
func TestWorkflowRunToolBackgroundRefusedWithoutRegistry(t *testing.T) {
	calls := 0
	swapRunRunner(t, echoRunner(""), &calls)

	var tool WorkflowRunTool
	out, err := tool.Execute(context.Background(), `{"spec":"`+wfGoldens+`sequential.yaml","background":true}`)
	if err == nil {
		t.Fatalf("background mode without a job registry was accepted:\n%s", out)
	}
	if !strings.Contains(err.Error(), "background") {
		t.Errorf("refusal = %q, want it to name background mode", err)
	}
	if calls != 0 {
		t.Errorf("runner ran %d times for a refused background request", calls)
	}
}

// TestWorkflowRunToolBackgroundRefusesBusySlot pins that both modes share the
// process-wide run slot and that a busy slot is refused synchronously: no job is
// minted for work that could not start.
func TestWorkflowRunToolBackgroundRefusesBusySlot(t *testing.T) {
	mgr := jobs.NewBackgroundJobs()
	defer mgr.Close()
	swapRunRunner(t, echoRunner(""), nil)

	workflowRunGate.Lock()
	defer workflowRunGate.Unlock()

	out, err := (&WorkflowRunTool{Jobs: mgr}).Execute(context.Background(),
		`{"spec":"`+wfGoldens+`sequential.yaml","background":true}`)
	if err == nil {
		t.Fatalf("a background run was accepted while the run slot was held:\n%s", out)
	}
	if !strings.Contains(err.Error(), "already in progress") {
		t.Errorf("refusal = %q, want it to say a run is in progress", err)
	}
	if got := len(mgr.List()); got != 0 {
		t.Errorf("a refused background run minted %d jobs", got)
	}
}

// TestWorkflowRunToolBackgroundInvalidDocumentFailsTheJob pins what background
// mode does with a document that resolves but does not validate: the handle is
// real, and the job's terminal record IS the refusal report, so the diagnostics
// reach the orchestrator through the ordinary completion rather than being lost
// behind a handle. Nothing is dispatched — the run refuses before it starts.
func TestWorkflowRunToolBackgroundInvalidDocumentFailsTheJob(t *testing.T) {
	mgr := jobs.NewBackgroundJobs()
	defer mgr.Close()
	calls := 0
	swapRunRunner(t, echoRunner(""), &calls)

	tool := &WorkflowRunTool{Jobs: mgr}
	out, err := tool.Execute(context.Background(), `{"spec":"`+wfAdversarial+`needs_self_cycle.yaml","background":true}`)
	if err != nil {
		t.Fatalf("background mode refused a resolvable document outright: %v\n%s", err, out)
	}
	var handle struct {
		JobID string `json:"job_id"`
	}
	if jerr := json.Unmarshal([]byte(out), &handle); jerr != nil || handle.JobID == "" {
		t.Fatalf("background result is not a job handle: %v\n%s", jerr, out)
	}
	st := waitForTerminal(t, mgr, handle.JobID)
	if st.StillRunning || st.Status != jobs.BGStatusFailed {
		t.Fatalf("terminal snapshot = %+v, want a failed job carrying the refusal", st)
	}
	if !strings.Contains(st.Result, "WF003") {
		t.Errorf("job result = %q, want the validation diagnostics as the report", st.Result)
	}
	if calls != 0 {
		t.Errorf("runner ran %d times for a refused document", calls)
	}
}

// waitForTerminal blocks until the job reaches a terminal state and returns its
// snapshot. Every background test uses it before it returns: a straggler holding
// the process-wide run slot would poison the next test.
func waitForTerminal(t *testing.T, mgr *jobs.BackgroundJobs, id string) jobs.BackgroundJobStatus {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, ok := mgr.Wait(ctx, id)
	if !ok {
		t.Fatalf("job %s is unknown to the registry", id)
	}
	if st.StillRunning {
		t.Fatalf("job %s never reached a terminal state", id)
	}
	return st
}

// TestWorkflowRunToolBackgroundCancelReachesTheRun pins that the job's context
// is the run's context: cancelling through the registry stops the scheduler
// instead of leaving it working behind a cancelled handle.
func TestWorkflowRunToolBackgroundCancelReachesTheRun(t *testing.T) {
	started := make(chan struct{}, 1)
	mgr := jobs.NewBackgroundJobs()
	defer mgr.Close()
	swapRunRunner(t, blockingRunner(started, nil), nil)

	tool := &WorkflowRunTool{Jobs: mgr}
	out, err := tool.Execute(context.Background(), `{"spec":"`+wfGoldens+`sequential.yaml","params":["task=verify"],"background":true}`)
	if err != nil {
		t.Fatalf("background Execute: %v\n%s", err, out)
	}
	var handle struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal([]byte(out), &handle); err != nil {
		t.Fatalf("background result is not a job handle: %v\n%s", err, out)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the background run never reached its first dispatch")
	}
	if !mgr.Cancel(handle.JobID) {
		t.Fatal("Cancel reported false for a running workflow job")
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, ok := mgr.Wait(waitCtx, handle.JobID)
	if !ok {
		t.Fatalf("job %s vanished after cancel", handle.JobID)
	}
	if st.Status != jobs.BGStatusCancelled {
		t.Fatalf("status after cancel = %q (%+v), want %q — the job context must be the run's context", st.Status, st, jobs.BGStatusCancelled)
	}
}
