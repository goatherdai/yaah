package pipeline

import "github.com/goatherdai/yaah/internal/types"

// stripDecision is one call's fate. Only keep=true retains a call; an
// empty reason is still a strip, not an implicit keep.
//
// outcome is the status the synthesized result carries once the call is
// stripped. Zero (unknown) means error: a refusal IS a failure to the model.
// A middleware that drops a call for its own reasons — nothing ran and
// nothing was wrong with it — asks for types.ToolOutcomeCancelled.
type stripDecision struct {
	keep    bool
	reason  string
	outcome types.ToolOutcome
}

// stripCalls is the single owner of the "remove a tool call and answer its
// id" mechanic shared by approval, inline_limit and supervisor_guard. It
// keeps calls for which decide returns keep, answers every stripped call
// with a result carrying the decision's outcome, records each stripped call
// with its row so the dispatch phase can publish the call's start/end event
// pair (Step.TakeStrippedCalls), assigns the filtered list back to msg, and
// returns the number stripped. InlineLimitMiddleware assigns the returned
// count to Step.InlineDropped.
//
// Removal and recording happen here, together, so a call can never be both
// recorded as stripped and dispatched: that invariant is structural, not a
// convention each middleware has to uphold (yaah-77f1).
//
// onStrip, when non-nil, fires once per stripped call before its result is
// recorded — the approval middleware uses it to emit its denial hook.
func stripCalls(
	msg *types.Message,
	step *Step,
	decide func(i int, tc types.ToolCall) stripDecision,
	onStrip func(tc types.ToolCall, reason string),
) int {
	filtered := make([]types.ToolCall, 0, len(msg.ToolCalls))
	dropped := 0
	for i, tc := range msg.ToolCalls {
		d := decide(i, tc)
		if d.keep {
			filtered = append(filtered, tc)
			continue
		}
		dropped++
		if onStrip != nil {
			onStrip(tc, d.reason)
		}
		row := types.ToolFailedMsg(tc.ID, tc.Function.Name, d.reason)
		if d.outcome == types.ToolOutcomeCancelled {
			row = types.ToolAbandonedMsg(tc.ID, tc.Function.Name, d.reason)
		}
		step.recordStripped(tc, row)
	}
	msg.ToolCalls = filtered
	return dropped
}
