// subagent_trace_profile.go renders the sub-agent trace profile a failed
// dispatch's error is enriched with. Building it means reading the Goatherd
// trace store, so it lives in the composition root that opens the store
// (yaah-jft9 part 5b): cmd/yaah injects the reader through
// runner.DelegateToolOpts (and StandaloneOpts), and the runner package
// neither imports internal/tracestore nor opens a store of its own.

package yaah

import (
	"context"
	"fmt"
	"strings"

	kerneltrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/types"
)

// subagentTraceProfile reads the trace the failed sub-agent left under
// sessionID and renders its tool-call profile: one line per declared call
// with the outcome its capture recorded, and a truthful header. The store is
// the session's already-open store (nil when tracing is off, which answers an
// empty profile); its lifetime belongs to the composition root, so the read
// borrows it and never closes it.
//
// The read is deliberately cancel-free: this profile exists to enrich a
// failed sub-agent, and the failure it diagnoses is often the very
// cancellation that would abort the read.
func subagentTraceProfile(ctx context.Context, store *kerneltrace.SQLiteTraceStore, sessionID string) string {
	if store == nil {
		return ""
	}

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
		// tool call is (types.ToolSchemaRefPrefix, shared with that package so
		// the two readers of one fact stream cannot classify differently).
		if env.Mode != kerneltrace.Declaration || !strings.HasPrefix(env.SchemaRef, types.ToolSchemaRefPrefix) {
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
