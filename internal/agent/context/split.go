package context

import (
	"github.com/goatherdai/yaah/internal/types"
)

// TurnRange identifies a contiguous turn: a user message followed by its
// assistant response and any tool results, ending at the next user message
// (or end of conversation).
type TurnRange struct {
	Start int // index of the user message that starts this turn
	End   int // exclusive: index of the next user message or len(messages)
}

// SplitResult describes a compaction split: messages before KeepStart are
// summarized, messages from KeepStart onward are preserved verbatim.
type SplitResult struct {
	KeepStart int // index into messages where the tail begins
}

// Turns segments messages into turn ranges starting at non-index-0 user
// messages. A "user" message at index 0 is the system prompt, not a turn.
// Messages before the first real user message are not in any turn.
// Ported from kilocode compaction.ts:161-177.
func Turns(messages []types.Message) []TurnRange {
	var result []TurnRange
	for i, m := range messages {
		if m.Role != "user" || i == 0 {
			continue
		}
		result = append(result, TurnRange{Start: i, End: len(messages)})
	}
	for i := 0; i < len(result)-1; i++ {
		result[i].End = result[i+1].Start
	}
	return result
}

// PreserveBudget returns the token budget for the preserved tail: 25% of the
// context window, clamped to [MinPreserveTokens, MaxPreserveTokens]. Ported
// from kilocode compaction.ts:152-158 (preserveRecentBudget).
func PreserveBudget(contextWindow int) int {
	budget := contextWindow / 4 // 25%
	if budget < MinPreserveTokens {
		budget = MinPreserveTokens
	}
	if budget > MaxPreserveTokens {
		budget = MaxPreserveTokens
	}
	return budget
}

// SplitTail finds the split point that keeps the most recent turns within the
// preserve budget, without splitting a tool-call/result pair. Walks backwards
// over turns, accumulating token sizes until the budget is exceeded. If a
// single turn exceeds the remaining budget, walks forward within that turn to
// find the earliest message that fits. Ported from kilocode compaction.ts:179-202.
func SplitTail(messages []types.Message, budget int) SplitResult {
	allTurns := Turns(messages)
	if len(allTurns) == 0 {
		// A rolled-over transcript can start its active turn with the
		// system-role ActiveTaskCarrier rather than a user row. Treat the
		// first non-system message as the start of a turn so a second
		// rollover preserves a tail instead of dropping the whole
		// conversation (which would leave a system-only prompt).
		start := 0
		for start < len(messages) && messages[start].Role == "system" {
			start++
		}
		if start >= len(messages) {
			return SplitResult{KeepStart: len(messages)} // only system rows
		}
		allTurns = []TurnRange{{Start: start, End: len(messages)}}
	}

	// Walk backwards over the most recent turns.
	total := 0
	keepStart := len(messages)
	for i := len(allTurns) - 1; i >= 0; i-- {
		t := allTurns[i]
		turnTokens := 0
		for j := t.Start; j < t.End; j++ {
			turnTokens += MessageTokens(messages[j])
		}
		if total+turnTokens <= budget {
			total += turnTokens
			keepStart = t.Start
			continue
		}
		// Turn doesn't fit entirely — try to split it.
		if splitAt := SplitTurn(messages, t, budget-total); splitAt >= 0 {
			keepStart = splitAt
		} else if keepStart == len(messages) {
			// No later turn fit and no contiguous tail of this turn fits
			// the budget. Keep the final exchange (including the assistant
			// call for any tool results) and summarize the rest.
			keepStart = t.End - 1
			for keepStart > t.Start && messages[keepStart].Role == "tool" {
				keepStart--
			}
		}
		break
	}

	// Never summarize past the first message (system prompt protection).
	if keepStart < 1 {
		keepStart = 1
	}
	return SplitResult{KeepStart: keepStart}
}

// SplitTurn finds the earliest message within a turn that fits within the
// remaining budget. Returns -1 if no split is possible (entire turn is too
// large or the turn has only one message). Ported from kilocode compaction.ts:203-218.
func SplitTurn(messages []types.Message, t TurnRange, budget int) int {
	if budget <= 0 || t.End-t.Start <= 1 {
		return -1
	}
	for start := t.Start + 1; start < t.End; start++ {
		size := 0
		for j := start; j < t.End; j++ {
			size += MessageTokens(messages[j])
		}
		if size <= budget {
			return start
		}
	}
	return -1
}

// ProtectReasoningTurns moves the compaction boundary back so the last
// protectTurns reasoning-carrying assistant messages stay in the kept tail.
//
// Thinking-mode providers (deepseek-flash, o-series, kimi-thinking) require
// reasoning_content on every assistant message a request SENDS back, but a
// request cannot be asked to pass back a message it no longer sends:
// dropping a whole turn is safe, and every kept assistant message keeps its
// reasoning verbatim. Protecting ALL historical reasoning instead — the
// original rule — made compaction a no-op for any provider that reasons on
// every turn: deepseek-flash does, so the boundary rewound to the oldest
// reasoning turn every time, oldMsgs stayed empty, trim rebuilt the
// identical list, and the context grew unbounded while compaction fired
// every turn (yaah-6a6c). The configured count is the protection window;
// older reasoning turns are summarized or trimmed like any other history.
// The recorded 400 is still covered: orphaned tool results are repaired at
// request time (agent_orphan.go), and a provider that rejects a trimmed
// history outright hits StripAllReasoning, which drops the thinking-mode
// contract for the rest of the session.
//
// protectTurns=0 disables protection entirely (explicit opt-out).
func ProtectReasoningTurns(messages []types.Message, keepStart, protectTurns int) int {
	if protectTurns <= 0 || keepStart <= 1 || keepStart >= len(messages) {
		return keepStart
	}
	// Reasoning already in the kept tail counts against the window.
	kept := 0
	for i := keepStart; i < len(messages); i++ {
		if isReasoningAssistant(messages[i]) {
			kept++
		}
	}
	boundary := keepStart
	// Pull in the nearest reasoning turns still outside the tail until the
	// window is satisfied. Walking backwards makes the final boundary the
	// oldest turn pulled in.
	for i := keepStart - 1; i >= 1 && kept < protectTurns; i-- {
		if !isReasoningAssistant(messages[i]) {
			continue
		}
		boundary = reasoningTurnStart(messages, i)
		kept++
	}
	return boundary
}

// TrimToCurrentUserTurn cuts the replayed history back to the current user
// turn: the leading message (the session's system prompt) plus everything from
// the message carrying the operator's current request onward. ok is false when
// nothing would be dropped — no user turn to cut back to, or the history is
// already a single turn.
//
// It exists for provider swaps (yaah-1109). A fallback onto a thinking-mode
// endpoint cannot consume assistant turns produced by the swapped-out
// non-thinking primary: those turns carry no reasoning signature, so the
// request omits the thinking blocks the endpoint demands and it answers 400
// ("the thinking mode must be passed back"). Dropping the foreign turns is the
// one recovery that needs no provider cooperation — a turn that is never sent
// needs no reasoning replayed with it — and the current user message is all the
// new provider needs to serve the turn.
//
// canonical is the loop's own conversation for this turn, taken before the
// request-only transforms (pruning, orphan repair) and without the transient
// wrap-up/budget notice the loop appends to the request after the user prompt.
// The boundary cannot be found in the request alone: those notices are
// user-role messages, so once one lands the LAST user message in the payload is
// the notice, and cutting back to it keeps [system, notice] while dropping the
// real request (review finding: user request preservation). The boundary is
// therefore the last user message whose content matches canonical's final user
// message; trailing notices survive because they follow it. A nil canonical
// falls back to the final user message, which is correct whenever the loop
// appended no notice.
func TrimToCurrentUserTurn(messages, canonical []types.Message) ([]types.Message, bool) {
	last := currentTurnStart(messages, canonical)
	if last <= 0 {
		return messages, false
	}
	// Index 0 is the system prompt (the loop prepends it) and is never
	// dropped: without it the model loses its identity and tool contract, so
	// the trim would cure the 400 by breaking the session.
	trimmed := make([]types.Message, 0, len(messages)-last+1)
	trimmed = append(trimmed, messages[0])
	trimmed = append(trimmed, messages[last:]...)
	if len(trimmed) == len(messages) {
		return messages, false
	}
	return trimmed, true
}

// currentTurnStart returns the index in messages where the turn carrying the
// operator's current request begins, or -1 when messages holds no user turn to
// cut back to. The turn is located by content against canonical so a trailing
// transient notice — a user-role message the loop appends after the real prompt
// — cannot be mistaken for the request itself.
func currentTurnStart(messages, canonical []types.Message) int {
	if task := lastUserContent(canonical); task != "" {
		for i := len(messages) - 1; i >= 1; i-- {
			if messages[i].Role == "user" && messages[i].Content == task {
				return i
			}
		}
	}
	// No canonical task to match (an unwired caller), or it is no longer in
	// the request: the final user message is the best available boundary.
	for i := len(messages) - 1; i >= 1; i-- {
		if messages[i].Role == "user" {
			return i
		}
	}
	return -1
}

// lastUserContent returns the content of the final user message in msgs — the
// instruction the model is answering right now. Empty when it carries none.
func lastUserContent(msgs []types.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && msgs[i].Content != "" {
			return msgs[i].Content
		}
	}
	return ""
}

// isReasoningAssistant reports whether m is an assistant message carrying
// reasoning_content.
func isReasoningAssistant(m types.Message) bool {
	return m.Role == "assistant" && m.ReasoningContent != ""
}

// reasoningTurnStart returns where the turn containing the assistant message
// at idx begins: the user message immediately before it when there is one, or
// the assistant message itself in a tool loop (assistant → tool → assistant),
// where the only user message is the original prompt far above. Walking back
// to that prompt would rewind the boundary to the start of the conversation —
// the yaah-6a6c no-op in its tool-loop form.
func reasoningTurnStart(messages []types.Message, idx int) int {
	if idx > 1 && messages[idx-1].Role == "user" {
		return idx - 1
	}
	return idx
}

// TruncateRunes slices s to at most maxLen runes, preserving head and tail
// with an ellipsis marker in between. Operates on rune boundaries to avoid
// corrupting multi-byte UTF-8 characters.
func TruncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	headLen := maxLen * 2 / 3
	tailLen := maxLen / 3
	return string(runes[:headLen]) + "\n...[truncated]...\n" + string(runes[len(runes)-tailLen:])
}

// SnapCutPastToolResults moves a cut point forward past any tool results
// so the first kept message is never a tool result whose assistant caller
// was dropped — an orphaned tool message is a hard 400 on every
// OpenAI-compatible provider. The reverse orphan (a kept caller whose
// results were dropped) cannot happen: a trim only drops from the oldest
// end, and results come after their caller. Boundary points that are
// assistant or user messages are exchange starts and pass through
// unchanged.
func SnapCutPastToolResults(messages []types.Message, keepStart int) int {
	for keepStart < len(messages) && messages[keepStart].Role == "tool" {
		keepStart++
	}
	return keepStart
}
