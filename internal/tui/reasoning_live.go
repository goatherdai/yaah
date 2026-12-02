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
// the event's own work is queued). The seal is also what settles the block's
// STATE: a block paints the tool-like running chevron until its phase seals and
// the completed check afterwards (yaah-u8pf), which is the one live-versus-
// resumed difference — a resumed block is always settled, and once a live phase
// seals the two paint identically.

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
// queued in event order on the coalesced path, so ordering against the
// response or tool block the sealing event goes on to paint holds there; the
// critical direct-send fallback can run off the queue, so it does not promise
// that ordering when the queue is saturated.
//
// Every non-thinking event seals a phase, including ones that have nothing to
// do with reasoning: a background SubAgentEndEvent arrives through the same
// HandleEvent, concurrently with the streaming deltas. That is by design — a
// phase is bounded by any interleaved event, so two adjacent reasoning blocks
// are one phase SPLIT, not a duplicated block, and no block ever grows across
// an unrelated event.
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
	write := func() { t.sealReasoningPhase(phase, text) }
	if t.queueUpdateCritical(write) {
		return
	}
	// The critical write can still be refused: a queue saturated past every
	// fallback runner and waiter token, or a shutdown. The write is idempotent
	// (UpsertReasoning's exact-string case reports Unchanged, and FinishReasoning
	// finds the block already settled), so one retry is free and covers a
	// transient saturation. A second refusal leaves the block truncated at the
	// last serviced update and still painting the running chevron — that residual
	// loss is counted by uiEventDrops at the drop site rather than recovered
	// here, because a third attempt would only prolong the same saturation.
	t.queueUpdateCritical(write)
}

// sealReasoningPhase is the write a phase's seal runs: the whole accumulated
// text, then the state transition that turns the running chevron into the
// completed check (yaah-u8pf). Both go through one closure so a retried seal is
// idempotent as a whole — the text write reports Unchanged the second time and
// FinishReasoning reports nothing to settle.
//
// ORDER matters: the text goes first, because a seal can be the first write a
// phase's block ever sees (the coalescer dropped every delta) and the state
// transition of a block that does not exist yet has nothing to settle.
func (t *App) sealReasoningPhase(phase uint64, text string) {
	t.applyReasoningText(phase, text)
	t.settleReasoning(phase)
}

// flushAnswerBeforePhase queues a flush of any buffered answer segment ahead of
// a new thinking phase's block write, so the transcript keeps the model's own
// order: the answer the model produced between two thinking phases paints
// between their blocks instead of below both.
//
// The defect this closes is a Stage C one. Before live blocks, thinking painted
// nothing, so a late-arriving answer item looked correctly placed. A
// ThinkingEvent now queues this phase's block write immediately, while the
// preceding answer's tokens are still only buffered — TokenDeltaEvent
// accumulates, and nothing but a flush turns them into an item — so whatever
// flushes later (FlushEvent, a tool start, a compaction card) appends the answer
// AFTER the newer phase's block.
//
// Delivery class: CRITICAL, the class the sibling must-deliver writes use (the
// seal's phase write in sealThinking, the tool block add in addToolStart). What
// this flush buys is ORDER, and a non-critical drop would silently fall back to
// the old answer-after-block order. It is not a durability claim: a dropped
// flush loses no text, because flushPendingTokens only resets pendingTokens when
// it actually runs, so a dropped one leaves the segment buffered for the next
// flush. The gate is the cheap atomic — a boundary with nothing streaming queues
// nothing — and flushPendingTokens re-checks under tokenMu, so a race with a
// concurrent flush is a no-op rather than a double append. Like the seal write,
// the critical direct-send fallback does not promise queue order once the queue
// is saturated; on an unsaturated FIFO the flush lands after the sealed phase's
// write (queued when the answer's first token sealed that phase) and before this
// phase's block.
func (t *App) flushAnswerBeforePhase() {
	if !t.isStreaming.Load() {
		return
	}
	t.queueUpdateCritical(func() {
		t.flushPendingTokens()
	})
}

// resetThinkingPhase discards the open thinking phase's accumulated text
// without sealing it into a block (:clear). The transcript is emptied under an
// open phase, so a later seal must not resurrect the pre-clear conversation as
// a fresh reasoning block, and the next delta must open a phase holding only
// its own text.
//
// thinkingPhase is NEVER reset: it stamps the block id, so a reused id would
// make the next phase's first update target a block from a conversation that no
// longer exists (or one an in-flight update still names). Monotonic ids keep
// every phase distinct for the life of the App.
//
// Clearing the OPEN phase is not the whole job, which is why the discard is
// also recorded as a CUTOFF: a phase that was already SEALED when the clear ran
// can still have its write sitting on the UI queue, holding the whole pre-clear
// text. That write runs after Tr.Clear(), finds no block under its id and
// appends one — resurrecting the conversation the clear just deleted. Nothing
// reachable from here can cancel a queued update, so the discard is published
// as state that applyReasoningText consults when the write finally lands.
func (t *App) resetThinkingPhase() {
	t.coalesceMu.Lock()
	t.thinkingOpen = false
	t.thinkingText.Reset()
	// Every phase up to and including the live one belongs to the conversation
	// that is going away. The next delta opens cutoff+1, so ids stay monotonic
	// and a fresh phase is never rejected by the clear that preceded it.
	t.thinkingCutoff = t.thinkingPhase
	t.coalesceMu.Unlock()
}

// applyReasoningText writes a phase's accumulated reasoning into its block and
// schedules the repaint the write earned. It must run on the UI goroutine: the
// transcript is UI state.
//
// A collapsed block's growth paints nothing new, so no repaint is scheduled —
// see transcript.ReasoningCollapsed.
//
// This is the SINGLE choke point every live-reasoning write passes through —
// the coalesced slot and the seal's critical write both land here — so the
// :clear cutoff is enforced here rather than at either caller. It is checked at
// APPLICATION time and not at enqueue time on purpose: the writes it has to
// reject were already scheduled when the clear ran, so the last moment that can
// still observe the discard is the moment the write touches the transcript.
// That single check covers both in-flight shapes: a seal write for a phase
// sealed before the clear, and a stale coalesced slot for one of the discarded
// phases.
func (t *App) applyReasoningText(phase uint64, text string) {
	if phase == 0 || text == "" {
		return
	}
	if t.reasoningDiscarded(phase) {
		return
	}
	switch t.tr.UpsertReasoning(liveReasoningID(phase), text) {
	case transcript.ReasoningCreated, transcript.ReasoningPainted:
		t.markDirty()
	}
}

// settleReasoning marks the phase's block settled and schedules the repaint its
// state change earned. The repaint is the only visible cost of a seal — the
// header's glyph changes (⟳ → ✓), so a block that painted nothing while it grew
// (folded, or suppressed) still has to repaint once here.
//
// The :clear cutoff is the same one applyReasoningText enforces, for the same
// reason: a seal write can be sitting on the queue when the conversation it
// belonged to is cleared, and a settlement must not resurrect an item the clear
// removed. It is also what makes this a no-op for a discarded phase's id — the
// block no longer exists, so there would be nothing to find anyway.
func (t *App) settleReasoning(phase uint64) {
	if phase == 0 || t.reasoningDiscarded(phase) {
		return
	}
	if t.tr.FinishReasoning(liveReasoningID(phase)) {
		t.markDirty()
	}
}

// reasoningDiscarded reports whether the :clear cutoff has retired phase. Both
// live-reasoning writes consult it at APPLICATION time; see applyReasoningText
// for why the check cannot live at enqueue time.
func (t *App) reasoningDiscarded(phase uint64) bool {
	t.coalesceMu.Lock()
	cutoff := t.thinkingCutoff
	t.coalesceMu.Unlock()
	return phase <= cutoff
}
