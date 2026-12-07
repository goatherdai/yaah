package tui

import (
	"testing"
	"time"

	"strings"

	"github.com/goatherdai/yaah/internal/control"
)

func TestHandleControlMsg_Approval(t *testing.T) {
	ui := New("test")

	var approvedName, approvedArgs string
	ui.ShowApprovalFn = func(name, args string, onAnswer func(bool)) {
		approvedName = name
		approvedArgs = args
		onAnswer(true)
	}

	ch := make(chan bool, 1)
	ui.handleControlMsg(&control.Approval{
		Name:      "bash",
		Args:      "git diff",
		ApproveCh: ch,
	})

	if approvedName != "bash" {
		t.Errorf("expected approval name 'bash', got %q", approvedName)
	}
	if approvedArgs != "git diff" {
		t.Errorf("expected approval args 'git diff', got %q", approvedArgs)
	}

	select {
	case approved := <-ch:
		if !approved {
			t.Error("expected approval to be true")
		}
	case <-time.After(time.Second):
		t.Fatal("approval channel never received answer")
	}
}

func TestHandleControlMsg_ApprovalDenied(t *testing.T) {
	ui := New("test")

	ui.ShowApprovalFn = func(name, args string, onAnswer func(bool)) {
		onAnswer(false)
	}

	ch := make(chan bool, 1)
	ui.handleControlMsg(&control.Approval{
		Name:      "bash",
		Args:      "rm -rf /",
		ApproveCh: ch,
	})

	select {
	case approved := <-ch:
		if approved {
			t.Error("expected approval to be false")
		}
	case <-time.After(time.Second):
		t.Fatal("approval channel never received answer")
	}
}

func TestHandleControlMsg_Continue(t *testing.T) {
	ui := New("test")

	var continueCalled bool
	ui.ShowApprovalFn = func(name, args string, onAnswer func(bool)) {
		continueCalled = true
		onAnswer(false)
	}

	ch := make(chan bool, 1)
	ui.handleControlMsg(&control.Continue{
		MaxIter:  10,
		AnswerCh: ch,
	})

	if !continueCalled {
		t.Error("expected ShowApproval to be called for CtrlContinue")
	}

	select {
	case cont := <-ch:
		if cont {
			t.Error("expected continue to be false")
		}
	case <-time.After(time.Second):
		t.Fatal("continue channel never received answer")
	}
}

// TestHandleControlMsg_CompactionSummary pins yaah-v378.5: the produced
// summary is rendered as a DURABLE conversation entry (not ephemeral
// status), with the trim fallback visible as "no summary produced".
// yaah-auc6: the manual :compact path renders a sealed themable tool row
// (icon + theme), then the compacted context as normal markdown. No card
// header, no token arithmetic, no double render.
func TestHandleControlMsg_CompactionSummary(t *testing.T) {
	ui := New("test")
	before := ui.tr.Len()

	ui.handleControlMsg(&control.CompactionSummary{
		Summary: "## Goal\n- address review comments\n\n## Done\n- landed the replay knob",
		Method:  "single",
		Before:  90000,
		After:   6000,
		Window:  200000,
	})

	if ui.tr.Len() != before+2 {
		t.Fatalf("transcript gained %d items, want 2 (tool row + summary)", ui.tr.Len()-before)
	}
	row := ui.tr.ItemAt(before)
	if row.ToolBlock == nil || row.ToolBlock.Name() != "compact" {
		t.Fatalf("item %d = %+v, want a compact toolblock", before, row)
	}
	if row.ToolBlock.IsRunning() {
		t.Error("manual compaction row left Running")
	}
	if !ui.tr.ItemAt(before + 1).Markdown {
		t.Error("compacted context is not normal markdown output")
	}
	ui.refreshMessages()
	painted := ui.tr.PaintedText()
	for _, unwanted := range []string{"90000 → 6000", "% saved", "no summary produced"} {
		if strings.Contains(painted, unwanted) {
			t.Errorf("bogus stat %q still rendered", unwanted)
		}
	}
	if !strings.Contains(painted, "landed the replay knob") {
		t.Errorf("summary body missing from painted transcript")
	}

	// Empty summary: still exactly one tool row, no second render.
	before2 := ui.tr.Len()
	ui.handleControlMsg(&control.CompactionSummary{Method: "trim", Before: 6000, After: 5000, Window: 200000})
	if got := ui.tr.Len() - before2; got != 1 {
		t.Errorf("empty-summary pass added %d items, want 1 (tool row only)", got)
	}
	if last := ui.tr.ItemAt(ui.tr.Len() - 1); last.ToolBlock == nil || last.ToolBlock.Name() != "compact" {
		t.Errorf("trim fallback rendered %+v, want a compact tool row", last)
	}
}
