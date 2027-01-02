package agent

import (
	"context"
	"fmt"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/prompts"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// buildTurnRequest runs PrepareStep middleware, builds the ChatRequest
// with MaxTurns/WrapUp logic and JSONMode, and records verbosely if asked.
func (l *runState) buildTurnRequest(ctx context.Context, iter int, messages []types.Message, pipe *pipeline.Pipeline, turnSpan trace.Span) (*pipeline.Step, types.ChatRequest, error) {
	step := &pipeline.Step{
		Messages:      messages,
		Tools:         l.buildToolDefs(),
		Iteration:     iter,
		MaxToolTurns:  l.Config.MaxToolTurns,
		MaxLoopCycles: l.Config.MaxLoopCycles,
		Model:         l.ActiveModel(),
		SystemPrompt:  l.Config.SystemPrompt,
	}

	var err error
	step, err = pipe.RunPrepareStep(ctx, step)
	if err != nil {
		return nil, types.ChatRequest{}, err
	}
	messages = step.Messages

	req := types.ChatRequest{
		Model:    l.ActiveModel(),
		Messages: l.prepareRequestMessages(messages),
		Tools:    l.buildToolsForLevel(),

		// Sampling overrides from the persona (parity W1.4); zero
		// omits the fields on the wire.
		Temperature: l.Config.Temperature,
		TopP:        l.Config.TopP,

		// The session's reasoning-effort selection; empty omits the
		// field (the provider's default).
		ReasoningEffort: l.Config.ReasoningEffort,
	}

	if limit := l.toolTurnCap(); limit > 0 {
		if iter >= limit {
			req.Tools = nil
			if l.Config.OtelEnabled && turnSpan != nil {
				attrs := []attribute.KeyValue{
					attribute.Int("maxturns.limit", l.Config.MaxToolTurns),
					attribute.Int("maxturns.iteration", iter),
				}
				// Budget provenance so a trace answers "who set this
				// budget?" directly (subagent-turn-budget-floors §4.7).
				if l.Config.BudgetTurnsSource != "" {
					attrs = append(attrs, attribute.String("maxturns.source", l.Config.BudgetTurnsSource))
				}
				turnSpan.AddEvent("maxturns.stripped", trace.WithAttributes(attrs...))
			}
			// The wrap-up notice is transient and the stripped request
			// would otherwise carry no explanation at all: the model
			// sees its tools vanish, narrates a next step it cannot
			// take, and the text-only answer ends the turn mid-task.
			l.injectBudgetExhaustedNotice(&req, turnSpan)
		} else if l.Config.WrapUpThreshold > 0 && iter >= limit-l.Config.WrapUpThreshold {
			l.injectWrapUpNotice(&req, turnSpan, limit-iter)
		}
	} else if l.Config.WrapUpThreshold > 0 && iter >= l.Config.MaxLoopCycles-l.Config.WrapUpThreshold {
		l.injectWrapUpNotice(&req, turnSpan, l.Config.MaxLoopCycles-iter)
	}

	// The run-start todo notice (yaah-dax8): a run that begins while the
	// session's todo list still holds non-terminal items tells the model,
	// once, how many remain open and asks it to finish or cancel them. Like
	// the wrap-up notice it is transient — appended to the request only,
	// never persisted — so it nudges without becoming part of the record.
	if iter == 0 && l.Config.OpenTodos != nil {
		if open := l.Config.OpenTodos(); open > 0 {
			req.Messages = append(req.Messages, types.UserMsg(prompts.OpenTodoMessage(open)))
		}
	}

	if l.Config.JSONMode {
		req.ResponseFormat = &types.ResponseFormat{Type: "json_object"}
	}

	return step, req, nil
}

// guardContextBeforeCall applies pre-flight context compaction when the
// estimated token count exceeds the context window or the serialized
// request exceeds the payload byte limit. Returns an error when the
// request ends up empty after compaction (unrecoverable).
func (l *Loop) guardContextBeforeCall(turnCtx context.Context, messages *[]types.Message, req *types.ChatRequest, turnSpan trace.Span) error {
	if l.Config.OtelVerbose && turnSpan != nil {
		observability.RecordConversation(turnSpan, *messages)
	}

	// Compaction is handled by the middleware pipeline (CompactionMiddleware.
	// PrepareStep). guardContextBeforeCall only validates that the request
	// is not empty — it does not trigger compaction. Loop state is synced
	// by runMiddleware's single-writer path (B6); no write here.
	if len(req.Messages) == 0 {
		err := fmt.Errorf("refusing to send empty message list to provider — %d messages after prepare", len(req.Messages))
		if turnSpan != nil {
			observability.RecordError(turnSpan, err)
			turnSpan.End()
		}
		return err
	}
	return nil
}

// recordTurnSpanAttrs populates OTel span attributes for the current
// turn: tool call counts, token usage, and model info.
func (l *Loop) recordTurnSpanAttrs(turnSpan trace.Span, messages []types.Message, msg types.Message, tokensBeforeTurn types.Usage, iter int, streamed bool) {
	toolNames := make([]string, 0, len(msg.ToolCalls))
	for _, tc := range msg.ToolCalls {
		toolNames = append(toolNames, tc.Function.Name)
	}
	turnAttrs := []attribute.KeyValue{
		attribute.Bool("turn.streamed", streamed),
		attribute.Int("turn.iteration", iter),
		attribute.Int("turn.tool_calls", len(msg.ToolCalls)),
		attribute.String("turn.tool_call_names", strings.Join(toolNames, ",")),
		attribute.Int("turn.messages", len(messages)),
		attribute.String("llm.model", l.ActiveModel()),
		attribute.Int("context.window", l.Config.ContextWindow),
		attribute.Int("llm.total_prompt_tokens", l.State.TotalTokens.PromptTokens),
		attribute.Int("llm.total_completion_tokens", l.State.TotalTokens.CompletionTokens),
		attribute.Int("turn.prompt_tokens", l.State.TotalTokens.PromptTokens-tokensBeforeTurn.PromptTokens),
		attribute.Int("turn.completion_tokens", l.State.TotalTokens.CompletionTokens-tokensBeforeTurn.CompletionTokens),
	}
	if l.State.TotalReasoningTokens > 0 {
		turnAttrs = append(turnAttrs, attribute.Int("llm.total_reasoning_tokens", l.State.TotalReasoningTokens))
	}
	if l.State.TotalCachedPromptTokens > 0 {
		turnAttrs = append(turnAttrs, attribute.Int("llm.total_cached_prompt_tokens", l.State.TotalCachedPromptTokens))
	}
	turnSpan.SetAttributes(turnAttrs...)
}

// executeToolPhase merges middleware-synthesized tool results (approval
// denials, inline-limit drops), executes the remaining calls via
// executeAndCollect, and invokes the PostTool middleware step.
// Call filtering itself lives in the pipeline (approval / inline_limit).
func (l *runState) executeToolPhase(turnCtx context.Context, iter int, msg types.Message, messages *[]types.Message, step **pipeline.Step, pipe *pipeline.Pipeline, turnSpan trace.Span) error {
	// MaxInlineToolsPerTurn truncation and approval denials are applied
	// by the pipeline's PostModel middleware (inline_limit / approval),
	// which synthesizes results for stripped calls on step.SynthesizedResults.
	calls := msg.ToolCalls

	if l.Config.OtelVerbose && turnSpan != nil && (*step).InlineDropped > 0 {
		turnSpan.AddEvent("inline.truncated", trace.WithAttributes(
			attribute.Int("inline.dropped", (*step).InlineDropped),
		))
	}

	if l.Config.OtelVerbose && turnSpan != nil {
		names := make([]string, len(calls))
		for i, tc := range calls {
			names[i] = tc.Function.Name
		}
		turnSpan.AddEvent("dispatch.inline", trace.WithAttributes(
			attribute.Int("inline.count", len(calls)),
			attribute.String("inline.tool_names", strings.Join(names, ",")),
		))
	}

	// Middleware (approval, inline_limit, supervisor guard) may have stripped
	// tool calls before dispatch; their synthesized results must enter the
	// conversation ahead of the executed-call results so every
	// tool_call_id on the assistant message is answered. Each stripped call
	// also gets the start/end pair the live view renders: without it the
	// model's batch shows a call the transcript never mentions, while a resume
	// derives a block from the persisted row.
	for _, sc := range (*step).TakeStrippedCalls() {
		l.publishStrippedCall(turnCtx, sc)
	}
	for _, m := range (*step).SynthesizedResults {
		*messages = append(*messages, m)
		l.Persister.Persist(m)
	}
	(*step).SynthesizedResults = nil

	// Approval evidence is consumed once, with this batch. Each call goroutine
	// receives only the grant matching its raw id, name, and arguments.
	grants := (*step).TakeApprovedCalls()
	// A GatePass that still carries GrantRequired is an explicit-allow
	// uncertain command (bash under approval: allow). The tool boundary
	// requires an exact-call grant for its own re-assessment, so attest the
	// same raw identity here; GateAsk commands instead reach this point only
	// after the approval surface recorded their grant.
	for _, tc := range calls {
		d := l.Authorize(tc.Function.Name, tc.Function.Arguments)
		if d.Gate == pipeline.GatePass && d.GrantRequired {
			grants = append(grants, toolcontract.CallGrant{
				CallID: tc.ID,
				Name:   tc.Function.Name,
				Args:   tc.Function.Arguments,
			})
		}
	}
	turnCtx = toolcontract.WithCallGrants(turnCtx, grants)
	toolResults := l.executeAndCollect(turnCtx, calls, messages)
	(*step).Messages = *messages

	var err error
	*step, err = pipe.RunPostTool(turnCtx, toolResults, *step)
	if err != nil {
		if turnSpan != nil {
			turnSpan.End()
		}
		l.State.Messages = *messages
		return err
	}

	return nil
}

// injectWrapUpNotice appends a transient wrap-up notice to the request,
// warning the model that its iteration budget is nearly exhausted so it
// finishes and summarizes before tools are stripped or the run ends.
// The notice lives only in the request — it is never persisted to the
// conversation history, and the countdown updates on each iteration.
func (l *Loop) injectWrapUpNotice(req *types.ChatRequest, turnSpan trace.Span, remaining int) {
	req.Messages = append(req.Messages, types.UserMsg(prompts.WrapUpMessage(remaining)))
	if l.Config.OtelEnabled && turnSpan != nil {
		turnSpan.AddEvent("maxturns.wrap_up", trace.WithAttributes(
			attribute.Int("maxturns.remaining", remaining),
		))
	}
}

// publishStrippedCall publishes the start/end event pair for a call a
// middleware removed before dispatch, so the live view shows the call the
// model's batch contained and settles it with the status its persisted row
// carries (yaah-77f1).
//
// The key is minted by the executed path's own helper from the run's dispatch
// ordinal (toolCallKey), and the ordinal is spent here — before any dispatch
// of this turn — so a stripped call's key cannot collide with an executed
// call's. A delegate's pair is published too: the views already route delegate
// events to the sub-agent pane and draw no tool block for them.
func (l *runState) publishStrippedCall(ctx context.Context, sc pipeline.StrippedCall) {
	if l.broker == nil {
		return
	}
	ordinal := l.toolIDGen.Add(1)
	key := toolCallKey(ctx, ordinal)
	turnID := toolCallScope(ctx)
	name := sc.Call.Function.Name
	args := abbreviateArgs(sc.Call.Function.Arguments, 80)

	l.broker.PublishMustDeliver(&events.ToolStartEvent{
		Key:     key,
		ID:      ordinal,
		CallID:  sc.Call.ID,
		Name:    name,
		Args:    args,
		RawArgs: sc.Call.Function.Arguments,
		TurnID:  turnID,
	})
	end := &events.ToolEndEvent{
		Key:     key,
		ID:      ordinal,
		CallID:  sc.Call.ID,
		Name:    name,
		Args:    args,
		RawArgs: sc.Call.Function.Arguments,
		Result:  sc.Result.Content,
		Outcome: sc.Outcome,
		TurnID:  turnID,
		// The row is the engine's whole report for this call, so what a
		// consumer shows as the outcome is exactly what the model was told.
		ResultBytes: len(sc.Result.Content),
	}
	// A refusal is a failure to the model and renders as one; a call that was
	// merely abandoned carries no error (see types.ToolOutcomeCancelled).
	if sc.Outcome == types.ToolOutcomeError {
		end.Error = sc.Result.Content
		if end.Error == "" {
			// An empty refusal reason is a legal strip (stripDecision); a
			// consumer that settles from Error must not then read the
			// refusal as a success (yaah-77f1).
			end.Error = "tool call refused"
		}
	}
	l.broker.PublishMustDeliver(end)
}

// injectBudgetExhaustedNotice appends the notice used on the iteration
// where the soft tool-turn cap has removed tools. Unlike the wrap-up
// countdown it is not transient in effect: it is the only explanation the
// model gets for the missing tools, so it must state that tool calls
// cannot execute and that this response is the final report.
func (l *Loop) injectBudgetExhaustedNotice(req *types.ChatRequest, turnSpan trace.Span) {
	req.Messages = append(req.Messages, types.UserMsg(prompts.BudgetExhaustedMessage()))
	if l.Config.OtelEnabled && turnSpan != nil {
		turnSpan.AddEvent("maxturns.budget_exhausted_notice")
	}
}

// toolTurnCap returns the effective soft tool-turn cap, or 0 when the cap
// is disabled. The cap is clamped below MaxLoopCycles so the loop always
// keeps one tool-free iteration to produce a final answer.
func (l *Loop) toolTurnCap() int {
	if l.Config.MaxToolTurns <= 0 {
		return 0
	}
	limit := l.Config.MaxToolTurns
	if limit >= l.Config.MaxLoopCycles {
		limit = l.Config.MaxLoopCycles - 1
	}
	return limit
}

// toolTurnsStripped reports whether iter ran with tools removed by the
// soft tool-turn cap.
func (l *Loop) toolTurnsStripped(iter int) bool {
	limit := l.toolTurnCap()
	return limit > 0 && iter >= limit
}
