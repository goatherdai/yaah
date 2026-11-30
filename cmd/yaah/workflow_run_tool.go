package yaah

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/workflow/discover"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/spf13/cobra"
)

// workflow_run_tool.go puts `yaah workflow run` on the orchestrator's belt as
// a tool (workflow-in-session Scope B, piece A).
//
// Layering, and why this lives in cmd/yaah and not internal/tools: the
// workflow host package imports internal/tools, so a tool there that reached
// the host (or the run command) would close an import cycle. This package
// already imports both, so the tool is a thin adapter over the same
// runWorkflowRun the CLI calls — one implementation of the command, two
// surfaces.
//
// The tool is host-side like the command: it validates the document with the
// same pipeline `validate` uses, and a document that fails is refused with
// its diagnostics rather than dispatched on. The report the tool returns is
// the command's own textual report — the orchestrator reads the same status,
// reason and outputs a human would.
// WorkflowRunTool exposes `yaah workflow run` to the orchestrator as a tool
// (workflow-in-session Scope B, piece A). It is a thin adapter over
// runWorkflowRun: by default the run is synchronous, and the tool's result is
// the run report the command would have printed.
//
// background: true gives the tool delegate's background shape (bead
// yaah-w0bd): the run starts as a job in the session's background job registry
// and the call returns a job handle immediately, so a long run does not hold
// the turn open — an orchestrator no longer has to rebuild that out of
// background_process plus a watch. The job is a jobs.Task job, not a sub-agent
// dispatch, so its lifecycle (status, cancel, wait, the durable terminal
// record, paged result reads) is the same subagent_jobs surface the delegate
// background jobs use, and its completion arrives the way a delegate
// background completion does: as a session wake carrying the run report.
type WorkflowRunTool struct {
	// progress, when non-nil, receives each committed external lifecycle
	// event's projection as the run executes. installControlBridges wires it
	// to the control surface for the TUI; it stays nil in a headless session,
	// where there is no view to feed and the report at completion is enough.
	// A background run projects onto the same bridge: the run outlives the
	// call, not the surface.
	progress func(exec.ProgressEvent)

	// Jobs, when non-nil, is the session's background job registry — the same
	// registry delegate's background dispatches land in. Background mode needs
	// it; without one the tool refuses background: true by name instead of
	// silently running blocking, because a caller that asked for a handle must
	// not be handed a held turn.
	Jobs *jobs.BackgroundJobs

	WS tools.Workspace
}

var _ tools.WorkspaceSetter = (*WorkflowRunTool)(nil)

// SetWorkspace receives the session's workspace (injected by the registry),
// so a bare spec name resolves against the session's working directory rather
// than the server process's.
func (t *WorkflowRunTool) SetWorkspace(ws tools.Workspace) { t.WS = ws }

func (t *WorkflowRunTool) Name() string { return toolcontract.ToolWorkflowRun }

func (t *WorkflowRunTool) Description() string {
	return prompts.ToolDescription("workflow_run")
}

func (t *WorkflowRunTool) Schema() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "spec": {
      "type": "string",
      "description": "Path to the workflow document to run (.yaml or .json), or a bare name resolved against the session's search directories (./workflows and each ancestor's workflows/ up to the git root, then ~/.yaah/workflows). --workflow-dir is CLI-only and does not apply here. Validated and resolved exactly as yaah workflow validate would."
    },
    "strict": {
      "type": "boolean",
      "description": "Treat validation warnings as refusals, like --strict on the command line. Default false."
    },
    "params": {
      "type": "array",
      "items": {"type": "string"},
      "description": "key=value parameter bindings for the document, like --param task=verify on the CLI."
    },
    "background": {
      "type": "boolean",
      "description": "Run the document as a background job and return its handle (a job_id to manage with subagent_jobs) immediately instead of holding this call until the run finishes. Default false: this call returns the run report. A spec that cannot be resolved is refused by this call itself, so no handle is minted for it; a document that resolves but fails validation mints a real job whose terminal record is the validation report and dispatches nothing. The run's report arrives later as a background-job completion; read the whole of it with subagent_jobs status. One workflow run executes per process at a time, so a background run holds that slot until it ends."
    }
  },
  "required": ["spec"]
}`)
}

func (t *WorkflowRunTool) Execute(ctx context.Context, args string) (string, error) {
	var p struct {
		Spec       string   `json:"spec"`
		Strict     bool     `json:"strict"`
		Params     []string `json:"params"`
		Background bool     `json:"background"`
	}
	if err := tools.StrictToolArgs("workflow_run", t.Schema(), args, &p); err != nil {
		return "", err
	}
	if p.Spec == "" {
		return "", fmt.Errorf("workflow_run: spec is required — the path to a workflow document")
	}
	// Resolve a bare name against the session's workspace, then hand an
	// absolute path to runWorkflowRun (which otherwise re-resolves against
	// the process cwd and would pick the wrong directory for a session with
	// its own working directory).
	if resolved, rerr := discover.Resolve(toolWorkDir(t.WS), p.Spec); rerr != nil {
		return "", rerr
	} else {
		p.Spec = resolved
	}
	opts := workflowRunOptions{
		workflowOptions: workflowOptions{strict: p.Strict, params: p.Params},
		progress:        t.progress,
		// The run's dispatched steps execute in the session's working
		// directory, not the server process's: a session may sit in a
		// different workspace, and a run that dispatched in the server's own
		// directory would act on the wrong tree.
		workdir: toolWorkDir(t.WS),
	}
	if p.Background {
		return t.startBackground(ctx, p.Spec, opts)
	}
	// Same single-flight gate as the TUI and ACP paths: the runner exchanges
	// run-specific retained runtime through a process-global pointer, so
	// overlapping runs would cross wires.
	if !workflowRunGate.TryLock() {
		return "", workflowRunBusy()
	}
	defer workflowRunGate.Unlock()
	report, err := runWorkflowReport(ctx, p.Spec, opts)
	if err != nil && report == "" {
		return "", err
	}
	// A non-empty report beside an error is the answer the model reads, so this
	// path swallows the error: the report carries the status, reason and
	// diagnostics. A background job must NOT swallow it (see startBackground) —
	// its job status is the machine-readable verdict.
	return report, nil
}

// startBackground launches the run as a background job and returns its handle.
//
// The single-flight gate is taken HERE rather than inside the run so a busy slot
// is refused synchronously: accepting a job and then failing to run it would
// hand the orchestrator a handle for work that never started. From here the gate
// belongs to the run — the closure releases it when the RUN ends, which is later
// than this call and is exactly why a lock held across frames, rather than a
// defer in this one, is right.
func (t *WorkflowRunTool) startBackground(ctx context.Context, spec string, opts workflowRunOptions) (string, error) {
	if t.Jobs == nil {
		return "", fmt.Errorf("workflow_run: background mode needs the session's background job registry and this composition has none; run without background to hold the call for the report")
	}
	if !workflowRunGate.TryLock() {
		return "", workflowRunBusy()
	}
	// opts is copied into the closure, so the run goroutine reads no field that
	// another goroutine writes.
	label := "workflow " + filepath.Base(spec)
	jobID, err := t.Jobs.LaunchTask(ctx, jobs.Task{
		Kind:        jobs.TaskKindWorkflow,
		Description: label,
		Run: func(jobCtx context.Context) (string, error) {
			// The run owns the slot it was granted; releasing it is the last
			// thing a run does, whether it succeeded, failed or was cancelled.
			defer workflowRunGate.Unlock()
			report, rerr := runWorkflowReport(jobCtx, spec, opts)
			if report == "" {
				return "", rerr
			}
			// Keep the error beside the report: the job's status is the
			// machine-readable verdict the orchestrator reads first, and a
			// document refused at the validation gate — or a run that stopped at
			// the door — must not report itself as a completed job. The report
			// stays readable either way, so nothing is lost by being honest here.
			return report, rerr
		},
	}, 0)
	if err != nil {
		// No job was minted, so no run will ever release the gate.
		workflowRunGate.Unlock()
		return "", err
	}
	return marshalBackgroundHandle(jobID, label), nil
}

// runWorkflowReport runs one workflow document and returns its report text and
// the command's own error. It does not decide what a caller should do with a
// non-empty report beside an error: the blocking path hands the model the report
// and no error (the report IS the answer there), while a background job keeps the
// error so its job status says failed rather than completed for a run that never
// ran. The caller owns the single-flight gate, because a background run releases
// it when the run ends rather than when this call returns.
func runWorkflowReport(ctx context.Context, spec string, opts workflowRunOptions) (string, error) {
	// The command writes its report to the writer it is handed and returns an
	// error for the two failure classes the CLI distinguishes: a document
	// refused before dispatch (whose diagnostics are the report) and a run
	// that reached the door and stopped there. Both must come back to the
	// model as the report text, so the buffer is preferred over the error
	// whenever it holds anything; the error is returned only when the buffer
	// is empty and there is otherwise nothing to show.
	var buf bytes.Buffer
	c := &cobra.Command{Use: "workflow run"}
	c.SetOut(&buf)
	c.SetErr(&buf)
	if ctx != nil {
		// A background run's context is the job's, so cancelling the job — or
		// the session root ending, or a job timeout — reaches the scheduler
		// through cmd.Context().
		c.SetContext(ctx)
	}
	err := runWorkflowRun(c, spec, opts)
	return buf.String(), err
}

// workflowRunBusy is the refusal for a run that cannot take the process-wide
// slot. It names the escape route because the slot may be held by a background
// run the caller started earlier, whose handle it already has.
func workflowRunBusy() error {
	return fmt.Errorf("workflow_run: a workflow run is already in progress in this session — one run executes at a time, and a background run holds the slot until it ends; wait for that job with subagent_jobs (action: wait) before starting another")
}

// backgroundHandle is the immediate result of a background run. It is
// deliberately the same three fields delegate's background accept returns, so an
// orchestrator handles both kinds of background work the same way; the
// completion arrives as a background-job envelope carrying the run report.
type backgroundHandle struct {
	Status string `json:"status"`
	JobID  string `json:"job_id"`
	Label  string `json:"label"`
}

func marshalBackgroundHandle(jobID, label string) string {
	data, err := json.Marshal(backgroundHandle{Status: "running", JobID: jobID, Label: label})
	if err != nil {
		return `{"status":"running"}`
	}
	return string(data)
}
