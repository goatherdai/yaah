package acp

import "github.com/goatherdai/yaah/internal/control"

// MethodWorkflowProgress is the yaah extension notification the agent
// emits for each live workflow node/run transition (control.WorkflowProgress,
// ACP-18). It is a notification with its own method, not a session/update
// variant: the v1 update union is a closed set, and an unknown sessionUpdate
// tag can make a strict client reject the whole notification. Clients that
// do not know the method ignore it, exactly like yaah/wake.
const MethodWorkflowProgress = "yaah/workflow_progress"

// WorkflowProgressNotification is the params of a yaah/workflow_progress
// notification. The fields mirror control.WorkflowProgress one to one:
// NodePath is empty for run-level facts, State is the small vocabulary a
// view renders directly, Attempt is the 1-based ordinal on "running",
// and Reason/RunStatus carry a terminal fact's cause and a finished run's
// disposition.
type WorkflowProgressNotification struct {
	SessionID string `json:"sessionId"`
	NodePath  string `json:"nodePath,omitempty"`
	State     string `json:"state"`
	Attempt   int    `json:"attempt,omitempty"`
	Reason    string `json:"reason,omitempty"`
	RunStatus string `json:"runStatus,omitempty"`
}

// notifyWorkflowProgress emits the extension notification if a connection
// is live. A missing connection (before initialize or after teardown) is a
// no-op; a workflow only runs inside a turn, so a live connection is the
// normal case and the drop is the teardown race.
func (s *Server) notifyWorkflowProgress(sessionID string, m *control.WorkflowProgress) {
	s.mu.Lock()
	c := s.conn
	s.mu.Unlock()
	if c == nil {
		return
	}
	c.notify(MethodWorkflowProgress, WorkflowProgressNotification{
		SessionID: sessionID,
		NodePath:  m.NodePath,
		State:     m.State,
		Attempt:   m.Attempt,
		Reason:    m.Reason,
		RunStatus: m.RunStatus,
	})
}
