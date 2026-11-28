package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync/atomic"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	goatherd "github.com/goatherdai/goatherd-runtime"
	"github.com/goatherdai/yaah/internal/types"
)

// GoatherdTraceMiddleware records every tool call as a declaration (intent)
// and capture (observation) in a Goatherd trace store.
type GoatherdTraceMiddleware struct {
	store           TraceSink
	bus             *kerneltrace.EffectBus
	scopeManager    *goatherd.ScopeManager
	sessionID       string
	ordinal         int
	lastFactIDs     []string
	turnRootFactIDs []string

	// turnID is the stable per-interaction ID set by the agent loop via
	// SetTurnContext; stamped into turn-lifecycle fact payloads so facts
	// join to OTel spans and persisted messages of the same interaction.
	turnID string

	// ownsStore controls whether Close closes the backing store.
	// Middleware built on the session-shared store (sub-agent pipelines)
	// must not close it — the store outlives any single sub-agent loop.
	ownsStore bool

	// retainedContext, when set, is stamped onto every fact group this
	// middleware appends. Sub-agents carry the dispatch's substrate,
	// containment, and role tool belt; the orchestrator leaves it nil.
	retainedContext *kerneltrace.RetainedContext

	// sessionContextRecorded makes the session-context fact a once-per-
	// middleware record even though the loop calls RecordSessionContext
	// every turn (the system prompt and tool belt can change after a
	// compaction or a role switch, but the start-of-session context is the
	// baseline the transcript rebuilds from).
	sessionContextRecorded bool
}

var nextOrdinal atomic.Int64

// NewGoatherdTraceMiddleware creates a trace middleware that owns the
// given store — Close will close it.
func NewGoatherdTraceMiddleware(store TraceSink, sessionID string) *GoatherdTraceMiddleware {
	return &GoatherdTraceMiddleware{
		store:     store,
		sessionID: sessionID,
		ordinal:   int(nextOrdinal.Add(1 << 20)),
		ownsStore: true,
	}
}

func (m *GoatherdTraceMiddleware) Name() string { return "goatherd_trace" }

// append is the single write path. It stamps the retained context (when set)
// on every group, so authority provenance rides the fact envelope instead of a
// mutable session column.
func (m *GoatherdTraceMiddleware) append(ctx context.Context, batch kerneltrace.AppendBatch) (kerneltrace.AppendReceipt, error) {
	if m.retainedContext != nil {
		for i := range batch.Groups {
			batch.Groups[i].RetainedContext = m.retainedContext
		}
	}
	return m.store.Append(ctx, kerneltrace.TrustedAppendContext, batch)
}

func (m *GoatherdTraceMiddleware) PrepareStep(ctx context.Context, step *Step) (*Step, error) {
	return step, nil
}

func (m *GoatherdTraceMiddleware) PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error) {
	return step, nil
}

// CaptureOutcome reads a trace capture payload's structured result. known is
// false when the payload carries no outcome at all — a capture written before
// outcomes were recorded — so a reader keeps its legacy success/error rule for
// exactly that case. A payload must never be read as "failed" merely because
// it has no success field: a cancelled call has neither (yaah-77f1.3).
func CaptureOutcome(payload map[string]any) (types.ToolOutcome, bool) {
	s, ok := payload["outcome"].(string)
	if !ok {
		return types.ToolOutcomeUnknown, false
	}
	return types.ParseToolOutcome(s), true
}

func (m *GoatherdTraceMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	if m.store == nil || m.sessionID == "" {
		return step, nil
	}

	for _, r := range results {
		m.ordinal++

		intentID := fmt.Sprintf("%s:tool:%d", m.sessionID, m.ordinal)
		schemaRef := types.ToolSchemaRef(r.Name)

		// Wrap args as RawMessage only if valid JSON; otherwise store as string.
		var argsJSON json.RawMessage
		if json.Valid([]byte(r.Args)) {
			argsJSON = json.RawMessage(r.Args)
		} else {
			argsJSON, _ = json.Marshal(r.Args)
		}

		payload := map[string]any{
			"tool": r.Name,
			"args": argsJSON,
		}
		if r.CallID != "" {
			payload["call_id"] = r.CallID
		}
		// Tool-observed supervision facts ride the declaration so the
		// advisory rules see what the tool saw (e.g. whether the write
		// target already existed) instead of re-deriving it — the
		// middleware has no workspace of its own.
		for k, v := range r.Meta {
			// Reserved keys stay middleware-owned: the rules match on
			// them, so a tool observation must not overwrite the
			// envelope fields (or "cmd", set below for shells).
			switch k {
			case "tool", "args", "cmd", "call_id":
				continue
			}
			payload[k] = v
		}
		// The kernel's supervision rules read the shell command from
		// the declaration payload's "cmd" (goatherd-adoption plan B1:
		// the advisory destructive rule matches patterns in it). yaah's
		// tool schemas call the field "command", and the shell tool is
		// bash on POSIX but powershell on Windows; copy it across for
		// both so rule events and trace facts stay one shape on every
		// platform the rules evaluate.
		if r.Name == "bash" || r.Name == "powershell" {
			var args struct {
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(r.Args), &args) == nil && args.Command != "" {
				payload["cmd"] = args.Command
			}
		}

		receipt, err := m.append(ctx, kerneltrace.AppendBatch{
			AppendIntentID: intentID,
			Groups: []kerneltrace.AppendGroup{{
				TraceOwnerID:  m.sessionID,
				CausalParents: m.lastFactIDs,
				FactDrafts: []kerneltrace.RecordDraft{{
					Mode:      kerneltrace.Declaration,
					SchemaRef: schemaRef,
					KindLabel: r.Name,
					Payload:   payload,
				}},
			}},
		})
		if err != nil {
			slog.Debug("goatherd_trace: declaration failed", "err", err)
			continue
		}

		capturePayload := map[string]any{
			"tool":     r.Name,
			"duration": r.Duration.String(),
		}
		if r.Outcome.Known() {
			capturePayload["outcome"] = string(r.Outcome)
		}
		// success is true-or-absent, never false, for a call that never
		// ran: a cancelled result is not a failure, and the supervision
		// error-rate advisory keys on exactly this field (yaah-77f1.3).
		if r.Outcome != types.ToolOutcomeCancelled {
			capturePayload["success"] = r.Error == nil
		}
		if r.CallID != "" {
			capturePayload["tool_call_id"] = r.CallID
		}
		if r.Error != nil {
			capturePayload["error"] = r.Error.Error()
		}
		for k, v := range traceToolOutput(r.Result) {
			capturePayload[k] = v
		}

		captureIntentID := fmt.Sprintf("%s:result:%d", m.sessionID, m.ordinal)
		captureReceipt, err := m.append(ctx, kerneltrace.AppendBatch{
			AppendIntentID: captureIntentID,
			Groups: []kerneltrace.AppendGroup{{
				TraceOwnerID:  m.sessionID,
				CausalParents: receipt.FactIDs,
				FactDrafts: []kerneltrace.RecordDraft{{
					Mode:      kerneltrace.Capture,
					SchemaRef: schemaRef + ".applied",
					KindLabel: r.Name + ":result",
					Payload:   capturePayload,
				}},
			}},
		})
		if err != nil {
			slog.Debug("goatherd_trace: capture failed", "err", err)
		}

		m.lastFactIDs = captureReceipt.FactIDs
	}

	return step, nil
}

// SetTurnContext records the stable per-interaction turn ID (generated by
// the agent loop) so every turn-lifecycle fact payload carries it. This
// makes Goatherd facts joinable to the OTel spans and messages rows of the
// same interaction. Safe to call before each Run.
func (m *GoatherdTraceMiddleware) SetTurnContext(turnID string) {
	m.turnID = turnID
}

// turnPayload returns the common turn-lifecycle payload fields including
// the cross-link IDs (session_id is the trace owner, which equals the
// session ID for main agents and the synthetic sub-ID for sub-agents).
func (m *GoatherdTraceMiddleware) turnPayload(turnNumber int) map[string]any {
	payload := map[string]any{
		"turn":       turnNumber,
		"session_id": m.sessionID,
	}
	if m.turnID != "" {
		payload["turn_id"] = m.turnID
	}
	return payload
}

// StartTurn records an execution-lifecycle declaration+capture pair marking
// the start of a turn. Returns the ordinal of the created record.
func (m *GoatherdTraceMiddleware) StartTurn(ctx context.Context, turnNumber int, model string, prompt string) {
	if m.store == nil || m.sessionID == "" {
		return
	}
	// Turn records are audit facts: they must land even when the caller's
	// context is already cancelled (FailTurn is reached precisely on the
	// cancelled path), so the store writes run cancel-free.
	ctx = context.WithoutCancel(ctx)
	m.ordinal++

	intentID := fmt.Sprintf("%s:turn:%d", m.sessionID, m.ordinal)
	payload := m.turnPayload(turnNumber)
	payload["model"] = model
	if prompt != "" {
		text, truncated := capTraceText(prompt)
		payload["prompt"] = text
		payload["prompt_bytes"] = len(prompt)
		if truncated {
			payload["prompt_truncated"] = true
		}
	}

	receipt, err := m.append(ctx, kerneltrace.AppendBatch{
		AppendIntentID: intentID,
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  m.sessionID,
			CausalParents: m.lastFactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: "yaah.execution.created.v1",
				KindLabel: "turn:created",
				Payload:   payload,
			}},
		}},
	})
	if err != nil {
		slog.Debug("goatherd_trace: turn start failed", "err", err)
		return
	}

	m.turnRootFactIDs = receipt.FactIDs

	startPayload := m.turnPayload(turnNumber)
	startPayload["model"] = model
	captureIntentID := fmt.Sprintf("%s:turn_start:%d", m.sessionID, m.ordinal)
	captureReceipt, err := m.append(ctx, kerneltrace.AppendBatch{
		AppendIntentID: captureIntentID,
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  m.sessionID,
			CausalParents: receipt.FactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.execution.started.v1",
				KindLabel: "turn:started",
				Payload:   startPayload,
			}},
		}},
	})
	if err != nil {
		slog.Debug("goatherd_trace: turn start capture failed", "err", err)
	} else {
		m.lastFactIDs = captureReceipt.FactIDs
	}
}

// EndTurn records a turn completion capture.
func (m *GoatherdTraceMiddleware) EndTurn(ctx context.Context, turnNumber int, promptTokens, completionTokens int) {
	if m.store == nil || m.sessionID == "" {
		return
	}
	// Audit facts must land regardless of cancellation (see StartTurn).
	ctx = context.WithoutCancel(ctx)
	m.ordinal++

	payload := m.turnPayload(turnNumber)
	payload["success"] = true
	payload["prompt_tokens"] = promptTokens
	payload["completion_tokens"] = completionTokens

	intentID := fmt.Sprintf("%s:turn_done:%d", m.sessionID, m.ordinal)
	receipt, err := m.append(ctx, kerneltrace.AppendBatch{
		AppendIntentID: intentID,
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  m.sessionID,
			CausalParents: m.turnRootFactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.execution.completed.v1",
				KindLabel: "turn:completed",
				Payload:   payload,
			}},
		}},
	})
	if err != nil {
		slog.Debug("goatherd_trace: turn complete failed", "err", err)
	} else {
		m.lastFactIDs = receipt.FactIDs
	}

	m.publishFrontier(ctx, turnNumber)
}

// FailTurn records a turn failure capture.
func (m *GoatherdTraceMiddleware) FailTurn(ctx context.Context, turnNumber int, err error) {
	if m.store == nil || m.sessionID == "" {
		return
	}
	// Audit facts must land regardless of cancellation (see StartTurn).
	ctx = context.WithoutCancel(ctx)
	m.ordinal++

	payload := m.turnPayload(turnNumber)
	payload["success"] = false
	errText := err.Error()
	if capped, truncated := capTraceText(errText); truncated {
		payload["error"] = capped
		payload["error_truncated"] = true
	} else {
		payload["error"] = errText
	}

	intentID := fmt.Sprintf("%s:turn_fail:%d", m.sessionID, m.ordinal)
	receipt, aerr := m.append(ctx, kerneltrace.AppendBatch{
		AppendIntentID: intentID,
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  m.sessionID,
			CausalParents: m.turnRootFactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: "yaah.execution.failed.v1",
				KindLabel: "turn:failed",
				Payload:   payload,
			}},
		}},
	})
	if aerr != nil {
		slog.Debug("goatherd_trace: turn fail recording failed", "err", aerr)
	} else {
		m.lastFactIDs = receipt.FactIDs
	}

	m.publishFrontier(ctx, turnNumber)
}

// publishFrontier publishes an immutable cut snapshot at the current
// ordinal so the CLI can read stable turn boundaries.
func (m *GoatherdTraceMiddleware) publishFrontier(ctx context.Context, turnNumber int) {
	if len(m.lastFactIDs) == 0 {
		return
	}
	// The frontier cut is part of the turn's durable record (see StartTurn).
	ctx = context.WithoutCancel(ctx)

	spec := kerneltrace.FrontierSpec{
		FrontierID:         fmt.Sprintf("%s:frontier:%d", m.sessionID, turnNumber),
		TargetTraceOwnerID: m.sessionID,
		ThroughFactID:      m.lastFactIDs[len(m.lastFactIDs)-1],
		AppendIntentID:     fmt.Sprintf("%s:frontier_intent:%d", m.sessionID, turnNumber),
	}
	_, err := m.store.PublishFrontier(ctx, kerneltrace.TrustedAppendContext, spec)
	if err != nil {
		slog.Debug("goatherd_trace: frontier publish failed", "err", err)
	}
}

// Ordinal returns the current trace ordinal.
func (m *GoatherdTraceMiddleware) Ordinal() int {
	return m.ordinal
}
func (m *GoatherdTraceMiddleware) Close(ctx context.Context) error {
	if m.store != nil && m.ownsStore {
		// Closing must not depend on the caller's cancellation: a Close
		// reached on an expired context would leak the store handle.
		return m.store.Close(context.WithoutCancel(ctx))
	}
	return nil
}

// Store returns the underlying trace store seam for inspection by CLI commands.
func (m *GoatherdTraceMiddleware) Store() TraceSink {
	return m.store
}

// SessionID returns the session identifier for this trace.
func (m *GoatherdTraceMiddleware) SessionID() string {
	return m.sessionID
}

// Bus returns the effect bus for real-time event subscription.
// Returns nil if supervision is not enabled.
func (m *GoatherdTraceMiddleware) Bus() *kerneltrace.EffectBus {
	return m.bus
}

// ScopeManager returns the scope manager for fork/merge/discard operations.
// Returns nil if supervision is not enabled.
func (m *GoatherdTraceMiddleware) ScopeManager() *goatherd.ScopeManager {
	return m.scopeManager
}
