package runner

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/tracestore"
	"github.com/goatherdai/yaah/internal/types"
)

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

func subagentTraceProfile(ctx context.Context, traceCfg tracestore.Config, sessionID string) string {
	// Do not open the store unless it already exists: creating the SQLite
	// file speculatively would conjure an empty store at the default path
	// as a side effect of a failed dispatch. A server backend has no file
	// to conjure, so the existence probe is SQLite-only.
	if traceCfg.IsSQLite() {
		if _, err := os.Stat(traceCfg.DSN); err != nil {
			return ""
		}
	}
	store, err := tracestore.Open(traceCfg)
	if err != nil {
		return ""
	}
	// The whole read is deliberately cancel-free, not just the Close: this
	// profile exists to enrich a failed sub-agent, and the failure it
	// diagnoses is often the very cancellation that would abort the read.
	defer store.Close(context.WithoutCancel(ctx))

	slice, err := store.ReadOwnerPrefix(context.WithoutCancel(ctx), kerneltrace.TrustedReadContext, sessionID, 99999, kerneltrace.ModeBoth)
	if err != nil || len(slice.FactIDs()) == 0 {
		return ""
	}

	captureByParent := make(map[string]struct {
		success   bool
		cancelled bool
		errMsg    string
	})
	for _, factID := range slice.FactIDs() {
		fact := slice.FactsByID[factID]
		if fact.GetEnvelope().Mode != kerneltrace.Capture {
			continue
		}
		causedBy := fact.GetEnvelope().CausedByIDs
		if len(causedBy) == 0 {
			continue
		}
		parentID := causedBy[0]
		if _, exists := captureByParent[parentID]; exists {
			continue
		}
		rec, ok := fact.(kerneltrace.Record)
		if !ok {
			continue
		}
		success, _ := rec.Body.Payload["success"].(bool)
		// A cancelled call has no success field and carries its explanation
		// as error text; reading only those two would report it as a failure
		// (yaah-77f1.3).
		cancelled := false
		if outcome, known := pipeline.CaptureOutcome(rec.Body.Payload); known && outcome == types.ToolOutcomeCancelled {
			cancelled = true
		}
		errMsg := ""
		if e, ok2 := rec.Body.Payload["error"].(string); ok2 {
			errMsg = e
		}
		captureByParent[parentID] = struct {
			success   bool
			cancelled bool
			errMsg    string
		}{success, cancelled, errMsg}
	}

	var lines []string
	seq := 0
	for _, factID := range slice.FactIDs() {
		fact := slice.FactsByID[factID]
		if fact.GetEnvelope().Mode != kerneltrace.Declaration {
			continue
		}
		kind := fact.GetView().KindLabel
		if kind == "turn:created" || kind == "turn:started" || kind == "turn:completed" || kind == "turn:failed" {
			continue
		}
		seq++
		cap := captureByParent[factID]
		status := "ok"
		switch {
		case cap.cancelled:
			status = "cancelled"
		case cap.errMsg != "":
			status = "error: " + cap.errMsg
		}
		lines = append(lines, fmt.Sprintf("  T%d %s  %s", seq, kind, status))
	}

	if len(lines) == 0 {
		return ""
	}
	return fmt.Sprintf("%d tool calls:\n%s", seq, strings.Join(lines, "\n"))
}
