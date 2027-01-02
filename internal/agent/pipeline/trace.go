package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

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
	turnRootFactIDs []string

	// mu guards the record ordinal, the chain tail (lastFactIDs) and the tail's
	// ordinal (tailOrdinal). All three are written from more than one goroutine:
	// the loop's turn boundaries write them on the run goroutine, while each tool
	// dispatch writes its own declaration from its own goroutine the moment its
	// call starts (DeclareTool). Every writer takes it — a lost increment would
	// hand two facts the same append intent, which the kernel resolves as a
	// conflict rather than by replaying.
	mu          sync.Mutex
	ordinal     int
	lastFactIDs []string
	tailOrdinal int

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

	// captureLost, when set, is told about a call whose observation never
	// reached the trace: the capture append failed, or the fallback pair's
	// declaration did, so the tool's observation rides nothing. The
	// middleware reports the loss and nothing more — it carries no
	// classification of its own — and the receiver (the supervision
	// service) decides what a lost observation means by evaluating it
	// through the same rule set a real capture takes. Nil (tracing off, no
	// supervision) reports nothing, which is a tracing-off session exactly
	// as before. Never on the call's critical path: the report cannot fail
	// the call (yaah-4nsi review r2).
	captureLost func(ownerID, toolName string)

	// sessionContextRecorded makes the session-context fact a once-per-
	// middleware record even though the loop calls RecordSessionContext
	// every turn (the system prompt and tool belt can change after a
	// compaction or a role switch, but the start-of-session context is the
	// baseline the transcript rebuilds from).
	sessionContextRecorded bool

	// declareAppendTimeout bounds the start-of-call declaration append (see
	// defaultDeclareAppendTimeout). It is per-middleware state rather than a
	// package var, so a test that needs a short bound sets THIS field on the
	// middleware it builds instead of mutating process-wide ambient state
	// (yaah-ioke). Zero means defaultDeclareAppendTimeout.
	declareAppendTimeout time.Duration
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

// PostTool writes each completed call's observation. A result carrying a
// declaration token already declared itself when the call STARTED, so only the
// capture is written here, parented to that declaration — writing the
// declaration again would record intent after the outcome it was supposed to
// precede (yaah-4nsi). A result without a token (no trace middleware at start,
// a failed start-of-call append, or a call the run cancelled before it started)
// gets today's declaration+capture pair, so a call that never announced itself
// still reads in a trace as intent followed by outcome.
func (m *GoatherdTraceMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	if m.store == nil || m.sessionID == "" {
		return step, nil
	}

	for _, r := range results {
		if r.Decl != nil {
			if err := m.appendToolCapture(context.WithoutCancel(ctx), *r.Decl, r); err != nil {
				slog.Debug("goatherd_trace: capture failed", "tool", r.Name, "err", err)
				m.noteCaptureLost(r)
			}
			continue
		}

		// The fallback is the path a call the run cancelled before it started
		// takes, so both of its writes are cancel-free like the token path's:
		// this pair is the only record that the call was attempted and how it
		// ended.
		writeCtx := context.WithoutCancel(ctx)
		ordinal, parents := m.reserveOrdinal()
		receipt, err := m.append(writeCtx, kerneltrace.AppendBatch{
			AppendIntentID: fmt.Sprintf("%s:tool:%d", m.sessionID, ordinal),
			Groups: []kerneltrace.AppendGroup{{
				TraceOwnerID:  m.sessionID,
				CausalParents: parents,
				FactDrafts: []kerneltrace.RecordDraft{{
					Mode:      kerneltrace.Declaration,
					SchemaRef: types.ToolSchemaRef(r.Name),
					KindLabel: r.Name,
					Payload:   toolDeclarationPayload(r.Name, r.Args, r.CallID),
				}},
			}},
		})
		if err != nil {
			slog.Debug("goatherd_trace: declaration failed", "tool", r.Name, "err", err)
			// Nothing landed for this call: its observation is lost exactly as
			// a failed capture's is, so the loss is reported the same way.
			m.noteCaptureLost(r)
			continue
		}
		m.advanceChain(ordinal, receipt.FactIDs)

		if err := m.appendToolCapture(writeCtx, ToolDecl{Ordinal: ordinal, FactIDs: receipt.FactIDs}, r); err != nil {
			slog.Debug("goatherd_trace: capture failed", "tool", r.Name, "err", err)
			m.noteCaptureLost(r)
		}
	}

	return step, nil
}

// defaultDeclareAppendTimeout bounds the start-of-call declaration append. The
// write runs on the DISPATCH path — the tool call waits for it — so it must
// not be able to hold a call at the gate: a slow or wedged trace backend would
// otherwise delay every tool call before it starts, which is the one cost
// moving the write to the start must not add. On expiry the append errors,
// DeclareTool returns nil, and PostTool's fallback writes the call's
// declaration and capture together, so the call proceeds and the trace still
// lands post-hoc (yaah-4nsi review r2).
//
// The bound is the middleware's declareAppendTimeout field, NOT a package var:
// a test shortens it on the middleware it builds, so no process-wide ambient
// state is mutated by a test (yaah-ioke).
const defaultDeclareAppendTimeout = 2 * time.Second

// declareTimeout returns the bound DeclareTool applies to the start-of-call
// declaration append: the middleware's own field when set, the production
// default otherwise — a struct literal naming only its store and session (the
// pipeline builder's shape) gets the default.
func (m *GoatherdTraceMiddleware) declareTimeout() time.Duration {
	if m.declareAppendTimeout > 0 {
		return m.declareAppendTimeout
	}
	return defaultDeclareAppendTimeout
}

// DeclareTool writes one tool call's declaration the moment the call starts and
// returns the token its capture is later parented to. Declaring at the start
// is the point: intent precedes outcome, so a call that crashes, times out, or
// is killed by the watchdog still leaves a fact naming what it attempted, and a
// reader can tell "no observation yet" from "never attempted" (yaah-4nsi).
//
// It is a dispatch-side write rather than a fourth Middleware hook: the fact
// must land before the tool runs, which is inside the dispatch, not at a
// pipeline boundary. That placement is also why the append is BOUNDED
// (declareTimeout): the call is waiting on it, so a stalled store must
// cost the trace this fact, never the call its start. A nil return means
// tracing is off or the append failed or timed out; PostTool then writes the
// call's declaration and capture together, so a trace failure never costs the
// trace its facts — or the call its result.
//
// The declaration carries only what is known when the call STARTS. What a tool
// observes while it runs (file_existed, shell_may_mutate) is an observation and
// rides the capture instead (see toolCapturePayload): a fact written at the
// start cannot know it (yaah-4nsi).
func (m *GoatherdTraceMiddleware) DeclareTool(ctx context.Context, name, args, callID string) *ToolDecl {
	if m.store == nil || m.sessionID == "" {
		return nil
	}
	// The declaration is an audit fact: it lands even when the caller's context
	// is already cancelled (see StartTurn) — but on the dispatch path it is
	// bounded, because the tool call cannot start until this returns.
	appendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.declareTimeout())
	defer cancel()
	ordinal, parents := m.reserveOrdinal()
	receipt, err := m.append(appendCtx, kerneltrace.AppendBatch{
		AppendIntentID: fmt.Sprintf("%s:tool:%d", m.sessionID, ordinal),
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  m.sessionID,
			CausalParents: parents,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Declaration,
				SchemaRef: types.ToolSchemaRef(name),
				KindLabel: name,
				Payload:   toolDeclarationPayload(name, args, callID),
			}},
		}},
	})
	if err != nil {
		slog.Debug("goatherd_trace: declaration failed", "tool", name, "err", err)
		return nil
	}
	m.advanceChain(ordinal, receipt.FactIDs)
	return &ToolDecl{Ordinal: ordinal, FactIDs: receipt.FactIDs}
}

// noteCaptureLost reports one call whose observation did not reach the trace.
// The middleware knows the loss, not its meaning: a lost capture is a write the
// advisory rules can no longer classify (the conservative "cannot say whether
// the file existed" case), and the receiver turns that into the guidance the
// model would have got had the capture landed (yaah-4nsi review r2). It is
// called from the middleware's failure paths only, and a nil receiver callback
// — no supervision — reports nothing.
func (m *GoatherdTraceMiddleware) noteCaptureLost(r ToolResult) {
	if m.captureLost == nil {
		return
	}
	m.captureLost(m.sessionID, r.Name)
}

// appendToolCapture writes one call's capture, parented to the declaration it
// observes, and advances the chain tail to it. Cancel-free: a cancelled call's
// capture is the record of how it ended, so it lands even when the run's
// context is already done.
func (m *GoatherdTraceMiddleware) appendToolCapture(ctx context.Context, decl ToolDecl, r ToolResult) error {
	receipt, err := m.append(ctx, kerneltrace.AppendBatch{
		AppendIntentID: fmt.Sprintf("%s:result:%d", m.sessionID, decl.Ordinal),
		Groups: []kerneltrace.AppendGroup{{
			TraceOwnerID:  m.sessionID,
			CausalParents: decl.FactIDs,
			FactDrafts: []kerneltrace.RecordDraft{{
				Mode:      kerneltrace.Capture,
				SchemaRef: types.ToolSchemaRef(r.Name) + ".applied",
				KindLabel: r.Name + ":result",
				Payload:   toolCapturePayload(r),
			}},
		}},
	})
	if err != nil {
		return err
	}
	m.advanceChain(decl.Ordinal, receipt.FactIDs)
	return nil
}

// reserveOrdinal allocates the trace's next ordinal together with the chain tail
// the fact written under it must cite. Both come from one lock acquisition: an
// ordinal paired with a tail some other writer has already replaced would fork
// the causal chain off a fact that no longer precedes it.
func (m *GoatherdTraceMiddleware) reserveOrdinal() (int, []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ordinal++
	return m.ordinal, m.lastFactIDs
}

// advanceChain moves the chain tail to a receipt's fact ids. An empty receipt
// (a write that failed) leaves the tail where it was: clearing it would fork
// every later fact off the root.
//
// The tail only moves FORWARD in ordinal order. reserveOrdinal pairs an ordinal
// with the tail atomically, but the tail itself is written here after the
// append, so two concurrent declarations can reserve (N, tail) and (N+1, tail)
// and have N+1's append land first: without this guard N's later receipt would
// move the tail BACKWARDS and strand N+1 outside the frontier cut
// publishFrontier takes from the tail.
func (m *GoatherdTraceMiddleware) advanceChain(ordinal int, factIDs []string) {
	if len(factIDs) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ordinal < m.tailOrdinal {
		return
	}
	m.lastFactIDs = factIDs
	m.tailOrdinal = ordinal
}

// chainTail returns the current chain tail under the lock.
func (m *GoatherdTraceMiddleware) chainTail() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastFactIDs
}

// toolDeclarationPayload builds a call's declaration payload. One builder for
// both write paths (the start-of-call declaration and the PostTool fallback
// pair) so the two cannot drift.
//
// It carries only what is known when the call STARTS — the tool, the args it
// was asked to run with, and its id: what the tool observes while it runs rides
// the capture (toolCapturePayload), because a declaration written at the start
// cannot know it (yaah-4nsi).
func toolDeclarationPayload(name, args, callID string) map[string]any {
	// Wrap args as RawMessage only if valid JSON; otherwise store as string.
	var argsJSON json.RawMessage
	if json.Valid([]byte(args)) {
		argsJSON = json.RawMessage(args)
	} else {
		argsJSON, _ = json.Marshal(args)
	}

	payload := map[string]any{
		"tool": name,
		"args": argsJSON,
	}
	if callID != "" {
		payload["call_id"] = callID
	}
	// The kernel's supervision rules read the shell command from the
	// declaration payload's "cmd" (goatherd-adoption plan B1: the advisory
	// destructive rule matches patterns in it). yaah's tool schemas call the
	// field "command", and the shell tool is bash on POSIX but powershell on
	// Windows; copy it across for both so rule events and trace facts stay one
	// shape on every platform the rules evaluate.
	if name == "bash" || name == "powershell" {
		var shell struct {
			Command string `json:"command"`
		}
		if json.Unmarshal([]byte(args), &shell) == nil && shell.Command != "" {
			payload["cmd"] = shell.Command
		}
	}
	return payload
}

// toolCapturePayload builds a call's capture payload. One builder for both write
// paths, for the same reason as the declaration's.
func toolCapturePayload(r ToolResult) map[string]any {
	capturePayload := map[string]any{
		"tool":     r.Name,
		"duration": r.Duration.String(),
	}
	if r.Outcome.Known() {
		capturePayload["outcome"] = string(r.Outcome)
	}
	// success is true-or-absent, never false, for a call that never ran: a
	// cancelled result is not a failure, and the supervision error-rate advisory
	// keys on exactly this field (yaah-77f1.3).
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
	// Tool-observed supervision facts are OBSERVATIONS, so they ride the capture:
	// the tool found them while it ran, which is exactly what the declaration
	// written at the start cannot know. The advisory rules that classify a call
	// by what the tool saw read them here (internal/supervision's
	// destructiveMatch). Reserved keys stay middleware-owned on BOTH halves, as
	// on the declaration, so an observation can never overwrite the outcome
	// fields — or the call's own args and shell command, which the declaration
	// carries as the intent they were.
	for k, v := range r.Meta {
		switch k {
		case "tool", "args", "cmd", "duration", "outcome", "success", "call_id", "tool_call_id", "error", "output", "output_bytes", "output_truncated", "output_spill":
			continue
		}
		capturePayload[k] = v
	}
	return capturePayload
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
	ordinal, parents := m.reserveOrdinal()

	intentID := fmt.Sprintf("%s:turn:%d", m.sessionID, ordinal)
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
			CausalParents: parents,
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
	captureIntentID := fmt.Sprintf("%s:turn_start:%d", m.sessionID, ordinal)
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
		m.advanceChain(ordinal, captureReceipt.FactIDs)
	}
}

// EndTurn records a turn completion capture.
func (m *GoatherdTraceMiddleware) EndTurn(ctx context.Context, turnNumber int, promptTokens, completionTokens int) {
	if m.store == nil || m.sessionID == "" {
		return
	}
	// Audit facts must land regardless of cancellation (see StartTurn).
	ctx = context.WithoutCancel(ctx)
	ordinal, _ := m.reserveOrdinal()

	payload := m.turnPayload(turnNumber)
	payload["success"] = true
	payload["prompt_tokens"] = promptTokens
	payload["completion_tokens"] = completionTokens

	intentID := fmt.Sprintf("%s:turn_done:%d", m.sessionID, ordinal)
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
		m.advanceChain(ordinal, receipt.FactIDs)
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
	ordinal, _ := m.reserveOrdinal()

	payload := m.turnPayload(turnNumber)
	payload["success"] = false
	errText := err.Error()
	if capped, truncated := capTraceText(errText); truncated {
		payload["error"] = capped
		payload["error_truncated"] = true
	} else {
		payload["error"] = errText
	}

	intentID := fmt.Sprintf("%s:turn_fail:%d", m.sessionID, ordinal)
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
		m.advanceChain(ordinal, receipt.FactIDs)
	}

	m.publishFrontier(ctx, turnNumber)
}

// publishFrontier publishes an immutable cut snapshot at the current
// ordinal so the CLI can read stable turn boundaries.
func (m *GoatherdTraceMiddleware) publishFrontier(ctx context.Context, turnNumber int) {
	tail := m.chainTail()
	if len(tail) == 0 {
		return
	}
	// The frontier cut is part of the turn's durable record (see StartTurn).
	ctx = context.WithoutCancel(ctx)

	spec := kerneltrace.FrontierSpec{
		FrontierID:         fmt.Sprintf("%s:frontier:%d", m.sessionID, turnNumber),
		TargetTraceOwnerID: m.sessionID,
		ThroughFactID:      tail[len(tail)-1],
		AppendIntentID:     fmt.Sprintf("%s:frontier_intent:%d", m.sessionID, turnNumber),
	}
	_, err := m.store.PublishFrontier(ctx, kerneltrace.TrustedAppendContext, spec)
	if err != nil {
		slog.Debug("goatherd_trace: frontier publish failed", "err", err)
	}
}

// Ordinal returns the current trace ordinal.
func (m *GoatherdTraceMiddleware) Ordinal() int {
	m.mu.Lock()
	defer m.mu.Unlock()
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
