package tui

import (
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
)

// tool_raw_args_test.go — the live start event carries both the abbreviated
// arguments for the collapsed row and the call's full arguments for the
// expanded one. The block has to receive both, or expanding it shows the same
// truncated line.

func TestToolStartEventKeepsTheRawArgs(t *testing.T) {
	ui, stop := newQueuedApp(t)
	defer stop()

	const full = `{"path":"internal/tui/blocks.go","edits":[{"oldString":"a","newString":"b"}]}`
	ui.HandleEvent(&agent.ToolStartEvent{
		Key:     "run1.1",
		ID:      1,
		Name:    "edit",
		Args:    `{"path":"internal/tui/bl…`,
		RawArgs: full,
	})

	// The queue's drain goroutine owns the block, so the assertion rides the
	// same queue the update did.
	waitForUI(t, ui, func() bool {
		blocks := toolBlocks(ui, "run1.1")
		return len(blocks) == 1 && blocks[0].RawArgs() == full
	}, "the block did not keep the start event's full arguments")
}
