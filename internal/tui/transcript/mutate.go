package transcript

import (
	"strconv"
	"strings"
	"time"

	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// mutate.go — in-place item mutations, log rewrites, and search. Every
// mutation that can change a painted item's row count bumps the item's
// gen (invalidating its caches) and marks the model for a full repaint.

// ToolEnd is the part of a tool's end event the transcript needs to settle a
// block: what the block should show, and how long the call itself took.
type ToolEnd struct {
	Summary  string
	Result   string
	Duration time.Duration
	// Error selects the block's terminal state: Error rather than Done.
	Error bool
	// Interrupted selects the Interrupted state: the call produced no result
	// because the engine cancelled it before it ran. Summary and Result have
	// nothing to show in that state, so they are ignored — the block takes the
	// shape the turn-end sweep and the restored transcript give an
	// interrupted row (yaah-77f1).
	Interrupted bool
	// SpillPath is the absolute path of the spill file holding the call's
	// untruncated result, empty when the result was published whole. The block
	// keeps it for the top zoom level; reading it is the App's business (it
	// owns the spill root and the bounded reader), never the renderer's.
	SpillPath string
}

// Settlement classifies how one tool end event met the transcript's blocks.
type Settlement int

const (
	// Settled: the end settled a Running block.
	Settled Settlement = iota
	// LateEnd: the end healed a block the turn-end sweep had already sealed
	// as Interrupted.
	LateEnd
	// DuplicateEnd: the block was already terminal, so nothing was written.
	DuplicateEnd
	// UnmatchedEnd: no block carried the key, so the end settled nothing. The
	// model keeps no copy — the caller records it against its turn
	// (internal/tui/tool_ledger.go) so a late start can inherit it.
	UnmatchedEnd
)

// SettleTool applies one tool end event to the block its key names. There is
// one rule for every end, success or failure, in order:
//
//  1. the LAST Running block with the key settles — a later run's call is the
//     live one, so an earlier block that happens to carry the same key is
//     never settled by it;
//  2. else an Interrupted block with the key heals (LateEnd): the turn-end
//     sweep sealed it before its end arrived, and it now shows the real
//     outcome, labelled with the event's own duration rather than the delay;
//  3. else a block with the key is already terminal and is left untouched
//     (DuplicateEnd): a second end never overwrites the first;
//  4. else nothing carries the key, and the caller decides what to do with an
//     end whose block does not exist yet (UnmatchedEnd). The model keeps no
//     copy: the view records it against its turn, so an end can be inherited by
//     a start that is late without any record outliving its own turn
//     (internal/tui/tool_ledger.go).
func (m *Model) SettleTool(key string, end ToolEnd) Settlement {
	lastRunning, lastInterrupted, matched := -1, -1, false
	for i := len(m.items) - 1; i >= 0; i-- {
		tb := m.items[i].ToolBlock
		if tb == nil || tb.ID() != key {
			continue
		}
		matched = true
		switch {
		case tb.IsRunning() && lastRunning < 0:
			lastRunning = i
		case tb.S() == toolblock.Interrupted && lastInterrupted < 0:
			lastInterrupted = i
		}
	}

	state := toolblock.Done
	switch {
	case end.Interrupted:
		state = toolblock.Interrupted
	case end.Error:
		state = toolblock.Error
	}
	switch {
	case lastRunning >= 0:
		m.sealTool(lastRunning, state, end)
		return Settled
	case lastInterrupted >= 0:
		m.sealTool(lastInterrupted, state, end)
		return LateEnd
	case matched:
		return DuplicateEnd
	default:
		return UnmatchedEnd
	}
}

// sealTool writes one settlement outcome into the block at index i and marks
// the painted rows stale.
func (m *Model) sealTool(i int, state toolblock.State, end ToolEnd) {
	m.items[i].ToolBlock.SealState(state, end.Summary, end.Result, end.Duration)
	// The spill path is recorded at seal time, on the block, so a view resolves
	// it once (see PendingToolSpill) rather than re-deriving it from the event
	// or from the notice's prose.
	m.items[i].ToolBlock.SetSpillPath(end.SpillPath)
	m.items[i].gen++
	m.dirty = dirtyFull
}

// PendingToolSpill reports the spill path of the LAST tool block carrying key
// when its full result has not been read yet. The backward scan follows
// SettleTool's rule: a later run's call is the live one.
func (m *Model) PendingToolSpill(key string) (string, bool) {
	for i := len(m.items) - 1; i >= 0; i-- {
		tb := m.items[i].ToolBlock
		if tb == nil || tb.ID() != key {
			continue
		}
		if !tb.SpillPending() {
			return "", false
		}
		return tb.SpillPath(), true
	}
	return "", false
}

// toolSpillWindow reports the item range a spill load may resolve for the
// window the reader is looking at.
//
// On a manual or reveal window (windowStart >= 0) it is the INTENDED window,
// not the last PAINTED range (m.start/m.end): Backfill and Reveal install the
// window and then load BEFORE the repaint runs, so m.start/m.end are still the
// previous frame's range and would miss the very items the new window just
// added. Reading the intended range is what lets the backfill/reveal hook
// resolve a spool the moment it enters the window.
//
// On the live tail (windowStart < 0) there is no installed window ahead of the
// repaint, so the painted range is exactly the rows the next frame shows and is
// used as-is.
func (m *Model) toolSpillWindow() (start, end int) {
	if m.windowStart < 0 {
		return m.start, m.end
	}
	end = len(m.items)
	if m.windowEnd >= 0 && m.windowEnd < end {
		end = m.windowEnd
	}
	return m.windowStart, end
}

// PendingToolSpills lists the keys of the tool blocks in the intended window
// whose spilled full result nobody has read yet. Window-scoped on purpose: a
// level change or a backfill/reveal must stay O(window), so blocks the reader
// has scrolled away from are resolved when they are painted again, not
// before.
func (m *Model) PendingToolSpills() []string {
	start, end := m.toolSpillWindow()
	if start < 0 || start > end {
		return nil
	}
	if end > len(m.items) {
		end = len(m.items)
	}
	var keys []string
	for i := start; i < end; i++ {
		if tb := m.items[i].ToolBlock; tb != nil && tb.SpillPending() {
			keys = append(keys, tb.ID())
		}
	}
	return keys
}

// ToolSpillInLoadWindow reports whether a spill load for the block carrying key
// belongs to the window the reader is looking at right now. It is the gate the
// per-settlement and inherited-start reads apply (App.loadToolSpill): a burst
// of settled tools must not read every off-screen spill, so a block outside the
// intended window keeps its spill PENDING and is resolved by the
// backfill/reveal hook when the window paints it. On the live tail (windowStart
// < 0) every settlement is at the visible tail, so the read proceeds.
//
// The scan runs backwards so the LAST block carrying the key wins, the same
// rule SettleTool and PendingToolSpill follow.
func (m *Model) ToolSpillInLoadWindow(key string) bool {
	if m.windowStart < 0 {
		return true
	}
	start, end := m.toolSpillWindow()
	if start < 0 || start > end {
		return false
	}
	for i := len(m.items) - 1; i >= 0; i-- {
		tb := m.items[i].ToolBlock
		if tb == nil || tb.ID() != key {
			continue
		}
		return i >= start && i < end
	}
	return false
}

// SetToolSpillContent stores the bounded spool content a caller read for the
// block carrying key, and bumps that item's generation so the level-keyed row
// cache re-renders it. It reports whether a block took the content.
//
// This is the write half of the ingestion seam: the read happens outside
// Repaint (see App.loadToolSpill), and this call is what makes the loaded text
// visible — without the gen bump the item's cached rows would survive, because
// the wrap cache is keyed on width, level and gen and neither of the first two
// changed.
func (m *Model) SetToolSpillContent(key string, c toolblock.SpoolContent) bool {
	for i := len(m.items) - 1; i >= 0; i-- {
		tb := m.items[i].ToolBlock
		if tb == nil || tb.ID() != key {
			continue
		}
		tb.SetSpillContent(c)
		m.items[i].gen++
		m.dirty = dirtyFull
		return true
	}
	return false
}

// MarkToolSpillUnavailable records that the block carrying key has a spill path
// that cannot be read (gone, unreadable, or refused by the containment check).
// The block degrades to its published truncated result; it must never be left
// showing an empty body, and it must never be retried on every repaint.
func (m *Model) MarkToolSpillUnavailable(key string) bool {
	for i := len(m.items) - 1; i >= 0; i-- {
		tb := m.items[i].ToolBlock
		if tb == nil || tb.ID() != key {
			continue
		}
		if !tb.SpillPending() {
			return false
		}
		tb.MarkSpillUnavailable()
		m.items[i].gen++
		return true
	}
	return false
}

// SettlePendingPrompts settles every PENDING prompt row of class to its
// delivered rendering, reporting how many rows it settled.
//
// All pending rows of a class settle together because the drain is bulk: the
// steer middleware empties its whole queue in one pass, and the follow-up
// middleware does the same at the next turn boundary, so one ingestion notice
// means that class's queued input was taken (yaah-1616.7). Rows are identified
// by class plus the pending flag, never by their text — two steers with the same
// body are two rows and both settle.
func (m *Model) SettlePendingPrompts(class PromptClass) int {
	settled := 0
	for i := range m.items {
		it := &m.items[i]
		if !it.IsPrompt || !it.PromptPending || it.PromptClass != class {
			continue
		}
		it.Text = it.settledPrompt
		it.PromptPending = false
		it.settledPrompt = ""
		it.gen++
		settled++
	}
	if settled > 0 {
		m.dirty = dirtyFull
	}
	return settled
}

// StopEcho is one stop line: the renderings the row wears as its interrupt
// resolves, and the turn generation that demanded the stop.
type StopEcho struct {
	// Pending reads while the halt is being delivered.
	Pending string
	// Interrupted is the terminal rendering when the interrupt landed.
	Interrupted string
	// Ended is the terminal rendering when the turn ended without the
	// interrupt landing: the neutral terminal, which must not claim the halt
	// took effect.
	Ended string
	// Gen is the turn that demanded the stop. The generation advances only at a
	// turn end, so a row whose Gen differs belongs to an older turn: it may not
	// be reused for this demand, and this demand's outcome may not be written
	// over it.
	Gen uint64
}

// BeginStopEcho renders the stop echo row and reports whether a NEW row was
// written: chrome text reading as pending (the interrupt is being delivered)
// until SealStopEcho settles it to the terminal its outcome earned.
//
// One stop shows one row per demand. A demand of the SAME turn (:stop, or a
// repeated Esc pair on an arm already spent) reuses the pending row instead of
// stacking another line under it — but it re-anchors it to the tail, because
// the echo flushes the streamed partial ahead of this call and a marker left
// where it was would sit above text the demand did not stop (yaah-e4j8).
//
// A pending row of an OLDER turn is never reused: its turn ended (the
// generation advances only at a turn end), so it settles to its neutral
// terminal in place and the live demand gets a row of its own. That is what
// keeps a stale row — one whose turn-end reconcile was dropped — from silently
// swallowing a later stop's feedback.
//
// The row is deliberately not a prompt — a stop is not input, so it must not
// enter promptIdxs and anchor the sticky header.
func (m *Model) BeginStopEcho(e StopEcho) bool {
	for i := range m.items {
		if m.items[i].stopPending && m.items[i].stopGen == e.Gen {
			m.reanchorStopEcho(i, e)
			return false
		}
	}
	for i := range m.items {
		if it := &m.items[i]; it.stopPending {
			it.settleStop(it.stopEnded)
		}
	}
	m.Append(stopEchoItem(e))
	m.dirty = dirtyFull
	return true
}

// reanchorStopEcho moves the pending stop row at index i to the tail — so the
// live demand's marker sits below the content it stops — carrying its pending
// state, its generation and the renderings of the latest demand with it.
func (m *Model) reanchorStopEcho(i int, e StopEcho) {
	it := m.items[i]
	it.stopInterrupted, it.stopEnded = e.Interrupted, e.Ended
	m.items = append(m.items[:i], m.items[i+1:]...)
	m.rebuildPromptIdxs()
	m.Append(it)
	m.dirty = dirtyFull
}

// SealStopEcho settles every pending stop echo row in place — the row that read
// "interrupting" takes its terminal rendering on the same line, the
// chevron-to-terminal transition a tool block makes — and reports how many rows
// it settled and how many of those belonged to gen, the settling turn.
//
// The outcome decides the rendering, and only the settling turn's own row may
// claim an interrupt: a row of an older turn settles neutrally, because this
// boundary never observed that turn's interrupt landing. Zero own rows means the
// turn's stop was never echoed through this view (a driver-side abort), so the
// caller decides whether the run's end still needs recording.
func (m *Model) SealStopEcho(gen uint64, interrupted bool) (settled, own int) {
	for i := range m.items {
		it := &m.items[i]
		if !it.stopPending {
			continue
		}
		if interrupted && it.stopGen == gen {
			it.settleStop(it.stopInterrupted)
			own++
		} else {
			it.settleStop(it.stopEnded)
		}
		settled++
	}
	if settled > 0 {
		m.dirty = dirtyFull
	}
	return settled, own
}

// ReasoningUpsert classifies what one UpsertReasoning call changed.
type ReasoningUpsert int

const (
	// ReasoningUnchanged: the block already held exactly this text, so nothing
	// was written and nothing needs repainting.
	ReasoningUnchanged ReasoningUpsert = iota
	// ReasoningCreated: the phase had no block yet, so one was appended at the
	// tail and the caller must paint it.
	ReasoningCreated
	// ReasoningPainted: the block's body grew while it paints, so its painted
	// rows are stale and the caller must repaint.
	ReasoningPainted
	// ReasoningCollapsed: no repaint is scheduled — either the block's body is
	// not painting (the reader left it folded and the level is below the detail
	// rung, so only the header paints, which the text never changes) or the
	// current level suppresses the item outright, as the output level does to
	// every reasoning item. Streaming into a folded or hidden reasoning section
	// therefore costs nothing, exactly as it did before live blocks existed:
	// m.dirty stays clean and the painted window is not rebuilt, which is the
	// only rebuild driver.
	//
	// The CACHE, however, is not the same question as the repaint. A suppressed
	// block whose section is EXPANDED has content-dependent rows cached from the
	// level that painted them, and that entry survives a zoom-out for any item
	// outside the painted window — so the growth bumps the item's gen to
	// invalidate it WITHOUT marking the model dirty (see UpsertReasoning). A
	// future rendering that depends on the text where this class is returned (a
	// "still thinking" marker, say) needs the same treatment: a gen bump here,
	// never a dirty bit, or it re-wraps the window per chunk.
	ReasoningCollapsed
)

// UpsertReasoning writes a live reasoning phase's accumulated text into its
// block, creating the block on the phase's first update, and reports what it
// changed. It is the live counterpart of the block history.go seeds for a
// resumed conversation: same constructor shape, same theme, same collapsed
// start — so one phase's text paints identical rows whether it arrived as
// events or as a restored message (yaah-ztz5), once the seal settles the
// difference in state (FinishReasoning).
//
// Updates mutate the existing block rather than appending another one: a phase
// is ONE item whose content grows, so no delta can leave a row behind in the
// scrollback (the same in-place rule BeginStopEcho/SealStopEcho follow). The
// block's expanded state is left untouched, so a reader who unfolded the
// section mid-stream keeps reading it unfolded.
func (m *Model) UpsertReasoning(id, text string) ReasoningUpsert {
	// The scan runs BACKWARDS so the LAST block carrying the id wins, the rule
	// SettleTool applies to a tool key. Ids are unique today, so this changes
	// nothing observable — but a forward scan silently targets the FIRST match
	// if that ever stops holding, and blocks are appended at the tail, so the
	// live one is the cheap one to find.
	for i := len(m.items) - 1; i >= 0; i-- {
		rb := m.items[i].ReasBlock
		if rb == nil || rb.ID() != id {
			continue
		}
		if rb.Content() == text {
			return ReasoningUnchanged
		}
		rb.SetContent(text)
		// Suppression is consulted BEFORE the body: a level that hides the item
		// paints none of it, so a block there is as invisible as a folded one and
		// streaming into it must not re-wrap the window per chunk. Reachable
		// whenever a reader expands a section and then zooms out mid-stream.
		//
		// "Body paints" is the BLOCK's rule (ShowsBody): the reader's toggle, or
		// a level at the detail rung, which auto-expands bodies. Consulting only
		// IsExpanded here would let a level-expanded body paint stale text — the
		// model would decide nothing visible changed while the renderer painted
		// the growth.
		if suppressed, body := m.suppressed(&m.items[i]), rb.ShowsBody(m.level); suppressed || !body {
			// Nothing visible changed here, so no repaint is scheduled and the
			// cost invariant holds. But the item's ROWS CACHE can still hold a
			// rendering from a level that DID paint its text: a block expanded
			// and painted at the detail level, then zoomed out of, keeps that
			// entry until some later wrap overwrites it — and a full repaint at
			// the suppressed level only re-wraps the painted WINDOW, so a block
			// the reader has scrolled away from keeps its detail-level entry
			// untouched. Without invalidation, zooming back in is a cache HIT
			// (same width, same gen, same level) and paints the pre-growth text.
			//
			// So a suppressed EXPANDED block bumps its generation. The bump is
			// deliberately NOT paired with m.dirty: dirty is what schedules the
			// rebuild, and a rebuild per chunk is the cost this class exists to
			// avoid. gen alone makes the next wrap of this item re-render it,
			// wherever that wrap comes from — SetLevel's window rebuild, a
			// backfill, an append, a reveal: itemRows compares rowsGen to gen.
			//
			// A folded block needs no bump in either case: its rendering is the
			// header alone, so a stale entry paints the same rows a fresh one
			// would. (Inside this branch, a painting body means suppressed — the
			// disjunction above admitted it through the first term.)
			if body {
				m.items[i].gen++
			}
			return ReasoningCollapsed
		}
		// The body paints, so the growth changed visible rows: the item's
		// generation is bumped and the next repaint is scheduled. dirtyFull is
		// the honest classification here, and it is NOT a per-delta window
		// re-wrap, for two reasons that a future reader deleting the comment and
		// "optimising" it away would lose.
		//
		// First, the append fast path could not serve this mutation at all:
		// canAppend requires NEW items at the TAIL (n > m.end), and an in-place
		// growth never adds an item — so a repaint after this call rebuilds
		// whatever the dirty bit says. Marking it dirtyFull therefore costs
		// exactly nothing over leaving dirtyAppended behind, and pretending
		// otherwise would only hide which path runs.
		//
		// Second, the rebuild's per-item work is a CACHE LOOKUP for every item
		// whose key is unchanged: itemRows is keyed on (gen, width, level), so
		// only the mutated item re-wraps and the rest of the rebuild is O(window)
		// bookkeeping — row assembly and byte summing over the PAINTED window,
		// never O(transcript). Combined with the coalescing that already fans
		// many deltas into one repaint, a detail-level stream therefore costs one
		// tail-item wrap per update rather than a wrap of the log.
		// TestUpsertReasoning_DetailLevelGrowthRewrapsOnlyTheMutatedItem pins
		// both halves: exactly one rebuild per coalesced delta, and an untouched
		// neighbour's wrapped rows served from cache.
		m.items[i].gen++
		m.dirty = dirtyFull
		return ReasoningPainted
	}
	m.Append(ReasoningItem(reasoning.New(id, text, reasoning.Running, m.theme)))
	return ReasoningCreated
}

// FinishReasoning settles the live phase's block: a running block paints the
// chevron, and the seal is what turns it into the completed check a Done tool
// shows (yaah-u8pf). It reports whether a repaint is needed.
//
// The block is settled IN PLACE and never appended or re-keyed, so a sealed
// phase stays one item whose text the seal already repaired (see
// App.sealThinking) — this call contributes only the state transition. It is
// idempotent, because the seal write that reaches it is retried: a second call
// finds the block Done and repaints nothing.
//
// Like every reasoning mutation, the level is consulted here rather than left to
// the renderer: at the output level the item is suppressed whole, so the seal
// must still bump the item's generation (the rows cache may hold a
// detail-level rendering) but must NOT mark the model dirty — a repaint at a
// level that paints nothing is the cost the collapsed class exists to avoid.
func (m *Model) FinishReasoning(id string) bool {
	// Backwards for the same reason UpsertReasoning scans backwards: the live
	// block is at the tail.
	for i := len(m.items) - 1; i >= 0; i-- {
		rb := m.items[i].ReasBlock
		if rb == nil || rb.ID() != id {
			continue
		}
		if !rb.Finish() {
			return false
		}
		m.items[i].gen++
		if m.suppressed(&m.items[i]) {
			return false
		}
		m.dirty = dirtyFull
		return true
	}
	return false
}

// SweepRunningReasoning settles every still-Running reasoning block at the turn
// boundary and reports how many it sealed. It is the reasoning sibling of
// SweepRunningTools, and it exists for the same reason (yaah-u8pf review): the
// phase seal is a queued write, and a queue saturated past every fallback runner
// and waiter token drops it — see App.sealThinking's retry rationale. The
// residual TEXT loss that leaves behind is already counted where it was
// observed, but the STATE has no other repair: without this sweep the block
// paints its running chevron (⟳) for the rest of the session while no later
// event can ever settle it. The turn is over, so nothing can still be growing.
//
// It reports a count rather than the sealed ids the tool sweep returns, because
// there is nothing to attribute: a reasoning block has no turn-stamped ledger
// (a dropped phase is counted at the drop site, and there is no end event whose
// loss could be matched against a block), so the count IS the whole report.
//
// Suppression is honoured the way FinishReasoning honours it: below the level
// that paints reasoning the sealed block owes no repaint, so its generation
// still bumps — the rows cache may hold a higher-level rendering — but the model
// is not marked dirty for it. The caller decides whether its own paint layer
// still needs a refresh; App.sweepTurn marks it, mirroring the tool sweep.
func (m *Model) SweepRunningReasoning() int {
	sealed := 0
	dirty := false
	for i := range m.items {
		rb := m.items[i].ReasBlock
		if rb == nil || !rb.IsRunning() {
			continue
		}
		if !rb.Finish() {
			continue
		}
		sealed++
		m.items[i].gen++
		if !m.suppressed(&m.items[i]) {
			dirty = true
		}
	}
	if dirty {
		m.dirty = dirtyFull
	}
	return sealed
}

// SweepRunningTools seals every still-Running tool block as interrupted. The
// turn is over when the sweep runs (the agent loop's DoneEvent), so a Running
// block's end event never arrived — without the sweep it renders a permanent
// chevron. It reports the keys it sealed, so a caller can attribute each block
// without re-reading the log.
//
// It carries no turn state of its own: the model keeps no record of ends that
// settled nothing (see SettleTool's rule 4), so what to attribute, what to keep
// for a start still in flight, and when a record is stale are all decisions the
// caller makes against its own turn-stamped ledger
// (internal/tui/tool_ledger.go). That split is deliberate — a sweep that also
// owned the records is what made a turn's records able to outlive their turn.
func (m *Model) SweepRunningTools() []string {
	sealed := make([]string, 0, 4)
	for i := range m.items {
		if tb := m.items[i].ToolBlock; tb != nil && tb.IsRunning() {
			tb.Interrupt()
			m.items[i].gen++
			sealed = append(sealed, tb.ID())
		}
	}
	if len(sealed) > 0 {
		m.dirty = dirtyFull
	}
	return sealed
}

// ToggleBlockByIndex toggles the nth toggleable block (reasoning or
// tool) and reports whether one existed at that index.
func (m *Model) ToggleBlockByIndex(n int) bool {
	idx := -1
	for i := range m.items {
		it := &m.items[i]
		if it.ToolBlock != nil || it.ReasBlock != nil {
			idx++
			if idx == n {
				return m.ToggleItem(i)
			}
		}
	}
	return false
}

// ToggleAllReasoning toggles every reasoning block.
func (m *Model) ToggleAllReasoning() {
	for i := range m.items {
		if rb := m.items[i].ReasBlock; rb != nil {
			rb.Toggle()
			m.items[i].gen++
		}
	}
	m.dirty = dirtyFull
}

// ToggleAllTools toggles every tool block.
func (m *Model) ToggleAllTools() {
	for i := range m.items {
		if tb := m.items[i].ToolBlock; tb != nil {
			tb.Toggle()
			m.items[i].gen++
		}
	}
	m.dirty = dirtyFull
}

// CollapseAll collapses every expandable block.
func (m *Model) CollapseAll() {
	for i := range m.items {
		it := &m.items[i]
		if rb := it.ReasBlock; rb != nil {
			for rb.IsExpanded() {
				rb.Toggle()
			}
			it.gen++
		}
		if tb := it.ToolBlock; tb != nil {
			for tb.IsExpanded() {
				tb.Toggle()
			}
			it.gen++
		}
	}
	m.dirty = dirtyFull
}

// TrimRetained bounds the retained log to the newest keep items
// (yaah-i19k, Robin round 2): keeping the scrollback across compaction
// must not grow memory without bound on a long session. The oldest items
// are dropped and the tail is copied so the old backing array — and every
// large tool result it holds — can be collected. The prompt index list is
// rebuilt and the window recomputes at the next full repaint because every
// index shifted.
func (m *Model) TrimRetained(keep int) {
	if keep <= 0 || len(m.items) <= keep {
		return
	}
	drop := len(m.items) - keep
	tail := make([]Item, keep)
	copy(tail, m.items[drop:])
	m.items = tail
	m.rebuildPromptIdxs()
	m.resetWindow()
	m.dirty = dirtyFull
}

func (m *Model) rebuildPromptIdxs() {
	m.promptIdxs = m.promptIdxs[:0]
	for i := range m.items {
		if m.items[i].IsPrompt {
			m.promptIdxs = append(m.promptIdxs, i)
		}
	}
}

// Clear empties the log. The window is stale the moment the log empties:
// recompute at the next repaint.
func (m *Model) Clear() {
	m.items = nil
	m.promptIdxs = nil
	m.userScrolled = false
	m.resetWindow()
	m.dirty = dirtyFull
}

func (m *Model) resetWindow() {
	m.windowStart = -1
	m.windowEnd = -1
}

// Search returns the index of the first item whose content contains the
// lowercased query. The search spans the whole log — not just the
// painted window — because items collapsed behind the seam still exist.
func (m *Model) Search(query string) (int, bool) {
	if query == "" {
		return 0, false
	}
	q := strings.ToLower(query)
	for i := range m.items {
		if strings.Contains(strings.ToLower(m.items[i].SearchText()), q) {
			return i, true
		}
	}
	return 0, false
}

// SearchItem reports whether item i's searchable text contains the
// query, and returns that text.
func (m *Model) SearchItem(i int, query string) (string, bool) {
	text := m.items[i].SearchText()
	q := strings.ToLower(query)
	return text, strings.Contains(strings.ToLower(text), q)
}

// ReportFound renders the ephemeral "found" notice for a search hit.
func (m *Model) ReportFound(k int) string {
	return "Found in message " + strconv.Itoa(k+1) + " of " + strconv.Itoa(len(m.items))
}
