// restore.go holds the persisted-row → conversation-message projection that
// resume and the display-only compaction archive share.

package engine

import (
	"encoding/json"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/types"
)

// RestoreMessages maps persisted rows back into conversation messages for a
// resume, applying the assistant-content cap on the way in.
//
// A row written before the creation-time cap existed can be any size (the
// 2.78 MB repetition loop that motivated the cap is one of them), and a
// restored transcript IS the next prompt: replaying an unbounded row re-poisons
// every turn for the rest of the session's life, and every later resume.
func RestoreMessages(rows []memory.Message) []types.Message {
	out := make([]types.Message, 0, len(rows))
	for _, m := range rows {
		msg := RestoreMessage(m)
		if msg.Role == "assistant" {
			msg = agent.CapAssistantContent(msg)
		}
		out = append(out, msg)
	}
	return out
}

// RestoreMessage maps a persisted message row back into a conversation
// message. Every field the provider needs on replay must be carried: the
// reasoning signature in particular, because a thinking block is only
// re-emitted when both its content and its signature are present.
func RestoreMessage(m memory.Message) types.Message {
	msg := types.Message{
		Role:               m.Role,
		Content:            m.Content,
		ReasoningContent:   m.ReasoningContent,
		ReasoningSignature: m.ReasoningSignature,
		Name:               m.ToolName,
		ToolCallID:         m.ToolCallID,
		// Tool result outcome and timing, so a resumed transcript settles a
		// block from the persisted status instead of guessing from the result
		// text (yaah-77f1). An unrecognized outcome parses as unknown, and
		// zero milliseconds means unmeasured — both fall back to the legacy
		// rule, exactly as a pre-outcome row did.
		Outcome:  types.ParseToolOutcome(m.Outcome),
		Duration: time.Duration(m.DurationMs) * time.Millisecond,
	}
	if m.ToolCalls != "" {
		json.Unmarshal([]byte(m.ToolCalls), &msg.ToolCalls)
	}
	// The persisted multimodal members of a user row (review round 1):
	// restoring only the Content text would replay the [image: …] /
	// [audio: …] placeholders to the provider while the payloads stayed
	// in the DB. A decode failure degrades to the text-only row — the
	// transcript projection is still intact — rather than failing the
	// whole resume.
	if m.Parts != "" {
		_ = json.Unmarshal([]byte(m.Parts), &msg.Parts)
	}
	// The persister writes a synthetic "[tool:name] {args}" content for an
	// assistant row that carried only tool calls (persist.go:newMessage).
	// The model never produced that text — a live run keeps Content empty
	// on those rows — so feeding it back as assistant prose on resume
	// primes the model to emit tool calls as text instead of structured
	// tool_calls. ACP then has no ToolStartEvent to render as a tool card
	// and the turn ends with the raw carrier as the answer. Match the exact
	// rendered carrier, not just its prefix: real assistant text alongside
	// a tool call may also begin with "[tool:".
	if len(msg.ToolCalls) > 0 && msg.Content == agentctx.SyntheticToolCarrier(msg.ToolCalls) {
		msg.Content = ""
	}
	return msg
}
