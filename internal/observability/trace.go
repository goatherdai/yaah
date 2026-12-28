package observability

import (
	"context"
	"fmt"
	"github.com/goatherdai/yaah/internal/textclip"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	gensemconv "go.opentelemetry.io/otel/semconv/v1.41.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/types"
)

// detailLen is the max length for full content/reasoning/summary/task
// attributes recorded for debugging. Large enough to capture a full model
// response (maxInnerSummaryLen and ToolResultMaxLen are both ~8000) while
// keeping Jaeger attribute payloads reasonable.
const detailLen = 8000

// systemPromptLen caps the recorded system prompt. Larger than detailLen
// because assembled prompts (identity + directives + project instructions
// + skills) routinely exceed 8KB, and the diagnostic value is in seeing
// the full prompt the model actually received. Matches the tui.body cap.
const systemPromptLen = 32768

// tracer returns the current tracer from the global provider.
// It must be called lazily (not stored in a package-level var) because
// the global TracerProvider may change after package init via Setup().
func tracer() trace.Tracer {
	return otel.Tracer("yaah")
}

// clientTraceParentKey is the context key carrying the W3C traceparent a
// client sent with its request (ACP session/prompt _meta.traceparent).
// The ACP server wraps the request context with it; StartPrompt reads it
// and links the prompt root span to the client's trace.
type clientTraceParentKey struct{}

// WithClientTraceParent returns ctx carrying the client traceparent for
// the request. An empty tp clears the value.
func WithClientTraceParent(ctx context.Context, tp string) context.Context {
	return context.WithValue(ctx, clientTraceParentKey{}, tp)
}

// ClientTraceParentFrom returns the client traceparent carried by ctx,
// or "" when the request carried none.
func ClientTraceParentFrom(ctx context.Context) string {
	if v, ok := ctx.Value(clientTraceParentKey{}).(string); ok {
		return v
	}
	return ""
}

// ParseTraceParent parses a W3C traceparent header value
// (version-traceid-spanid-flags) into the remote span context it names.
// The bool reports whether the value parsed; a malformed or unparsable
// traceparent yields false and no link is made. The flags field maps the
// sampled bit ("01") to FlagsSampled; every other bit pattern leaves the
// flags zero (the link itself is what matters, not the sampling decision).
func ParseTraceParent(tp string) (trace.SpanContext, bool) {
	parts := strings.Split(strings.TrimSpace(tp), "-")
	if len(parts) != 4 || len(parts[0]) != 2 {
		return trace.SpanContext{}, false
	}
	tid, err := trace.TraceIDFromHex(parts[1])
	if err != nil {
		return trace.SpanContext{}, false
	}
	sid, err := trace.SpanIDFromHex(parts[2])
	if err != nil {
		return trace.SpanContext{}, false
	}
	var flags trace.TraceFlags
	if parts[3] == "01" {
		flags = trace.FlagsSampled
	}
	return trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    tid,
		SpanID:     sid,
		TraceFlags: flags,
		Remote:     true,
	}), true
}

// StartPrompt creates the root span for a single user-visible question-
// to-answer interaction. All agent.turn spans for this prompt are
// children of this span. The prompt text is truncated to 200 chars as
// an attribute so traces are self-documenting. sessionID and turnID
// cross-link the span tree to `sessions`/`messages` rows and Goatherd
// turn facts carrying the same turn_id.
//
// When the request context carries a client traceparent (ACP
// session/prompt _meta.traceparent, set via WithClientTraceParent), the
// root span LINKS to the client's span — a link, not a parent, because
// the client's trace and yaah's trace are separate traces that correlate
// rather than nest.
func StartPrompt(ctx context.Context, sessionID, turnID, prompt string) (context.Context, trace.Span) {
	var spanOpts []trace.SpanStartOption
	if tp := ClientTraceParentFrom(ctx); tp != "" {
		if sc, ok := ParseTraceParent(tp); ok {
			spanOpts = append(spanOpts, trace.WithLinks(trace.Link{SpanContext: sc}))
		}
	}
	ctx, span := tracer().Start(ctx, "prompt", spanOpts...)
	attrs := []attribute.KeyValue{}
	if sessionID != "" {
		attrs = append(attrs, attribute.String("session.id", sessionID))
	}
	if turnID != "" {
		attrs = append(attrs, attribute.String("turn.id", turnID))
	}
	if prompt != "" {
		attrs = append(attrs, attribute.String("prompt.text", truncate(safeString(prompt), 200)))
	}
	span.SetAttributes(attrs...)
	return ctx, span
}

// StartTurn creates a span for one agent loop iteration. The returned
// context should flow into the LLM call and tool execution for that
// turn so nested spans are children. turnID is the stable per-prompt ID
// shared with the messages rows and Goatherd facts for this interaction.
func StartTurn(ctx context.Context, turnNum int, turnID, prompt string) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, "agent.turn")
	attrs := []attribute.KeyValue{
		attribute.Int("turn.number", turnNum),
	}
	if turnID != "" {
		attrs = append(attrs, attribute.String("turn.id", turnID))
	}
	if prompt != "" {
		attrs = append(attrs, attribute.String("turn.prompt", truncate(safeString(prompt), 200)))
	}
	span.SetAttributes(attrs...)
	return ctx, span
}

// TraceIDFromContext returns the hex W3C trace ID of the current span in
// ctx, or "" when tracing is disabled or no valid span context exists.
func TraceIDFromContext(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return sc.TraceID().String()
}

// StartTool creates a span for a single tool execution. The operation
// name is the tool name; the full args are stored as an attribute so
// they are visible in the Jaeger detail panel without cluttering the
// waterfall bars.
func StartTool(ctx context.Context, name, argsJSON string) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, name)
	span.SetAttributes(
		attribute.String("tool.name", name),
		attribute.String("tool.args", truncate(safeString(argsJSON), 200)),
	)
	return ctx, span
}

// FinishTool adds a completion event with the abbreviated result and
// error (if any). It does NOT end the span — the caller owns End().
func FinishTool(span trace.Span, result string, err error) {
	if err != nil {
		RecordError(span, err)
	}
	if result != "" {
		span.AddEvent("result", trace.WithAttributes(
			attribute.String("tool.result", truncate(safeString(result), 200)),
		))
	}
}

// StartWait creates the span for one blocking wait_for call. Only the
// predicate kind is recorded; its target (URL, command, path) is deliberately
// absent so a trace does not carry a secret or a file name.
func StartWait(ctx context.Context, kind string) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, "yaah.wait")
	span.SetAttributes(attribute.String("wake.kind", safeString(kind)))
	return ctx, span
}

// FinishWait records the wait's outcome and ends its span.
func FinishWait(span trace.Span, fired, timedOut, interrupted, errored bool, elapsed time.Duration) {
	if span == nil {
		return
	}
	span.SetAttributes(
		attribute.Bool("wake.fired", fired),
		attribute.Bool("wake.timed_out", timedOut),
		attribute.Bool("wake.interrupted", interrupted),
		attribute.Bool("wake.errored", errored),
		attribute.Int64("wake.elapsed_ms", elapsed.Milliseconds()),
	)
	span.End()
}

// RecordWatchArm records a short arm span. The watch id is not secret, but the
// predicate target is not included.
func RecordWatchArm(ctx context.Context, kind, id string) {
	_, span := tracer().Start(ctx, "yaah.watch.arm")
	span.SetAttributes(attribute.String("wake.kind", safeString(kind)))
	if id != "" {
		span.SetAttributes(attribute.String("wake.id", safeString(id)))
	}
	span.End()
}

// RecordWatchFire records a short fire span with the terminal state.
func RecordWatchFire(ctx context.Context, kind, state, id string, missed bool) {
	_, span := tracer().Start(ctx, "yaah.watch.fire")
	span.SetAttributes(
		attribute.String("wake.kind", safeString(kind)),
		attribute.String("wake.state", safeString(state)),
		attribute.Bool("wake.missed", missed),
	)
	if id != "" {
		span.SetAttributes(attribute.String("wake.id", safeString(id)))
	}
	span.End()
}

// StartPrune creates a span for a soft-prune pass — the Tier-0 context
// reclaim that elides stale tool-result content without an LLM call. The
// reason ("post_tool" | "post_compaction" | "payload_limit") is recorded as
// an attribute so Jaeger shows why the pass ran. FinishPrune ends the span.
func StartPrune(ctx context.Context, reason string) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, "prune")
	span.SetAttributes(
		attribute.String("prune.reason", safeString(reason)),
	)
	return ctx, span
}

// FinishPrune records the prune outcome as span attributes and ends the span.
// It takes primitive fields rather than a pipeline.PruneStats so the
// observability package stays free of an import on internal/agent/pipeline.
func FinishPrune(span trace.Span, reason string, candidates, marked, reclaimed, protectedSkipped, totalMarked int, committed bool) {
	if span == nil {
		return
	}
	span.SetAttributes(
		attribute.String("prune.reason", safeString(reason)),
		attribute.Int("prune.candidates", candidates),
		attribute.Int("prune.marked", marked),
		attribute.Int("prune.reclaimed_tokens", reclaimed),
		attribute.Int("prune.protected_skipped", protectedSkipped),
		attribute.Bool("prune.committed", committed),
		attribute.Int("prune.total_marked", totalMarked),
	)
	span.End()
}

// StartLLM creates a span for a single Chat Completions call. The
// model name is an attribute; a completion event carries the prompt
// size, response size, and duration.
func StartLLM(ctx context.Context, model string) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, "llm.chat")
	span.SetAttributes(
		attribute.String("llm.model", model),
		gensemconv.GenAIRequestModel(model),
	)
	return ctx, span
}

// FinishLLM records prompt/completion token counts and duration as an event.
// The token usage is additionally mirrored onto the span as GenAI
// semantic-convention attributes (see genAIUsageAttrs) — SigNoz's
// signozllmpricing processor prices spans from span-level gen_ai.usage.*
// attributes, not from yaah's llm.* event attributes.
func FinishLLM(span trace.Span, promptLen, systemLen int, usage types.Usage) {
	attrs := []attribute.KeyValue{
		attribute.Int("llm.messages", promptLen),
		attribute.Int("llm.system_len", systemLen),
		attribute.Int("llm.prompt_tokens", usage.PromptTokens),
		attribute.Int("llm.completion_tokens", usage.CompletionTokens),
		attribute.Int("llm.total_tokens", usage.TotalTokens),
	}
	if d := usage.CompletionTokensDetails; d != nil && d.ReasoningTokens > 0 {
		attrs = append(attrs, attribute.Int("llm.reasoning_tokens", d.ReasoningTokens))
	}
	if d := usage.PromptTokensDetails; d != nil && d.CachedTokens > 0 {
		attrs = append(attrs, attribute.Int("llm.cached_prompt_tokens", d.CachedTokens))
	}
	span.SetAttributes(genAIUsageAttrs(usage)...)
	span.AddEvent("tokens", trace.WithAttributes(attrs...))
}

// StartStream creates a span for a streaming LLM call. The returned
// context should flow into SendStream so the provider wrapper inherits
// the span hierarchy.
func StartStream(ctx context.Context, model string) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, "llm.stream")
	span.SetAttributes(
		attribute.String("llm.model", model),
		gensemconv.GenAIRequestModel(model),
	)
	return ctx, span
}

// genAIUsageAttrs maps a types.Usage onto the GenAI semantic-convention
// span attributes consumed by SigNoz's signozllmpricing processor:
// gen_ai.usage.input_tokens, gen_ai.usage.output_tokens, and — when the
// provider reported a cache hit — gen_ai.usage.cache_read.input_tokens.
// The semconv input total must be cache-INCLUSIVE, so it comes from
// Usage.GenAIInputTokens, which prefers an explicit aggregate total and
// otherwise uses the provider-set Usage.PromptIncludesCache shape flag:
// OpenAI prompt_tokens include cache reads, while Anthropic InputTokens do not.
// cache_read keeps reporting only the cache READ portion via
// Usage.CacheTokens, which covers both wire shapes: PromptTokensDetails
// on raw provider usage and the top-level CachedPromptTokens aggregate
// on streamed usage.
func genAIUsageAttrs(usage types.Usage) []attribute.KeyValue {
	attrs := []attribute.KeyValue{
		gensemconv.GenAIUsageInputTokens(usage.GenAIInputTokens()),
		gensemconv.GenAIUsageOutputTokens(usage.CompletionTokens),
	}
	if cached := usage.CacheTokens(); cached > 0 {
		attrs = append(attrs, gensemconv.GenAIUsageCacheReadInputTokens(cached))
	}
	return attrs
}

// MirrorGenAIUsage sets the GenAI semconv usage attributes on an LLM
// span alongside yaah's own llm.* attributes. Exported for the
// streaming path (internal/agent/llm), which mirrors the ACCUMULATED
// stream usage onto the llm.stream span: native Anthropic streams split
// usage across chunks (input tokens in message_start, output tokens in
// a later message_delta), so mirroring a single chunk would clobber the
// earlier counts.
func MirrorGenAIUsage(span trace.Span, usage types.Usage) {
	if span == nil {
		return
	}
	span.SetAttributes(genAIUsageAttrs(usage)...)
}

// FinishStream adds first-token latency and token count events to a
// streaming span. ttft is the time until the first content or tool-call
// delta arrived; totalTokens is the count of content deltas emitted.
func FinishStream(span trace.Span, ttftMs int64, totalTokens int, toolCalls int) {
	span.AddEvent("stream", trace.WithAttributes(
		attribute.Int64("llm.ttft_ms", ttftMs),
		attribute.Int("llm.stream_tokens", totalTokens),
		attribute.Int("llm.tool_calls", toolCalls),
	))
}

// StartWorkflowRun opens the span that owns one workflow execution. The run
// id may be empty when the scheduler will mint one; FinishWorkflowRun carries
// the final id as an attribute so a consumer can always group by it.
func StartWorkflowRun(ctx context.Context, specPath string) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, "workflow.run")
	if specPath != "" {
		span.SetAttributes(attribute.String("workflow.spec_path", safeString(specPath)))
	}
	return ctx, span
}

// FinishWorkflowRun stamps a run span with its final disposition.
func FinishWorkflowRun(span trace.Span, runID, status, reason string, dispatches int, elapsed time.Duration, err error) {
	if span == nil {
		return
	}
	span.SetAttributes(
		attribute.String("workflow.run_id", runID),
		attribute.String("workflow.status", status),
		attribute.String("workflow.reason", safeString(reason)),
		attribute.Int("workflow.dispatches", dispatches),
		attribute.Int64("workflow.elapsed_ms", elapsed.Milliseconds()),
	)
	if err != nil {
		RecordError(span, err)
		return
	}
	if isFailedWorkflowStatus(status) {
		span.SetStatus(codes.Error, reason)
		return
	}
	span.SetStatus(codes.Ok, "")
}

func isFailedWorkflowStatus(status string) bool {
	switch status {
	case "failed", "aborted", "budget_exceeded", "cancelled":
		return true
	default:
		return false
	}
}

// WorkflowNodeAttrs are the facts a workflow node span carries. They are kept
// in one struct so the progress observer and the dispatch attribution path
// cannot drift to different attribute names.
type WorkflowNodeAttrs struct {
	RunID      string
	NodePath   string
	NodeID     string
	NodeKind   string
	ScopeID    string
	Lane       string
	Attempt    int
	DispatchID string
}

// StartWorkflowNode opens a span for one node instance. It is started from the
// run-span context so every node joins the run in SigNoz without placing OTel
// inside the deterministic reducer.
func StartWorkflowNode(ctx context.Context, a WorkflowNodeAttrs) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, "workflow.node")
	attrs := []attribute.KeyValue{
		attribute.String("workflow.run_id", a.RunID),
		attribute.String("workflow.node_id", a.NodeID),
		attribute.String("workflow.node_path", a.NodePath),
		attribute.String("workflow.node_kind", a.NodeKind),
		attribute.String("workflow.scope_id", a.ScopeID),
		attribute.String("workflow.lane", a.Lane),
	}
	if a.Attempt > 0 {
		attrs = append(attrs, attribute.Int("workflow.attempt", a.Attempt))
	}
	if a.DispatchID != "" {
		attrs = append(attrs, attribute.String("workflow.dispatch_id", a.DispatchID))
	}
	span.SetAttributes(attrs...)
	return ctx, span
}

// DispatchAttributes returns the attempt-specific attributes that can be set
// on a node span after a dispatch starts.
func DispatchAttributes(a WorkflowNodeAttrs) []attribute.KeyValue {
	attrs := []attribute.KeyValue{}
	if a.Attempt > 0 {
		attrs = append(attrs, attribute.Int("workflow.attempt", a.Attempt))
	}
	if a.DispatchID != "" {
		attrs = append(attrs, attribute.String("workflow.dispatch_id", a.DispatchID))
	}
	return attrs
}

// FinishWorkflowNode stamps a node span with its terminal disposition.
func FinishWorkflowNode(span trace.Span, status, reason string) {
	if span == nil {
		return
	}
	span.SetAttributes(
		attribute.String("workflow.node_status", status),
		attribute.String("workflow.node_reason", safeString(reason)),
	)
	if status == "failed" || status == "timeout" {
		span.SetStatus(codes.Error, reason)
		return
	}
	span.SetStatus(codes.Ok, "")
}

type workflowAttrsKey struct{}

// WithWorkflowAttrs attaches workflow identity to a dispatch context so the
// sub-agent span can name the run and node that dispatched it, even though
// that span is created deep inside the agent loop.
func WithWorkflowAttrs(ctx context.Context, a WorkflowNodeAttrs) context.Context {
	return context.WithValue(ctx, workflowAttrsKey{}, a)
}

// WorkflowAttrsFromContext reads the workflow identity attached to a dispatch
// context. A zero value means this sub-agent was not dispatched by a workflow.
func WorkflowAttrsFromContext(ctx context.Context) WorkflowNodeAttrs {
	if ctx == nil {
		return WorkflowNodeAttrs{}
	}
	if a, ok := ctx.Value(workflowAttrsKey{}).(WorkflowNodeAttrs); ok {
		return a
	}
	return WorkflowNodeAttrs{}
}

// StartSubAgent creates a span for a sub-agent dispatched by the task
// tool. The operation name includes role and description so the
// waterfall bar itself is readable.
func StartSubAgent(ctx context.Context, role, description string) (context.Context, trace.Span) {
	name := "subagent: " + role
	if description != "" {
		name += " — " + truncate(description, 60)
	}
	ctx, span := tracer().Start(ctx, name)
	span.SetAttributes(
		attribute.String("subagent.role", role),
		attribute.String("subagent.description", safeString(description)),
	)
	if a := WorkflowAttrsFromContext(ctx); a.RunID != "" || a.NodeID != "" {
		span.SetAttributes(
			attribute.String("workflow.run_id", a.RunID),
			attribute.String("workflow.node_id", a.NodeID),
			attribute.String("workflow.node_path", a.NodePath),
			attribute.String("workflow.dispatch_id", a.DispatchID),
		)
	}
	span.AddEvent("dispatched", trace.WithAttributes(
		attribute.String("subagent.role", role),
		attribute.String("subagent.task", safeString(description)),
	))
	return ctx, span
}

// FinishSubAgent adds a completion event with status and duration.
func FinishSubAgent(span trace.Span, err error) {
	if err != nil {
		span.AddEvent("failed", trace.WithAttributes(
			attribute.String("subagent.error", safeString(err.Error())),
		))
		RecordError(span, err)
	} else {
		span.AddEvent("completed")
		span.SetStatus(codes.Ok, "")
	}
}

// RecordError marks the span as errored and records the error string.
func RecordError(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, safeString(err.Error()))
		span.RecordError(err)
	}
}

// ────────────────────────────────────────────────────────────────────
// Verbose tracing helpers. These record full model content, reasoning,
// tool-call payloads, and conversation context as span attributes/events.
// They are gated on the Loop's OtelVerbose flag at the call sites — when
// verbose tracing is off, the loop never calls them, so there is zero
// overhead and Jaeger only sees the lightweight span tree
// (turn/stream/tool) with token counts.
// ────────────────────────────────────────────────────────────────────

// RecordAssistantResponse records the full model response on a span:
// content, reasoning, refusal, and every tool call's name + arguments.
// Pass the finish_reason if known (empty string to omit).
func RecordAssistantResponse(span trace.Span, msg types.Message, finishReason string) {
	if span == nil {
		return
	}
	attrs := []attribute.KeyValue{
		attribute.String("llm.content", truncate(safeString(msg.Content), detailLen)),
		attribute.Int("llm.content_len", len(msg.Content)),
		attribute.Int("llm.tool_calls", len(msg.ToolCalls)),
	}
	if finishReason != "" {
		attrs = append(attrs, attribute.String("llm.finish_reason", finishReason))
	}
	if msg.ReasoningContent != "" {
		attrs = append(attrs,
			attribute.String("llm.reasoning", truncate(safeString(msg.ReasoningContent), detailLen)),
			attribute.Int("llm.reasoning_len", len(msg.ReasoningContent)),
		)
	}
	if msg.Refusal != "" {
		attrs = append(attrs, attribute.String("llm.refusal", truncate(safeString(msg.Refusal), detailLen)))
	}
	for i, tc := range msg.ToolCalls {
		attrs = append(attrs,
			attribute.String(fmt.Sprintf("llm.tool_call.%d.name", i), tc.Function.Name),
			attribute.String(fmt.Sprintf("llm.tool_call.%d.args", i), truncate(safeString(tc.Function.Arguments), detailLen)),
		)
	}
	span.AddEvent("assistant.response", trace.WithAttributes(attrs...))
}

// RecordConversation records a compact overview of the message history on
// a span so the full context the model is about to see is visible in
// Jaeger — one event per message carrying role, content length, a short
// preview, and tool-call names. Use at the start of a turn to capture the
// conversation the model is responding to.
func RecordConversation(span trace.Span, messages []types.Message) {
	if span == nil || len(messages) == 0 {
		return
	}
	for i, m := range messages {
		attrs := []attribute.KeyValue{
			attribute.String(fmt.Sprintf("msg.%d.role", i), m.Role),
			attribute.Int(fmt.Sprintf("msg.%d.content_len", i), len(m.Content)),
		}
		if m.Content != "" {
			attrs = append(attrs, attribute.String(fmt.Sprintf("msg.%d.preview", i), truncate(safeString(m.Content), 200)))
		}
		if len(m.ToolCalls) > 0 {
			names := make([]string, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				names = append(names, tc.Function.Name)
			}
			attrs = append(attrs, attribute.StringSlice(fmt.Sprintf("msg.%d.tools", i), names))
		}
		span.AddEvent("msg", trace.WithAttributes(attrs...))
	}
}

// SystemContent joins the content of all system messages in a request,
// in order. Returns "" when there are none.
func SystemContent(msgs []types.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		if m.Role != "system" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(m.Content)
	}
	return b.String()
}

// RecordSystemPrompt records the exact system prompt the model sees on
// this call as a span event, so Jaeger shows what the agent (or sub-agent)
// actually received — identity, directives, role guidance, and all.
// Verbose-only; capped at systemPromptLen.
func RecordSystemPrompt(span trace.Span, system string) {
	if span == nil || system == "" {
		return
	}
	span.AddEvent("system_prompt", trace.WithAttributes(
		attribute.String("llm.system", truncate(safeString(system), systemPromptLen)),
		attribute.Int("llm.system_len", len(system)),
	))
}

// RecordStreamEnd records how a streaming LLM call terminated and whether
// usage metadata was captured. Surfaces the degenerate streams that end
// without a usage chunk (the spans that show no token attributes) so the
// close path is visible: "channel_closed", "finish_reason", "errs_nil",
// or "ctx_done".
func RecordStreamEnd(span trace.Span, path string, finishReason string, usageCaptured bool, contentLen, toolCalls int) {
	if span == nil {
		return
	}
	attrs := []attribute.KeyValue{
		attribute.String("stream.end_path", path),
		attribute.Bool("llm.usage_captured", usageCaptured),
		attribute.Int("llm.content_len", contentLen),
		attribute.Int("llm.tool_calls", toolCalls),
	}
	if finishReason != "" {
		attrs = append(attrs, attribute.String("llm.finish_reason", finishReason))
	}
	span.AddEvent("stream_end", trace.WithAttributes(attrs...))
}

func truncate(s string, n int) string {
	return textclip.HeadWithin(s, n, "...")
}

// RecordTUIView records the rendered TUI view as a span event. It creates
// a short-lived span so the view is visible in Jaeger traces for debugging
// rendering issues. The body is truncated to 32k to avoid overwhelming the
// collector. If preScan and postScan differ, the delta helps pinpoint zone
// marker corruption.
func RecordTUIView(preScan, postScan string) {
	ctx := context.Background()
	tracer := otel.Tracer("yaah.tui")
	_, span := tracer.Start(ctx, "tui.render")
	defer span.End()

	if len(preScan) > 32768 {
		preScan = preScan[:32768] + "...[truncated]"
	}
	span.SetAttributes(attribute.String("tui.body", safeString(preScan)))

	if postScan != "" && postScan != preScan {
		if len(postScan) > 32768 {
			postScan = postScan[:32768] + "...[truncated]"
		}
		span.SetAttributes(attribute.String("tui.body_postscan", safeString(postScan)))
	}
}

// RecordTurnResponse records the LLM response on a short-lived child span
// that is ended immediately. This span survives parent crashes — even if
// the parent turn span is never ended, the OTel SDK exports independently
// ended child spans, making them visible in traces for crash diagnostics.
func RecordTurnResponse(ctx context.Context, contentLen, toolCallCount int, toolNames []string, finishReason string) {
	_, span := tracer().Start(ctx, "turn.response")
	defer span.End()
	span.SetAttributes(
		attribute.Int("response.content_len", contentLen),
		attribute.Int("response.tool_calls", toolCallCount),
		attribute.String("response.finish_reason", finishReason),
	)
	if len(toolNames) > 0 {
		span.SetAttributes(attribute.StringSlice("response.tool_names", toolNames))
	}
}

// RecordToolDispatch records tool execution start on a short-lived child
// span. The span ends immediately so it is exported regardless of whether
// the parent turn span or individual tool spans are later lost.
func RecordToolDispatch(ctx context.Context, toolCount int, toolNames []string) {
	_, span := tracer().Start(ctx, "turn.dispatch_tools")
	defer span.End()
	span.SetAttributes(
		attribute.Int("dispatch.count", toolCount),
	)
	if len(toolNames) > 0 {
		span.SetAttributes(attribute.StringSlice("dispatch.tool_names", toolNames))
	}
}

// RecordToolDispatchDone records tool execution completion on a short-lived
// child span. It captures the number of results and any error encountered
// during the dispatch phase (not individual tool errors).
func RecordToolDispatchDone(ctx context.Context, resultCount int, dispatchErr error) {
	_, span := tracer().Start(ctx, "turn.dispatch_done")
	defer span.End()
	span.SetAttributes(
		attribute.Int("dispatch.results", resultCount),
	)
	if dispatchErr != nil {
		RecordError(span, dispatchErr)
	}
}

// RecordToolGoroutine records a checkpoint inside the tool execution
// goroutine. The span is ended immediately (no defer) so it is exported
// even if the goroutine later blocks.  Without this, a blocked goroutine
// would leave the span dangling and invisible in traces.
// phase is one of: "spawned", "acquire_concurrency", "publish_start", "published".
func RecordToolGoroutine(ctx context.Context, toolName, phase string) {
	_, span := tracer().Start(ctx, "tool.goroutine")
	span.SetAttributes(
		attribute.String("tool.name", toolName),
		attribute.String("tool.phase", phase),
	)
	span.End()
}

// safeString replaces invalid UTF-8 byte sequences with the Unicode
// replacement character so the result is safe for protobuf string fields
// (which require valid UTF-8).
func safeString(s string) string {
	return strings.ToValidUTF8(s, "\uFFFD")
}
