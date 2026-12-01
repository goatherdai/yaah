package transcript

import (
	"strconv"
	"strings"
	"time"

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
	m.items[i].gen++
	m.dirty = dirtyFull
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

// BeginStopEcho appends the stop echo row: chrome text reading as pending
// (the interrupt is being delivered) until SealStopEcho settles it to settled.
// It reports whether a new row was written.
//
// One stop shows one row: while a stop row is still pending a second demand
// (:stop, or a repeated Esc pair on an arm already spent) reuses that row
// instead of stacking another line under it. The row is deliberately not a
// prompt — a stop is not input, so it must not enter promptIdxs and anchor the
// sticky header (yaah-e4j8).
func (m *Model) BeginStopEcho(pending, settled string) bool {
	for i := range m.items {
		if m.items[i].stopPending {
			return false
		}
	}
	m.Append(stopEchoItem(pending, settled))
	return true
}

// SealStopEcho settles every pending stop echo row to its terminal rendering in
// place — the row that read "interrupting" reads "interrupted" on the same line,
// the chevron-to-terminal transition a tool block makes — and reports how many
// rows it settled. Zero means no stop was echoed (a driver-side abort that never
// went through the view's stop request), so the caller decides whether the run's
// end still needs recording.
func (m *Model) SealStopEcho() int {
	settled := 0
	for i := range m.items {
		it := &m.items[i]
		if !it.stopPending {
			continue
		}
		it.Text = it.stopSettled
		it.stopPending = false
		it.stopSettled = ""
		it.gen++
		settled++
	}
	if settled > 0 {
		m.dirty = dirtyFull
	}
	return settled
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
