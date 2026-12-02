package tui

import (
	"context"
	"time"

	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
)

const (
	uiEventQueueSize         = 512
	uiEventCriticalWaitLimit = 10 * time.Millisecond

	// uiMaxDirectFallbacks caps goroutines spawned by enqueueUIEventDirect.
	// tview's QueueUpdate/QueueUpdateDraw block until the main loop services
	// them, so uncapped spawning piles up blocked goroutines whenever the UI
	// thread stalls, and any straggler after App.Run returns blocks forever.
	uiMaxDirectFallbacks = 8

	// uiMaxDirectWaiters bounds goroutines waiting for a runner slot once
	// uiMaxDirectFallbacks is held (see enqueueUIEventDirect).
	uiMaxDirectWaiters = 16
)

type uiEvent struct {
	draw bool
	fn   func()
}

// startUIEventLoop starts a single consumer that serializes UI updates.
func (t *App) startUIEventLoop(done <-chan struct{}) {
	go func() {
		for {
			select {
			case <-done:
				return
			case ev := <-t.uiEventCh:
				if ev.fn == nil {
					continue
				}
				if ev.draw {
					t.App.QueueUpdateDraw(ev.fn)
				} else {
					t.App.QueueUpdate(ev.fn)
				}
			}
		}
	}()
}

func (t *App) queueUpdate(fn func()) {
	t.enqueueUIEvent(false, fn, false)
}

func (t *App) queueUpdateDraw(fn func()) {
	t.enqueueUIEvent(true, fn, false)
}

// queueUpdateCritical enqueues a mutator whose loss would misreport state. It
// reaches the queue even when the queue is saturated (a bounded direct
// fallback), and reports whether the update was scheduled — see
// enqueueUIEvent, which is the one place that return value is defined.
func (t *App) queueUpdateCritical(fn func()) bool {
	return t.enqueueUIEvent(false, fn, true)
}

func (t *App) queueUpdateDrawCritical(fn func()) bool {
	return t.enqueueUIEvent(true, fn, true)
}

func (t *App) queueThinkingUpdate(text string) {
	t.coalesceMu.Lock()
	// A delta with no phase open starts one: whatever ended the previous phase
	// (an answer token, a tool call, the turn end) sealed it, so its text must
	// not bleed into this block.
	if !t.thinkingOpen {
		t.thinkingOpen = true
		t.thinkingPhase++
		t.thinkingText.Reset()
	}
	t.thinkingText.WriteString(text)
	t.pendingThinkingLabel = text
	t.thinkingSeq++
	// The phase a new slot serves is captured HERE, in the same locked section
	// that marks the slot queued, and the closure carries it. A slot that is
	// already pending does not re-capture (the coalesced early return below):
	// it keeps serving the phase it was queued for. Reading the phase at
	// service time instead let a slot queued for phase A write phase B into the
	// transcript, because B's deltas coalesce into A's still-pending slot while
	// A's seal write sits behind it in the queue — see runThinkingUpdate.
	phase := t.thinkingPhase
	if t.thinkingQueued {
		t.coalesceMu.Unlock()
		observability.RecordTUIQueueEvent(context.Background(), "thinking", "coalesced", t.uiQueueDepth())
		return
	}
	t.thinkingQueued = true
	t.coalesceMu.Unlock()

	t.queueUpdateDraw(func() {
		t.runThinkingUpdate(phase)
	})
}

// runThinkingUpdate services the coalesced thinking slot queued for captured.
//
// INVARIANT: a coalesced slot serves only its originating phase. The slot
// coalesces, so it can still be pending after the phase it was queued for is
// sealed and a later phase has opened; the state read here is whichever phase
// is open NOW. Writing that to the slot's block would materialise the LATER
// phase first — the sealed phase's critical write is queued behind this slot
// — and the blocks would paint in reverse phase order even on an unsaturated
// FIFO. So a slot whose captured phase is no longer the current one applies
// nothing (the sealed phase's own seal write owns its text) and re-arms itself
// for the current phase, capturing it FRESH so the new phase gets its own
// callback behind that seal write.
func (t *App) runThinkingUpdate(captured uint64) {
	t.coalesceMu.Lock()
	label := t.pendingThinkingLabel
	seq := t.thinkingSeq
	phase, text := t.thinkingPhase, t.thinkingText.String()
	t.coalesceMu.Unlock()

	t.setBaseActivity(activity.Reasoning, "")
	t.activityLine.SetPreview(label)
	// The block capture rides the same coalesced update as the 60-rune
	// preview: one queue slot serves both surfaces, and the coalescer's drops
	// are what the phase's seal repairs with the full accumulated text. A
	// stale slot writes neither the block (it belongs to another phase) nor a
	// different preview (the preview always shows the newest delta).
	if phase == captured {
		t.applyReasoningText(phase, text)
	}

	t.coalesceMu.Lock()
	if phase == captured && seq == t.thinkingSeq {
		t.thinkingQueued = false
		t.coalesceMu.Unlock()
		return
	}
	// Either a delta arrived while this slot was serviced (seq advanced) or
	// the slot is stale (a later phase opened before it ran). Both re-arm, and
	// the re-arm captures the phase open NOW, never the one this slot was
	// queued for: re-arming with a stale phase would skip forever instead of
	// serving the phase that owns the accumulated text. thinkingQueued stays
	// set, so deltas arriving meanwhile coalesce into this re-armed slot.
	rearm := t.thinkingPhase
	t.coalesceMu.Unlock()

	t.queueUpdateDraw(func() {
		t.runThinkingUpdate(rearm)
	})
}

func (t *App) queueContextInfoUpdate(tokens, window int) {
	t.coalesceMu.Lock()
	t.pendingContextTokens = tokens
	t.pendingContextWindow = window
	t.contextSeq++
	if t.contextQueued {
		t.coalesceMu.Unlock()
		observability.RecordTUIQueueEvent(context.Background(), "context", "coalesced", t.uiQueueDepth())
		return
	}
	t.contextQueued = true
	t.coalesceMu.Unlock()

	t.queueUpdateDraw(func() {
		t.runContextInfoUpdate()
	})
}

func (t *App) runContextInfoUpdate() {
	t.coalesceMu.Lock()
	tokens := t.pendingContextTokens
	window := t.pendingContextWindow
	seq := t.contextSeq
	t.coalesceMu.Unlock()

	t.contextTokens = tokens
	t.contextWindow = window
	t.renderInfoPane()

	t.coalesceMu.Lock()
	if seq == t.contextSeq {
		t.contextQueued = false
		t.coalesceMu.Unlock()
		return
	}
	t.coalesceMu.Unlock()

	t.queueUpdateDraw(func() {
		t.runContextInfoUpdate()
	})
}

// enqueueUIEvent sends event work into a bounded queue. Non-critical events
// are dropped when full. Critical events wait briefly, then fall back to
// direct async QueueUpdate/QueueUpdateDraw so they are not dropped.
// It reports whether delivery was scheduled; a non-critical drop returns
// false so callers that own a "queued" flag can clear it.
func (t *App) enqueueUIEvent(draw bool, fn func(), critical bool) bool {
	if fn == nil {
		return true
	}

	t.bgMu.Lock()
	ch := t.uiEventCh
	done := t.bgDone
	depth := 0
	if ch != nil {
		depth = len(ch)
	}
	t.bgMu.Unlock()

	if ch == nil {
		observability.RecordTUIQueueEvent(context.Background(), "direct", "fallback", -1)
		return t.enqueueUIEventDirect(draw, fn)
	}

	eventType := "update"
	if draw {
		eventType = "draw"
	}

	ev := uiEvent{draw: draw, fn: fn}
	select {
	case ch <- ev:
		observability.RecordTUIQueueEvent(context.Background(), eventType, "enqueued", depth)
		return true
	default:
	}

	if !critical {
		t.uiEventDrops.Add(1)
		observability.RecordTUIQueueEvent(context.Background(), eventType, "dropped", depth)
		return false
	}

	timer := time.NewTimer(uiEventCriticalWaitLimit)
	defer timer.Stop()
	select {
	case ch <- ev:
		observability.RecordTUIQueueEvent(context.Background(), eventType, "enqueued", depth)
		return true
	case <-done:
		return false
	case <-timer.C:
		t.uiEventFallbacks.Add(1)
		observability.RecordTUIQueueEvent(context.Background(), eventType, "fallback", depth)
		return t.enqueueUIEventDirect(draw, fn)
	}
}

// enqueueUIEventDirect runs an event outside the managed queue. It is the
// critical-path fallback when the queue is saturated, or the path before
// Run() starts the consumer. It reports whether the event was scheduled:
// false means it was dropped (waiter pool full) or abandoned at shutdown,
// so the caller — requestRefresh's coalescing flag — can recover instead
// of treating the loss as a scheduled refresh.
//
// Runner concurrency is capped by uiMaxDirectFallbacks. When the cap is
// held, the event still runs: a runner goroutine waits for a slot —
// backpressure, not loss, because this path carries critical mutators
// whose loss is the stuck-tool-block class of bug. The waiting happens on
// the runner goroutine, never on the caller: HandleEvent runs on the
// agent loop and must return immediately
// (TestHandleEvent_DoesNotBlock). uiMaxDirectWaiters bounds the runner
// pileup when the UI thread stops servicing work; beyond it events are
// dropped and counted.
func (t *App) enqueueUIEventDirect(draw bool, fn func()) bool {
	t.bgMu.Lock()
	done := t.bgDone
	t.bgMu.Unlock()

	// Reserve capacity: a free runner slot if one is available, else a
	// bounded waiter token, else drop.
	waiting := false
	select {
	case t.fallbackSem <- struct{}{}:
	default:
		select {
		case t.fallbackWaiters <- struct{}{}:
			waiting = true
			t.uiEventFallbackSat.Add(1)
			observability.RecordTUIQueueEvent(context.Background(), "direct", "saturated", -1)
		default:
			t.uiEventDrops.Add(1)
			observability.RecordTUIQueueEvent(context.Background(), "direct", "dropped", -1)
			return false
		}
	}

	go func() {
		if waiting {
			// Upgrade the waiter token into a runner slot once one
			// frees, aborting at shutdown.
			select {
			case t.fallbackSem <- struct{}{}:
			case <-done:
				<-t.fallbackWaiters
				return
			}
			<-t.fallbackWaiters
		}
		defer func() { <-t.fallbackSem }()

		// Best-effort shutdown check: shrinks the window in which a
		// straggler blocks forever on QueueUpdate after App.Run returns.
		if done != nil {
			select {
			case <-done:
				return
			default:
			}
		}
		if draw {
			t.App.QueueUpdateDraw(fn)
		} else {
			t.App.QueueUpdate(fn)
		}
	}()
	return true
}

func (t *App) uiQueueDepth() int {
	t.bgMu.Lock()
	defer t.bgMu.Unlock()
	if t.uiEventCh == nil {
		return -1
	}
	return len(t.uiEventCh)
}
