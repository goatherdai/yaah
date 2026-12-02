package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/types"
)

// delegate_marker_test.go — the conversation trace of a delegate call
// (yaah-3j3r): one start marker and one end marker per dispatch, paired in
// event order even when the UI queue's saturated fallback applies the end
// first, visible on resume, and carrying the envelope's warnings.

// plainTextLines returns the transcript's plain text items' text — the
// in-band notices and markers — in order.
func plainTextLines(ui *App) []string {
	var out []string
	for i := 0; i < ui.tr.Len(); i++ {
		it := ui.tr.ItemAt(i)
		if it.Text != "" && it.ToolBlock == nil && !it.IsPrompt && !it.Markdown {
			out = append(out, it.Text)
		}
	}
	return out
}

// textLinesMatch reports whether the plain text lines contain exactly the
// given lines, in order, with nothing else. The marker text carries the
// theme's dim tag around it, so the line is compared, not the tag.
func textLinesMatch(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) || !strings.HasPrefix(got[i], "[") {
			return false
		}
	}
	return true
}

// snapshotTextLines reads the transcript's plain text items through the UI
// queue, serialized with the drain goroutine's painting: a transcript read
// straight from the test goroutine races that painter under -race
// (yaah-aamw).
func snapshotTextLines(t *testing.T, ui *App) []string {
	t.Helper()
	got := make(chan []string, 1)
	onUI(t, ui, func() { got <- plainTextLines(ui) })
	select {
	case lines := <-got:
		return lines
	case <-time.After(2 * time.Second):
		t.Fatal("text snapshot never reached the UI loop")
		return nil
	}
}

// TestDelegateMarkersPairAndCreateNoBlock pins the live path: a delegate
// call appends exactly one start marker and one end marker to the
// conversation — the role, never the task text — and still creates no tool
// block, with no orphan recorded against the ledger that owns blocks.
func TestDelegateMarkersPairAndCreateNoBlock(t *testing.T) {
	ui := newQueuedApp(t)

	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args:    `{"role":"developer","prompt":"rewrite the parser and audit every caller"}`,
		RawArgs: `{"role":"developer","prompt":"rewrite the parser and audit every caller","description":"parser work"}`,
	})
	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Result:  `{"status":"report","result":"the report text"}`,
		Outcome: types.ToolOutcomeOK,
	})

	want := []string{"delegate → developer", "delegate → report"}
	waitForUI(t, ui, func() bool { return textLinesMatch(plainTextLines(ui), want) },
		"the delegate call did not produce exactly the marker pair")

	blocks := 0
	onUI(t, ui, func() { blocks = len(toolBlocks(ui, "run1.1")) })
	if blocks != 0 {
		t.Fatalf("a delegate call created a tool block: %d", blocks)
	}
	counts := ui.toolOrphanCounts()
	if len(counts) != 0 {
		t.Fatalf("marker emission polluted the block ledger's orphan tally: %v", counts)
	}
}

// TestDelegateEndBeforeStartPairsInEventOrder pins the reordered path the
// saturated queue can produce: the critical-update fallback applies an end
// while the start still waits in the queue (internal/tui/event_queue.go),
// so the end marker must hold under the call's key and land only when the
// start line lands — immediately after it (yaah-3j3r AC4).
func TestDelegateEndBeforeStartPairsInEventOrder(t *testing.T) {
	ui := newQueuedApp(t)

	// The fallback applied the end update first: no start has landed.
	onUI(t, ui, func() {
		ui.appendDelegateEnd("run1.1", "delegate → report")
	})
	if got := snapshotTextLines(t, ui); len(got) != 0 {
		t.Fatalf("the end marker appended before its start: %v", got)
	}

	// The start's update runs afterwards: the pair lands together, start
	// first, end right after it.
	onUI(t, ui, func() {
		ui.appendDelegateStart("run1.1", "developer")
	})
	want := []string{"delegate → developer", "delegate → report"}
	if got := snapshotTextLines(t, ui); !textLinesMatch(got, want) {
		t.Fatalf("the reordered pair did not land as start then end: %v", got)
	}
	// The held end was consumed, not left behind.
	ui.delegateMu.Lock()
	held := len(ui.delegateHeldEnds)
	ui.delegateMu.Unlock()
	if held != 0 {
		t.Fatalf("a held end leaked after its start landed: %d", held)
	}
}

// TestDelegateDroppedStartEndRendersAlone pins the loss path: a start whose
// update could never be scheduled settles its key from the event forwarder,
// so the end marker renders alone rather than waiting forever behind a
// start that is never coming.
func TestDelegateDroppedStartEndRendersAlone(t *testing.T) {
	ui := newQueuedApp(t)

	// The forwarder's drop path (proxy.go), as it runs off the UI goroutine.
	ui.dropDelegateStart("run1.1")

	onUI(t, ui, func() {
		ui.appendDelegateEnd("run1.1", "delegate → interrupted")
	})
	want := []string{"delegate → interrupted"}
	if got := snapshotTextLines(t, ui); !textLinesMatch(got, want) {
		t.Fatalf("the end did not render alone after a dropped start: %v", got)
	}
}

// TestDelegateDroppedStartWiring drives the same loss path through
// HandleEvent under a saturated queue, the way the tool-block drop tests do:
// the start's update is refused while saturated (so the forwarder settles
// the key), and the end's update — scheduled once the queue drains — must
// render its marker alone, with no block and no ledger orphan.
func TestDelegateDroppedStartWiring(t *testing.T) {
	ui := newQueuedApp(t)

	restore := saturate(t, ui)
	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args:    `{"role":"developer"}`,
		RawArgs: `{"role":"developer","prompt":"do the thing"}`,
	})
	restore()

	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Result:  "cancelled",
		Error:   "context canceled",
		Outcome: types.ToolOutcomeCancelled,
	})

	want := []string{"delegate → interrupted"}
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), want)
	}, "the end marker did not render alone after its start update was dropped")

	blocks := 0
	onUI(t, ui, func() { blocks = len(toolBlocks(ui, "run1.1")) })
	if blocks != 0 {
		t.Fatalf("a delegate call created a tool block: %d", blocks)
	}
	counts := ui.toolOrphanCounts()
	if len(counts) != 0 {
		t.Fatalf("the marker paths polluted the block ledger's orphan tally: %v", counts)
	}
}

// TestDelegateRefusedEmptyReasonFails pins the empty-error outcome: a
// refusal with an empty reason is an error end with empty text and must
// render failed, not done — the same branch rule the block settlement
// applies (yaah-77f1, Robin r1).
func TestDelegateRefusedEmptyReasonFails(t *testing.T) {
	ui := newQueuedApp(t)

	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args:    `{"role":"developer"}`,
		RawArgs: `{"role":"developer"}`,
	})
	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Outcome: types.ToolOutcomeError,
	})

	want := []string{"delegate → developer", "delegate → failed: error"}
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), want)
	}, "an empty-reason refusal must render failed, not done")
}

// TestDelegatePairingStateRetires pins that the pairing maps hold only
// in-flight or lost dispatches: a completed pair retires its key, so a
// long session's marker state does not grow with its dispatch count
// (Robin r1).
func TestDelegatePairingStateRetires(t *testing.T) {
	ui := newQueuedApp(t)

	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args: `{"role":"developer"}`, RawArgs: `{"role":"developer"}`,
	})
	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Result: `{"status":"report"}`, Outcome: types.ToolOutcomeOK,
	})
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui),
			[]string{"delegate → developer", "delegate → report"})
	}, "the marker pair did not land")

	waitForUI(t, ui, func() bool {
		ui.delegateMu.Lock()
		defer ui.delegateMu.Unlock()
		return len(ui.delegateStarted) == 0 && len(ui.delegateAppended) == 0 && len(ui.delegateHeldEnds) == 0
	}, "a completed pair left its key in the pairing state")
}

// TestDelegateDroppedEndSettledBySweep pins the dangling-pair path: an end
// whose update could not be scheduled leaves a start marker with nothing
// coming after it, so the turn-end sweep settles the pair with an
// interrupted marker — the marker analogue of the block seal (yaah-ebhe,
// Robin r1).
func TestDelegateDroppedEndSettledBySweep(t *testing.T) {
	ui := newQueuedApp(t)

	// The start lands normally.
	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args: `{"role":"developer"}`, RawArgs: `{"role":"developer"}`,
	})
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), []string{"delegate → developer"})
	}, "the start marker never landed")

	// The end's update is refused while saturated: recorded as lost.
	restore := saturate(t, ui)
	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Result: `{"status":"report"}`, Outcome: types.ToolOutcomeOK,
	})
	restore()

	// The turn ends: the sweep settles the pair.
	ui.HandleEvent(&agent.DoneEvent{Response: "done", ContextWindow: 8000})

	want := []string{"delegate → developer", "delegate → interrupted"}
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), want)
	}, "the sweep did not settle the dangling start marker")

	waitForUI(t, ui, func() bool {
		ui.delegateMu.Lock()
		defer ui.delegateMu.Unlock()
		return len(ui.delegateStarted) == 0 && len(ui.delegateEndLost) == 0
	}, "the settled pair left its records in the pairing state")
}

// TestDelegateDroppedEndBeforeDroppedStartSweptAlone pins the both-dropped
// corner: the start settles its key on the forwarder, the end's update is
// refused too, and the sweep then renders the interrupted end alone — the
// same end-alone convention the dropped-start path renders live.
func TestDelegateDroppedEndBeforeDroppedStartSweptAlone(t *testing.T) {
	ui := newQueuedApp(t)

	restore := saturate(t, ui)
	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args: `{"role":"developer"}`, RawArgs: `{"role":"developer"}`,
	})
	restore()
	restore = saturate(t, ui)
	ui.HandleEvent(&agent.ToolEndEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Result: "cancelled", Error: "context canceled", Outcome: types.ToolOutcomeCancelled,
	})
	restore()

	ui.HandleEvent(&agent.DoneEvent{Response: "done", ContextWindow: 8000})

	want := []string{"delegate → interrupted"}
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), want)
	}, "the sweep did not settle the both-dropped dispatch")

	blocks := 0
	onUI(t, ui, func() { blocks = len(toolBlocks(ui, "run1.1")) })
	if blocks != 0 {
		t.Fatalf("a delegate call created a tool block: %d", blocks)
	}
}

// TestDelegateMissingEndSettledBySweep pins the missing-end path: a start
// marker whose end event never arrives at all — not merely a dropped
// update — settles at the turn boundary, mirroring the seal sweepTurn
// performs for a still-Running block (yaah-ebhe, Robin r2).
func TestDelegateMissingEndSettledBySweep(t *testing.T) {
	ui := newQueuedApp(t)

	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args: `{"role":"developer"}`, RawArgs: `{"role":"developer"}`,
	})
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), []string{"delegate → developer"})
	}, "the start marker never landed")

	// No ToolEndEvent arrives; the turn ends.
	ui.HandleEvent(&agent.DoneEvent{Response: "done", ContextWindow: 8000})

	want := []string{"delegate → developer", "delegate → interrupted"}
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), want)
	}, "the sweep did not settle the start marker with no end coming")

	waitForUI(t, ui, func() bool {
		ui.delegateMu.Lock()
		defer ui.delegateMu.Unlock()
		return len(ui.delegateStarted) == 0 && len(ui.delegateAppended) == 0
	}, "the settled pair left its records in the pairing state")
}

// TestRestoreHistoryDelegateEmptyError pins the empty-error resume row: a
// persisted refusal with no reason settles to the same failed marker the
// live view renders, not a success (yaah-77f1, Robin r2).
func TestRestoreHistoryDelegateEmptyError(t *testing.T) {
	ui := New("test")
	ui.SetHistory([]HistoryItem{
		{
			Kind: HistoryAssistant,
			ToolCalls: []HistoryToolCall{
				{ID: "call-1", Name: "delegate", Delegate: true, Failed: true},
			},
		},
	})
	ui.restoreHistory()

	want := []string{"delegate → default", "delegate → failed: error"}
	if got := plainTextLines(ui); !textLinesMatch(got, want) {
		t.Fatalf("the empty-error delegate markers are wrong: %v", got)
	}
}

// TestDelegateEndLine pins the end marker's rendering: the outcome is
// authoritative, the envelope's own vocabulary names what settled, and the
// warnings — where a supervision intervention surfaces — ride the line
// (yaah-3j3r AC2).
func TestDelegateEndLine(t *testing.T) {
	tests := []struct {
		name string
		res  string
		err  string
		intr bool
		want string
	}{
		{
			name: "interrupted ignores the cancellation error text",
			err:  "context canceled", intr: true,
			want: "delegate → interrupted",
		},
		{
			name: "error text clips to its first line",
			err:  "world never became ready\nlater detail",
			want: "delegate → failed: world never became ready",
		},
		{
			name: "proposal envelope names its proposal",
			res:  `{"status":"proposal","proposal_id":"p-7"}`,
			want: "delegate → proposal p-7",
		},
		{
			name: "proposal without an id still names the lane",
			res:  `{"status":"proposal"}`,
			want: "delegate → proposal",
		},
		{
			name: "report with an intervention warning",
			res:  `{"status":"report","warnings":["supervisor steered the run: budget"]}`,
			want: "delegate → report — ⚠ supervisor steered the run: budget",
		},
		{
			name: "multiple warnings ride one line",
			res:  `{"status":"report","warnings":["dispatch world degraded: no worktree","supervisor steered the run: budget"]}`,
			want: "delegate → report — ⚠ dispatch world degraded: no worktree; supervisor steered the run: budget",
		},
		{
			name: "shared lane",
			res:  `{"status":"shared"}`,
			want: "delegate → shared workspace",
		},
		{
			name: "background accept",
			res:  `{"status":"running"}`,
			want: "delegate → running in background",
		},
		{
			name: "completed background job",
			res:  `{"status":"completed","result":"done text"}`,
			want: "delegate → done",
		},
		{
			name: "seal failed",
			res:  `{"status":"seal_failed"}`,
			want: "delegate → seal failed",
		},
		{
			name: "error envelope keeps its own words",
			res:  `{"status":"error","error":"timed out waiting for the world"}`,
			want: "delegate → failed: timed out waiting for the world",
		},
		{
			name: "raw report text renders done",
			res:  "the child's plain report text",
			want: "delegate → done",
		},
		{
			name: "truncated envelope renders done",
			res:  `{"status":"report","result":"aaa` + strings.Repeat("b", 400) + `...[truncated]`,
			want: "delegate → done",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := delegateEndLine(tt.res, tt.err, tt.intr); got != tt.want {
				t.Fatalf("delegateEndLine() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestDelegateStartLine pins the start marker: the role, or the engine's
// own default when the call did not name one.
func TestDelegateStartLine(t *testing.T) {
	if got := delegateStartLine("developer"); got != "delegate → developer" {
		t.Fatalf("delegateStartLine(developer) = %q", got)
	}
	if got := delegateStartLine(""); got != "delegate → default" {
		t.Fatalf("delegateStartLine(\"\") = %q, want the engine's default role", got)
	}
}

// TestDelegateStartRoleFallback pins that the marker's role comes from the
// call's full arguments with the engine's fallback, never from the task
// text.
func TestDelegateStartRoleFallback(t *testing.T) {
	ui := newQueuedApp(t)

	ui.HandleEvent(&agent.ToolStartEvent{
		Key: "run1.1", ID: 1, Name: "delegate",
		Args:    `{"prompt":"do the thing"}`,
		RawArgs: `{"prompt":"do the thing"}`,
	})
	waitForUI(t, ui, func() bool {
		return textLinesMatch(plainTextLines(ui), []string{"delegate → default"})
	}, "a call with no role did not render the engine's default")
}

// TestDelegateRoleFromArgs pins the extraction: json.Unmarshal semantics,
// exactly the engine's own parseTaskArgs, so a prompt carrying the literal
// text of a role field can never leak into the marker.
func TestDelegateRoleFromArgs(t *testing.T) {
	tests := []struct {
		name string
		args string
		want string
	}{
		{"role", `{"role":"reviewer","prompt":"p"}`, "reviewer"},
		{"no role", `{"prompt":"p"}`, ""},
		{"unparseable", `{"prompt":"use "role":"x" syntax"}`, ""},
		{"task text never matches", `{"prompt":"now delegate with role developer"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := delegateRoleFromArgs(tt.args); got != tt.want {
				t.Fatalf("delegateRoleFromArgs(%q) = %q, want %q", tt.args, got, tt.want)
			}
		})
	}
}

// TestRestoreHistoryDelegateMarkers pins the resumed path: a restored
// delegate row renders the same two lines the live view appends, from the
// same facts, and creates no block — in call order with the blocks of its
// own batch (yaah-3j3r AC3).
func TestRestoreHistoryDelegateMarkers(t *testing.T) {
	ui := New("test")
	ui.SetHistory([]HistoryItem{
		{
			Kind: HistoryAssistant,
			Text: "running the batch",
			ToolCalls: []HistoryToolCall{
				{
					ID: "call-1", Name: "delegate", Delegate: true,
					Args:   `{"role":"reviewer","prompt":"review the diff"}`,
					Result: `{"status":"report","warnings":["supervisor steered the run: budget"]}`,
				},
				{
					ID: "call-2", Name: "read", Args: `{"path":"a.go"}`,
					Summary: "read a.go (3 chars)", Result: "abc",
				},
			},
		},
	})
	ui.restoreHistory()

	want := []string{
		"delegate → reviewer",
		"delegate → report — ⚠ supervisor steered the run: budget",
	}
	if got := plainTextLines(ui); !textLinesMatch(got, want) {
		t.Fatalf("the restored delegate markers are wrong: %v", got)
	}
	blocks := 0
	for i := 0; i < ui.tr.Len(); i++ {
		if tb := ui.tr.ItemAt(i).ToolBlock; tb != nil {
			blocks++
			if tb.ID() == "history-tool-0-0" {
				t.Fatalf("the delegate row created a block: %s", tb.ID())
			}
		}
	}
	if blocks != 1 {
		t.Fatalf("restored blocks = %d, want only the read call's", blocks)
	}
}

// TestRestoreHistoryDelegateInterrupted pins the interrupted projection on
// resume: a delegate row whose turn ended before a result existed renders
// the same interrupted end marker the live view renders for a cancelled
// call.
func TestRestoreHistoryDelegateInterrupted(t *testing.T) {
	ui := New("test")
	ui.SetHistory([]HistoryItem{
		{
			Kind: HistoryAssistant,
			ToolCalls: []HistoryToolCall{
				{ID: "call-1", Name: "delegate", Delegate: true, Interrupted: true},
			},
		},
	})
	ui.restoreHistory()

	want := []string{"delegate → default", "delegate → interrupted"}
	if got := plainTextLines(ui); !textLinesMatch(got, want) {
		t.Fatalf("the interrupted delegate markers are wrong: %v", got)
	}
}
