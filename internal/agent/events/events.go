// Package events defines the typed event system for the agent loop. Each
// event type satisfies the sealed Event interface and is delivered to
// agent.View implementations and the internal pubsub broker.
package events

import (
	"time"

	"github.com/goatherdai/yaah/internal/compactiontext"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/types"
)

// =============================================================================
// Typed event system (Phase 1 — new API)
// =============================================================================
//
// Event is a sealed interface for all agent events. Each event type is a
// concrete struct implementing eventMarker(). Consumers use type switches:
//
//	switch e := evt.(type) {
//	case *agent.TokenDeltaEvent:
//	    // handle token delta
//	case *agent.ToolEndEvent:
//	    // handle tool completion
//	}
//
// Pointer receivers are used so nil checks work naturally in type switches.
//
// Recorded decision — per-event sequence numbers and a PublishContext variant
// were evaluated for this fan-out and DECLINED for now: drop visibility is
// served by the broker's delivered/dropped counters and by
// TryPublishMustDeliver's bool fallback (per-subscriber stats are
// yaah-8jou.5), and no consumer currently needs drop detection or
// mid-fan-out cancellation. Revisit when a concrete need appears.
//
// Reversed in part for yaah-1050.1.1, deliberately: the effect-stream
// snapshot (`scope_ops snapshot`) needs a cursor so a poll can resume
// instead of re-reading an agent's whole prefix, and it takes the KERNEL's
// per-owner ordinal — the durable sequence the trace store already assigns
// every fact on an owner path. The broker still has no per-event sequence
// numbers, and must not grow them: the ordinal is a property of the retained
// trace, not of an in-process fan-out, so a replayed or resumed session keeps
// the same cursor while event delivery keeps its fire-and-forget shape.

// Event is the interface all agent events satisfy.
// The interface is sealed via the unexported eventMarker method.
//
// An event is read-only once published: the broker hands the SAME pointer to
// every subscriber, and each view's forwarder goroutine runs concurrently with
// the others. A view that needs a modified event must copy it first — writing
// through the received pointer races every other consumer of that event.
type Event interface {
	eventMarker()
}

// TokenDeltaEvent is emitted for each streamed token from the model.
type TokenDeltaEvent struct{ Text string }

func (*TokenDeltaEvent) eventMarker() {}

// ThinkingEvent is emitted when the model outputs reasoning/thinking text
// (e.g. DeepSeek R1 reasoning tokens, Anthropic extended thinking).
type ThinkingEvent struct{ Text string }

func (*ThinkingEvent) eventMarker() {}

// FlushEvent is emitted when the model finishes a streaming segment and
// is about to start a tool call or a new iteration. The view should flush
// accumulated streaming content to the message list.
type FlushEvent struct{ Content string }

func (*FlushEvent) eventMarker() {}

// ToolStartEvent is emitted before a tool begins execution.
type ToolStartEvent struct {
	// Key is the call's identity, unique for the whole session: it is
	// composed from the interaction ID (minted once per Loop.Run) and the
	// run's dispatch ordinal, and is shared with the matching ToolEndEvent.
	// Views key the block they open on it; it is the only identity a tool
	// call has (yaah-77f1).
	Key string
	// ID is the run's dispatch ordinal. It restarts at 1 on every prompt
	// (a fresh Loop is built per prompt), so it is NOT an identity: two
	// prompts of one session reuse the same values. Views must not key a
	// block on it.
	ID      int64
	CallID  string // provider tool_call id, when the model supplied one; empty when it supplied none
	Name    string // tool name (e.g. "read", "grep")
	Args    string // abbreviated arguments for display
	RawArgs string // full, unabbreviated JSON arguments (views derive file locations from it)
	// TurnID is the run's turn id — the same value the run's persisted message
	// rows carry as turn_id — so a view can join a tool event to the rows of
	// the interaction that produced it. Additive: views may ignore it, and it
	// is empty for an event emitted outside a turn context.
	TurnID string
}

func (*ToolStartEvent) eventMarker() {}

// ToolEndEvent is emitted after a tool completes execution.
type ToolEndEvent struct {
	// Key is the call's identity, unique for the whole session (interaction
	// ID + dispatch ordinal, as on ToolStartEvent) and shared with the
	// matching ToolStartEvent. A view settles the block carrying this key;
	// the run-scoped ID below is not an identity (yaah-77f1).
	Key      string
	ID       int64         // run-scoped dispatch ordinal (restarts at 1 per prompt); not an identity
	CallID   string        // provider tool_call id, when the model supplied one; empty when it supplied none
	Name     string        // tool name
	Args     string        // abbreviated arguments
	RawArgs  string        // full, unabbreviated JSON arguments (edit-class views derive diffs from it)
	Result   string        // truncated result
	Duration time.Duration // execution duration
	Error    string        // error message (empty on success)
	// Outcome is the structured result — ok, error or cancelled — so a consumer
	// settles a block from a status instead of pattern-matching Result
	// (yaah-77f1). The zero value is types.ToolOutcomeUnknown, which an end
	// event never carries. Cancelled is published for a call the engine did not
	// run: one cancelled while queued for a concurrency slot, or one a
	// middleware removed before dispatch. Interrupted is never published — no
	// result exists to carry it, so a view derives it structurally.
	Outcome types.ToolOutcome
	// Truncated reports whether Result fell under the loop's context-safety
	// cap, and ResultBytes is the untruncated size it was cut from — both
	// measured at the emit site, where the full text was still in hand. A
	// consumer must not read a truncated Result as the tool's whole output.
	Truncated   bool
	ResultBytes int
	// SpillPath is the ABSOLUTE path of the spill file holding the
	// untruncated result, measured at the emit site like Truncated and
	// ResultBytes: the loop writes the raw output there before it cuts, so
	// the path is a fact about this call rather than something a consumer
	// recovers by parsing Result's notice.
	//
	// Empty means no spill exists for this call, in each of the three cases
	// it can be: the result was under the cap (nothing was cut, so nothing
	// was spilled), the call never ran (the cancelled end), or the spill
	// write failed (the notice says the dropped bytes are stored nowhere).
	// An ERROR end also leaves it empty even when a killed delegate's partial
	// output was spilled: the failure text is not full-result content, so a
	// view renders it as published. A consumer must treat the path as
	// untrusted input — it names a file to read, so validate it against the
	// spill root before opening it.
	SpillPath string
	// TurnID is the run's turn id, matching ToolStartEvent.TurnID and the
	// turn_id on the run's persisted message rows.
	TurnID string
}

func (*ToolEndEvent) eventMarker() {}

// SubAgentStartEvent is emitted when a sub-agent (delegate) begins.
type SubAgentStartEvent struct {
	SubAgentID string // unique sub-agent identifier ("sa-N" foreground, "bg-N" background, "rt-N" direct runner task: review panel passes, a proposal continue/fork)
	Role       string // sub-agent role (e.g. "developer", "analyst")
	Model      string // model assigned to the sub-agent
	Prompt     string // abbreviated task description
	// World is the resolved dispatch world ("worktree", "container", or
	// "shared"). Plain strings keep the events package free of a subagent
	// import; empty means unresolved and every surface renders nothing.
	World         string
	WorldDegraded bool
	WorldReason   string
}

func (*SubAgentStartEvent) eventMarker() {}

// SubAgentModelEvent reports the model a running sub-agent resolved to, after
// its start event. Direct-runner dispatches (review_panel passes, proposal
// continue/fork, the consolidator) publish start before provisioning, so their
// model is known only later; this event carries that late resolution to views
// that keep a live row. The id matches the SubAgentStartEvent it updates.
type SubAgentModelEvent struct {
	SubAgentID string
	Model      string
}

func (*SubAgentModelEvent) eventMarker() {}

// SubAgentEndEvent is emitted when a sub-agent completes.
type SubAgentEndEvent struct {
	SubAgentID string        // matches the SubAgentStartEvent's SubAgentID
	Role       string        // sub-agent role
	Model      string        // model used by the sub-agent
	Prompt     string        // abbreviated task description
	Duration   time.Duration // total execution duration
	Error      string        // error message (empty on success)
	Result     string        // truncated final result (empty on error or background)
	// World mirrors SubAgentStartEvent's resolved dispatch world.
	World         string
	WorldDegraded bool
	WorldReason   string
}

func (*SubAgentEndEvent) eventMarker() {}

// EscalationEvent is emitted when a sub-agent raises a structured escalation
// (blocker, critical, warning, or info). The orchestrator should inspect the
// severity and decide whether to halt sibling sub-agents or report to the user.
type EscalationEvent struct {
	SubAgentRole   string // sub-agent role (e.g. "developer", "analyst")
	SubAgentPrompt string // task description
	Severity       string // info | warning | blocker | critical
	Summary        string // one-line summary of the issue
	Detail         string // full explanation
	Suggestion     string // recommended next step
}

func (*EscalationEvent) eventMarker() {}

// TitleSetEvent is emitted when a session's persisted title transitions
// from empty (the first user message that derives one — mirroring
// TouchSession's one-shot rule in the store). UpdatedAt is Unix seconds.
// Consumers forward it so clients show live session names; it fires at
// most once per untitled session.
type TitleSetEvent struct {
	Title     string
	UpdatedAt int64
}

func (*TitleSetEvent) eventMarker() {}

// AgentChangedEvent is emitted at session start when the session runs as a
// persona other than the default build orchestrator (yaah-21uk.10), and on
// every mid-session persona switch. The old plan/build mode aliases are gone
// (yaah-21uk.12), but ModeChangedEvent remains live for the read-only/full
// mode axis: the cmd/yaah session plumbing publishes it from switchMode's
// dispatchEvent path. Views can show which persona the session actually is
// ("Session persona: plan") instead of the identity being invisible. Plain
// build sessions emit nothing at start — build is the silent default; a
// switch TO build is announced, because the event itself is the change.
type AgentChangedEvent struct {
	// Persona is the resolved persona name ("plan", or a registry
	// persona's file stem).
	Persona string
	// ReadOnly reports that the session is in read-only mode — the
	// session's mode axis (decouple-persona-mode-approval), not a
	// persona property. Independent of which persona the event announces.
	ReadOnly bool
	// Detail is the optional clause appended after the persona in the
	// notice — the regime sentence the next run enforces. Empty on the
	// session-start announcement, which keeps its short wording.
	Detail string
}

func (*AgentChangedEvent) eventMarker() {}

// ModeChangedEvent is emitted on a mid-session mode-axis switch (parity
// follow-up of yaah-21uk.12: interactive mode switching in the TUI and
// REPL, alongside the ACP session/set_mode surface). It carries the new
// posture so every view can show the regime the session now runs —
// read-only or full — in-band, the same way a persona switch is
// announced. A switch to the mode the session already runs is a no-op
// and emits nothing.
type ModeChangedEvent struct {
	// ReadOnly reports the NEW mode: true means the session is now
	// read-only (the inspection set only), false full access.
	ReadOnly bool
	// Detail is the regime sentence the next run's directive enforces —
	// the same clause the persona-switch notice carries, so both notices
	// describe the regime identically.
	Detail string
}

func (*ModeChangedEvent) eventMarker() {}

// Notice renders the one-line in-band notice every view shows. The wording
// states the mode, not the persona: the mode axis is session state —
// switching it says nothing about which persona is running.
func (e *ModeChangedEvent) Notice() string {
	if e.ReadOnly {
		return "Session mode: read-only — " + e.Detail
	}
	return "Session mode: full — " + e.Detail
}

// Notice renders the one-line in-band notice every view shows, so all
// consumers describe the persona identically. A
// switch notice carries the Detail clause (regime sentence, deprecation);
// the session-start announcement keeps the bare wording with the
// read-only marker.
func (e *AgentChangedEvent) Notice() string {
	n := "Session persona: " + e.Persona
	if e.Detail != "" {
		return n + " — " + e.Detail
	}
	if e.ReadOnly {
		n += " (read-only)"
	}
	return n
}

// WakeEvent announces a harness wake: an armed watch fired, or a background
// delegate completed, between turns; the session is about to run the injected
// prompt. Text is that prompt (a watch digest with evidence, or a completion
// envelope), so every view can show what woke the session rather than only the
// model's response.
type WakeEvent struct {
	Text string
	// Summary is a compact, condition-only summary of the fired watches, one
	// line per event even when several fires batch into one digest. It is
	// composed where the digest is (the wake manager) from the fired
	// predicates, not parsed back out of Text, and it carries no evidence —
	// the TUI renders it as the hot-pink fire row. Text remains the
	// model-facing digest, byte-for-byte unchanged.
	Summary string
}

func (*WakeEvent) eventMarker() {}

// SteerIngestedEvent announces that the loop has TAKEN the steering messages
// its steer buffer held: the steer middleware drains that whole buffer in one
// pass at a tool-round boundary, so one event covers every queued steer. A view
// that echoed a steer as PENDING input settles its pending steer rows on it —
// the input has reached the model, so the row may stop claiming it is still
// queued (yaah-1616.7).
//
// Published must-deliver: a dropped notice leaves a row telling the operator
// their steer has not been read after the model already read it, and no later
// event repairs that (the drain is the only signal).
type SteerIngestedEvent struct {
	// Count is how many steering messages the drain ingested. It always equals
	// len(Entries); existing views can keep settling rows from the count alone.
	Count int
	// Entries are the messages taken in this drain pass, in delivery order.
	// Channel-sourced entries have an empty ID; user-typed entries carry the id
	// returned when they were queued. Text is as typed, without "[STEER] ".
	Entries []promptqueue.Entry
}

func (*SteerIngestedEvent) eventMarker() {}

// FollowUpIngestedEvent is the follow-up counterpart of SteerIngestedEvent: the
// follow-up middleware drained its queue at a turn boundary and the model will
// see those messages. A view settles the pending follow-up rows it echoed
// (yaah-1616.7).
//
// Published must-deliver for the same reason as SteerIngestedEvent: the drain is
// the only signal that the queued input was taken, so a drop is unrecoverable.
type FollowUpIngestedEvent struct {
	// Count is how many follow-up messages the drain ingested. It always equals
	// len(Entries), as on SteerIngestedEvent.
	Count int
	// Entries are the messages taken in this drain pass, in delivery order.
	// Channel-sourced entries have an empty ID; user-typed entries carry their
	// addressable id.
	Entries []promptqueue.Entry
}

func (*FollowUpIngestedEvent) eventMarker() {}

// DoneEvent is emitted when the agent loop completes (success or error).
// It carries the final response text (if any), error information,
// context window statistics for the status bar, finish reason from the last
// turn, cumulative token usage, and the response model string.
//
// ContextTokens is the char/4 estimate of the full conversation history.
// LastPromptTokens is the provider-shaped prompt count for the last turn,
// used by compaction's raw gate. LastPromptTokensInclusive is the
// cache-inclusive context size; views should prefer it. (Compaction
// separately subtracts the cached subset.)
type DoneEvent struct {
	Response string
	Error    string
	// Interrupted reports that the run ended because of a deliberate
	// stop (Esc/:stop, supervisor root-halt) rather than completing or
	// failing: Error is empty, and Response carries whatever the model
	// produced before the halt. Views seal the partial with an
	// interrupted marker instead of surfacing an error.
	Interrupted               bool
	ContextTokens             int // char/4 estimate of all messages
	ContextWindow             int
	LastPromptTokens          int // provider-shaped prompt tokens (compaction raw gate)
	LastPromptTokensInclusive int // cache-inclusive provider prompt size (views)
	FinishReason              string
	Usage                     types.Usage
	ResponseModel             string
	// OpenTodos is the session's non-terminal todo count at run end,
	// read through the loop's own hook rather than a view's control-plane
	// snapshot: the control.Todos update and this event travel separate
	// queues, so a view reading its own copy can race the final update
	// and report a stale count (yaah-dax8, Robin r2). Zero means nothing
	// open — or no hook, for loops without the tool.
	OpenTodos int
}

func (*DoneEvent) eventMarker() {}

// CompactionStartedEvent is emitted when context compaction begins.
type CompactionStartedEvent struct {
	BeforeTokens int
	TargetTokens int
	Reason       string // "threshold", "overflow", "budget-only"
}

func (*CompactionStartedEvent) eventMarker() {}

// CompactionDoneEvent is emitted when context compaction finishes.
type CompactionDoneEvent struct {
	BeforeTokens    int
	AfterTokens     int
	SavingsPct      float64
	Method          string // "single", "chunked"
	ElapsedSeconds  float64
	IneffectiveNote string // non-empty when compaction was ineffective
	OldMsgCount     int    // messages compacted (summarized or dropped)
	KeepMsgCount    int    // messages preserved verbatim
	Budget          int    // preserve-budget tokens for the tail
	// Summary is the compaction summary text when the pass produced one
	// (single/chunked); empty for trim fallback and skipped passes. Views
	// render it as the readable record of what replaced the context
	// (yaah-i19k) — the event is the only carrier on the automatic path.
	Summary string
}

func (*CompactionDoneEvent) eventMarker() {}

// HonestDoneLine is the honest one-line completion signal for a finished
// compaction: which path ran, or why nothing changed. No token arithmetic,
// no percentages, no savings/elapsed (yaah-28md). It is the single home of
// the ladder — ACP (bracketed fallback line and the no-summary chunk body),
// the REPL stderr line, the web status/card header, and the TUI compact-row
// tag all render it verbatim — so the surfaces cannot drift (yaah-2q0c).
// The effective-pass tail is compactiontext.CompactedLine, shared with the
// manual :compact path's header (control.CompactionSummary.Header), so
// even the two owners of that wording cannot drift (yaah-k1og). A skipped
// pass (OldMsgCount == 0) claims nothing; the ineffective note
// outranks the compacted wording whenever the pass carried one.
func (e *CompactionDoneEvent) HonestDoneLine() string {
	if e.OldMsgCount == 0 {
		if e.IneffectiveNote != "" {
			return e.IneffectiveNote
		}
		return "context unchanged"
	}
	if e.Summary == "" && e.IneffectiveNote != "" {
		// Trim fallback with no summary: the note is the honest line.
		return e.IneffectiveNote
	}
	return compactiontext.CompactedLine(e.Method)
}

// Compile-time interface satisfaction checks.
var (
	_ Event = (*TokenDeltaEvent)(nil)
	_ Event = (*ThinkingEvent)(nil)
	_ Event = (*FlushEvent)(nil)
	_ Event = (*ToolStartEvent)(nil)
	_ Event = (*ToolEndEvent)(nil)
	_ Event = (*SubAgentStartEvent)(nil)
	_ Event = (*SubAgentEndEvent)(nil)
	_ Event = (*EscalationEvent)(nil)
	_ Event = (*TitleSetEvent)(nil)
	_ Event = (*AgentChangedEvent)(nil)
	_ Event = (*ModeChangedEvent)(nil)
	_ Event = (*WakeEvent)(nil)
	_ Event = (*SteerIngestedEvent)(nil)
	_ Event = (*FollowUpIngestedEvent)(nil)
	_ Event = (*DoneEvent)(nil)
	_ Event = (*CompactionStartedEvent)(nil)
	_ Event = (*CompactionDoneEvent)(nil)
)
