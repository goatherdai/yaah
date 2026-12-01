package tui

import (
	"strconv"

	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// reasoning_live.go — live reasoning capture (Stage C of yaah-74ff, yaah-ztz5).
//
// Before this, a reasoning section existed only after a resume: the live path
// kept just the activity line's 60-rune preview, so Ctrl+R and the detail
// levels had nothing to show until the session was reloaded. The capture here
// is ADDITIVE — the preview keeps its own path, its own coalescing and its own
// clip (event_queue.go queueThinkingUpdate, components/activity SetPreview).
//
// ThinkingEvent.Text is a DELTA. Verified at the publisher rather than assumed:
// the streaming path publishes one chunk's ReasoningContent
// (internal/agent/llm/stream.go, `c.OnThinking(delta.ReasoningContent)`) and
// internal/agent/lifecycle_init.go forwards it verbatim
// (`l.broker.Publish(&ThinkingEvent{Text: text})`); the non-streaming path
// publishes the single whole message once (client.go). So a phase's text is
// the CONCATENATION of its deltas — accumulating a snapshot would drop text,
// concatenating a snapshot twice would duplicate it.
//
// Lifecycle, in one sentence per seam: a phase OPENS on the first delta with no
// phase open, GROWS in place on every further delta, and SEALS on any event
// that is not a thinking delta (sealThinking, called from HandleEvent before
// the event's own work is queued). The rendering carries no "in progress"
// state at all, deliberately: a live block and a resumed block with the same
// text must paint the same rows, so there is nothing to settle at the seal
// beyond the phase's final text.

// liveReasoningID names a live phase's block. The prefix must never collide
// with the restored namespace ("history-reason-<i>", history.go): a live block
// and a restored one are different items even when their text matches, so a
// resumed transcript can never be mutated by a late live update.
func liveReasoningID(phase uint64) string {
	return "live-reason-" + strconv.FormatUint(phase, 10)
}

// sealThinking closes the open thinking phase, if any. It is called for every
// event that is not a thinking delta, so it is idempotent and cheap when
// nothing is open.
//
// The phase's text is written one final time through a CRITICAL update. The
// coalesced thinking updates are lossy by design (a saturated queue drops
// them), and the deltas a phase ends with are exactly the text no later update
// will ever carry again — a dropped tail would leave the block permanently
// truncated at whatever the last serviced update happened to see. The update is
// enqueued in event order, so it still lands ahead of the response or tool
// block the sealing event goes on to paint.
func (t *App) sealThinking() {
	t.coalesceMu.Lock()
	if !t.thinkingOpen {
		t.coalesceMu.Unlock()
		return
	}
	t.thinkingOpen = false
	// The accumulated text is deliberately NOT cleared: a thinking update that
	// is still in flight re-reads the latest state, and re-writing this same
	// text is a no-op (UpsertReasoning's unchanged case). The builder is reset
	// when the NEXT phase opens.
	phase, text := t.thinkingPhase, t.thinkingText.String()
	t.coalesceMu.Unlock()

	if phase == 0 || text == "" {
		return
	}
	t.queueUpdateCritical(func() { t.applyReasoningText(phase, text) })
}

// applyReasoningText writes a phase's accumulated reasoning into its block and
// schedules the repaint the write earned. It must run on the UI goroutine: the
// transcript is UI state.
//
// A collapsed block's growth paints nothing new, so no repaint is scheduled —
// see transcript.ReasoningCollapsed.
func (t *App) applyReasoningText(phase uint64, text string) {
	if phase == 0 || text == "" {
		return
	}
	switch t.tr.UpsertReasoning(liveReasoningID(phase), text) {
	case transcript.ReasoningCreated, transcript.ReasoningPainted:
		t.markDirty()
	}
}
