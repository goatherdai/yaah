package agent

import (
	"context"
	"log/slog"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/types"
)

// EstimatedTokens returns the estimated token count for all messages
// in the Loop's conversation history (l.State.Messages). This is the
// canonical estimate used by lifecycle events and control messages.
// Compacted methods should use cm.estimatedTokens() which reads the
// ContextManager's Messages snapshot.
func (l *Loop) EstimatedTokens() int {
	total := 0
	for _, m := range l.State.Messages {
		total += agentctx.MessageTokens(m)
	}
	return total
}

// prepareRequestMessages builds the ephemeral message slice sent to the
// provider for a single turn. It chains the request-time transformations that
// must NOT mutate the stored conversation history (l.State.Messages):
//
//  1. repairOrphans — drop orphaned tool results, synthesize results for
//     interrupted tool calls (allocates a fresh slice).
//  2. applyPruning  — replace soft-pruned tool results with bounded excerpts (Tier-0 context reclaim).
//
// ReasoningContent is NOT stripped: thinking-mode providers (e.g. DeepSeek)
// require it to be passed back in every assistant message. Stripping it
// triggers a 400: "The reasoning_content in the thinking mode must be passed
// back to the API."
//
// Because repairOrphans always returns a new slice, the stored history is never
// mutated by any of these passes.
func (l *Loop) prepareRequestMessages(messages []types.Message) []types.Message {
	out := l.applyPruning(repairOrphans(messages))

	// Guard: verify no reasoning-carrying assistant messages were lost.
	// The compaction/trim pipeline must either preserve every reasoning
	// message or fold its content into a system message summary.
	if src := agentctx.CountReasoningMessages(messages); agentctx.CountReasoningMessages(out) < src {
		slog.Error("reasoning_content lost — compaction or trim pipeline may have dropped reasoning-carrying messages",
			"source_count", agentctx.CountReasoningMessages(messages),
			"output_count", agentctx.CountReasoningMessages(out),
		)
	}

	return out
}

// StripAllReasoning permanently removes ReasoningContent from every assistant
// message in l.State.Messages. Called when a thinking-mode provider returns the
// "reasoning_content must be passed back" 400 error — the session is no longer
// in a valid thinking state and must continue without reasoning.
func (l *Loop) StripAllReasoning() {
	for i := range l.State.Messages {
		if l.State.Messages[i].Role == "assistant" {
			l.State.Messages[i].ReasoningContent = ""
		}
	}
}

// compactContext checks if the estimated token count exceeds the given
// fraction of ContextWindow. If threshold is 0, defaults to 0.25 (25%).
// If over budget, it uses the LLM to summarize old messages into a
// structured summary, preserving the system message and recent turns.
// Falls back to simple trimming if the LLM call fails or returns empty.
//
// Preflight: when LastPromptTokens is 0 (first call), uses preflightTokens
// with the configurable EstimateFactor (default 1.3) to estimate tokens.
// Cache subtraction: when LastCachedPromptTokens > 0, it is subtracted from
// LastPromptTokens so heavily-cached conversations don't over-trigger
// compaction (cached tokens are effectively free at the provider).
func (l *Loop) compactContext(ctx context.Context, threshold float64) {
	l.ctxMgr().compactContext(ctx, threshold)
}

// CompactionResult reports what a manual compaction pass produced: the
// summary (empty when every summarizer attempt failed and the pass fell
// back to trimming) and which path produced it. IneffectiveNote carries
// the pass's own note — why summarization failed, or the anti-thrash
// cooldown — when it produced one; with an empty summary the note IS the
// honest done-line (CompactionDoneEvent.HonestDoneLine's rule), not a
// suffix to re-append. Callers render it in the conversation stream
// (yaah-v378.5).
type CompactionResult struct {
	Summary         string
	Method          string // "single", "chunked", or "trim"
	IneffectiveNote string
}

// ForceCompact runs a single compaction pass on the loop's current messages,
// bypassing cooldowns and threshold guards so the user's explicit :compact
// command always runs. It binds a view-less per-run state first (without
// creating a broker or forwarder goroutine) and flushes the persister on
// completion.
//
// ForceCompact must NOT be called concurrently with Run on the same Loop.
// It binds a view-less run state so no broker/forwarder goroutine is created —
// callers must use a loop that is not running.
//
// The threshold parameter is forwarded to compactContext; pass 0 for the
// default 25% threshold. Cooldowns and ineffective-compaction counters are
// cleared before compaction so the guard at the top of compactContext does
// not skip the pass.
func (l *Loop) ForceCompact(ctx context.Context, threshold float64) CompactionResult {
	// Bind a view-less per-run state: we never call Run(), so no broker or
	// forwarder goroutine is created (teardown would never close them and that
	// would leak). The collaborators were eagerly assembled by the constructor,
	// so nothing is repaired here.
	_ = l.newRunStateWithView(nil)

	// Clear cooldown and ineffective-compaction state so the explicit
	// user request is not skipped by guards designed for automatic
	// in-loop compaction.
	cm := l.ctxMgr()
	cm.State.IneffectiveCompactions = 0
	if cm.SessionID != "" && cm.DB != nil {
		if err := cm.DB.SetCompactionCooldown(cm.SessionID, 0, 0); err != nil {
			slog.Warn("ForceCompact: failed to clear compaction cooldown", "error", err)
		}
	}

	// Force the token estimate high enough to bypass the threshold gate.
	// compactContext checks effectiveTokens >= ContextWindow * threshold;
	// setting LastPromptTokens to ContextWindow guarantees the gate fires.
	// Save and restore so subsequent automatic checks see the real estimate.
	savedLastPromptTokens := cm.State.LastPromptTokens
	cm.State.LastPromptTokens = cm.ContextWindow

	l.compactContext(ctx, threshold)

	// Restore the real token estimate so the next automatic compaction
	// check doesn't see an inflated value and compact without cause.
	cm.State.LastPromptTokens = savedLastPromptTokens

	// Flush any debounced writes from the persister so they are not lost.
	if l.Persister != nil {
		l.Persister.Flush()
	}

	return CompactionResult{
		Summary:         cm.State.LastCompactionSummary,
		Method:          cm.State.LastCompactionMethod,
		IneffectiveNote: cm.State.LastCompactionNote,
	}
}

// trimContext removes old messages when the estimated token count exceeds
// 80% of ContextWindow. Preserves the system message and recent exchanges.
// Reasoning-carrying assistant messages are protected via ProtectReasoningTurns.
// This is a fallback when LLM-powered compaction is unavailable.
func (l *Loop) trimContext() {
	l.ctxMgr().trimContext()
}
