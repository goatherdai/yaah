package engine

import (
	"sync"

	"github.com/goatherdai/yaah/internal/agent"
)

// EventBuffer holds a session's pending between-run events. A view whose
// HandleEvent can safely run outside a prompt (TUI, web) receives events
// immediately; the rest are buffered until the next run's view forwarder
// drains them, so a background completion cannot interleave with the REPL
// prompt or an ACP connection write.
type EventBuffer struct {
	mu   sync.Mutex
	view agent.View
	// pending buffers session-scoped events for views whose
	// HandleEvent cannot safely run outside a prompt (the REPL and ACP
	// connection writers). Each event keeps the view it was produced for, so
	// an ACP session switch cannot replay another session's completion into
	// the new connection. Bounded so a view that never runs again cannot
	// retain results forever.
	pending []pendingEvent
	// evictedStarts records sub-agent IDs whose buffered start was dropped by
	// the cap; their later end is dropped too instead of rendering an
	// unmatched completion.
	evictedStarts map[string]bool
}

// SetView installs the view between-run events are delivered to.
func (b *EventBuffer) SetView(v agent.View) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.view = v
}

// View returns the view currently installed.
func (b *EventBuffer) View() agent.View {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.view
}

// maxPendingEvents bounds the between-run event buffer. A view that
// never starts another run (headless serve) must not retain result strings
// indefinitely.
const maxPendingEvents = 64

// pendingEvent pairs an event with the view that was current when it
// arrived. Unsafe views change between ACP prompts, so delivery must not use
// whatever view happens to be current at drain time.
type pendingEvent struct {
	view agent.View
	evt  agent.Event
}

// Dispatch delivers a session-scoped event to the current view. Only
// views that marshal HandleEvent onto their own UI loop (or otherwise guard
// their output) accept events between runs; the rest are buffered until the
// next run's view forwarder drains them, so a background completion cannot
// interleave with the REPL prompt or an ACP connection write. Nil and Noop
// views drop the event.
func (b *EventBuffer) Dispatch(evt agent.Event) {
	b.mu.Lock()
	v := b.view
	if v == nil || isNoopView(v) {
		b.mu.Unlock()
		return
	}
	safe := false
	if sink, ok := v.(interface{ AcceptsEventsBetweenRuns() bool }); ok {
		safe = sink.AcceptsEventsBetweenRuns()
	}
	if !safe {
		if len(b.pending) >= maxPendingEvents {
			b.evictOldestLocked()
		}
		if end, ok := evt.(*agent.SubAgentEndEvent); ok && b.evictedStarts[end.SubAgentID] {
			delete(b.evictedStarts, end.SubAgentID)
			b.mu.Unlock()
			return
		}
		b.pending = append(b.pending, pendingEvent{view: v, evt: evt})
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	v.HandleEvent(evt)
}

// evictOldestLocked drops the oldest buffered event. When that event
// is a sub-agent start, its matching end is dropped too, so the cap cannot
// leave a completion without its start. Caller holds b.mu.
func (b *EventBuffer) evictOldestLocked() {
	if len(b.pending) == 0 {
		return
	}
	first := b.pending[0]
	if start, ok := first.evt.(*agent.SubAgentStartEvent); ok {
		paired := false
		for i := 1; i < len(b.pending); i++ {
			end, ok := b.pending[i].evt.(*agent.SubAgentEndEvent)
			if ok && end.SubAgentID == start.SubAgentID && b.pending[i].view == first.view {
				b.pending = append(b.pending[:i], b.pending[i+1:]...)
				paired = true
				break
			}
		}
		if !paired {
			if b.evictedStarts == nil {
				b.evictedStarts = make(map[string]bool)
			}
			b.evictedStarts[start.SubAgentID] = true
		}
	}
	b.pending = b.pending[1:]
}

// isNoopView reports whether v discards events, so buffering them for a
// future run would only waste memory.
func isNoopView(v agent.View) bool {
	switch v.(type) {
	case agent.NoopView, *agent.NoopView:
		return true
	default:
		return false
	}
}

// Deliver replays buffered events to the view that produced
// them. It runs on the run's BrokerView forwarder goroutine, before any live
// broker event, so the view still sees events from exactly one goroutine and
// start/end order is preserved.
func (b *EventBuffer) Deliver() {
	b.mu.Lock()
	pending := b.pending
	b.pending = nil
	b.mu.Unlock()
	for _, p := range pending {
		if p.view != nil {
			p.view.HandleEvent(p.evt)
		}
	}
}
