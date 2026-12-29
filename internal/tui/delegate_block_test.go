package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/types"
)

// delegate_block_test.go — a delegate call renders as a tool block, exactly
// the way bash or read does: one indented block per dispatch, drawn with an
// icon when the call starts and settled in place when its end arrives —
// never one line on start plus another on finish. The block ledger owns its
// fate like any other call's, and a restored conversation replays the same
// block from the persisted row.

const delegateArgs = `{"role":"developer","description":"parser work","prompt":"rewrite the parser"}`

// plainTextLines returns the transcript's plain text items' text — the
// in-band notices — in order, so a test can assert the delegate drew none.
// The read rides the UI queue: newQueuedApp's drain goroutine may be
// repainting the same model, and a direct test-goroutine read races it.
func plainTextLines(t *testing.T, ui *App) []string {
	t.Helper()
	var out []string
	onUI(t, ui, func() { out = plainTextLinesOnUI(ui) })
	return out
}

// plainTextLinesOnUI is the allocation-free read for a callback already
// running on the UI queue, such as waitForUI's condition. Calling the barrier
// form from inside that callback would queue a second barrier behind itself.
func plainTextLinesOnUI(ui *App) []string {
	var out []string
	for i := 0; i < ui.tr.Len(); i++ {
		it := ui.tr.ItemAt(i)
		if it.Text != "" && it.ToolBlock == nil && !it.IsPrompt && !it.Markdown {
			out = append(out, it.Text)
		}
	}
	return out
}

// snapshotBlocks reads the transcript's tool blocks through the UI queue,
// serialized with the drain goroutine's painting (see snapshotTextLines).
func snapshotBlocks(t *testing.T, ui *App) []*toolblock.Block {
	t.Helper()
	got := make(chan []*toolblock.Block, 1)
	onUI(t, ui, func() { got <- toolBlocks(ui, "run1.1") })
	select {
	case blocks := <-got:
		return blocks
	case <-time.After(2 * time.Second):
		t.Fatal("block snapshot never reached the UI loop")
		return nil
	}
}

// TestDelegateRendersOneSettledBlock pins the live path: a delegate start
// renders exactly one Running block and its end settles that same block in
// place — the sub-agent summary on the settled row, no marker lines in
// band, and no orphan recorded against the ledger that owns blocks.
func TestDelegateRendersOneSettledBlock(t *testing.T) {
	ui := newQueuedApp(t)

	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate", Args: delegateArgs, RawArgs: delegateArgs,
	})
	blocks := snapshotBlocks(t, ui)
	if len(blocks) != 1 || !blocks[0].IsRunning() {
		t.Fatalf("the delegate start did not render exactly one running block: %d", len(blocks))
	}
	if got := len(plainTextLines(t, ui)); got != 0 {
		t.Fatalf("the delegate start wrote in-band lines: %d", got)
	}
	// The collapsed running row shows the args as facts, not raw JSON.
	if out := blocks[0].Render(); !strings.Contains(out, "role: developer") || strings.Contains(out, "{") {
		t.Errorf("the running row did not clean up the JSON args: %q", out)
	}

	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "delegate", Args: delegateArgs,
		Result:  `{"status":"report","result":"the report text"}`,
		Outcome: types.ToolOutcomeOK,
	})
	blocks = snapshotBlocks(t, ui)
	if len(blocks) != 1 || blocks[0].S() != toolblock.Done {
		t.Fatalf("the delegate end did not settle the same block: %d blocks", len(blocks))
	}
	if out := blocks[0].Render(); !strings.Contains(out, "🤖") || !strings.Contains(out, "sub-agent: developer") {
		t.Errorf("the settled block lost its icon or sub-agent summary: %q", out)
	}
	if got := len(ui.toolOrphanCounts()); got != 0 {
		t.Fatalf("block settlement polluted the orphan tally: %v", ui.toolOrphanCounts())
	}
}

// TestDelegateEndStatesSettleTheBlock pins the terminal states the live
// path renders for a dispatch that did not succeed: a cancelled end is
// interrupted regardless of its error text, and an error end with no text
// (the refusal-with-no-reason case, yaah-77f1) is still a failure — never a
// success block.
func TestDelegateEndStatesSettleTheBlock(t *testing.T) {
	tests := []struct {
		name string
		end  *agent.ToolEndEvent
		want toolblock.State
	}{
		{
			name: "cancelled end is interrupted",
			end: &agent.ToolEndEvent{
				Key: "run1.1", ID: 1, Name: "delegate", Args: delegateArgs,
				Error: "context canceled", Outcome: types.ToolOutcomeCancelled,
			},
			want: toolblock.Interrupted,
		},
		{
			name: "refusal with empty reason fails",
			end: &agent.ToolEndEvent{
				Key: "run1.1", ID: 1, Name: "delegate", Args: delegateArgs,
				Outcome: types.ToolOutcomeError,
			},
			want: toolblock.Error,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ui := newQueuedApp(t)
			ui.HandleEvent(&agent.ToolStartEvent{
				Key: "run1.1", ID: 1, Name: "delegate", Args: delegateArgs, RawArgs: delegateArgs,
			})
			ui.HandleEvent(tt.end)
			blocks := snapshotBlocks(t, ui)
			if len(blocks) != 1 || blocks[0].S() != tt.want {
				t.Fatalf("block state = %d, want %d (%d blocks)", blocks[0].S(), tt.want, len(blocks))
			}
		})
	}
}

// TestRestoreHistoryDelegateBlocks pins the resumed path: a restored
// delegate row renders the same settled tool block the live view renders,
// from the same facts, in call order with the blocks of its own batch.
func TestRestoreHistoryDelegateBlocks(t *testing.T) {
	ui := New("test")
	ui.SetHistory([]HistoryItem{
		{
			Kind: HistoryAssistant,
			Text: "running the batch",
			ToolCalls: []HistoryToolCall{
				{
					ID: "call-1", Name: "delegate", Args: delegateArgs,
					Summary: "sub-agent: developer · parser work",
					Result:  `{"status":"report","result":"the report text"}`,
				},
				{
					ID: "call-2", Name: "read", Args: `{"path":"a.go"}`,
					Summary: "read a.go (3 chars)", Result: "abc",
				},
			},
		},
	})
	ui.restoreHistory()

	var ids []string
	var states []toolblock.State
	for i := 0; i < ui.tr.Len(); i++ {
		if tb := ui.tr.ItemAt(i).ToolBlock; tb != nil {
			ids = append(ids, tb.ID())
			states = append(states, tb.S())
		}
	}
	wantIDs := []string{"history-tool-0-0", "history-tool-0-1"}
	wantStates := []toolblock.State{toolblock.Done, toolblock.Done}
	if len(ids) != len(wantIDs) {
		t.Fatalf("restored blocks = %v, want the delegate and the read call", ids)
	}
	for i := range wantIDs {
		if ids[i] != wantIDs[i] || states[i] != wantStates[i] {
			t.Fatalf("restored block %d = (%s, %d), want (%s, %d)", i, ids[i], states[i], wantIDs[i], wantStates[i])
		}
	}
}

// TestRestoreHistoryDelegateInterrupted pins the interrupted projection on
// resume: a delegate row whose turn ended before a result existed renders
// the same Interrupted block state the live view renders.
func TestRestoreHistoryDelegateInterrupted(t *testing.T) {
	ui := New("test")
	ui.SetHistory([]HistoryItem{
		{
			Kind: HistoryAssistant,
			ToolCalls: []HistoryToolCall{
				{ID: "call-1", Name: "delegate", Args: delegateArgs, Interrupted: true},
			},
		},
	})
	ui.restoreHistory()

	if got := len(toolBlocks(ui, "history-tool-0-0")); got != 1 {
		t.Fatalf("restored delegate blocks = %d, want one", got)
	}
	if tb := toolBlocks(ui, "history-tool-0-0")[0]; tb.S() != toolblock.Interrupted {
		t.Fatalf("restored delegate state = %d, want Interrupted", tb.S())
	}
}

// TestRestoreHistoryDelegateEmptyError pins the empty-error refusal on
// resume: a failed row whose error text did not persist settles to the
// same Error block state the live view renders (yaah-77f1).
func TestRestoreHistoryDelegateEmptyError(t *testing.T) {
	ui := New("test")
	ui.SetHistory([]HistoryItem{
		{
			Kind: HistoryAssistant,
			ToolCalls: []HistoryToolCall{
				{ID: "call-1", Name: "delegate", Args: delegateArgs, Failed: true},
			},
		},
	})
	ui.restoreHistory()

	if tb := toolBlocks(ui, "history-tool-0-0")[0]; tb.S() != toolblock.Error {
		t.Fatalf("restored empty-error delegate state = %d, want Error", tb.S())
	}
}

// TestLongDelegateArgsRenderCleanedRow pins the long-call path the engine's
// own abbreviation breaks: a call whose full JSON exceeds the engine's
// 80-rune clip arrives with Args as an invalid prefix, so the display line
// must be derived from the full RawArgs and clipped to the same budget —
// leading facts, never a brace fragment (Robin #659 r1).
func TestLongDelegateArgsRenderCleanedRow(t *testing.T) {
	full := `{"role":"developer","description":"parser work","prompt":"` +
		strings.Repeat("x", 120) + `"}`
	abbreviated := string([]rune(full)[:77]) + "..."
	ui := newQueuedApp(t)

	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate", Args: abbreviated, RawArgs: full,
	})
	blocks := snapshotBlocks(t, ui)
	if len(blocks) != 1 || !blocks[0].IsRunning() {
		t.Fatalf("the long-args delegate start did not render one running block: %d", len(blocks))
	}
	out := blocks[0].Render()
	if !strings.Contains(out, "role: developer · description: parser work") {
		t.Errorf("the long-args row lost its leading facts: %q", out)
	}
	if strings.Contains(out, "{") || !strings.Contains(out, "prompt: xxxxxxx") {
		t.Errorf("the long-args row was not derived from the full arguments: %q", out)
	}
}
