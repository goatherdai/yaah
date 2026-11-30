package tui

// workflow_pane.go — the Workflow pane's animation plumbing, the counterpart of
// the Subagents pane pair in blocks.go (syncSubAgentBusy / advanceSubAgentSpinners).
// It lives in its own file so the run model's view glue is one concern, separate
// from the block operations in blocks.go.

// syncWorkflowBusy updates the atomic flag that keeps the animation ticker
// alive while a workflow node is executing. It mirrors syncSubAgentBusy: true
// iff the run model currently has a running node and the run has not finished.
func (t *App) syncWorkflowBusy() {
	if t.workflowRun != nil && t.workflowRun.Running() {
		t.workflowBusy.Store(true)
		return
	}
	t.workflowBusy.Store(false)
}

// advanceWorkflowSpinner advances the running node's spinner and repaints the
// pane, but only when a frame actually moved — mirroring advanceSubAgentSpinners.
func (t *App) advanceWorkflowSpinner() {
	if t.workflowRun != nil && t.workflowRun.AdvanceSpinner() {
		t.renderWorkflowPane()
	}
}
