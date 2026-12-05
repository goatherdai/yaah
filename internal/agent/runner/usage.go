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

// toolSchemaRefPrefix marks a tool declaration in the trace: the middleware
// writes "yaah.tool.<name>.v1" for the call and "<...>.applied" for its
// capture. It mirrors the supervisor snapshot's constant of the same name
// (internal/agent/supervision/snapshot.go) so the two readers of one fact
// stream agree on what counts as a tool call; the copy is local because this
// package cannot import that one.
const toolSchemaRefPrefix = "yaah.tool."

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
	unpaired := 0
	for _, factID := range slice.FactIDs() {
		fact := slice.FactsByID[factID]
		env := fact.GetEnvelope()
		// Count only TOOL declarations. A declaration is not necessarily a
		// tool call: a turn boundary, a session-context record, or a
		// supervisor:inject steering note is also a declaration, and counting
		// one would inflate the header — a steered child with no calls of its
		// own would report "1 tool call, 1 with no result". The filter is the
		// same schema prefix the supervisor's snapshot uses to decide what a
		// tool call is (internal/agent/supervision/snapshot.go, which cannot be
		// shared because this package must not import that one).
		if env.Mode != kerneltrace.Declaration || !strings.HasPrefix(env.SchemaRef, toolSchemaRefPrefix) {
			continue
		}
		kind := fact.GetView().KindLabel
		seq++
		cap, paired := captureByParent[factID]
		if !paired {
			// The call declared itself when it started and no observation
			// followed: it is in flight, the run died before it returned, or the
			// capture append failed. Not a failure and not an empty result —
			// reporting either would send the reader hunting for something that
			// is not there (yaah-4nsi).
			unpaired++
			lines = append(lines, fmt.Sprintf("  T%d %s  no-result", seq, kind))
			continue
		}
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
	// The total counts every call the trace declares, and a non-zero no-result
	// share is stated beside it rather than folded into the total: a call that
	// never returned is the interesting row in a failed dispatch, so it must not
	// vanish from the count (yaah-4nsi).
	header := fmt.Sprintf("%d tool calls", seq)
	if unpaired > 0 {
		header = fmt.Sprintf("%d tool calls, %d with no result", seq, unpaired)
	}
	return header + ":\n" + strings.Join(lines, "\n")
}
