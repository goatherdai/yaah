package tui

import (
	"strconv"
	"time"

	"github.com/goatherdai/yaah/internal/tui/components/reasoning"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
	"github.com/goatherdai/yaah/internal/tui/transcript"
	"github.com/rivo/tview"
)

// HistoryKind identifies the visible role of a restored conversation row.
// System rows and other conversation internals are filtered out by the
// driver before they reach the TUI — the same rows ACP's session/load
// replay skips.
type HistoryKind uint8

const (
	HistoryUser HistoryKind = iota
	HistoryAssistant
	// HistoryWatch is a persisted harness wake: an armed watch fired and its
	// digest was injected as a user turn. It replays as the tool-style fire
	// row, not a user prompt, so a resumed transcript matches the live one.
	// Text carries the condition-only summary derived from the digest.
	HistoryWatch
	// HistoryCompaction is a persisted compaction carrier: the anchored
	// continuation notice's summary, or the trim fallback's marker text.
	// It replays as the compaction card so a resumed transcript keeps the
	// record of what replaced the earlier context (yaah-i19k).
	HistoryCompaction
)

// HistoryToolCall is one tool call from a restored assistant row, paired
// with its result (when the conversation contains one).
//
// The outcome fields are settled by the driver from the persisted status, not
// from the result text: Error is a persisted failure and Interrupted a call
// known to have produced no result.
type HistoryToolCall struct {
	ID      string
	Name    string
	Args    string
	Summary string
	Result  string
	// Error is the persisted failure text; non-empty means the call failed
	// and the block renders in the live view's Error state.
	Error string
	// Interrupted marks a call that produced no result — the turn ended
	// before one existed, so there is nothing to summarize. It renders the
	// live view's Interrupted state instead of implying a successful empty
	// result.
	Interrupted bool
	// Failed marks a call the persisted status classifies as an error, set
	// even when the persisted content is empty (the refusal-with-no-reason
	// case, yaah-77f1). Both the block rows and the delegate marker pair
	// read it, so an empty-error resume row settles to the same failed
	// state the live view renders.
	Failed bool
	// Delegate marks a restored delegate call: it replays as the one-line
	// marker pair instead of a tool block, matching the live view's
	// routing (proxy.go). Args still carry the call's full argument JSON,
	// and Result/Error/Interrupted settle from the persisted status with
	// the same convention the block rows use.
	Delegate bool
	// Duration is the measured execution time. Zero means no measurement
	// (a row persisted before durations, or an interrupted call), which
	// renders as no duration rather than 0ms.
	Duration time.Duration
}

// HistoryItem is one visible row of a conversation being restored into the
// transcript. The driver builds these from the session's persisted messages;
// the TUI stays independent of the storage and message wire types.
type HistoryItem struct {
	Kind      HistoryKind
	Text      string // user text, or assistant markdown
	Reasoning string // assistant reasoning, rendered as a collapsible block
	ToolCalls []HistoryToolCall
}

// SetHistory installs the conversation to seed into the transcript. It must
// be called before Run; restoreHistory consumes it on the main goroutine
// before the event loops start delivering live events.
func (t *App) SetHistory(items []HistoryItem) {
	t.history = items
}

// restoreHistory appends the pre-loaded conversation to the transcript
// model. It runs on the setup goroutine (before App.Run), so direct
// mutation is safe; callers schedule the resulting redraw with markDirty
// once the UI event loops are running.
func (t *App) restoreHistory() {
	for i, item := range t.history {
		switch item.Kind {
		case HistoryUser:
			t.tr.Append(transcript.PromptItem(
				t.Theme.Tag(t.Theme.User, tview.Escape(promptDisplay(item.Text))),
				item.Text,
			))
		case HistoryWatch:
			t.tr.Append(t.watchFireItem(item.Text))
		case HistoryCompaction:
			// The compaction card, resumed (yaah-i19k): the same shape the
			// live paths render — dim header, markdown summary. Per-pass
			// token counts are not persisted, so the resumed header names
			// the rollover instead of the numbers.
			t.appendCompactionCard("context compacted — earlier discussion summarized", item.Text)
		case HistoryAssistant:
			if item.Reasoning != "" {
				id := "history-reason-" + strconv.Itoa(i)
				// A restored phase is always settled: the stored turn finished,
				// so the block paints the completed check the live block took on
				// at its seal.
				// A restored phase is always settled: the stored turn finished,
				// so the block paints the completed check the live block took on
				// at its seal. The state is spelled at the constructor because
				// that is the only thing separating the two shapes (yaah-u8pf).
				t.tr.Append(transcript.ReasoningItem(reasoning.New(id, item.Reasoning, reasoning.Done, t.Theme)))
			}
			if item.Text != "" {
				t.tr.Append(transcript.MarkdownItem(item.Text))
			}
			for j, call := range item.ToolCalls {
				// Always namespace restored IDs. Live tool events key their
				// blocks on the session-unique event Key; a restored row's
				// namespace must therefore never coincide with a live one,
				// or a live tool's settlement would land on the restored
				// block and leave its own stuck as Running (yaah-77f1).
				if call.Delegate {
					// The delegate marker pair, resumed (yaah-3j3r): the
					// same two lines the live view appends, from the same
					// facts, so a restored conversation keeps the dispatch
					// trace. No block is created, matching the live routing.
					// The error text rides the persisted row's content —
					// engine-prefixed exactly as the block rows render it —
					// and an empty-content error row settles failed, the
					// same rule the live view applies to a refusal with no
					// reason (yaah-77f1).
					errText := call.Error
					if errText == "" && call.Failed {
						errText = "error"
					}
					t.tr.Append(t.delegateNotice(delegateStartLine(delegateRoleFromArgs(call.Args))))
					t.tr.Append(t.delegateNotice(delegateEndLine(call.Result, errText, call.Interrupted)))
					continue
				}
				id := "history-tool-" + strconv.Itoa(i) + "-" + strconv.Itoa(j)
				// A resumed row carries NO spill path: the spill file the live
				// run read is not referenced by the persisted result, so this
				// block has nothing for the top zoom level to load and paints
				// its published (truncated) body at level 4 exactly as it does
				// at level 3 — a deliberate live-only limitation of Stage D1
				// (yaah-zstk). The persisted result's own truncation notice
				// still names where the full output went, so the reader is not
				// left without a pointer; only the in-place full rendering is
				// unavailable after a resume.
				tb := toolblock.New(id, call.Name, call.Args, t.Theme)
				// The stored call carries the provider's full argument JSON, so a
				// restored row's expanded view shows the same detail a live one does.
				tb.SetRawArgs(call.Args)
				switch {
				case call.Error != "":
					// Match the live path (proxy.go): the failed block carries
					// the tool name, not the computed result summary.
					tb.Fail(call.Name+" \u274C", call.Error)
				case call.Failed:
					// A persisted error with no reason (the refusal case,
					// yaah-77f1) must settle failed exactly as the live path
					// does — an error end with empty text still renders the
					// failed block — instead of falling through to a
					// Completed block with the tool name as its summary
					// (yaah-dstx).
					tb.Fail(call.Name+" \u274C", call.Error)
				case call.Interrupted:
					// The live view's terminal state for a call whose result
					// never arrived. There is no summary to show and no
					// success to imply.
					tb.Interrupt()
				default:
					summary := call.Summary
					if summary == "" {
						summary = call.Name
					}
					tb.Complete(summary, call.Result)
				}
				// A measured duration is rendered exactly as a live block
				// renders it; a row without one must not claim 0ms.
				if call.Duration > 0 {
					tb.SetDurationLabel(toolblock.DurationLabel(call.Duration))
				} else {
					tb.SetDurationLabel("\u2014")
				}
				t.tr.Append(transcript.ToolItem(tb))
			}
		}
	}
	// The log was seeded in bulk; the incremental append fast path must
	// not try to diff it against an empty painted window.
	t.tr.RequestFull()
}

// bootstrapHistory seeds the transcript and schedules its first redraw.
// Run calls it after the UI event loops exist but before App.Run drains
// them, so restored rows are already in the transcript when the first
// live event callback runs. markDirty sees a live queue and enqueues one
// refresh instead of falling back to a goroutine blocked on tview.
func (t *App) bootstrapHistory() {
	if len(t.history) == 0 {
		return
	}
	t.restoreHistory()
	t.history = nil
	t.markDirty()
}
