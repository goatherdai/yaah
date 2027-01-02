package runner

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/types"
)

// subAgentUsageReporter turns a sub-agent loop's cumulative usage snapshots
// into additive deltas for the parent's usage observer. The loop's OnUsage
// fires after every model call with its running total, so reporting the
// difference from the previous snapshot lets a parent session attribute and
// display spend while the dispatch is still running instead of waiting for
// the run to finish.
type subAgentUsageReporter struct {
	usage    *types.Usage
	observer func(types.Usage)
	mu       sync.Mutex
	reported types.Usage
}

func newSubAgentUsageReporter(usage *types.Usage, observer func(types.Usage)) *subAgentUsageReporter {
	return &subAgentUsageReporter{usage: usage, observer: observer}
}

// observe reports the delta between running and the last snapshot it saw.
func (r *subAgentUsageReporter) observe(running types.Usage) {
	r.report(running)
}

// flush reports any usage the final total holds beyond the last observed
// snapshot.
func (r *subAgentUsageReporter) flush(total types.Usage) {
	r.report(total)
}

func (r *subAgentUsageReporter) report(snapshot types.Usage) {
	r.mu.Lock()
	delta := snapshot.Subtract(r.reported)
	r.reported = snapshot
	r.mu.Unlock()
	if !reportableUsageDelta(delta) {
		return
	}
	if r.usage != nil {
		r.usage.Accumulate(delta)
	}
	if r.observer != nil {
		r.observer(delta)
	}
}

// reportableUsageDelta reports whether delta carries any token worth
// attributing. A zero snapshot must never reach the parent as a delta.
func reportableUsageDelta(delta types.Usage) bool {
	if delta.PromptTokens > 0 || delta.CompletionTokens > 0 || delta.TotalTokens > 0 ||
		delta.CachedPromptTokens > 0 || delta.CacheInclusivePromptTokens > 0 {
		return true
	}
	if d := delta.CompletionTokensDetails; d != nil {
		return d.ReasoningTokens != 0 || d.AudioTokens != 0 ||
			d.AcceptedPredictionTokens != 0 || d.RejectedPredictionTokens != 0
	}
	return false
}

// recordSubAgentUsage persists the child's cumulative usage as a trace fact.
// The orchestrator's session totals fold child usage in, so state.db exposes
// only the aggregate sub-agent share. This fact keeps the per-dispatch and
// per-role split available to benchmark metrics and trace readers.
func recordSubAgentUsage(ctx context.Context, store pipeline.TraceSink, sessionID, parentSession, role, model, lane string, gen uint64, usage types.Usage) {
	if pipeline.SinkIsNil(store) || sessionID == "" {
		return
	}
	payload := map[string]any{
		"role":                 role,
		"model":                model,
		"lane":                 lane,
		"parent_session":       parentSession,
		"prompt_tokens":        usage.PromptTokens,
		"completion_tokens":    usage.CompletionTokens,
		"total_tokens":         usage.TotalTokens,
		"cached_prompt_tokens": usage.CacheTokens(),
	}
	_, err := store.Append(ctx, kerneltrace.TrustedAppendContext, kerneltrace.AppendBatch{
		// The append intent must be distinct per generation: the kernel
		// rejects a reused intent with changed content and silently
		// replays the first receipt for identical content, so a redirect
		// successor's usage would never persist (review finding 6). The
		// trace owner stays the session — only the intent key is per-run.
		AppendIntentID: fmt.Sprintf("%s:usage:g%d", sessionID, gen),
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID: sessionID,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.subagent.usage.v1",
				KindLabel: "subagent:usage",
				Payload:   payload,
			}},
		}},
	})
	if err != nil {
		slog.Debug("subagent usage trace failed", "session", sessionID, "err", err)
	}
}
