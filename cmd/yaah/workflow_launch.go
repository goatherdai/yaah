package yaah

// workflow_launch.go is the shared driver behind the workflow command
// surfaces: the TUI's :workflow run / :workflow list and the ACP /workflow
// commands both go through here, so resolution, the read guard, the mode
// floor, the single-flight gate, and the run itself behave identically.
// The run is the CLI's runWorkflowRun — one implementation of the command,
// three surfaces (CLI, TUI, ACP).

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/workflow/discover"
	"github.com/goatherdai/yaah/internal/workflow/exec"
	"github.com/spf13/cobra"
)

// workflowCtrlSendTimeout bounds one workflow control message's wait for
// the surface's control channel — the same bound the TUI's inline launcher
// used. Progress and the run report are render-only facts; a surface that
// stops draining must not wedge a run, and a run must not block a surface.
const workflowCtrlSendTimeout = 5 * time.Second

// sendWorkflowCtrl delivers one workflow control message to whatever
// surface is currently attached, bounded like the TUI's launcher send.
func (s *agentSession) sendWorkflowCtrl(msg control.Msg) {
	s.mu.RLock()
	ch := s.ctrlCh
	s.mu.RUnlock()
	if ch == nil {
		return
	}
	timer := time.NewTimer(workflowCtrlSendTimeout)
	defer timer.Stop()
	select {
	case ch <- msg:
	case <-timer.C:
	}
}

// WorkflowSpecs discovers the runnable workflow documents for the
// session's working directory — the listing :workflow list and the ACP
// /workflow list render. Discovery is the same search order the CLI and
// the model-facing tools use (discover.List).
func (s *agentSession) WorkflowSpecs() ([]control.WorkflowListEntry, error) {
	specs, err := discover.List(s.workflowWorkDir())
	if err != nil {
		return nil, err
	}
	entries := make([]control.WorkflowListEntry, 0, len(specs))
	for _, spec := range specs {
		entries = append(entries, control.WorkflowListEntry{Name: spec.Name, Path: spec.Path})
	}
	return entries, nil
}

// LaunchWorkflow resolves, guards, and starts one workflow run
// asynchronously, returning the resolved spec path. Refusals are errors
// the caller reports on its own surface; once started, the run reports on
// the session's control channel — each committed transition as
// control.WorkflowProgress and the final report as
// control.WorkflowRunReport — so every attached surface (TUI pane, ACP
// yaah/workflow_progress notification plus the readable report chunk)
// renders the same facts.
//
// Guards, in order:
//
//   - the mode floor: a read-only (plan) session cannot dispatch a run.
//     The workflow_run tool is withheld from the belt in plan mode, and
//     the command surfaces must not be a bypass around that floor.
//   - resolution against the session's working directory (a bare name
//     against the search dirs; a path passes through).
//   - the read guard: the spec must be a readable file.
//   - the process-wide single-flight gate: the runner exchanges
//     run-specific retained runtime through a process-global pointer, so
//     two overlapping runs would cross wires on proposal-lane work.
func (s *agentSession) LaunchWorkflow(spec string) (string, error) {
	if s.IsReadOnly() {
		return "", errors.New("read-only session (plan mode) cannot run workflows")
	}
	if spec == "" {
		return "", errors.New("workflow spec is required — a bare name or a path")
	}
	resolved, err := discover.Resolve(s.workflowWorkDir(), spec)
	if err != nil {
		return "", err
	}
	if st, serr := os.Stat(resolved); serr != nil {
		return "", fmt.Errorf("cannot read spec: %w", serr)
	} else if st.IsDir() {
		return "", fmt.Errorf("cannot read spec: %s is a directory, not a file", resolved)
	}
	if !workflowRunGate.TryLock() {
		return "", workflowRunBusy()
	}
	go func() { // a run can take minutes; never hold the caller
		defer workflowRunGate.Unlock()
		var buf bytes.Buffer
		c := &cobra.Command{Use: "workflow run"}
		c.SetOut(&buf) // capture the CLI's own report text
		c.SetErr(&buf)
		err := runWorkflowRun(c, resolved, workflowRunOptions{
			progress: func(p exec.ProgressEvent) {
				if msg := workflowProgressMsg(p); msg != nil {
					s.sendWorkflowCtrl(msg)
				}
			},
			// The run's dispatched steps execute in the session's
			// working directory, not the server process's: an ACP
			// session may sit in its own workspace.
			workdir: s.workflowWorkDir(),
		})
		report := buf.String()
		if err != nil && strings.TrimSpace(report) == "" {
			// The run failed before it could write a report; surface
			// the error rather than an empty body under "failed".
			report = err.Error()
		}
		s.sendWorkflowCtrl(&control.WorkflowRunReport{
			Path:   resolved,
			OK:     err == nil,
			Report: report,
		})
	}()
	return resolved, nil
}

// workflowWorkDir is the directory workflow discovery and execution
// resolve against: the session's own working directory, falling back to
// the process cwd for sessions that never set one. The cwd is immutable
// after session construction, so no lock is needed.
func (s *agentSession) workflowWorkDir() string {
	if s.cwd != "" {
		return s.cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}
