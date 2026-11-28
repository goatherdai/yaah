package tui

import (
	"sync/atomic"
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/types"
)

// The activity line's Tool overlay is derived from the in-flight set
// (syncToolActivity), not pushed once per start. These tests drive it
// through the proxy the way the engine does: a start and an end per call,
// under one turn, with concurrent calls overlapping (yaah-77f1 child 5).

func activityStart(key string, id int64, name string) *agent.ToolStartEvent {
	return &agent.ToolStartEvent{Key: key, ID: id, Name: name, Args: "{}"}
}

func activityEnd(key string, id int64, name string) *agent.ToolEndEvent {
	return &agent.ToolEndEvent{Key: key, ID: id, Name: name, Args: "{}", Outcome: types.ToolOutcomeOK}
}

// activityNow reads the state and detail on the UI goroutine, so a test
// never races the drain goroutine that runs queued updates.
func activityNow(t *testing.T, ui *App) (activity.State, string) {
	t.Helper()
	var s activity.State
	var d string
	waitForUI(t, ui, func() bool {
		s, d = ui.ActivityState(), ui.activityLine.Detail()
		return true
	}, "activity probe never serviced")
	return s, d
}

// settleQueued returns once every update queued before it has run. The
// sentinel rides the critical path, which is not dropped; the precondition
// is at most one thinking update outstanding — the coalescer can re-queue
// itself at the tail of the non-critical path, behind the sentinel.
func settleQueued(t *testing.T, ui *App) {
	t.Helper()
	var processed atomic.Bool
	ui.queueUpdateCritical(func() { processed.Store(true) })
	waitForUI(t, ui, processed.Load, "queued updates never settled")
}

func TestConcurrentToolsKeepTheOverlayUntilTheLastEnd(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.1", 1, "bash"))
	ui.HandleEvent(activityStart("run1.2", 2, "read"))
	waitForUI(t, ui, func() bool {
		return ui.ActivityState() == activity.Tool && ui.activityLine.Detail() == "bash, read"
	}, "two in-flight calls did not show both names")

	ui.HandleEvent(activityEnd("run1.1", 1, "bash"))
	waitForUI(t, ui, func() bool { return ui.activityLine.Detail() == "read" },
		"the first end did not narrow the label to the remaining call")
	if s, _ := activityNow(t, ui); s != activity.Tool {
		t.Fatalf("state after the first of two ends = %v, want Tool", s)
	}

	ui.HandleEvent(activityEnd("run1.2", 2, "read"))
	waitForUI(t, ui, func() bool { return ui.ActivityState() != activity.Tool },
		"the last end did not pop the overlay")
	waitForUI(t, ui, func() bool { return len(ui.inFlight) == 0 }, "the in-flight set was not emptied")
}

// The depth-1 stack used to store the overlay as its own restore target
// when a base update arrived during it, so the end popped back to a
// stale "Running" label. The base must be updated beneath the overlay
// instead, and the end must reveal it.
func TestReasoningTickDuringAToolKeepsTheOverlayAndItsBase(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.1", 1, "bash"))
	waitForUI(t, ui, func() bool { return ui.ActivityState() == activity.Tool }, "the start did not raise the overlay")

	ui.HandleEvent(&agent.ThinkingEvent{Text: "checking the output"})
	settleQueued(t, ui)
	if s, _ := activityNow(t, ui); s != activity.Tool {
		t.Fatalf("state after a reasoning tick during a tool = %v, want Tool", s)
	}

	ui.HandleEvent(activityEnd("run1.1", 1, "bash"))
	if s, _ := activityNow(t, ui); s != activity.Reasoning {
		t.Fatalf("state after the end = %v, want Reasoning (the base under the overlay), not a stale Tool", s)
	}
}

// Done seals every block of the turn; no call of the finished turn may
// leak into the next turn's label.
func TestDoneClearsTheInFlightSet(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.1", 1, "bash"))
	ui.HandleEvent(activityStart("run1.2", 2, "read"))
	waitForUI(t, ui, func() bool { return ui.activityLine.Detail() == "bash, read" }, "two calls did not register")

	ui.HandleEvent(&agent.DoneEvent{})
	waitForUI(t, ui, func() bool { return ui.ActivityState() == activity.Idle }, "Done did not settle the activity line")
	waitForUI(t, ui, func() bool { return len(ui.inFlight) == 0 }, "Done left calls in flight")

	ui.HandleEvent(activityStart("run2.1", 1, "grep"))
	waitForUI(t, ui, func() bool { return ui.activityLine.Detail() == "grep" },
		"the next turn's label leaked the previous turn's calls")
}

// A delegate draws no tool block and owns the SubAgent state instead, so
// its pair must leave the tool overlay and the set untouched — including
// when a real call is in flight alongside it: the delegate's end must not
// pop the other call's overlay.
func TestDelegatePairDoesNotTouchTheToolOverlay(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.0", 9, "bash"))
	ui.HandleEvent(activityStart("run1.1", 1, "delegate"))
	settleQueued(t, ui)
	waitForUI(t, ui, func() bool { return len(ui.inFlight) == 1 && ui.inFlight["run1.0"] == "bash" },
		"the in-flight set does not hold exactly the real call")

	ui.HandleEvent(activityEnd("run1.1", 1, "delegate"))
	settleQueued(t, ui)
	waitForUI(t, ui, func() bool { return ui.activityLine.Detail() == "bash" },
		"the delegate's end popped or altered the real call's overlay")
}

// A tool ending while a question is on screen must not dismiss it: the
// end settles only the tool overlay. (The old unconditional Restore
// popped whatever overlay was up.)
func TestToolEndDoesNotPopAnotherOverlay(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.1", 1, "bash"))
	waitForUI(t, ui, func() bool { return ui.ActivityState() == activity.Tool }, "the start did not raise the overlay")
	ui.queueUpdateCritical(func() { ui.setActivity(activity.Asking, "") })
	if s, _ := activityNow(t, ui); s != activity.Asking {
		t.Fatalf("setup: state = %v, want Asking", s)
	}

	ui.HandleEvent(activityEnd("run1.1", 1, "bash"))
	if s, _ := activityNow(t, ui); s != activity.Asking {
		t.Fatalf("state after a tool end during a question = %v, want Asking", s)
	}

	ui.queueUpdateCritical(func() { ui.restoreActivity() })
	if s, _ := activityNow(t, ui); s != activity.Idle {
		t.Fatalf("state after the question resolved = %v, want Idle (no calls left, no stale Tool)", s)
	}
}

// The nested composition: a tool, a delegate, and a question. Resolving
// the question pops the depth-1 stack to the base state; sync must then
// land on the still-running delegate rather than re-pushing the tool
// (which would make the label depend on event order).
func TestQuestionResolvedDuringADelegateLandsOnTheDelegate(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.0", 9, "bash"))
	ui.HandleEvent(&agent.SubAgentStartEvent{SubAgentID: "sa1", Role: "developer", Prompt: "p"})
	if s, d := activityNow(t, ui); s != activity.SubAgent || d != "developer" {
		t.Fatalf("setup: state = %v %q, want SubAgent developer", s, d)
	}
	ui.queueUpdateCritical(func() { ui.setActivity(activity.Asking, "") })
	if s, _ := activityNow(t, ui); s != activity.Asking {
		t.Fatalf("setup: state = %v, want Asking", s)
	}
	ui.queueUpdateCritical(func() { ui.restoreActivity() })
	if s, d := activityNow(t, ui); s != activity.SubAgent || d != "developer" {
		t.Fatalf("state after resolving the question = %v %q, want SubAgent developer", s, d)
	}
}

// The label names the first two calls in start order, then a bracketed count.
func TestToolActivityDetailNames(t *testing.T) {
	ui := New("test")
	for _, c := range [][2]string{{"k1", "bash"}, {"k2", "read"}, {"k3", "grep"}, {"k4", "ls"}} {
		ui.inFlightAdd(c[0], c[1])
	}
	if got := ui.toolActivityDetail(); got != "bash, read (+2 more)" {
		t.Errorf("detail = %q, want %q", got, "bash, read (+2 more)")
	}
	ui.inFlightRemove("k1")
	ui.inFlightRemove("k3")
	ui.inFlightRemove("k4")
	if got := ui.toolActivityDetail(); got != "read" {
		t.Errorf("detail after removals = %q, want %q", got, "read")
	}
	ui.inFlightAdd("k2", "read")
	if got := ui.toolActivityDetail(); got != "read" {
		t.Errorf("detail after a duplicate start = %q, want %q", got, "read")
	}
	ui.inFlightAdd("k5", "ls")
	if got := ui.toolActivityDetail(); got != "read, ls" {
		t.Errorf("detail after re-adding = %q, want %q", got, "read, ls")
	}
}

// A deliberate stop (the Esc hook → HideThinking) is a turn boundary: it
// empties the set. A tool end delivered afterwards must not resurrect a
// "Running …" label — and with it the stop gate — against a run that no
// longer exists.
func TestStopDoesNotResurrectTheToolOverlay(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.1", 1, "bash"))
	ui.HandleEvent(activityStart("run1.2", 2, "read"))
	waitForUI(t, ui, func() bool { return ui.activityLine.Detail() == "bash, read" }, "two calls did not register")

	ui.queueUpdateCritical(func() { ui.HideThinking() })
	if s, d := activityNow(t, ui); s != activity.Idle || d != "" {
		t.Fatalf("after the stop: state = %v %q, want Idle", s, d)
	}
	waitForUI(t, ui, func() bool { return len(ui.inFlight) == 0 }, "the stop left calls in flight")

	ui.HandleEvent(activityEnd("run1.1", 1, "bash"))
	settleQueued(t, ui)
	var state activity.State
	var active bool
	waitForUI(t, ui, func() bool {
		state, active = ui.ActivityState(), ui.agentActive
		return true
	}, "probe never serviced")
	if state != activity.Idle {
		t.Fatalf("state after a lingering end = %v, want Idle (no resurrection)", state)
	}
	if active {
		t.Error("agentActive was re-armed by a lingering end")
	}
}
