package engine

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

// A view that cannot safely write between runs (REPL/ACP) receives the event
// when the next run's view forwarder drains the buffer.
func TestDispatchEventBuffersForUnsafeView(t *testing.T) {
	var buf EventBuffer
	view := &captureView{}
	buf.SetView(view)

	buf.Dispatch(&agent.SubAgentEndEvent{SubAgentID: "bg-1"})
	if len(view.events) != 0 {
		t.Fatalf("unsafe view received %d event(s) between runs, want 0", len(view.events))
	}

	buf.Deliver()
	if len(view.events) != 1 {
		t.Fatalf("view received %d event(s) after drain, want 1", len(view.events))
	}
	if _, ok := view.events[0].(*agent.SubAgentEndEvent); !ok {
		t.Fatalf("delivered event = %T, want *agent.SubAgentEndEvent", view.events[0])
	}
	if len(buf.pending) != 0 {
		t.Errorf("pending buffer = %d after drain, want 0", len(buf.pending))
	}
}

// Views that marshal HandleEvent onto their own queue (TUI/web) receive
// between-run events immediately.
func TestDispatchEventDeliversForSafeView(t *testing.T) {
	var buf EventBuffer
	view := &safeCaptureView{}
	buf.SetView(view)

	buf.Dispatch(&agent.SubAgentEndEvent{SubAgentID: "bg-1"})
	if len(view.events) != 1 {
		t.Fatalf("safe view received %d event(s), want 1", len(view.events))
	}
	if len(buf.pending) != 0 {
		t.Errorf("safe view buffered %d event(s), want 0", len(buf.pending))
	}
}

// Headless/serve sessions have no view; buffering their events would retain
// results forever.
func TestDispatchEventDropsWithoutView(t *testing.T) {
	var buf EventBuffer
	buf.Dispatch(&agent.SubAgentEndEvent{SubAgentID: "bg-1"})
	if len(buf.pending) != 0 {
		t.Fatalf("no-view session buffered %d event(s), want 0", len(buf.pending))
	}

	buf.SetView(agent.NoopView{})
	buf.Dispatch(&agent.SubAgentEndEvent{SubAgentID: "bg-2"})
	if len(buf.pending) != 0 {
		t.Fatalf("NoopView session buffered %d event(s), want 0", len(buf.pending))
	}
}

// ACP installs a new view per prompt. Buffered events must replay to the
// view that produced them, not to whichever session arrives next.
func TestPendingEventsKeepTheirDestinationView(t *testing.T) {
	var buf EventBuffer
	viewA := &captureView{}
	viewB := &captureView{}

	buf.SetView(viewA)
	buf.Dispatch(&agent.SubAgentEndEvent{SubAgentID: "bg-a"})

	buf.SetView(viewB)
	buf.Deliver()

	if len(viewA.events) != 1 {
		t.Fatalf("view A received %d event(s), want 1", len(viewA.events))
	}
	if len(viewB.events) != 0 {
		t.Fatalf("view B received %d event(s), want 0", len(viewB.events))
	}
}

// An unsafe view that never starts another run must not grow the buffer
// without bound.
func TestDispatchEventBufferIsBounded(t *testing.T) {
	var buf EventBuffer
	buf.SetView(&captureView{})

	for i := 0; i < maxPendingEvents+10; i++ {
		buf.Dispatch(&agent.SubAgentEndEvent{SubAgentID: "bg"})
	}
	if got := len(buf.pending); got != maxPendingEvents {
		t.Fatalf("pending buffer = %d, want %d", got, maxPendingEvents)
	}
}

// Evicting a start must evict its matching end too, so the cap cannot leave
// a lone completion for the REPL/ACP to render.
func TestPendingEventEvictionDropsStartAndEndTogether(t *testing.T) {
	var buf EventBuffer
	buf.SetView(&captureView{})

	buf.Dispatch(&agent.SubAgentStartEvent{SubAgentID: "bg-1"})
	for i := 0; i < maxPendingEvents-1; i++ {
		buf.Dispatch(&agent.SubAgentStartEvent{SubAgentID: "bg-other"})
	}
	buf.Dispatch(&agent.SubAgentEndEvent{SubAgentID: "bg-1"})
	// Buffer is at the cap, with bg-1's start at the front and its end last.
	// The next dispatch evicts the start and must take the end with it.
	buf.Dispatch(&agent.SubAgentStartEvent{SubAgentID: "bg-next"})

	for _, p := range buf.pending {
		if end, ok := p.evt.(*agent.SubAgentEndEvent); ok && end.SubAgentID == "bg-1" {
			t.Fatal("evicted start left its matching end in the buffer")
		}
	}
}

// View reports the installed view under the buffer's own lock.
func TestEventBufferView(t *testing.T) {
	var buf EventBuffer
	if got := buf.View(); got != nil {
		t.Fatalf("View() = %v, want nil on a fresh buffer", got)
	}
	view := &captureView{}
	buf.SetView(view)
	if got := buf.View(); got != view {
		t.Fatalf("View() = %v, want the installed view", got)
	}
}
