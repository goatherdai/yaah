package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/jobs"
	"github.com/goatherdai/yaah/internal/observability"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/types"
)

// MaxIterationsError is returned when the agent loop exhausts its configured
// iteration budget without producing a text answer. Use errors.Is with a zero
// value to match:
//
//	errors.Is(err, MaxIterationsError{})
//
// IterationsSource / TurnsSource carry the budget provenance
// (subagent-turn-budget-floors §4.7) when known, so retry guidance can say
// "exhausted 5 iterations (source: call)" instead of a bare count.
type MaxIterationsError struct {
	MaxIter          int
	MaxTurns         int
	IterationsSource string
	TurnsSource      string
}

func (e MaxIterationsError) Error() string {
	msg := fmt.Sprintf("max iterations (%d) reached", e.MaxIter)
	if e.MaxTurns > 0 {
		msg += fmt.Sprintf(" with %d tool turns", e.MaxTurns)
		if e.TurnsSource != "" {
			msg += fmt.Sprintf(" (turns source %s)", e.TurnsSource)
		}
	}
	if e.IterationsSource != "" {
		msg += fmt.Sprintf(" (iterations source %s)", e.IterationsSource)
	}
	return msg
}

func (e MaxIterationsError) Is(target error) bool {
	_, ok := target.(MaxIterationsError)
	return ok
}

// ActiveModel returns the serving model for this loop, tracking a provider
// fallback: the LLM client owns the live route (rotated on fallback) while the
// assembled Loop.Config stays immutable. Before the first call the client's
// model equals the configured one, so this matches the old post-call Config
// sync without mutating the Loop.
func (l *Loop) ActiveModel() string {
	if l.LLM != nil && l.LLM.Model != "" {
		return l.LLM.Model
	}
	return l.Config.Model
}

// activeProviderName is the serving provider label, tracking a fallback via the
// LLM client's live route.
func (l *Loop) activeProviderName() string {
	if l.LLM != nil && l.LLM.ProviderName != "" {
		return l.LLM.ProviderName
	}
	return l.Config.ProviderName
}

// providerError labels a provider failure with the serving provider and
// model. An orchestrator can then attribute a sub-agent outage without
// reading config or probing endpoints. The label degrades gracefully when
// either value is unknown.
func (l *Loop) providerError(err error) error {
	// Prefer the client's live identity: it rotates with the provider on
	// a fallback, so a failed fallback attempt is attributed to the
	// provider and model that actually ran. Config fields describe the
	// last successful attempt and may lag.
	providerName := l.Config.ProviderName
	model := l.Config.Model
	if l.LLM != nil {
		if l.LLM.ProviderName != "" {
			providerName = l.LLM.ProviderName
		}
		if l.LLM.Model != "" {
			model = l.LLM.Model
		}
	}
	label := model
	if providerName != "" {
		if label == "" {
			label = providerName
		} else {
			label = providerName + "/" + label
		}
	}
	if label == "" {
		return fmt.Errorf("provider error: %w", err)
	}
	return fmt.Errorf("provider error [%s]: %w", label, err)
}

// turnError attributes a failed LLM call. When the turn context is already
// done, the call did not fail at the provider — the run's wall-clock budget
// expired (or the caller cancelled). Labeling that as a provider error sends
// operators chasing the wrong service; the sub-agent timeout is configured
// per role and reported by the dispatch layer.
func (l *Loop) turnError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		if err != nil {
			// Keep the provider cause for logs while errors.Is still routes the
			// failure through the deadline/cancellation path.
			return fmt.Errorf("%w: %v", ctxErr, err)
		}
		return ctxErr
	}
	return l.providerError(err)
}

// buildPipeline assembles the middleware pipeline from config. Sub-agent
// loops get the curated sub-agent pipeline; the orchestrator gets the
// full default pipeline.
//
// It also hangs the pipeline's trace middleware on the run state, which is the
// one capability dispatch needs outside the middleware hooks: a call's trace
// declaration is written when the call starts, inside the dispatch, so that
// fact must be reachable from there (yaah-4nsi). Nil when tracing is off.
func (l *runState) buildPipeline() *pipeline.Pipeline {
	pipe := l.newPipeline()
	l.traceMw = pipe.GoatherdTraceMiddleware()
	return pipe
}

func (l *runState) newPipeline() *pipeline.Pipeline {
	if l.pipelineOverride != nil {
		return l.pipelineOverride
	}
	if l.Config.IsSubAgent {
		return pipeline.NewSubAgentPipeline(l.toPipelineConfig())
	}
	return pipeline.NewFromConfig(l.toPipelineConfig())
}

// Compact satisfies the pipeline.Compactor interface (steer-drain
// path). It runs compaction against an isolated state view and returns
// the compacted slice; the middleware assigns it to step.Messages and
// runMiddleware adopts it — l.State.Messages is never written here
// (single-writer invariant, review finding B6).
func (l *Loop) Compact(ctx context.Context, messages []types.Message, threshold float64) []types.Message {
	return l.compactMessagesIsolated(ctx, messages, threshold)
}

// publishSteerIngested tells views that the queued steering input was taken by
// a drain pass, so a row echoed as pending input settles (yaah-1616.7). It is
// published must-deliver: the drain is the only signal that the steer reached
// the model, so a dropped notice leaves a row claiming the steer is still
// queued after the model already read it, and nothing later repairs that.
func (l *runState) publishSteerIngested(entries []promptqueue.Entry) {
	if l.broker == nil {
		return
	}
	l.broker.PublishMustDeliver(&SteerIngestedEvent{Count: len(entries), Entries: entries})
}

// publishFollowUpIngested is the follow-up counterpart — must-deliver for the
// same reason (yaah-1616.7).
func (l *runState) publishFollowUpIngested(entries []promptqueue.Entry) {
	if l.broker == nil {
		return
	}
	l.broker.PublishMustDeliver(&FollowUpIngestedEvent{Count: len(entries), Entries: entries})
}

// toPipelineConfig builds a PipelineConfig from the Loop's current settings.
func (l *runState) toPipelineConfig() pipeline.PipelineConfig {
	// The approve callback is wired only when an approval surface exists
	// (a call-aware bridge or a plain handler). With neither, the
	// middleware's nil-approve branch denies asks as unavailable instead
	// of reporting a user refusal nobody made (yaah-jft9).
	var approve func(ctx context.Context, callID, name, args string) bool
	if l.ApproveCallFn != nil || l.ApproveFn != nil {
		approve = func(ctx context.Context, callID, name, args string) bool {
			humanOnly := toolcontract.HumanOnlyFromContext(ctx)
			if l.ApproveCallFn != nil {
				if humanOnly {
					return l.ApproveCallFn(ctx, callID, name, args)
				}
				return l.ApproveCallFn(ctx, callID, name, abbreviateArgs(args, 120))
			}
			if humanOnly {
				return l.approveToolExact(name, args)
			}
			return l.approveTool(name, args)
		}
	}
	return pipeline.PipelineConfig{
		Steer:               l.Steer,
		FollowUps:           l.FollowUps,
		SteerQueue:          l.SteerQueue,
		FollowUpQueue:       l.FollowUpQueue,
		ContextWindow:       l.Config.ContextWindow,
		CompactionThreshold: l.Config.CompactionThreshold,
		Compactor:           l.CtxMgr,
		SteerDrain: func(ctx context.Context, messages []types.Message) []types.Message {
			return l.Compact(ctx, messages, 0)
		},
		SteerIngested:     l.publishSteerIngested,
		FollowUpIngested:  l.publishFollowUpIngested,
		ApprovalAuthorize: l.Authorize,
		ApprovalApprove:   approve,
		ApprovalEmitDeny: func(name, args, errMsg string) {
			if l.Hooks == nil {
				return
			}
			l.Hooks.Emit(HookEvent{Event: events.ToolStart, ToolName: name, ToolArgs: args})
			l.Hooks.Emit(HookEvent{Event: events.ToolEnd, ToolName: name, ToolArgs: args, ToolError: errMsg, ToolResult: errMsg})
		},
		LoopDetectCount:          l.Config.LoopDetectCount,
		LoopDetectWindow:         l.Config.LoopDetectWindow,
		IntentSteerAfter:         l.Config.IntentSteerAfter,
		IntentHaltAfter:          l.Config.IntentHaltAfter,
		EvidenceGuardNudge:       l.Config.EvidenceGuardNudge,
		EvidenceGuardHalt:        l.Config.EvidenceGuardHalt,
		MaxToolConcurrency:       l.Config.MaxToolConcurrency,
		MaxInlineToolsPerTurn:    l.Config.MaxInlineToolsPerTurn,
		ToolConc:                 l.toolConcurrency,
		MaxSubAgentConcurrency:   l.Config.MaxSubAgentConcurrency,
		PromptCaching:            l.Config.PromptCaching,
		ConsolidateTurnsInterval: l.Config.ConsolidateTurnsInterval,
		ConsolidateItersInterval: l.Config.ConsolidateItersInterval,
		ConsolidateDispatch: func(ctx context.Context, kind string) {
			if l.ConsolidateFn != nil {
				l.ConsolidateFn(ctx, kind)
			}
		},
		Pruner:          l.CtxMgr.Pruner,
		PruneHooks:      l.pruneHooks(),
		ConflictTracker: l.ConflictTracker,
		ConflictOnCheck: func(ctx context.Context, model string, turn int) {
			if l.Hooks == nil {
				return
			}
			l.Hooks.Emit(HookEvent{Event: events.ConflictCheck, Turn: turn, Model: model})
		},
		ConflictOnFound: func(ctx context.Context, model string, turn int, report string, fileCount int) {
			if l.Hooks != nil {
				l.Hooks.Emit(HookEvent{Event: events.ConflictDetect, Turn: turn, Model: model, ConflictFiles: fileCount})
			}
			if span := trace.SpanFromContext(ctx); span.IsRecording() {
				span.SetAttributes(attribute.Int("conflict.files", fileCount))
				span.AddEvent("conflict.detected", trace.WithAttributes(
					attribute.Int("conflict.files", fileCount),
				))
			}
		},
		ConflictPersist: func(msg types.Message) {
			if l.Persister != nil {
				l.Persister.Persist(msg)
			}
		},

		SessionID:       l.Config.SessionID,
		TraceStore:      l.Config.TraceStore,
		RetainedContext: l.Config.RetainedContext,
		// The blocking pre-dispatch guard (adoption plan B2) rides the
		// sub-agent pipeline; the orchestrator pipeline ignores it. The
		// role's resolved shell allowlist rides with it so the guard
		// narrows to this dispatch's role rather than the global default.
		DestructiveGuard:  l.Config.DestructiveGuard,
		ShellGuardAllow:   l.Config.ShellGuardAllow,
		ShellGuardDenyRec: l.Config.ShellGuardDenyRec,
		// A sub-agent write whose capture cannot be written still has to reach
		// the advisory rules, so the loss is reported to the same service the
		// guard above comes from (yaah-4nsi review r2).
		CaptureLost: l.Config.CaptureLost,
	}
}

// lastAssistantText returns the content of the most recent assistant message
// that carried text, or "" when none did. A deadline between turns keeps it as
// the run's partial result, the same honesty the turn-error path gives a
// streamed partial; it is never appended to the conversation.
func lastAssistantText(messages []types.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "assistant" && messages[i].Content != "" {
			return messages[i].Content
		}
	}
	return ""
}

// Run executes the full conversation loop for a single user message
// using the middleware pipeline. Each Run creates its own per-run state, so a
// reused Loop never lazily repairs collaborators and gets a fresh event
// generation (finding A4 / F2 / F9).
func (l *Loop) Run(ctx context.Context, userInput string) (response string, runErr error) {
	if l.validationErr != nil {
		return "", l.validationErr
	}
	return l.newRunState().runInput(ctx, userInput, nil)
}

// RunWithParts executes one turn whose user message carries multimodal
// parts (image/audio from ACP prompt blocks). userInput stays the
// display text: it is what hooks, traces, and the transcript record,
// while parts are what the providers receive.
func (l *Loop) RunWithParts(ctx context.Context, userInput string, parts []types.ContentPart) (response string, runErr error) {
	if len(parts) == 0 {
		return l.Run(ctx, userInput)
	}
	if l.validationErr != nil {
		return "", l.validationErr
	}
	return l.newRunState().runInput(ctx, userInput, parts)
}

func (l *runState) runInput(ctx context.Context, userInput string, parts []types.ContentPart) (response string, runErr error) {
	// Refuse an invalid assembly rather than silently repairing it: a Loop
	// built without a model surfaces the missing model here (the vendor
	// default is gone).
	if l.validationErr != nil {
		return "", l.validationErr
	}
	// turnID is the stable per-interaction cross-link shared by the OTel
	// spans, the persisted messages, and the Goatherd turn facts of this
	// prompt-to-answer exchange.
	turnID := newTurnID()
	if l.Config.OtelEnabled {
		var rootSpan trace.Span
		ctx, rootSpan = observability.StartPrompt(ctx, l.Config.SessionID, turnID, userInput)
		defer func() {
			if runErr != nil {
				observability.RecordError(rootSpan, runErr)
			}
			rootSpan.End()
		}()
	}
	if l.Persister != nil {
		traceID := ""
		if l.Config.OtelEnabled {
			traceID = observability.TraceIDFromContext(ctx)
		}
		l.Persister.SetTurnContext(traceID, turnID)
	}
	// Tool-call identity (yaah-77f1): every tool start/end event this run
	// emits carries a key unique for the whole session, composed from this
	// interaction's ID. A fresh Loop is built per prompt, so the dispatch
	// ordinal alone repeats across prompts and can never be an identity.
	return l.runMiddleware(withToolCallScope(ctx, turnID), userInput, turnID, parts)
}

// runMiddleware executes the agent loop using the middleware pipeline.
func (l *runState) runMiddleware(ctx context.Context, userInput, turnID string, parts []types.ContentPart) (response string, runErr error) {
	defer l.publishDone(&response, &runErr)
	defer l.teardown(&runErr)

	// Release unused turn checkpoints when the Run ends, success or
	// failure — restores consume their own checkpoints as they happen.
	if l.turnCheckpointActive() {
		defer func() {
			if err := l.Config.TurnCheckpointer.Prune(ctx); err != nil {
				slog.Debug("turn_checkpoint: final prune failed", "err", err)
			}
			l.State.TurnCheckpoints = nil
		}()
	}

	// Register the loop's broker event hooks on the session-scoped
	// background manager so background sub-agents emit live
	// SubAgentStart/End events while this loop is active. Cleared on
	// return so jobs that finish between Runs do not publish to a
	// retired broker. Usage attribution lives on the manager (session
	// scope) and is therefore never lost.
	//
	// Wired only after the per-run state has armed this Run's broker, so the
	// hook closures observe the final run-scoped event generation (F9).
	l.wireBackgroundHooks()
	defer l.unwireBackgroundHooks()
	// Per-Run signal: a previous Run's budget end must not color this one.
	l.State.TurnBudgetExhausted = false
	l.initMessages(userInput, parts)

	// messages is the authoritative working copy of the conversation for
	// this Run. l.State.Messages has exactly two writers: the deferred
	// sync below (every exit path) and the end-of-iteration sync so
	// mid-run readers (diagnostics, UI usage, checkpoints) see fresh
	// state. Compaction results are adopted explicitly from the LLM
	// client's return path (review finding B6).
	messages := l.State.Messages
	defer func() { l.State.Messages = messages }()

	// A deliberate stop (see ErrRunHalted) classifies the run's outcome
	// before the teardown and publishDone defers see it (LIFO: registered
	// last, runs first). The partial answer is sealed into the
	// conversation with an interrupted marker — a cancelled call's
	// partial is returned today but never appended, so the session and
	// the resumed transcript lose it — and the run's error becomes the
	// halt sentinel so surfaces report an interruption, not a failed
	// provider call.
	defer func() {
		if !RunHalted(ctx) {
			return
		}
		if response != "" {
			sealed := types.Message{Role: "assistant", Content: response + HaltedContentSuffix}
			messages = append(messages, sealed)
			if l.Persister != nil {
				l.Persister.Persist(sealed)
			}
		}
		runErr = ErrRunHalted
	}()
	pipe := l.buildPipeline()
	traceMw := pipe.GoatherdTraceMiddleware()

	for {
		for iter := 0; iter < l.Config.MaxLoopCycles; iter++ {
			turnStart := time.Now()
			if traceMw != nil {
				traceMw.SetTurnContext(turnID)
				traceMw.StartTurn(ctx, iter, l.ActiveModel(), userInput)
			}

			select {
			case <-ctx.Done():
				if traceMw != nil {
					traceMw.FailTurn(ctx, iter, ctx.Err())
				}
				// A deadline between turns keeps the model's last completed
				// text as the partial result — an assistant turn that carried
				// real analysis alongside its tool calls must not be discarded
				// (yaah-szyp). Returned, not appended, like the turn-error
				// partial. Cancellation keeps the empty result.
				if ctx.Err() == context.DeadlineExceeded {
					return lastAssistantText(messages), ctx.Err()
				}
				return "", ctx.Err()
			default:
			}

			if l.Heartbeat != nil {
				l.Heartbeat(ctx)
			}

			// Snapshot workspace + conversation before the model turn so
			// a failed turn can be rewound to this point.
			l.checkpointTurn(ctx, messages)

			l.Hooks.Emit(HookEvent{
				Event:  events.TurnStart,
				Prompt: userInput,
				Turn:   iter,
				Model:  l.ActiveModel(),
			})

			var turnSpan trace.Span
			turnCtx := ctx
			if l.Config.OtelEnabled {
				turnCtx, turnSpan = observability.StartTurn(ctx, iter, turnID, userInput)
			}

			step, req, err := l.buildTurnRequest(ctx, iter, messages, pipe, turnSpan)
			if err != nil {
				// The turn ends here: end its span so a PrepareStep halt
				// (intent_loop, middleware errors) does not leak the trace.
				if turnSpan != nil {
					observability.RecordError(turnSpan, err)
					turnSpan.End()
				}
				if traceMw != nil {
					traceMw.FailTurn(ctx, iter, err)
				}
				return "", err
			}
			messages = step.Messages

			if traceMw != nil {
				traceMw.RecordSessionContext(ctx, l.traceSessionContext(step, pipe))
			}

			if err := l.guardContextBeforeCall(turnCtx, &messages, &req, turnSpan); err != nil {
				if traceMw != nil {
					traceMw.FailTurn(ctx, iter, err)
				}
				return "", err
			}

			tokensBeforeTurn := l.State.TotalTokens
			llmStart := time.Now()

			result, err := l.LLM.Call(turnCtx, req)
			if err != nil {
				// A failed call can still have billable usage: the exhausted
				// attempt captured in RecoveryUsage and the final failing
				// attempt in Usage. Account for both before returning; there
				// is no successful response to set context occupancy from.
				l.foldFailedCallUsage(result)
				if turnSpan != nil {
					observability.RecordError(turnSpan, err)
					turnSpan.End()
				}
				// Adopt overflow-recovery compaction even on failure: the
				// compacted baseline was already persistence-rebased, so
				// the in-memory state must match it (B6).
				if result.Compacted {
					messages = result.CompactedMessages
				}
				if traceMw != nil {
					traceMw.FailTurn(ctx, iter, err)
				}
				// Keep whatever the model streamed before the failure. A deadline
				// that lands mid-completion otherwise turns "almost done" into an
				// empty result, and the dispatcher cannot tell a lost partial from
				// a model that said nothing. Callers decide whether to show it; it
				// is not appended to the conversation.
				return result.Message.Content, l.turnError(turnCtx, err)
			}
			msg := result.Message

			// Adopt overflow-recovery compaction (or trimming) at the
			// defined compaction point — Call never mutates loop state
			// directly (B6).
			if result.Compacted {
				messages = result.CompactedMessages
			}

			// Short-lived diagnostic span — survives parent crash.
			observability.RecordTurnResponse(turnCtx, len(msg.Content), len(msg.ToolCalls),
				toolCallNames(msg.ToolCalls), result.FinishReason)

			// The LLM client owns the live serving route (it rotates on a
			// fallback); the assembled Loop is never mutated. Reads of the
			// serving model/provider go through ActiveModel/activeProviderName.
			l.addUsage(result.Usage)
			l.addRecoveryUsage(result.RecoveryUsage)
			l.State.LastFinishReason = result.FinishReason
			l.State.LastResponseModel = result.ResponseModel

			// A provider can emit the same tool_use id twice in one
			// response, or re-use an id the conversation already carries
			// (DSML recovery also restarts its id sequence on resume).
			// Two calls sharing an id produce two tool results for one
			// tool_use, and the provider rejects every later request
			// with 400 "each tool_use must have a single result".
			// Rename collisions before the message is dispatched,
			// persisted, or replayed.
			var renamedIDs []string
			msg, renamedIDs = dedupeToolCallIDs(messages, msg)
			if len(renamedIDs) > 0 {
				slog.Warn("provider emitted duplicate tool_use ids; renamed the collisions",
					"provider", l.activeProviderName(),
					"model", l.ActiveModel(),
					"ids", strings.Join(renamedIDs, ","))
			}

			// Bound the message before it joins the conversation: the
			// appended copy is what re-enters the next prompt, and the
			// persisted row must match it (yaah-hge6).
			msg = CapAssistantContent(msg)
			messages = append(messages, msg)
			l.Persister.Persist(msg)
			if traceMw != nil {
				traceMw.RecordAssistant(ctx, &msg, iter)
			}

			observability.RecordLLMCall(turnCtx, time.Since(llmStart), result.Usage.PromptTokens, result.Usage.CompletionTokens)

			if turnSpan != nil {
				l.recordTurnSpanAttrs(turnSpan, messages, msg, tokensBeforeTurn, iter, result.Streamed)
			}

			if len(msg.ToolCalls) == 0 {
				if turnSpan != nil {
					turnSpan.End()
				}
				// A tool-free iteration means the soft cap stripped
				// tools: the text is a budget end, not a model-chosen
				// finish. ACP surfaces this as max_turn_requests.
				l.State.TurnBudgetExhausted = l.toolTurnsStripped(iter)
				l.State.Messages = messages // end-of-iteration sync; the deferred write covers the return
				observability.RecordAgentTurn(turnCtx, time.Since(turnStart))
				if traceMw != nil {
					traceMw.EndTurn(ctx, iter, result.Usage.PromptTokens, result.Usage.CompletionTokens)
				}
				return msg.Content, nil
			}

			if result.Streamed && msg.Content != "" && l.broker != nil {
				l.broker.PublishMustDeliver(&FlushEvent{Content: msg.Content})
			}

			step, err = pipe.RunPostModel(ctx, &msg, step)
			if err != nil {
				if traceMw != nil {
					traceMw.FailTurn(ctx, iter, err)
				}
				return "", err
			}

			observability.RecordToolDispatch(turnCtx, len(msg.ToolCalls),
				toolCallNames(msg.ToolCalls))

			err = l.executeToolPhase(turnCtx, iter, msg, &messages, &step, pipe, turnSpan)
			observability.RecordToolDispatchDone(turnCtx, len(msg.ToolCalls), err)
			if err != nil {
				if traceMw != nil {
					traceMw.FailTurn(ctx, iter, err)
				}
				guidance := fmt.Sprintf(turnFailureGuidanceFormat, err)
				if l.restoreLastTurnCheckpoint(ctx, &messages, guidance) {
					if turnSpan != nil {
						turnSpan.End()
					}
					continue
				}
				return "", err
			}

			if turnSpan != nil {
				turnSpan.End()
			}

			observability.RecordAgentTurn(turnCtx, time.Since(turnStart))

			messages = step.Messages
			for i := l.Persister.MsgIdx(); i < len(messages); i++ {
				l.Persister.Persist(messages[i])
			}
			l.State.Messages = messages // end-of-iteration sync (single deferred write covers exits)
		}
		// max iterations reached — ask whether to continue
		if l.ContinueAfterMaxIter == nil || !l.ContinueAfterMaxIter() {
			// Rewind the last turn and retry with a fresh budget until
			// the restore cap is hit; then fall through to the error.
			if l.restoreLastTurnCheckpoint(ctx, &messages, exhaustionGuidance) {
				continue
			}
			err := MaxIterationsError{
				MaxIter:          l.Config.MaxLoopCycles,
				MaxTurns:         l.Config.MaxToolTurns,
				IterationsSource: l.Config.BudgetIterationsSource,
				TurnsSource:      l.Config.BudgetTurnsSource,
			}
			l.State.TurnBudgetExhausted = true
			if traceMw != nil {
				traceMw.FailTurn(ctx, l.Config.MaxLoopCycles, err)
			}
			return "", err
		}
	}
}

// wireBackgroundHooks registers the loop's broker as the event sink for
// background sub-agent start/end events while this loop is active. It is
// a no-op when no background manager is attached or no broker exists.
func (l *runState) wireBackgroundHooks() {
	if l.BackgroundJobs == nil {
		return
	}
	l.BackgroundJobs.SetLoopHooks(
		func(id, role, model, prompt string, world jobs.SubAgentWorld) {
			evt := &SubAgentStartEvent{
				SubAgentID: id, Role: role, Model: model, Prompt: prompt,
				World: world.Resolved, WorldDegraded: world.Degraded, WorldReason: world.Reason,
			}
			if l.broker != nil && l.broker.TryPublishMustDeliver(evt) {
				return
			}
			l.BackgroundJobs.NotifySessionStart(id, role, model, prompt, world)
		},
		func(id, role, model, prompt, result string, dur time.Duration, err string, world jobs.SubAgentWorld) {
			evt := &SubAgentEndEvent{
				SubAgentID: id, Role: role, Model: model, Prompt: prompt,
				Duration: dur, Error: err, Result: result,
				World: world.Resolved, WorldDegraded: world.Degraded, WorldReason: world.Reason,
			}
			if l.broker != nil && l.broker.TryPublishMustDeliver(evt) {
				return
			}
			l.BackgroundJobs.NotifySessionEnd(id, role, model, prompt, result, dur, err, world)
		},
	)
}

// toolCallNames extracts the function names from a slice of tool calls.
func toolCallNames(calls []types.ToolCall) []string {
	names := make([]string, len(calls))
	for i, tc := range calls {
		names[i] = tc.Function.Name
	}
	return names
}

// unwireBackgroundHooks clears the loop-scoped event hooks so background
// jobs finishing between Runs do not publish to a retired broker. Usage
// attribution (OnUsage) is session-scoped on the manager and is left
// intact.
func (l *runState) unwireBackgroundHooks() {
	if l.BackgroundJobs == nil {
		return
	}
	l.BackgroundJobs.SetLoopHooks(nil, nil)
}
