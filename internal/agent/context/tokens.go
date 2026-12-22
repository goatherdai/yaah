// Package context provides pure helper functions for agent context-window
// management: token estimation, payload sizing, turn splitting, pruning,
// chunked compaction, and tool-result truncation. It is a leaf package —
// it must not import internal/agent.
package context

import (
	"fmt"
	"math"
	"strings"

	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/types"
)

// DefaultEstimateFactor is the default multiplier applied to char/4 token
// estimates to compensate for provider tokenizer undercounting (especially
// for code and JSON).
const DefaultEstimateFactor = 1.3

// DefaultRawCompactionThreshold is the fraction of ContextWindow at which
// compaction fires based on raw (non-cache-adjusted) prompt tokens. It guards
// against latency degradation in heavily-cached conversations where the
// effective-token trigger never fires. 0.25 fires earlier than hermes's 50%
// threshold.
const DefaultRawCompactionThreshold = 0.25

// MaxPayloadBytes is the serialized request size above which the payload-size
// guard forces compaction regardless of token estimates. Token heuristics
// (chars/4) can undercount code and JSON by 2-4x, so a byte-level check catches
// oversized payloads the token trigger misses. ~1.25MB matches kilocode's
// prompt.ts payload-limit prune threshold.
const MaxPayloadBytes = 1_250_000

// Token-budget clamp for the preserved tail after compaction. The budget is
// 25% of the context window, clamped to [MinPreserveTokens, MaxPreserveTokens]
// so huge windows don't over-preserve and small windows keep a usable floor.
const (
	MinPreserveTokens = 2000
	MaxPreserveTokens = 8000
)

// PruneMessageMaxLen is the threshold above which old messages are pruned
// before being sent to the LLM summarizer during compaction.
const PruneMessageMaxLen = 2000

// MinContextFloor is the minimum trigger threshold for compaction, preventing
// over-aggressive compaction on small-window models.
const MinContextFloor = 64000

// SummaryTemplate returns the structured Markdown prompt sent to the compact
// provider. It is loaded from the embedded prompts package.
func SummaryTemplate() string { return prompts.SummaryTemplate() }

// MessageTokens estimates the token count of a single message using chars/4
// for content, reasoning content, plus tool-call arguments. Applies a 10-token
// floor for role/metadata. ReasoningContent is counted because it is serialized
// in every provider request and contributes to the real prompt size; omitting it
// causes token estimates (and therefore compaction triggers) to undercount.
func MessageTokens(m types.Message) int {
	tokens := len(m.Content)/4 + len(m.ReasoningContent)/4
	for _, tc := range m.ToolCalls {
		tokens += len(tc.Function.Arguments)/4 + len(tc.Function.Name)/4
	}
	if tokens < 10 {
		tokens = 10
	}
	return tokens
}

// PreflightTokens estimates the token count for a request payload (messages +
// tools) with a configurable multiplier to compensate for provider tokenizer
// undercounting (especially for code and JSON). The factor parameter defaults
// to 1.3 (DefaultEstimateFactor) and is configurable via EstimateFactor on the
// Loop. Ported from kilocode overflow.ts:8,71.
func PreflightTokens(messages []types.Message, tools []types.ToolDef, factor float64) int {
	total := 0
	for _, m := range messages {
		total += MessageTokens(m)
	}
	for _, t := range tools {
		total += len(t.Function.Description)/4 + len(t.Function.Parameters)/4 + 10
	}
	if factor <= 0 {
		factor = DefaultEstimateFactor
	}
	return int(math.Ceil(float64(total) * factor))
}

// EstimatePayloadBytes estimates the serialized size of a chat request payload
// (messages plus tool definitions) in bytes. It backs the payload-size guard: a
// byte-level check catches oversized requests that the chars/4 token heuristic
// misses, since that heuristic systematically undercounts code and JSON.
func EstimatePayloadBytes(messages []types.Message, tools []types.ToolDef) int {
	total := 0
	for _, m := range messages {
		total += len(m.Content) + len(m.ReasoningContent)
		for _, tc := range m.ToolCalls {
			total += len(tc.Function.Arguments) + len(tc.Function.Name) + len(tc.ID)
		}
	}
	for _, t := range tools {
		total += len(t.Function.Description) + len(t.Function.Parameters) + len(t.Function.Name)
	}
	return total
}

// internalUserPrefixes lists the content prefixes of user-role messages
// that carry agent-internal guidance (steering, loop detection,
// supervision, conflict reports, background dispatch) rather than text
// the operator typed. IsInternalUserContent is the canonical predicate for
// views that replay a transcript; internal/memory's titleSkipPrefixes is
// the separate (title-oriented) registry — keep the two in sync when a new
// synthetic prefix is introduced.
var internalUserPrefixes = []string{"[STEER] ", "SUPERVISOR: ", "CONFLICT: ", "[BACKGROUND"}

// IsInternalUserContent reports whether content is an agent-internal
// user-role row rather than text the operator typed. Transcript consumers
// (ACP session/load replay, TUI resume) use it to skip rows that never
// reached the client during a live run.
func IsInternalUserContent(content string) bool {
	for _, prefix := range internalUserPrefixes {
		if strings.HasPrefix(content, prefix) {
			return true
		}
	}
	return false
}

// syntheticToolCarrierPrefix is the content the persister writes for an
// assistant row that carried only tool calls (internal/agent/persist.go).
const syntheticToolCarrierPrefix = "[tool:"

// IsSyntheticToolCarrier reports whether content has the placeholder
// prefix. Callers MUST also check that the row carries tool calls: the
// persister only writes the placeholder in that case, and assistant text
// that merely starts with "[tool:" is a real reply, not an internal row.
func IsSyntheticToolCarrier(content string) bool {
	return strings.HasPrefix(content, syntheticToolCarrierPrefix)
}

// SyntheticToolCarrier renders the exact placeholder content the persister
// writes for an assistant message that carried only tool calls. Writers and
// readers must share this renderer: the prefix predicate alone cannot tell a
// generated placeholder from genuine assistant text beginning with "[tool:".
func SyntheticToolCarrier(calls []types.ToolCall) string {
	parts := make([]string, 0, len(calls))
	for _, tc := range calls {
		parts = append(parts, fmt.Sprintf("[tool:%s] %s", tc.Function.Name, tc.Function.Arguments))
	}
	return strings.Join(parts, "\n")
}

// ActiveTaskCarrierPrefix is the marker compaction prefixes onto the
// system-role carrier that re-injects the operator's task after the original
// user prompt was summarized away. Kept as one constant so the writer and
// the duplicate check agree on the exact spelling.
const ActiveTaskCarrierPrefix = "Active task (preserve verbatim):\n"

// ActiveTaskCarrier renders the preserved-task carrier.
func ActiveTaskCarrier(task string) string {
	return ActiveTaskCarrierPrefix + task
}

// ActiveTaskPrompt returns the most recent user message that is genuinely
// the operator's task, with the synthetic traffic removed. When the task was
// already carried forward by a prior rollover (a system-role
// ActiveTaskCarrier), its original text is returned too: a second rollover
// whose kept tail has no user-role rows must still preserve the task instead
// of losing it.
// Compaction re-injects it as the preserved instruction — yaah-l12q: a
// re-inject that captured the latest [STEER] churn notice instead of the
// task let the live orch-compact run finish its whole analysis and never
// write the report.
func ActiveTaskPrompt(msgs []types.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role == "system" {
			if task, ok := strings.CutPrefix(m.Content, ActiveTaskCarrierPrefix); ok && task != "" {
				return task
			}
			continue
		}
		if m.Role != "user" || m.Content == "" {
			continue
		}
		if IsInternalUserContent(m.Content) {
			continue
		}
		return m.Content
	}
	return ""
}

// CountReasoningMessages counts assistant messages carrying
// reasoning_content. The result is an exact count, not a turn count.
func CountReasoningMessages(msgs []types.Message) int {
	n := 0
	for _, m := range msgs {
		if m.Role == "assistant" && m.ReasoningContent != "" {
			n++
		}
	}
	return n
}
