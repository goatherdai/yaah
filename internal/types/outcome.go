package types

// ToolOutcome is a tool call's structured result: what happened, as opposed
// to the free-form text the tool returned.
//
// It exists so a consumer settling a tool block — the resumed transcript
// above all — decides from a status instead of pattern-matching the result
// text, which misclassifies a successful command whose output happens to
// start with "error: " (yaah-77f1, yaah-bmv3).
//
// The zero value means UNKNOWN, and unknown is NOT success: it is a row
// written before outcomes were persisted, or a call whose fate the engine
// never learned. Consumers keep their legacy text rule for exactly that case
// and never treat unknown as ok.
type ToolOutcome string

const (
	// ToolOutcomeUnknown is the zero value: no producer recorded an outcome.
	// Every in-tree writer of a tool result row sets one — the dispatch path
	// (internal/agent/agent_tools.go) and the middleware that synthesizes a
	// result without running the tool (ToolFailedMsg) — so a persisted row
	// carrying it was written before outcomes were persisted. A new writer
	// MUST set one: the alternative is the legacy text rule deciding its
	// rows on resume.
	ToolOutcomeUnknown ToolOutcome = ""
	// ToolOutcomeOK is a call that ran to completion and returned a result.
	ToolOutcomeOK ToolOutcome = "ok"
	// ToolOutcomeError is a call that failed: the engine holds an error for
	// it and the result text is the flattened error.
	ToolOutcomeError ToolOutcome = "error"
	// ToolOutcomeCancelled is a call abandoned before it ran: work queued for a
	// concurrency slot that was then cancelled, or a call the engine removed
	// before dispatch for a reason that says nothing was wrong with it (the
	// inline tool-limit drop). The model may still see a result row for it (the
	// engine explains what happened), but nothing ran, so it is not an error.
	ToolOutcomeCancelled ToolOutcome = "cancelled"
	// ToolOutcomeInterrupted is a call with no result: the turn ended before
	// a result existed for it. The resumed transcript derives it
	// structurally (a call row with no matching result row), because there
	// is no result to have carried the status.
	ToolOutcomeInterrupted ToolOutcome = "interrupted"
)

// Known reports whether an outcome was actually recorded. A caller deciding
// from status must treat !Known() as "no data" and fall back to its legacy
// rule rather than assume success.
func (o ToolOutcome) Known() bool { return o != ToolOutcomeUnknown }

// ParseToolOutcome maps a persisted outcome string back onto the type. An
// unrecognized string — a row written by a newer binary, or garbage — parses
// as ToolOutcomeUnknown rather than as a status nobody defined, so an
// unknown future value degrades to the legacy rule instead of being trusted.
func ParseToolOutcome(s string) ToolOutcome {
	switch o := ToolOutcome(s); o {
	case ToolOutcomeOK, ToolOutcomeError, ToolOutcomeCancelled, ToolOutcomeInterrupted:
		return o
	}
	return ToolOutcomeUnknown
}

// ToolFailedMsg is a tool result the engine synthesized WITHOUT running the
// tool for a call it REFUSED: an approval denial, a supervisor-guard denial.
// The call failed from the model's point of view, so it carries the error
// outcome explicitly — a synthesized row must never persist with an unknown
// status, or the resume projection falls back to reading its text and may
// show a call that never ran as a success (yaah-77f1).
func ToolFailedMsg(callID, name, content string) Message {
	msg := ToolResultMsg(callID, name, content)
	msg.Outcome = ToolOutcomeError
	return msg
}

// ToolAbandonedMsg is a tool result the engine synthesized for a call it
// removed before running it for a reason of its own — no refusal and no
// failure, the call simply never ran (the inline-limit drop). It carries the
// cancelled outcome for the same reason ToolFailedMsg carries the error one:
// the status, not the text, is what a consumer settles from.
func ToolAbandonedMsg(callID, name, content string) Message {
	msg := ToolResultMsg(callID, name, content)
	msg.Outcome = ToolOutcomeCancelled
	return msg
}
