package tui

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/toolfmt"
	"github.com/goatherdai/yaah/internal/tui/components/activity"
	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/goatherdai/yaah/internal/types"
)

// compactionRetentionItems bounds the scrollback retained across an
// effective compaction (yaah-i19k): the newest N items survive and older
// history is dropped, so keeping the rendered record cannot grow a long
// session's transcript memory without bound.
const compactionRetentionItems = 2000

// toolBlockKey picks the id a tool block is keyed on. The event's session-unique
// Key is authoritative; a keyless event (a legacy or test dispatch) falls back to
// the run-scoped ordinal, matching the pre-yaah-77f1 behaviour rather than
// opening an empty-key block. The other views carry the same fallback
// (acp.correlateID, the web wire's tool_id), so the TUI is not the lone exception.
//
// That the fallback repeats on every prompt is handled where it matters — in the
// ledger, which matches records on (turn generation, key) rather than the key
// alone, so a keyless call can never settle another turn's block (yaah-ol3r).
func toolBlockKey(key string, id int64) string {
	if key != "" {
		return key
	}
	return strconv.FormatInt(id, 10)
}

func (t *App) HandleEvent(event agent.Event) {
	// Every event that is not a thinking delta bounds the live thinking phase
	// (see sealThinking): a reasoning block is ONE phase's text, so whatever
	// the model did next — emitted an answer token, called a tool, ended the
	// turn — seals it here, before the event's own work is queued. That single
	// seam also means no later event can resurrect a sealed block.
	if _, thinking := event.(*agent.ThinkingEvent); !thinking {
		t.sealThinking()
	}
	switch e := event.(type) {
	case *agent.TokenDeltaEvent:
		t.tokensRx.Add(1)
		t.tokenMu.Lock()
		t.pendingTokens.WriteString(e.Text)
		first := !t.isStreaming.Swap(true)
		t.tokenMu.Unlock()
		if first {
			t.queueUpdateDrawCritical(func() {
				t.setBaseActivity(activity.Responding, "")
			})
		}
	case *agent.ThinkingEvent:
		// Answer text buffered by TokenDeltaEvent belongs BEFORE this phase, not
		// after it. The buffered segment was sealed into its own item only when
		// some event flushes it, and the thinking update below queues this
		// phase's block write immediately — so a segment still in pendingTokens
		// would be appended by the NEXT flush, i.e. after this phase's block,
		// and the reader would see thinking A, thinking B, then the answer that
		// was actually produced between them. Flushing at the boundary keeps
		// token buffering, FlushEvent and flushPendingTokens unchanged; it only
		// orders the flush ahead of the block write.
		t.flushAnswerBeforePhase()
		t.queueThinkingUpdate(e.Text)
	case *agent.FlushEvent:
		t.queueUpdate(func() {
			t.flushPendingTokens()
		})
	case *agent.ToolStartEvent:
		// The block is keyed on the event's session-unique identity.
		// e.ID is the run's dispatch ordinal (it restarts at 1 on every
		// prompt), so keying on it alone made a later prompt's call
		// settle an earlier prompt's block (yaah-77f1). A dropped update
		// is counted below: the block it would have created never exists.
		key := toolBlockKey(e.Key, e.ID)
		// The generation is read HERE, on the forwarder goroutine in event
		// order: reading it when the queued update runs would let a later
		// turn's DoneEvent bump it first, which is exactly the cross-turn
		// confusion the ledger's generation exists to prevent.
		gen := t.turnGen.Load()
		var delegateRole string
		if e.Name == "delegate" {
			// The start marker names the role the engine resolves for the
			// call — parsed from the full arguments exactly as parseTaskArgs
			// parses them — and never the task text (yaah-3j3r).
			delegateRole = delegateRoleFromArgs(e.RawArgs)
		}
		scheduled := t.queueUpdateCritical(func() {
			if e.Name == "delegate" {
				// A delegate draws no tool block; its trace in the
				// conversation is the marker pair (delegate_marker.go).
				t.appendDelegateStart(key, delegateRole)
				return
			}
			// The overlay is derived from the in-flight set, never pushed
			// once per start: with N calls in flight every end but the
			// last must leave it up (syncToolActivity).
			t.inFlightAdd(key, e.Name)
			t.syncToolActivity()
			t.addToolStart(gen, key, e.Name, e.Args, e.RawArgs)
		})
		if !scheduled {
			if e.Name == "delegate" {
				// The start marker's update will never run, so no start
				// line will exist for this dispatch. Settle the key so the
				// end marker renders alone instead of holding forever.
				t.dropDelegateStart(key)
			} else {
				// The update will never run, so no block exists for this
				// call. Count the loss here, where it is observed, and record
				// it so the turn-end sweep does not also attribute the block
				// — and does not keep waiting for a start that cannot come.
				t.ledger.markStartDropped(gen, key)
				t.recordToolOrphan(orphanKindDroppedStart)
			}
		}
	case *agent.ToolEndEvent:
		// The same key the start used: a dropped end is recorded under it so
		// the turn-end sweep can attribute the block it could not settle.
		key := toolBlockKey(e.Key, e.ID)
		gen := t.turnGen.Load()
		// Captured on the forwarder goroutine, in event order, like the delegate
		// line: the closure below runs later, on the UI queue.
		spillPath := e.SpillPath
		var delegateEnd string
		if e.Name == "delegate" {
			// The end marker's facts are derived HERE, in event order, so
			// the queued update carries the line it will append. The same
			// derivation rule the tool block settlement applies below: the
			// outcome decides — a cancelled end is interrupted regardless
			// of its error text, and an error outcome is a failure even
			// with empty text (the refusal-with-empty-reason case,
			// yaah-77f1), so it can never fall through to a success
			// rendering (yaah-3j3r).
			errText := ""
			if e.Outcome != types.ToolOutcomeCancelled {
				errText = e.Error
				if errText == "" && e.Outcome == types.ToolOutcomeError {
					errText = "error"
				}
			}
			delegateEnd = delegateEndLine(e.Result, errText, e.Outcome == types.ToolOutcomeCancelled)
		}
		scheduled := t.queueUpdateCritical(func() {
			if e.Name == "delegate" {
				t.appendDelegateEnd(key, delegateEnd)
				return
			}
			t.inFlightRemove(key)
			switch {
			case e.Outcome == types.ToolOutcomeCancelled:
				// The engine cancelled the call before it ran (queued and then
				// cancelled, or removed by a middleware), so there is no result
				// to show. The block takes the Interrupted state the resumed
				// transcript projects for the same row (cmd/yaah/tui_history.go,
				// applyToolResult) instead of claiming a failure the call never
				// had. Nothing else about the end depends on this branch.
				t.settleToolEnd(gen, key, transcript.ToolEnd{Duration: e.Duration, Interrupted: true})
			case e.Outcome == types.ToolOutcomeError || e.Error != "":
				// The status decides; Error is the fallback for an end that
				// carries no outcome. A refusal with an empty reason is an
				// error end with empty text and must not fall through to the
				// success rendering below (yaah-77f1).
				t.settleToolEnd(gen, key, transcript.ToolEnd{
					Summary:  e.Name + " \u274C",
					Result:   e.Error,
					Duration: e.Duration,
					Error:    true,
				})
			default:
				t.settleToolEnd(gen, key, transcript.ToolEnd{
					Summary:  toolfmt.Summary(e.Name, e.Args, e.Result),
					Result:   e.Result,
					Duration: e.Duration,
					// Only a success end carries one: an error end's text is
					// published as-is (events.ToolEndEvent.SpillPath), so
					// forwarding it to the cancelled/error arms would advertise
					// content no renderer paints.
					SpillPath: spillPath,
				})
			}
			// Only the tool overlay is settled here. Popping whatever overlay
			// is up would dismiss an approval or question that happened to be
			// showing while the call ran (syncToolActivity).
			t.syncToolActivity()
		})
		if !scheduled {
			if e.Name == "delegate" {
				// The end marker's update will never run. Record the loss
				// so the turn-end sweep — or a start that lands later —
				// settles the pair with an interrupted marker instead of
				// leaving a start line with nothing coming after it
				// (sweepDroppedDelegateEnds).
				t.recordDelegateEndLost(key)
			} else {
				// The end will never be applied. Count it as the drop it is
				// and record it, so the turn-end sweep — or, if the start is
				// still in flight, the start itself — seals the block (never
				// a permanent chevron) without claiming the loss as its own.
				t.ledger.markEndLost(gen, key)
				t.recordToolOrphan(orphanKindDroppedEnd)
			}
		}
	case *agent.SubAgentStartEvent:
		t.queueUpdateDrawCritical(func() {
			t.AddSubAgentStart(e.SubAgentID, e.Role, e.Prompt,
				toolfmt.SubagentWorldLabel(e.World, e.WorldDegraded, e.WorldReason))
			t.setActivity(activity.SubAgent, activity.FormatSubAgentDetail(e.Role, len(t.subAgents)))
		})
	case *agent.SubAgentEndEvent:
		t.queueUpdateDrawCritical(func() {
			if e.Error != "" {
				t.AddSubAgentError(e.SubAgentID)
			} else {
				t.AddSubAgentEnd(e.SubAgentID)
			}
			if len(t.subAgents) > 0 {
				// Through setActivity, not SetState: the busy flag and the
				// info pane must follow the state write like every other one.
				t.setActivity(activity.SubAgent, activity.FormatSubAgentDetail(e.Role, len(t.subAgents)))
			} else {
				t.restoreActivity()
			}
		})
	case *agent.EscalationEvent:
		t.queueUpdateCritical(func() {
			t.flushPendingTokens()
			msg := fmt.Sprintf("[%s]\u26A0 %s[-]", t.Theme.Error, e.Summary)
			t.tr.Append(transcript.TextItem(msg))
			t.markDirty()
		})
	case *agent.CompactionStartedEvent:
		t.queueUpdateCritical(func() {
			t.flushPendingTokens()
			detail := fmt.Sprintf("%.1fK→%.1fK", float64(e.BeforeTokens)/1000, float64(e.TargetTokens)/1000)
			t.setActivity(activity.Compacting, detail)
			msg := fmt.Sprintf("[%s]%s[-]", t.Theme.Dim, e.StartedSummary())
			t.tr.Append(transcript.TextItem(msg))
			t.markDirty()
		})
	case *agent.CompactionDoneEvent:
		t.queueUpdateCritical(func() {
			t.flushPendingTokens()
			t.restoreActivity()
			// yaah-i19k (reverses yaah-30t6 AC3): the transcript is the
			// human record of the session, not a mirror of the model's
			// context. Compaction rewrites the context, not the rendered
			// history: the scrollback stays and the summary lands in band
			// through the shared card renderer (the automatic path adds a
			// savings/elapsed detail line the manual path does not measure).
			if e.OldMsgCount == 0 {
				// Skipped/ineffective pass: history is unchanged upstream,
				// so nothing is claimed or erased — stats line only.
				msg := fmt.Sprintf("[%s]%s[-]", t.Theme.Dim, e.DoneSummary())
				t.tr.Append(transcript.TextItem(msg))
			} else {
				card := &control.CompactionSummary{
					Summary: e.Summary,
					Method:  e.Method,
					Before:  e.BeforeTokens,
					After:   e.AfterTokens,
				}
				header := card.Header()
				if e.Summary == "" {
					header += control.NoSummaryNote
				}
				t.appendCompactionCard(header, e.Summary)
				detail := control.CompactionDetail(e.SavingsPct, e.ElapsedSeconds, e.IneffectiveNote)
				t.tr.Append(transcript.TextItem(fmt.Sprintf("[%s]%s[-]", t.Theme.Dim, detail)))
				// Keeping the scrollback must not grow the transcript without
				// bound: an effective compaction trims retention to the newest
				// compactionRetentionItems items (the card just appended
				// included). Robin round 2, yaah-i19k.
				t.tr.TrimRetained(compactionRetentionItems)
			}
			t.markDirty()
		})
	case *agent.TitleSetEvent:
		// Intentionally ignored: the TUI's in-app session display does
		// not track titles yet; pickers read them from the store.
	case *agent.AgentChangedEvent:
		// In-band persona marker in the conversation, next to the compaction
		// notes — session start and mid-session switches (including the
		// deprecated mode aliases): which persona the session runs as stays
		// in the transcript, not only in the info pane. Only non-build
		// personas announce at start (yaah-21uk.10).
		t.queueUpdateCritical(func() {
			t.flushPendingTokens()
			msg := fmt.Sprintf("[%s]%s[-]", t.Theme.Dim, e.Notice())
			t.tr.Append(transcript.TextItem(msg))
			t.markDirty()
		})
	case *agent.ModeChangedEvent:
		// In-band mode marker, same transcript line as a persona switch:
		// the regime the session now runs stays visible in the
		// conversation, next to the persona switch notices. dispatchEvent
		// buffers it for views that cannot take writes between runs.
		t.queueUpdateCritical(func() {
			t.flushPendingTokens()
			msg := fmt.Sprintf("[%s]%s[-]", t.Theme.Dim, e.Notice())
			t.tr.Append(transcript.TextItem(msg))
			t.markDirty()
		})
	case *agent.WakeEvent:
		// A watch fired between turns: render it as a tool-style fire row (the
		// condition-only summary the wake manager computed), not a restyled
		// user prompt. The model-facing digest (e.Text) is the injected turn;
		// Summary is the typed, condition-only text the row shows.
		t.queueUpdateCritical(func() {
			t.flushPendingTokens()
			t.addWatchFire(e.Summary)
		})
	case *agent.SteerIngestedEvent:
		// The loop took the queued steer(s): the row that rendered as PENDING
		// input is now really delivered, so it settles to the prompt icon. The
		// drain is bulk, so one notice settles every pending steer row
		// (yaah-1616.7). Live only — a resumed transcript has no pending rows.
		//
		// Critical, not lossy: the ingestion notice is the ONLY signal that
		// the queued input was taken, so a dropped update would leave the row
		// permanently claiming it is still queued (no later event repairs
		// it) — the same must-deliver rationale the event itself carries.
		t.queueUpdateCritical(func() {
			t.settlePendingPrompt(transcript.PromptSteer)
		})
	case *agent.FollowUpIngestedEvent:
		// Same for queued follow-ups, at the turn boundary that drains them.
		t.queueUpdateCritical(func() {
			t.settlePendingPrompt(transcript.PromptFollowUp)
		})
	case *agent.DoneEvent:
		// The generation is closed HERE, in event order: every tool event of
		// this turn was already stamped with gen, and any event of the next
		// turn will be stamped gen+1 — even if it is handled before this
		// sweep's closure runs on the UI goroutine. That is what makes a
		// turn's records impossible to consume from another turn.
		gen := t.turnGen.Load()
		t.turnGen.Add(1)
		scheduled := t.queueUpdateDrawCritical(func() {
			flushed := t.flushPendingTokens()
			// A stale arm must not carry into the next turn: one Esc
			// then must arm again, not fire.
			t.stopArmedAt = time.Time{}
			echoFlushed := t.stopEchoFlushed.Swap(false)
			// Self-healing seal: any tool block still Running has no end
			// event coming — the turn is over. Sweep it to a terminal
			// state with an interrupted marker instead of leaving a
			// permanent chevron (yaah-ebhe), and attribute this turn's
			// losses once. The same boundary settles stray reasoning
			// (sweepTurn), whose seal write is droppable in exactly the
			// same way.
			t.sweepTurn(gen)
			// The marker pair's own reconciliation, same turn boundary: a
			// delegate dispatch whose end never lands settles here.
			t.sweepDanglingDelegateEnds()
			// The run ended with todos still open (yaah-dax8): say so in
			// band, next to the other harness notices, so the open work
			// is visible in the conversation — the pane alone does not
			// say the run is over with items unfinished. The count rides
			// on the event: the control-plane Todos update and this
			// event travel separate queues, so reading the pane's copy
			// would race the run's final update (Robin r2).
			if open := e.OpenTodos; open > 0 {
				t.tr.Append(transcript.TextItem(fmt.Sprintf(
					"[%s]%d todo(s) remain open — finish or cancel them[-]",
					t.Theme.Dim, open)))
				t.markDirty()
			}
			t.setActivity(activity.Idle, "")
			// The response renders only when neither the stop echo's
			// flush nor this flush painted it: the streamed buffer and
			// DoneEvent.Response are two renderings of one text, and
			// the stop path already flushed the buffer at request time.
			if !flushed && !echoFlushed && e.Response != "" {
				t.addAssistantResponse(e.Response)
			}
			// The stop line settles in place (yaah-e4j8, yaah-ny97): the
			// row that has read "interrupting" since the halt was
			// requested takes the terminal its OUTCOME earned on the same
			// line, so a deliberate stop is recorded once instead of
			// twice — "interrupted" when the halt landed, the neutral
			// "turn ended" when this turn ended without it ("interrupting"
			// must never outlive its turn, and must never be recorded as a
			// halt that did not happen). An interrupted end with no echo
			// behind it (a driver-side abort never called requestStop)
			// still records the run's end. The generation is the one
			// captured above, in event order: this turn's row carries it,
			// and an older turn's row can never claim this interrupt.
			t.settleStopEcho(gen, e.Interrupted)
			if e.Error != "" {
				t.showErrorDialog("Error", e.Error)
			}
			t.markDirty()

			if e.ContextWindow > 0 {
				ct := e.ContextTokens
				if e.LastPromptTokensInclusive > 0 {
					ct = e.LastPromptTokensInclusive
				} else if e.LastPromptTokens > 0 {
					ct = e.LastPromptTokens
				}
				t.contextTokens = ct
				t.contextWindow = e.ContextWindow
			}
			t.renderInfoPane()
		})
		if !scheduled {
			// The turn-end reconciliation never runs: nothing sweeps this
			// turn, so a still-Running block keeps its chevron. The sweep
			// cannot be run here — the transcript belongs to the UI
			// goroutine — and re-queueing it could seal the NEXT turn's
			// blocks, so the loss is recorded instead of recovered.
			//
			// No record needs discarding here: the entries this sweep would
			// have retired are stamped gen, the next turn's events are stamped
			// gen+1, and attribution matches on the generation — so a stale
			// entry cannot suppress the next turn's accounting, and the next
			// sweep retires it as stale (yaah-ol3r).
			t.recordToolOrphan(orphanKindDroppedSweep)
		}
	}
}

// appendCompactionCard renders the compaction card shared by the automatic
// path (CompactionDoneEvent) and the manual :compact path
// (control.CompactionSummary): a dim header line followed by the summary as
// markdown. The markdown renderer emits its own color tags, so the summary
// item must not be wrapped in tview tags (yaah-v378.5, yaah-i19k).
func (t *App) appendCompactionCard(header, summary string) {
	t.tr.Append(transcript.TextItem(fmt.Sprintf("[%s]%s[-]", t.Theme.Dim, header)))
	if summary != "" {
		t.tr.Append(transcript.MarkdownItem(summary))
	}
}

func (t *App) flushPendingTokens() bool {
	if !t.isStreaming.Load() {
		return false
	}
	t.tokenMu.Lock()
	if t.pendingTokens.Len() == 0 {
		t.tokenMu.Unlock()
		return false
	}
	raw := t.pendingTokens.String()
	t.pendingTokens.Reset()
	t.tokenMu.Unlock()

	_, span := otel.Tracer("yaah").Start(context.Background(), "tui.flush",
		trace.WithAttributes(
			attribute.Int64("tokens_rx", t.tokensRx.Load()),
			attribute.Int64("chars_written", t.charsWritten.Load()),
			attribute.Int64("chars_rendered", t.tr.CharsRendered()),
			attribute.Int("pending_len", len(raw)),
		))
	span.End()

	t.addAssistantResponse(raw)
	t.isStreaming.Store(false)
	return true
}
