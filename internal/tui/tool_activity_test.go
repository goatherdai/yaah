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

// settleQueued returns once every update queued before it has run.
func settleQueued(t *testing.T, ui *App) {
	t.Helper()
	var processed atomic.Bool
	ui.queueUpdate(func() { processed.Store(true) })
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
// its pair must leave the tool overlay and the set untouched.
func TestDelegatePairDoesNotTouchTheToolOverlay(t *testing.T) {
	ui := gateApp()
	done := make(chan struct{})
	defer close(done)
	drainUIEvents(ui, done)

	ui.HandleEvent(activityStart("run1.1", 1, "delegate"))
	settleQueued(t, ui)
	if s, _ := activityNow(t, ui); s != activity.Idle {
		t.Fatalf("state after a delegate start = %v, want Idle", s)
	}
	waitForUI(t, ui, func() bool { return len(ui.inFlight) == 0 }, "a delegate start entered the in-flight set")

	ui.HandleEvent(activityEnd("run1.1", 1, "delegate"))
	settleQueued(t, ui)
	if s, _ := activityNow(t, ui); s != activity.Idle {
		t.Fatalf("state after a delegate end = %v, want Idle", s)
	}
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

// The label names the first two calls in start order, then a count.
func TestToolActivityDetailNames(t *testing.T) {
	ui := New("test")
	for _, c := range [][2]string{{"k1", "bash"}, {"k2", "read"}, {"k3", "grep"}, {"k4", "ls"}} {
		ui.inFlightAdd(c[0], c[1])
	}
	if got := ui.toolActivityDetail(); got != "bash, read +2 more" {
		t.Errorf("detail = %q, want %q", got, "bash, read +2 more")
	}
	ui.inFlightRemove("k1")
	ui.inFlightRemove("k3")
	ui.inFlightRemove("k4")
	if got := ui.toolActivityDetail(); got != "read" {
		t.Errorf("detail after removals = %q, want %q", got, "read")
	}
	// A re-delivered start is not a second entry.
	ui.inFlightAdd("k2", "read")
	if got := ui.toolActivityDetail(); got != "read" {
		t.Errorf("detail after a duplicate start = %q, want %q", got, "read")
	}
}
