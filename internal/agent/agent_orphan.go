package agent

import (
	"github.com/goatherdai/yaah/internal/types"
)

const interruptedToolResult = "[error: tool call was interrupted and did not produce a result. you may retry this call if the result is still needed.]"

// repairOrphans removes or repairs tool-call/result pairs that would make a
// provider reject the replay. It returns a new slice and never mutates its
// input. The invariants it enforces, in order:
//
//   - every tool result answers a tool call on the immediately preceding
//     assistant message; orphaned and duplicate results are dropped
//   - every tool call on an assistant message gets exactly one tool result
//     directly after that message; missing results are synthesized so a
//     later user or assistant turn cannot sit between the call and result
//   - a tool call id is used by only one assistant message; a repeated id
//     (a persisted duplicate of an already-answered call) is dropped from
//     the later message, and a later message that repeats the previous
//     assistant turn verbatim is dropped entirely
//
// The duplicate-id case is a resume artifact: an assistant tool-call row can
// be persisted twice around its tool result, so the provider sees two
// tool_use blocks sharing one id with only one tool_result block. The
// Anthropic API then rejects the request with 400 "tool_use ids were found
// without tool_result blocks immediately after". Deduping by occurrence and
// pairing results per assistant message repairs both the Anthropic and
// OpenAI wire shapes at the agent boundary.
func repairOrphans(messages []types.Message) []types.Message {
	out := make([]types.Message, 0, len(messages))
	usedCallIDs := make(map[string]bool)
	var prevAssistant types.Message
	havePrevAssistant := false

	for i := 0; i < len(messages); {
		m := messages[i]
		if m.Role == "tool" {
			// A result at a position where no assistant message owns it:
			// an orphaned result (or one displaced from its caller).
			i++
			continue
		}
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			out = append(out, m)
			i++
			continue
		}

		// Drop tool calls already used by an earlier assistant message or
		// repeated within this one. The first occurrence keeps its pairing
		// with the result that answered it.
		calls := make([]types.ToolCall, 0, len(m.ToolCalls))
		for _, tc := range m.ToolCalls {
			if tc.ID != "" && (usedCallIDs[tc.ID] || hasToolCall(calls, tc.ID)) {
				continue
			}
			if tc.ID != "" {
				usedCallIDs[tc.ID] = true
			}
			calls = append(calls, tc)
		}
		assistant := m
		assistant.ToolCalls = calls

		// A message that carried only duplicate calls and repeats the
		// previous assistant turn verbatim adds nothing and would replay an
		// unanswered tool_use; drop it.
		if len(calls) == 0 && havePrevAssistant &&
			assistant.Content == prevAssistant.Content &&
			assistant.ReasoningContent == prevAssistant.ReasoningContent {
			i++
			continue
		}
		if len(calls) == 0 && assistant.Content == "" && assistant.ReasoningContent == "" {
			i++
			continue
		}

		out = append(out, assistant)
		prevAssistant = assistant
		havePrevAssistant = true

		// Consume the contiguous tool results that answer this assistant
		// message, dropping results that name no call here (orphans and
		// duplicate results).
		answered := make(map[string]bool)
		j := i + 1
		for j < len(messages) && messages[j].Role == "tool" {
			r := messages[j]
			if r.ToolCallID != "" && hasToolCall(calls, r.ToolCallID) && !answered[r.ToolCallID] {
				answered[r.ToolCallID] = true
				out = append(out, r)
			}
			j++
		}

		// Synthesize missing results directly after the assistant message
		// that owns the calls: providers require each tool result to
		// immediately follow its call, and the history may continue with
		// user/assistant messages after an interrupted turn.
		for _, tc := range calls {
			if !answered[tc.ID] {
				out = append(out, types.ToolResultMsg(tc.ID, tc.Function.Name, interruptedToolResult))
			}
		}
		i = j
	}

	return out
}

func hasToolCall(calls []types.ToolCall, id string) bool {
	for _, tc := range calls {
		if tc.ID == id {
			return true
		}
	}
	return false
}
