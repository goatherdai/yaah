// agent_session_workflow.go is the session side of the workflow command
// surfaces: the TUI's :workflow run / :workflow list and the ACP /workflow
// commands both go through here, so resolution, the read guard, the mode
// floor, the single-flight refusal and the async report behave identically.
// The run itself stays the CLI's runWorkflowRun — one implementation of the
// command, three surfaces (CLI, TUI, ACP) — injected as WorkflowRunFunc.

package engine

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/workflow/discover"
	"github.com/goatherdai/yaah/internal/workflow/exec"
)

// WorkflowRunFunc is the composition root's half of a workflow launch.
// LaunchWorkflow has already resolved the spec and checked it is a readable
// file. The function claims the process-wide single-flight gate — reporting
// its refusal synchronously when another run holds it — and then executes the
// document on its own goroutine, reporting each committed lifecycle event
// through progress and the final report through report.
type WorkflowRunFunc func(resolved, workdir string, progress func(exec.ProgressEvent), report func(control.WorkflowRunReport)) error

// workflowCtrlSendTimeout bounds one workflow control message's wait for
// the surface's control channel — the same bound the TUI's inline launcher
// used. Progress and the run report are render-only facts; a surface that
// stops draining must not wedge a run, and a run must not block a surface.
const workflowCtrlSendTimeout = 5 * time.Second

// sendWorkflowCtrl delivers one workflow control message to whatever
// surface is currently attached, bounded like the TUI's launcher send.
func (s *AgentSession) sendWorkflowCtrl(msg control.Msg) {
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
func (s *AgentSession) WorkflowSpecs() ([]control.WorkflowListEntry, error) {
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
func (s *AgentSession) LaunchWorkflow(spec string) (string, error) {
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
	if s.workflowRun == nil {
		return "", errors.New("workflow execution is not wired into this session")
	}
	// A run can take minutes: the hook takes the process-wide gate and returns
	// its refusal synchronously, then executes on its own goroutine so the
	// caller is never held.
	if err := s.workflowRun(resolved, s.workflowWorkDir(),
		func(p exec.ProgressEvent) {
			if msg := WorkflowProgressMsg(p); msg != nil {
				s.sendWorkflowCtrl(msg)
			}
		},
		func(rep control.WorkflowRunReport) {
			s.sendWorkflowCtrl(&rep)
		}); err != nil {
		return "", err
	}
	return resolved, nil
}

// workflowWorkDir is the directory workflow discovery and execution
// resolve against: the session's own working directory, falling back to
// the process cwd for sessions that never set one. The cwd is immutable
// after session construction, so no lock is needed.
func (s *AgentSession) workflowWorkDir() string {
	if s.cwd != "" {
		return s.cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return ""
}

// WorkflowProgressMsg projects one exec progress fact onto the control-plane
// vocabulary. It returns nil for the scheduler's mechanical facts —
// settlement, fanout, loop, branch, aggregate, select, gate, and attempt
// bookkeeping — which a progress view does not render.
func WorkflowProgressMsg(p exec.ProgressEvent) *control.WorkflowProgress {
	m := &control.WorkflowProgress{NodePath: p.NodePath, Attempt: p.Attempt, Reason: p.Reason}
	switch p.Kind {
	case exec.EventRunStarted, exec.EventRunResumed:
		m.State = "started"
	case exec.EventNodeReady:
		m.State = "queued"
	case exec.EventDispatchStarted:
		m.State = "running"
	case exec.EventNodeSucceeded:
		m.State = "succeeded"
	case exec.EventNodeFailed:
		m.State = "failed"
	case exec.EventNodeSkipped:
		m.State = "skipped"
	case exec.EventNodeCancelled:
		m.State = "cancelled"
	case exec.EventRunFinished:
		m.State = "finished"
		m.RunStatus = string(p.RunStatus)
	case exec.EventBudgetExceeded:
		m.State = "finished"
		m.Reason = "budget exceeded"
	default:
		return nil
	}
	return m
}
