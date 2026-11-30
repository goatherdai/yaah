package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/types"
)

// drawRightPane paints the app's right column onto a fresh simulation screen
// and returns its rows, so a test can assert what the side panes actually show.
func drawRightPane(t *testing.T, ui *App, width, height int) []string {
	t.Helper()
	sim := newPaneSim(t, width, height)
	ui.rightPane.SetRect(0, 0, width, height)
	ui.rightPane.Draw(sim)
	sim.Show()
	return paintedRows(sim, width, height)
}

// TestWorkflowPane_HiddenUntilRunStarts pins that the Workflow pane takes no
// room before a run exists: nothing painted, zero derived rows.
func TestWorkflowPane_HiddenUntilRunStarts(t *testing.T) {
	ui := newTestUI()
	if got := ui.workflowPaneRows(); got != 0 {
		t.Fatalf("workflowPaneRows with no run = %d, want 0", got)
	}
	ui.renderWorkflowPane()
	rows := drawRightPane(t, ui, 40, 20)
	if strings.Contains(strings.Join(rows, "\n"), "Workflow") {
		t.Fatalf("workflow pane painted before a run started; rows: %q", rows)
	}
}

// TestWorkflowPane_SizesToRun pins the dynamic sizing: header + one row per
// node + border, capped so a large run cannot crowd out the Tasks pane, and
// the pane is painted once a run starts.
func TestWorkflowPane_SizesToRun(t *testing.T) {
	ui := newTestUI()
	ui.handleControlMsg(&control.WorkflowProgress{State: "started"})
	ui.handleControlMsg(&control.WorkflowProgress{NodePath: "steps.a", State: "queued"})
	ui.handleControlMsg(&control.WorkflowProgress{NodePath: "steps.b", State: "succeeded"})

	// header(1) + 2 nodes + 2 border rows.
	if got := ui.workflowPaneRows(); got != 5 {
		t.Fatalf("workflowPaneRows = %d, want 5", got)
	}
	rows := drawRightPane(t, ui, 40, 20)
	joined := strings.Join(rows, "\n")
	if !strings.Contains(joined, "Workflow") {
		t.Fatalf("workflow title not painted after a run started; rows: %q", rows)
	}
	if !strings.Contains(joined, "steps.a") || !strings.Contains(joined, "steps.b") {
		t.Fatalf("workflow node rows not painted; rows: %q", rows)
	}
}

// TestWorkflowPane_RunLevelFailureHeader pins the wiring from the control-plane
// fact to the pane's header (yaah-9drc): a run that fails with no failed node
// carries only its disposition (and reason), so the pane must receive the run
// status or it paints a clean check over a failed run.
func TestWorkflowPane_RunLevelFailureHeader(t *testing.T) {
	ui := newTestUI()
	ui.handleControlMsg(&control.WorkflowProgress{State: "started"})
	ui.handleControlMsg(&control.WorkflowProgress{NodePath: "steps.work", State: "succeeded"})
	ui.handleControlMsg(&control.WorkflowProgress{
		State:     "finished",
		RunStatus: "failed",
		Reason:    "open_proposals_at_run_end: 1 proposal(s) left without a disposition",
	})
	out := ui.WorkflowPane.GetText(false)
	if !strings.Contains(out, "workflow failed") {
		t.Fatalf("pane rendered a clean header for a run-level failure: %q", out)
	}
	if !strings.Contains(out, "open_proposals_at_run_end") {
		t.Fatalf("pane dropped the run's terminal reason: %q", out)
	}
}

// TestWorkflowPane_LongReasonDoesNotPushNodesOut pins the one-row-per-node
// contract at the painted-cell level: the pane's fixed height budgets one line
// per node, so a long reason must clip at the pane edge, not wrap into rows
// that push later nodes out of the rect (PR #577 review, LOW). With wrapping
// enabled the 200-rune reason below spans ~5 painted rows at width 40 and
// steps.b/steps.c disappear from the 6-row pane.
func TestWorkflowPane_LongReasonDoesNotPushNodesOut(t *testing.T) {
	ui := newTestUI()
	ui.handleControlMsg(&control.WorkflowProgress{State: "started"})
	ui.handleControlMsg(&control.WorkflowProgress{
		NodePath: "steps.a", State: "failed", Reason: strings.Repeat("x", 200),
	})
	ui.handleControlMsg(&control.WorkflowProgress{NodePath: "steps.b", State: "queued"})
	ui.handleControlMsg(&control.WorkflowProgress{NodePath: "steps.c", State: "queued"})
	ui.renderWorkflowPane()
	rows := drawRightPane(t, ui, 40, 20)
	joined := strings.Join(rows, "\n")
	for _, path := range []string{"steps.a", "steps.b", "steps.c"} {
		if !strings.Contains(joined, path) {
			t.Fatalf("node %s pushed out of the pane by a wrapped reason; rows: %q", path, rows)
		}
	}
}

// TestWorkflowPane_HeightCapped pins the 12-row cap.
func TestWorkflowPane_HeightCapped(t *testing.T) {
	ui := newTestUI()
	ui.handleControlMsg(&control.WorkflowProgress{State: "started"})
	for i := 0; i < 20; i++ {
		ui.handleControlMsg(&control.WorkflowProgress{
			NodePath: fmt.Sprintf("steps.n%d", i), State: "queued",
		})
	}
	if got := ui.workflowPaneRows(); got != 12 {
		t.Fatalf("workflowPaneRows for a 20-node run = %d, want the 12-row cap", got)
	}
}

// TestWorkflowProgressAddsNoTranscriptItems pins the conversation-suppression
// invariant: per-node progress facts render only in the Workflow pane, never
// as transcript items — the conversation keeps just the workflow_run tool block.
func TestWorkflowProgressAddsNoTranscriptItems(t *testing.T) {
	ui := newTestUI()
	facts := []*control.WorkflowProgress{
		{State: "started"},
		{NodePath: "steps.a", State: "queued"},
		{NodePath: "steps.a", State: "running", Attempt: 1},
		{NodePath: "steps.a", State: "succeeded"},
		{NodePath: "steps.b", State: "failed", Reason: "boom"},
		{State: "finished"},
	}
	for _, m := range facts {
		ui.handleControlMsg(m)
	}
	if got := ui.tr.Len(); got != 0 {
		t.Fatalf("workflow progress appended %d transcript items, want 0", got)
	}
	if ui.workflowRun == nil || ui.workflowRun.LineCount() == 0 {
		t.Fatal("workflow progress did not reach the pane model")
	}
}

// TestWorkflowBusy_DrivesAndClears pins the ticker gate: busy is set while a
// node runs, an advance repaints the pane, and busy clears when the node
// settles.
func TestWorkflowBusy_DrivesAndClears(t *testing.T) {
	ui := newTestUI()
	ui.handleControlMsg(&control.WorkflowProgress{State: "started"})
	ui.handleControlMsg(&control.WorkflowProgress{NodePath: "steps.a", State: "running", Attempt: 1})
	if !ui.workflowBusy.Load() {
		t.Fatal("workflowBusy not set while a node runs")
	}
	before := ui.WorkflowPane.GetText(false)
	ui.advanceWorkflowSpinner()
	after := ui.WorkflowPane.GetText(false)
	if after == before {
		t.Fatalf("advanceWorkflowSpinner did not repaint the pane; before=%q after=%q", before, after)
	}

	ui.handleControlMsg(&control.WorkflowProgress{NodePath: "steps.a", State: "succeeded"})
	if ui.workflowBusy.Load() {
		t.Fatal("workflowBusy did not clear once the node settled")
	}
}

// TestWorkflowRunToolSealsDone pins that a workflow_run tool call driven through
// the normal start+end event path seals its block Done with a check, so the
// conversation's single tool block reads as "the call completed" (the run
// verdict lives in the Workflow pane, not the block's error state).
func TestWorkflowRunToolSealsDone(t *testing.T) {
	ui := newTestUI()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(&agent.ToolStartEvent{Key: "run1.1", ID: 1, Name: "workflow_run", Args: `{"spec":"x"}`})
	waitForUI(t, ui, func() bool {
		if ui.tr.Len() == 0 {
			return false
		}
		tb := ui.tr.ItemAt(0).ToolBlock
		return tb != nil && tb.Name() == "workflow_run" && tb.S() == toolblock.Running
	}, "workflow_run block did not start")

	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "workflow_run", Args: `{"spec":"x"}`,
		Outcome: types.ToolOutcomeOK,
	})
	waitForUI(t, ui, func() bool {
		tb := ui.tr.ItemAt(0).ToolBlock
		return tb != nil && tb.S() == toolblock.Done && strings.Contains(tb.Render(), "✓")
	}, "workflow_run block did not seal Done with a check")
}
