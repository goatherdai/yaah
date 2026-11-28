package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/goatherdai/yaah/internal/types"
)

// tool_cancelled_test.go — a tool end carrying the cancelled status
// (yaah-77f1.2). The engine now publishes one for a call it removed before
// dispatch and for one cancelled while queued; the live block must render the
// same state the resumed transcript projects for that row
// (cmd/yaah/tui_history.go, applyToolResult), not a failure the call never had.

// TestCancelledToolEndRendersInterrupted pins the live half: the end arrives
// with a cancellation error in Error, which the pre-change handler read as a
// failure. The block must settle as Interrupted instead.
func TestCancelledToolEndRendersInterrupted(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(&agent.ToolStartEvent{Key: "run1.1", ID: 1, Name: "read", Args: `{"path":"a"}`})
	ui.HandleEvent(&agent.ToolEndEvent{
		Key:      "run1.1",
		ID:       1,
		Name:     "read",
		Args:     `{"path":"a"}`,
		Result:   "cancelled",
		Outcome:  types.ToolOutcomeCancelled,
		Error:    "context canceled",
		Duration: 20 * time.Millisecond,
	})

	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), "◌")
	}, "a cancelled end did not render the interrupted marker")
	waitForUI(t, ui, func() bool {
		return !strings.Contains(ui.tr.PaintedText(), "✗")
	}, "a cancelled end rendered as a failure")
	waitForUI(t, ui, func() bool {
		return runningToolBlocks(ui) == 0
	}, "the cancelled call's block was left running")
}

// TestCancelledEndBeforeItsStartSettlesInterrupted pins the reordered path:
// the critical-update fallback can apply an end before its own start, so the
// block is created from the stashed end — as Interrupted, not as a success.
func TestCancelledEndBeforeItsStartSettlesInterrupted(t *testing.T) {
	ui := gateApp()
	ui.settleToolEnd(ui.turnGen.Load(), "run1.1", transcript.ToolEnd{
		Duration:    250 * time.Millisecond,
		Interrupted: true,
	})
	ui.AddToolStart("run1.1", "read", `{"path":"a"}`)

	blocks := toolBlocks(ui, "run1.1")
	if len(blocks) != 1 {
		t.Fatalf("blocks for the call = %d, want 1", len(blocks))
	}
	if blocks[0].S() != toolblock.Interrupted {
		t.Fatalf("block state = %v, want %v (a cancelled call never succeeded)", blocks[0].S(), toolblock.Interrupted)
	}
	if n := runningToolBlocks(ui); n != 0 {
		t.Fatalf("%d block(s) left Running", n)
	}
	if rendered := blocks[0].Render(); !strings.Contains(rendered, "◌") {
		t.Errorf("block not rendered interrupted: %q", rendered)
	}
}

// TestErrorOutcomeWithEmptyErrorRendersError pins that the live view settles
// from the outcome: a refusal with an empty reason is an error end with empty
// text, and it must render as a failure rather than fall through to the
// success path (yaah-77f1).
func TestErrorOutcomeWithEmptyErrorRendersError(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(&agent.ToolStartEvent{Key: "run1.1", ID: 1, Name: "read", Args: `{"path":"a"}`})
	ui.HandleEvent(&agent.ToolEndEvent{
		Key:      "run1.1",
		ID:       1,
		Name:     "read",
		Args:     `{"path":"a"}`,
		Outcome:  types.ToolOutcomeError,
		Duration: 20 * time.Millisecond,
	})

	waitForUI(t, ui, func() bool {
		return strings.Contains(ui.tr.PaintedText(), "✗")
	}, "an error outcome with empty text did not render as a failure")
	waitForUI(t, ui, func() bool {
		return runningToolBlocks(ui) == 0
	}, "the refused call's block was left running")
}
