package observability

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var meter = otel.Meter("yaah")

var (
	toolCalls    metric.Int64Counter
	toolErrors   metric.Int64Counter
	toolDuration metric.Int64Histogram

	llmCalls            metric.Int64Counter
	llmDuration         metric.Int64Histogram
	llmPromptTokens     metric.Int64Histogram
	llmCompletionTokens metric.Int64Histogram
	llmStreamTTFT       metric.Int64Histogram

	compactionCount         metric.Int64Counter
	compactionDuration      metric.Int64Histogram
	compactionSavingsTokens metric.Int64Histogram
	compactionSavingsPct    metric.Int64Histogram
	compactionBeforeTokens  metric.Int64Histogram
	compactionAfterTokens   metric.Int64Histogram

	agentTurns        metric.Int64Counter
	agentTurnDuration metric.Int64Histogram

	tuiQueueEvents  metric.Int64Counter
	tuiQueueDepth   metric.Int64Histogram
	tuiRefreshCount metric.Int64Counter
	tuiRefreshDur   metric.Int64Histogram
	tuiRefreshCad   metric.Int64Histogram

	memoryEmbedFailures metric.Int64Counter

	workflowRunsActive metric.Int64UpDownCounter

	tuiToolOrphans metric.Int64Counter
)

func initMetrics() {
	toolCalls, _ = meter.Int64Counter(
		"yaah.tool.calls",
		metric.WithDescription("Number of tool calls dispatched"),
	)
	toolErrors, _ = meter.Int64Counter(
		"yaah.tool.errors",
		metric.WithDescription("Number of tool calls that failed"),
	)
	toolDuration, _ = meter.Int64Histogram(
		"yaah.tool.duration_ms",
		metric.WithDescription("Tool execution duration in milliseconds"),
		metric.WithUnit("ms"),
	)

	llmCalls, _ = meter.Int64Counter(
		"yaah.llm.calls",
		metric.WithDescription("Number of LLM chat completions calls"),
	)
	llmDuration, _ = meter.Int64Histogram(
		"yaah.llm.duration_ms",
		metric.WithDescription("LLM call duration in milliseconds"),
		metric.WithUnit("ms"),
	)
	llmPromptTokens, _ = meter.Int64Histogram(
		"yaah.llm.prompt_tokens",
		metric.WithDescription("Prompt tokens per LLM call"),
	)
	llmCompletionTokens, _ = meter.Int64Histogram(
		"yaah.llm.completion_tokens",
		metric.WithDescription("Completion tokens per LLM call"),
	)
	llmStreamTTFT, _ = meter.Int64Histogram(
		"yaah.llm.stream_ttft_ms",
		metric.WithDescription("Time to first token in streaming LLM calls"),
		metric.WithUnit("ms"),
	)

	compactionCount, _ = meter.Int64Counter(
		"yaah.compaction.count",
		metric.WithDescription("Number of context compactions"),
	)
	compactionDuration, _ = meter.Int64Histogram(
		"yaah.compaction.duration_ms",
		metric.WithDescription("Compaction duration in milliseconds"),
		metric.WithUnit("ms"),
	)
	compactionSavingsTokens, _ = meter.Int64Histogram(
		"yaah.compaction.savings_tokens",
		metric.WithDescription("Tokens saved per compaction"),
	)
	compactionSavingsPct, _ = meter.Int64Histogram(
		"yaah.compaction.savings_pct",
		metric.WithDescription("Compaction savings as integer percentage (0-100)"),
	)
	compactionBeforeTokens, _ = meter.Int64Histogram(
		"yaah.compaction.before_tokens",
		metric.WithDescription("Estimated tokens before compaction"),
	)
	compactionAfterTokens, _ = meter.Int64Histogram(
		"yaah.compaction.after_tokens",
		metric.WithDescription("Estimated tokens after compaction"),
	)

	agentTurns, _ = meter.Int64Counter(
		"yaah.agent.turns",
		metric.WithDescription("Number of agent loop turns"),
	)
	agentTurnDuration, _ = meter.Int64Histogram(
		"yaah.agent.turn_duration_ms",
		metric.WithDescription("Agent turn duration in milliseconds"),
		metric.WithUnit("ms"),
	)

	tuiQueueEvents, _ = meter.Int64Counter(
		"yaah.tui.ui_queue.events",
		metric.WithDescription("TUI UI queue events by outcome and type"),
	)
	tuiQueueDepth, _ = meter.Int64Histogram(
		"yaah.tui.ui_queue.depth",
		metric.WithDescription("Sampled TUI UI queue depth"),
	)
	tuiRefreshCount, _ = meter.Int64Counter(
		"yaah.tui.refresh.count",
		metric.WithDescription("Number of TUI refresh renders"),
	)
	tuiRefreshDur, _ = meter.Int64Histogram(
		"yaah.tui.refresh.duration_ms",
		metric.WithDescription("TUI refresh duration in milliseconds"),
		metric.WithUnit("ms"),
	)
	tuiRefreshCad, _ = meter.Int64Histogram(
		"yaah.tui.refresh.cadence_ms",
		metric.WithDescription("Milliseconds since previous TUI refresh"),
		metric.WithUnit("ms"),
	)

	tuiToolOrphans, _ = meter.Int64Counter(
		"yaah.tui.tool_orphans",
		metric.WithDescription("Tool call lifecycle drift by orphan_kind: end events that met no block or a settled one, tool updates that could never be scheduled, and still-Running blocks sealed by the turn-end sweep"),
	)

	memoryEmbedFailures, _ = meter.Int64Counter(
		"yaah.memory.embed_failures",
		metric.WithDescription("Number of memory embedding operations that failed"),
	)

	workflowRunsActive, _ = meter.Int64UpDownCounter(
		"yaah.workflow.runs.active",
		metric.WithDescription("Number of workflow runs currently executing"),
	)
}

// RecordWorkflowRunActive adjusts the live workflow-run gauge. A process crash
// cannot decrement it, so dashboards should treat it as a live signal rather
// than an audit count.
func RecordWorkflowRunActive(ctx context.Context, delta int64) {
	if workflowRunsActive == nil || delta == 0 {
		return
	}
	workflowRunsActive.Add(ctx, delta)
}

// RecordToolCall records a tool execution outcome.
func RecordToolCall(ctx context.Context, toolName string, duration time.Duration, hasError bool) {
	if toolCalls == nil {
		return
	}
	attr := attribute.String("tool_name", toolName)
	ms := duration.Milliseconds()
	toolCalls.Add(ctx, 1, metric.WithAttributes(attr))
	toolDuration.Record(ctx, ms, metric.WithAttributes(attr))
	if hasError {
		toolErrors.Add(ctx, 1, metric.WithAttributes(attr))
	}
}

// RecordLLMCall records an LLM chat completions call.
func RecordLLMCall(ctx context.Context, duration time.Duration, promptTokens, completionTokens int) {
	if llmCalls == nil {
		return
	}
	llmCalls.Add(ctx, 1)
	llmDuration.Record(ctx, duration.Milliseconds())
	llmPromptTokens.Record(ctx, int64(promptTokens))
	llmCompletionTokens.Record(ctx, int64(completionTokens))
}

// RecordLLMStreamTTFT records the time-to-first-token for a streaming call.
func RecordLLMStreamTTFT(ctx context.Context, ttft time.Duration) {
	if llmStreamTTFT == nil {
		return
	}
	llmStreamTTFT.Record(ctx, ttft.Milliseconds())
}

// RecordCompaction records a context compaction outcome.
func RecordCompaction(ctx context.Context, reason string, duration time.Duration, beforeTokens, afterTokens int, savingsPct float64) {
	if compactionCount == nil {
		return
	}
	attr := attribute.String("compaction_reason", reason)
	compactionCount.Add(ctx, 1, metric.WithAttributes(attr))
	compactionDuration.Record(ctx, duration.Milliseconds(), metric.WithAttributes(attr))
	compactionSavingsTokens.Record(ctx, int64(beforeTokens-afterTokens), metric.WithAttributes(attr))
	compactionSavingsPct.Record(ctx, int64(savingsPct*100), metric.WithAttributes(attr))
	compactionBeforeTokens.Record(ctx, int64(beforeTokens), metric.WithAttributes(attr))
	compactionAfterTokens.Record(ctx, int64(afterTokens), metric.WithAttributes(attr))
}

// RecordAgentTurn records an agent loop turn.
func RecordAgentTurn(ctx context.Context, duration time.Duration) {
	if agentTurns == nil {
		return
	}
	agentTurns.Add(ctx, 1)
	agentTurnDuration.Record(ctx, duration.Milliseconds())
}

// RecordTUIQueueEvent records a queue event outcome and queue depth sample.
func RecordTUIQueueEvent(ctx context.Context, eventType, outcome string, depth int) {
	if tuiQueueEvents == nil {
		return
	}
	attrs := metric.WithAttributes(
		attribute.String("event_type", eventType),
		attribute.String("outcome", outcome),
	)
	tuiQueueEvents.Add(ctx, 1, attrs)
	if depth >= 0 {
		tuiQueueDepth.Record(ctx, int64(depth), attrs)
	}
}

// RecordTUIToolOrphan counts one tool-block orphan, classified by kind:
//
//   - "unmatched_end": an end event met no block at all. It is recorded against
//     its turn so a merely-late start can still create the block settled.
//   - "dropped_start": a tool start's UI update could never be scheduled, so
//     no block was ever created for that call.
//   - "dropped_end": a tool end's UI update could never be scheduled. The loss
//     is attributed here, where it was observed. Whichever seam reaches the
//     block seals it: the turn-end sweep if the block exists by then, otherwise
//     the start itself, which creates the block terminal from the record. The
//     record is stamped with its turn and survives that turn's sweep for exactly
//     this case, keyed or keyless alike.
//   - "duplicate_end": an end met a block that was already terminal.
//   - "late_end": an end healed a block the sweep had sealed as interrupted.
//   - "swept": a still-Running block sealed by the turn-end sweep. After the
//     drop accounting this means only that the end never arrived and no seam
//     observed the loss.
//   - "dropped_sweep": the turn-end reconciliation itself could never be
//     scheduled, so nothing swept this turn. Recorded because it is the only
//     seam that observes a missing turn boundary. The turn's ledger entries are
//     retired by the next sweep instead, and because attribution matches on the
//     turn generation a stale entry cannot be mistaken for a fresh loss.
func RecordTUIToolOrphan(ctx context.Context, kind string) {
	if tuiToolOrphans == nil {
		return
	}
	tuiToolOrphans.Add(ctx, 1, metric.WithAttributes(attribute.String("orphan_kind", kind)))
}

// RecordTUIRefresh records refresh count, duration, cadence, and queue depth.
func RecordTUIRefresh(ctx context.Context, duration time.Duration, cadence time.Duration, queueDepth int) {
	if tuiRefreshCount == nil {
		return
	}
	tuiRefreshCount.Add(ctx, 1)
	tuiRefreshDur.Record(ctx, duration.Milliseconds())
	if cadence > 0 {
		tuiRefreshCad.Record(ctx, cadence.Milliseconds())
	}
	if queueDepth >= 0 {
		tuiQueueDepth.Record(ctx, int64(queueDepth), metric.WithAttributes(attribute.String("event_type", "refresh"), attribute.String("outcome", "sample")))
	}
}

// RecordMemoryEmbedFailure records one failed memory embedding
// operation. op names the swallow point: "embed_memory",
// "embed_message", "search_memory_vector", "search_messages_vector",
// or "reconcile_embeddings".
func RecordMemoryEmbedFailure(ctx context.Context, op string) {
	if memoryEmbedFailures == nil {
		return
	}
	memoryEmbedFailures.Add(ctx, 1, metric.WithAttributes(attribute.String("op", op)))
}
