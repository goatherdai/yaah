package yaah

import (
	"testing"

	"github.com/goatherdai/yaah/internal/agent"
)

type captureView struct {
	events []agent.Event
}

func (v *captureView) HandleEvent(evt agent.Event) { v.events = append(v.events, evt) }

type safeCaptureView struct {
	captureView
}

func (v *safeCaptureView) AcceptsEventsBetweenRuns() bool { return true }

// The session delegates its between-run event buffer to engine.EventBuffer;
// these tests pin the delegation. The buffer's own internals (bound, eviction
// pairing, pending counts) are covered by internal/engine/events_test.go.

// A view that cannot safely write between runs (REPL/ACP) receives the event
// when the next run's view forwarder drains the buffer.
func TestDispatchEventBuffersForUnsafeView(t *testing.T) {
	sess := &agentSession{}
	view := &captureView{}
	sess.SetView(view)

	sess.dispatchEvent(&agent.SubAgentEndEvent{SubAgentID: "bg-1"})
	if len(view.events) != 0 {
		t.Fatalf("unsafe view received %d event(s) between runs, want 0", len(view.events))
	}

	sess.deliverPendingEvents()
	if len(view.events) != 1 {
		t.Fatalf("view received %d event(s) after drain, want 1", len(view.events))
	}
	if _, ok := view.events[0].(*agent.SubAgentEndEvent); !ok {
		t.Fatalf("delivered event = %T, want *agent.SubAgentEndEvent", view.events[0])
	}
}

// Views that marshal HandleEvent onto their own queue (TUI/web) receive
// between-run events immediately.
func TestDispatchEventDeliversForSafeView(t *testing.T) {
	sess := &agentSession{}
	view := &safeCaptureView{}
	sess.SetView(view)

	sess.dispatchEvent(&agent.SubAgentEndEvent{SubAgentID: "bg-1"})
	if len(view.events) != 1 {
		t.Fatalf("safe view received %d event(s), want 1", len(view.events))
	}
}

// Headless/serve sessions have no view; buffering their events would retain
// results forever.
func TestDispatchEventDropsWithoutView(t *testing.T) {
	sess := &agentSession{}
	sess.dispatchEvent(&agent.SubAgentEndEvent{SubAgentID: "bg-1"})

	sess.SetView(agent.NoopView{})
	sess.dispatchEvent(&agent.SubAgentEndEvent{SubAgentID: "bg-2"})
	sess.deliverPendingEvents()
}

// ACP installs a new view per prompt. Buffered events must replay to the
// view that produced them, not to whichever session arrives next.
func TestPendingEventsKeepTheirDestinationView(t *testing.T) {
	sess := &agentSession{}
	viewA := &captureView{}
	viewB := &captureView{}

	sess.SetView(viewA)
	sess.dispatchEvent(&agent.SubAgentEndEvent{SubAgentID: "bg-a"})

	sess.SetView(viewB)
	sess.deliverPendingEvents()

	if len(viewA.events) != 1 {
		t.Fatalf("view A received %d event(s), want 1", len(viewA.events))
	}
	if len(viewB.events) != 0 {
		t.Fatalf("view B received %d event(s), want 0", len(viewB.events))
	}
}
