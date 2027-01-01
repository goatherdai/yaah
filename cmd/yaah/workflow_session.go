package yaah

// workflow_session.go is the composition root's half of a session workflow
// launch: the engine's AgentSession owns the guards, the resolution and the
// async report, and calls this hook to claim the process-wide single-flight
// gate and execute the document through the CLI's own runWorkflowRun — one
// implementation of the command, three surfaces (CLI, TUI, ACP).

import (
	"bytes"
	"strings"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/spf13/cobra"
)

// sessionWorkflowRun is the engine's WorkflowRunFunc: it takes the
// process-wide run gate — returning the busy refusal synchronously, so the
// caller still reports a refusal rather than a started run — and then executes
// the resolved spec on its own goroutine, projecting each committed progress
// fact and reporting the CLI's own report text at completion.
func sessionWorkflowRun(resolved, workdir string, progress func(exec.ProgressEvent), report func(control.WorkflowRunReport)) error {
	if !workflowRunGate.TryLock() {
		return workflowRunBusy()
	}
	go func() { // a run can take minutes; never hold the caller
		defer workflowRunGate.Unlock()
		var buf bytes.Buffer
		c := &cobra.Command{Use: "workflow run"}
		c.SetOut(&buf) // capture the CLI's own report text
		c.SetErr(&buf)
		err := runWorkflowRun(c, resolved, workflowRunOptions{
			progress: progress,
			// The run's dispatched steps execute in the session's
			// working directory, not the server process's: an ACP
			// session may sit in its own workspace.
			workdir: workdir,
		})
		text := buf.String()
		if err != nil && strings.TrimSpace(text) == "" {
			// The run failed before it could write a report; surface
			// the error rather than an empty body under "failed".
			text = err.Error()
		}
		report(control.WorkflowRunReport{
			Path:   resolved,
			OK:     err == nil,
			Report: text,
		})
	}()
	return nil
}
