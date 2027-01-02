package tui

import (
	"context"
	"time"

	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/textclip"
	"github.com/goatherdai/yaah/internal/toolfmt"
	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
	"github.com/goatherdai/yaah/internal/tui/components/subagent"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/tui/transcript"
)

// blocks.go — block operations (reasoning, tool, sub-agent). Reasoning
// and tool blocks are transcript items; their in-place mutations go
// through the model's mutators, which bump the item's generation and
// mark the model for a full repaint. Sub-agents are not transcript
// items; they render in their own pane as running work, and their
// dispatch renders as the delegate call's own tool block.

// AddReasoningBlock creates a reasoning block and appends it to the
// transcript. The block is created DONE: this API appends content that is
// already complete (a resumed or synthesised section), while the live path
// streams into a running block through transcript.Model.UpsertReasoning and
// settles it at the phase seal (yaah-u8pf).
func (t *App) AddReasoningBlock(id, content string) {
	rb := reasoning.New(id, content, reasoning.Done, t.Theme)
	t.tr.Append(transcript.ReasoningItem(rb))
	t.markDirty()
}

// Orphan kinds recorded on the yaah.tui.tool_orphans counter.
const (
	// orphanKindUnmatchedEnd: an end/error event arrived whose tool block
	// does not exist — dropped, reordered, or belonging to a cleared log.
	orphanKindUnmatchedEnd = "unmatched_end"
	// orphanKindSwept: a still-Running block sealed by the turn-end sweep.
	// After the drop accounting below, this means only that the call's end
	// never arrived AND no seam observed it being lost.
	orphanKindSwept = "swept"
	// orphanKindLateEnd: an end event healed a block the turn-end sweep had
	// already sealed as Interrupted — the event was merely late.
	orphanKindLateEnd = "late_end"
	// orphanKindDuplicateEnd: an end event met a block that was already
	// terminal. Nothing was overwritten.
	orphanKindDuplicateEnd = "duplicate_end"
	// orphanKindDroppedStart: a tool start event's UI update could not be
	// scheduled, so no block was ever created for the call.
	orphanKindDroppedStart = "dropped_start"
	// orphanKindDroppedEnd: a tool end event's UI update could not be
	// scheduled. The loss is attributed here, where it was observed, not to
	// the sweep. The block is sealed by whichever seam reaches it: the sweep if
	// the block exists at turn end; otherwise the start itself, when it lands
	// after the sweep, creates the block terminal from this record.
	orphanKindDroppedEnd = "dropped_end"
	// orphanKindDroppedSweep: the DoneEvent's turn-end reconciliation could
	// not be scheduled. Nothing sweeps this turn, so any still-Running block
	// keeps its chevron until the next sweep retires it as stale. The
	// sweep itself cannot be run from the event goroutine — the transcript
	// is owned by the UI goroutine — so the loss is recorded instead of
	// recovered: it is the only seam that observes it.
	orphanKindDroppedSweep = "dropped_sweep"
)

// recordToolOrphan records one tool-block orphan kind: on the durable OTel
// counter, and on an in-process tally. The tally exists because the instruments
// are bound only in a metrics-configured process, so the classification would
// otherwise be unwitnessable — the same reason the queue outcomes keep
// uiEventDrops beside RecordTUIQueueEvent.
func (t *App) recordToolOrphan(kind string) {
	t.toolOrphanMu.Lock()
	if t.toolOrphans == nil {
		t.toolOrphans = make(map[string]int, 6)
	}
	t.toolOrphans[kind]++
	t.toolOrphanMu.Unlock()
	observability.RecordTUIToolOrphan(context.Background(), kind)
}

// toolOrphanCounts returns a copy of the orphan tally, keyed by kind.
func (t *App) toolOrphanCounts() map[string]int {
	t.toolOrphanMu.Lock()
	defer t.toolOrphanMu.Unlock()
	out := make(map[string]int, len(t.toolOrphans))
	for kind, n := range t.toolOrphans {
		out[kind] = n
	}
	return out
}

// AddToolError settles the block carrying key into its error state, and
// counts how the end met the transcript (see transcript.SettleTool).
func (t *App) AddToolError(key, summary, err string, dur time.Duration) {
	t.settleToolEnd(t.turnGen.Load(), key, transcript.ToolEnd{Summary: summary, Result: err, Duration: dur, Error: true})
}

// AddToolStart adds a tool block to the transcript.
// Note: flushes any pending streaming tokens first.
//
// A start can be applied AFTER its own end: the critical-update fallback runs an
// end directly when the UI queue is saturated while the start still waits in the
// queue (internal/tui/event_queue.go). The ledger holds such an end under
// (turn, key), so the block is created from it already settled rather than
// Running — and that holds even if the turn-end sweep has already run, because
// the entry survives its own turn's sweep for exactly this case.
//
// A start that lands after the sweep, for a call whose END update was dropped
// instead, is created terminal: nothing survived to render, but nothing else
// will ever seal it either, and a Running block would keep its chevron for the
// rest of the session.
func (t *App) AddToolStart(key, name, args string) {
	t.addToolStart(t.turnGen.Load(), key, name, args, "")
}

// argsDisplayRunes bounds the collapsed row's args line. The engine's own
// abbreviation clips the raw JSON to 80 runes; the cleaned-up one-line form
// is derived from the FULL arguments and clipped to the same budget, so a
// long delegate prompt reads as its leading facts instead of an
// ever-growing row.
const argsDisplayRunes = 80

// displayArgs builds the collapsed row's args line from the call's full
// argument JSON when it is available. The engine's abbreviated Args is a
// rune-clipped PREFIX of the raw JSON — a long call's abbreviation is no
// longer valid JSON, and InlineJSON deliberately passes invalid JSON
// through — so deriving from Args would paint raw braces for exactly the
// long calls the cleanup exists for (Robin #659 r1). Without full
// arguments (the keyless AddToolStart path, a test dispatch) the
// abbreviation itself is cleaned as far as it can be.
func displayArgs(args, rawArgs string) string {
	if rawArgs != "" {
		return textclip.HeadRunes(toolfmt.InlineJSON(rawArgs), argsDisplayRunes, "…")
	}
	return toolfmt.InlineJSON(args)
}

// addToolStart is AddToolStart for a specific turn, used by the event path where
// the generation is captured when the event is handled rather than when the
// queued update runs. rawArgs is the call's full arguments; args is their
// abbreviated display form, cleaned up here so the collapsed row paints facts
// (key · value), not the raw JSON the engine abbreviated.
func (t *App) addToolStart(gen uint64, key, name, args, rawArgs string) {
	args = displayArgs(args, rawArgs)
	t.flushPendingTokens()
	tb := toolblock.New(key, name, args, t.Theme)
	tb.SetRawArgs(rawArgs)
	if loss, ok := t.ledger.takeForStart(gen, key); ok {
		if loss.hasEnd {
			state := toolblock.Done
			switch {
			case loss.end.Interrupted:
				// A cancelled end inherited by its own start: the call never
				// ran, so the block opens in the state the resumed transcript
				// projects for that row rather than as a success.
				state = toolblock.Interrupted
			case loss.end.Error:
				state = toolblock.Error
			}
			tb.SealState(state, loss.end.Summary, loss.end.Result, loss.end.Duration)
			// The inherited end carries the spill path too; install it so the
			// loadToolSpill below resolves the full result for a call whose end
			// beat its start (the saturated-queue fallback this ledger exists for).
			tb.SetSpillPath(loss.end.SpillPath)
		} else if loss.endLost {
			tb.Interrupt()
		}
	}
	t.tr.Append(transcript.ToolItem(tb))
	t.markDirty()
	// An inherited end can carry a spill path, and this start is the moment the
	// block that owns it appears. The load is a no-op below the top level and
	// for a block with nothing spilled.
	t.loadToolSpill(key)
}

// AddToolEnd settles the block carrying key with the call's result.
// The caller (proxy.go) is responsible for routing errors via AddToolError.
// Tools may legitimately return empty results (e.g., successful delete with no output).
func (t *App) AddToolEnd(key, summary, result string, dur time.Duration) {
	t.settleToolEnd(t.turnGen.Load(), key, transcript.ToolEnd{Summary: summary, Result: result, Duration: dur})
}

// settleToolEnd applies one end event through the transcript's single
// settlement rule and surfaces whatever it could not do: a healed or duplicated
// end is real drift in the event stream and is counted, while a settled block
// only needs its repaint scheduled.
//
// gen is the turn the event belongs to, captured when the event was handled (see
// toolLedger). An end that settles no block is recorded under (gen, key) so the
// block its own start creates can inherit it — including when the turn-end sweep
// has already run, which is why the entry outlives its turn's sweep.
func (t *App) settleToolEnd(gen uint64, key string, end transcript.ToolEnd) {
	switch t.tr.SettleTool(key, end) {
	case transcript.Settled:
		t.markDirty()
	case transcript.LateEnd:
		t.markDirty()
		t.recordToolOrphan(orphanKindLateEnd)
	case transcript.DuplicateEnd:
		t.recordToolOrphan(orphanKindDuplicateEnd)
	case transcript.UnmatchedEnd:
		t.ledger.stashEnd(gen, key, end)
		t.recordToolOrphan(orphanKindUnmatchedEnd)
	}
	// The settlement is what installs the block's spill path, so the full
	// result can only be read after it — here, at the ingestion boundary the
	// end event already runs on, never inside a repaint. A no-op at the lower
	// levels (nothing paints the full body there) and for a block with nothing
	// spilled.
	t.loadToolSpill(key)
}

// SweepStuckToolBlocks seals every still-Running tool block as interrupted,
// settles any stray running reasoning block, and attributes this turn's tool
// losses. It is the turn-end reconciliation, and it returns the number of TOOL
// blocks it sealed (the tool ledger's unit of account).
func (t *App) SweepStuckToolBlocks() int {
	return t.sweepTurn(t.turnGen.Load())
}

// sweepTurn closes generation gen: seal what is Running (tool blocks and
// reasoning blocks alike), attribute each tool loss exactly once, and retire the
// records the sweep is responsible for.
//
// The sweep can run while a start from this same turn is still in flight — the
// critical fallback runs the reconciliation directly, ahead of a start still
// waiting in the saturated queue — so an entry that still holds an end for a
// start that may land survives it (see toolLedger.closeTurn). That is why the
// sweep does not simply clear its turn's records, and why the entry, not the
// sweep, is what carries the turn boundary.
func (t *App) sweepTurn(gen uint64) int {
	entries := t.ledger.closeTurn(gen)
	sealed := t.tr.SweepRunningTools()
	// The reasoning sweep rides the SAME turn boundary, and deliberately not a
	// separate one (yaah-u8pf review): a phase's seal is a queued write that a
	// saturated queue can drop past both fallbacks, and the state transition is
	// the one part of that loss no later event repairs — without this the block
	// paints a running chevron for the rest of the session. Placed here, the
	// sweep covers every entry into the turn-end reconciliation, including the
	// saturation fallback's direct SweepStuckToolBlocks call, which is exactly
	// the state a dropped seal leaves behind. It contributes nothing to the
	// tool orphan accounting: reasoning blocks have no turn-stamped ledger.
	sealedReasoning := t.tr.SweepRunningReasoning()

	for _, key := range sealed {
		// Attribute to the drop when a record explains this seal, so a loss
		// observed at the drop is not also claimed by the recovery.
		//
		// This turn's own record always explains it. A record from an EARLIER
		// turn matters only when that turn's sweep never ran: its blocks were
		// then never sealed, so the block being sealed now is that turn's,
		// arriving late — counting it as swept as well would count one loss
		// twice. If the earlier turn did sweep, its blocks were sealed then, so
		// a seal now belongs to a later call and the stale record must not
		// suppress it.
		//
		// The one case left imprecise is a keyless call (whose block key is the
		// run-scoped ordinal) in two consecutive turns whose sweeps were both
		// lost: the stale record may then name an earlier call than the block
		// it suppresses. It costs one unreported swept count and never settles a
		// block, which is the right side of the trade against reintroducing the
		// per-key uniqueness flag (yaah-ol3r review).
		if e, ok := entries[key]; ok && (e.endLost || e.startDropped) &&
			(e.gen == gen || !t.ledger.didSweep(e.gen)) {
			t.ledger.spend(e.gen, key)
			continue
		}
		t.recordToolOrphan(orphanKindSwept)
	}
	if len(sealed) > 0 || sealedReasoning > 0 {
		t.markDirty()
	}
	return len(sealed)
}

// AddSubAgentStart adds a sub-agent to the dedicated Subagents pane. The
// pane shows only running work; the conversation's durable record of the
// dispatch is the delegate call's own tool block.
func (t *App) AddSubAgentStart(id, role, task, model, world string) {
	sb := subagent.New(t.roleRegistry, id, role, task)
	sb.SetModel(model)
	sb.SetWorld(world)
	t.subAgents = append(t.subAgents, sb)
	t.subAgentsBusy.Store(true)
	t.renderBackgroundJobsPane()
}

// SetSubAgentModel fills in a model that was not known at start. Direct-runner
// dispatches publish it through SubAgentModelEvent once provisioning resolves;
// updating the existing row keeps the pane's two-line layout intact.
func (t *App) SetSubAgentModel(id, model string) {
	if sb := t.findSubAgent(id); sb != nil && sb.Model() != model {
		sb.SetModel(model)
		t.renderBackgroundJobsPane()
	}
}

// AddSubAgentEnd completes a sub-agent and drops it from the pane. The pane
// shows only running work, so keeping terminal blocks would be dead state.
func (t *App) AddSubAgentEnd(id string) {
	if sb := t.findSubAgent(id); sb != nil {
		sb.Complete()
		t.removeSubAgent(id)
		t.syncSubAgentBusy()
		t.renderBackgroundJobsPane()
	}
}

// AddSubAgentError fails a sub-agent and drops it from the pane.
func (t *App) AddSubAgentError(id string) {
	if sb := t.findSubAgent(id); sb != nil {
		sb.Fail()
		t.removeSubAgent(id)
		t.syncSubAgentBusy()
		t.renderBackgroundJobsPane()
	}
}

// findSubAgent returns the sub-agent block with the given id, if any.
func (t *App) findSubAgent(id string) *subagent.Block {
	for _, sb := range t.subAgents {
		if sb.ID() == id {
			return sb
		}
	}
	return nil
}

// removeSubAgent drops a terminal block from the pane's active set.
func (t *App) removeSubAgent(id string) {
	for i, sb := range t.subAgents {
		if sb.ID() == id {
			t.subAgents = append(t.subAgents[:i], t.subAgents[i+1:]...)
			return
		}
	}
}

// syncSubAgentBusy updates the atomic flag that keeps the animation ticker
// alive while sub-agents run, including background dispatches that outlive
// the turn's activity-line state.
func (t *App) syncSubAgentBusy() {
	for _, sb := range t.subAgents {
		if sb.S() == subagent.Active {
			t.subAgentsBusy.Store(true)
			return
		}
	}
	t.subAgentsBusy.Store(false)
}

// advanceSubAgentSpinners advances every active sub-agent's spinner and
// repaints the pane. Driven by the activity ticker while agents are running.
func (t *App) advanceSubAgentSpinners() {
	advanced := false
	for _, sb := range t.subAgents {
		if sb.S() == subagent.Active {
			sb.AdvanceSpinner()
			advanced = true
		}
	}
	if advanced {
		t.renderBackgroundJobsPane()
	}
}

// ToggleBlockByIndex toggles the nth toggleable block (reasoning or tool).
func (t *App) ToggleBlockByIndex(n int) {
	if t.tr.ToggleBlockByIndex(n) {
		t.refreshMessages()
	}
}

// ToggleBlockAtView expands or collapses the block at the top of the viewport.
// The top row is where the reader's attention is, so that is the block the key
// means; a top row that is a heading, or the tail of a block scrolled past,
// falls through to the next block below it. It reports whether anything
// toggled, so a view holding no block leaves the key visibly inert instead of
// repainting for nothing.
func (t *App) ToggleBlockAtView() bool {
	i := t.tr.ToggleableItemAtRow(t.pane.Offset())
	if i < 0 {
		return false
	}
	// Claim manual scroll before the repaint: refreshMessages re-snaps to the
	// tail whenever the view is in follow mode, which would scroll the block
	// just toggled off the top by exactly its expansion. Items above the top
	// row do not move, so re-anchoring on the captured row keeps the header
	// where the reader was.
	top := t.pane.Offset()
	t.tr.SetScrolled(true)
	t.tr.ToggleItem(i)
	t.refreshMessages()
	t.pane.ScrollTo(top)
	return true
}

// toggleBlockAtView is the keyhandler form of ToggleBlockAtView; the switch in
// input.go discards the result.
func (t *App) toggleBlockAtView() { t.ToggleBlockAtView() }

// CollapseAll collapses all expandable blocks.
func (t *App) CollapseAll() {
	t.tr.CollapseAll()
	t.refreshMessages()
}

func (t *App) toggleAllReasoning() {
	t.tr.ToggleAllReasoning()
	t.refreshMessages()
}

func (t *App) toggleAllTools() {
	t.tr.ToggleAllTools()
	t.refreshMessages()
}
