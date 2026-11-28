package agent

import (
	"context"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/types"
	"go.opentelemetry.io/otel/attribute"
)

// applyPruning returns the message slice to send to the provider, with
// soft-pruned tool results replaced by bounded excerpts. It is a no-op
// (returns the input slice unchanged) when no Pruner is attached or
// nothing has been pruned — the Pruner.Filter fast path returns the same
// backing array, so the common early-session case allocates nothing.
func (l *Loop) applyPruning(messages []types.Message) []types.Message {
	if l.CtxMgr.Pruner == nil {
		return messages
	}
	return l.CtxMgr.Pruner.Filter(messages)
}

// pruneHooks wires the SoftPruneMiddleware telemetry callbacks. The JSONL
// emit hook is always set (emitHook is nil-safe via HookDir). The OTel
// hook is set only when tracing is enabled, so the middleware skips span
// creation entirely when OtelEnabled is false.
func (l *Loop) pruneHooks() pipeline.PruneHooks {
	hooks := pipeline.PruneHooks{
		Emit: l.pruneEmit,
	}
	if l.Config.OtelEnabled {
		hooks.Otel = l.pruneOtel
	}
	return hooks
}

// pruneEmit translates a prune outcome into a best-effort JSONL hook event.
func (l *Loop) pruneEmit(s pipeline.PruneStats) {
	l.Hooks.Emit(HookEvent{
		Event:            events.ContextPrune,
		PruneReason:      s.Reason,
		PruneCandidates:  s.Candidates,
		PruneMarked:      s.Marked,
		PruneReclaimed:   s.ReclaimedTokens,
		PruneProtected:   s.ProtectedSkipped,
		PruneCommitted:   s.Committed,
		PruneTotalMarked: s.TotalMarked,

		PrunePayloadTokens: s.PayloadTokens,
		PrunePressureLimit: s.PressureLimit,
		PruneBelowPressure: s.BelowPressure,
	})
}

// pruneOtel records a single OTel span for a prune pass. Only wired when
// OtelEnabled is true (see pruneHooks).
//
// The pressure decision rides as extra attributes set before the span ends
// rather than as more positional parameters on observability.FinishPrune: the
// existing signature already carries seven positional values, and appending
// three adjacent ints to it would make a transposition bug easier to write
// than to spot.
func (l *Loop) pruneOtel(ctx context.Context, s pipeline.PruneStats) {
	_, span := observability.StartPrune(ctx, s.Reason)
	if span != nil {
		span.SetAttributes(
			attribute.Int("prune.payload_tokens", s.PayloadTokens),
			attribute.Int("prune.pressure_limit", s.PressureLimit),
			attribute.Bool("prune.below_pressure", s.BelowPressure),
		)
	}
	observability.FinishPrune(span, s.Reason, s.Candidates, s.Marked, s.ReclaimedTokens, s.ProtectedSkipped, s.TotalMarked, s.Committed)
}
