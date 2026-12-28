package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/agent/errorclassify"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/types"
)

// Client wraps a provider with streaming, retry, and fallback logic.
type Client struct {
	Provider         Provider
	FallbackProvider Provider

	// Breaker is the shared per-credential health registry. Nil disables
	// health accounting for directly-constructed clients and tests; the
	// composition root injects the process-wide registry into production loops.
	Breaker *providerhealth.Registry

	// swappedFromPrimary records that a fallback swap happened in ANY
	// earlier Call. Unlike the per-Call swap guard, this persists across
	// turns: after the swap, c.Provider stays on the fallback for every
	// later turn, so the replayed mixed history keeps failing on thinking-
	// mode endpoints — and the classifier must keep naming the swap as the
	// cause on every subsequent turn, not just the first (yaah-31j).
	//
	// The swap can also be triggered for reasons that have nothing to do with
	// thinking blocks (a degenerate repetition loop, for one), so the flag is
	// a fact about the provider, not a diagnosis: a later error whose text
	// points at reasoning-strip advice may have been caused by an unrelated
	// swap, and the advice names a fix that has already been applied.
	swappedFromPrimary bool
	// ProviderName / FallbackProviderName label the two providers in
	// error envelopes. They are swapped together with Provider and
	// FallbackProvider so a failed attempt is attributed to the provider
	// that actually served it.
	ProviderName         string
	FallbackProviderName string
	Model                string
	FallbackModel        string
	MaxRetries           int
	RetryBackoff         time.Duration
	ContextWindow        int
	SessionID            string
	// SessionIDFn stamps the session ID onto the context of every Call so
	// providers can set affinity headers. Nil leaves the context untouched.
	// Injected by the caller: the LLM seam must not import the provider
	// package to do this itself (yaah-9RCG).
	SessionIDFn func(ctx context.Context, sessionID string) context.Context
	OnToken     TokenCallback
	OnThinking  ThinkingCallback
	// OnStreamUsage, when set, observes the aggregate stream usage after
	// each provider usage chunk. It never changes the returned usage or
	// billing fold; the caller must not accumulate these snapshots.
	OnStreamUsage  StreamUsageCallback
	Compact        CompactFunc
	Trim           TrimFunc
	OtelEnabled    bool
	OtelVerbose    bool
	StripReasoning func() // called to permanently strip reasoning from session history
	replayCount    int    // tracks empty-response replays within a single Call

	// Heartbeat reports liveness for the running call. Injected by the
	// caller so this seam does not reach into the tool layer (yaah-9RCG).
	// Nil means "emit no liveness signal".
	Heartbeat func(ctx context.Context)

	// HeartbeatInterval throttles the sub-agent liveness heartbeats
	// emitted while a stream is being consumed. Zero means 5s. Tests
	// shorten it to observe per-chunk heartbeats.
	HeartbeatInterval time.Duration

	// OnMessagesReplaced, when non-nil, is invoked after a recovery inside
	// Call replaces the replayed message list wholesale — currently only the
	// provider-swap trim. The loop wires it to its persistence rebase so the
	// stored transcript and message cursor match the baseline the loop
	// adopts; without it the DB keeps the discarded rows and a resumed
	// session reloads the foreign history the trim just dropped (yaah-1109
	// review).
	OnMessagesReplaced func(msgs []types.Message)

	// CanonicalMessages, when non-nil, returns the loop's conversation for
	// the current turn: before the request-only transforms (pruning, orphan
	// repair) and without the transient wrap-up/budget notice buildTurnRequest
	// appends after the user prompt. The swap trim needs it because the
	// request alone cannot name the operator's current request once a notice
	// is the last user message in the payload (yaah-1109 review).
	CanonicalMessages func() []types.Message

	prematureCount int // tracks premature-stream-close replays within a single Call
	dialectSeq     int // monotonic ID counter for dialect-recovered tool calls
}

// CallResult holds the outcome of a single LLM call. Response metadata
// (FinishReason, ResponseModel) is kept separate from the message so it
// never pollutes the conversation history or gets persisted to the DB.
//
// Compacted/CompactedMessages carry overflow-recovery compaction (or
// trimming) performed by the CompactFunc/TrimFunc during Call back to
// the loop, so it can adopt the compacted conversation at the iteration
// boundary instead of the compaction mutating loop state from inside
// Call (review finding B6).
type CallResult struct {
	Message  types.Message
	Streamed bool
	Usage    types.Usage
	// RecoveryUsage is usage billed by an attempt that was replayed after
	// output-budget exhaustion. It is kept separate from Usage because the
	// loop must add it to session totals without replacing LastPromptTokens
	// (which describes the final attempt's conversation occupancy).
	RecoveryUsage     types.Usage
	FinishReason      string
	ResponseModel     string
	Compacted         bool
	CompactedMessages []types.Message
}

// maxStripReasoningAttempts bounds how many times Call strips reasoning
// content and replays the request. A provider that keeps rejecting the
// stripped payload falls through to the classified retry path (bounded by
// MaxRetries) instead of spinning forever (finding A2).
const maxStripReasoningAttempts = 3

const (
	// outputBudgetRetryCeiling bounds the doubled cap so an already
	// generous explicit max_tokens cannot overflow into a value the model
	// rejects outright.
	outputBudgetRetryCeiling = 65536
)

// OutputBudgetProvider is implemented by providers that can report the
// output-token cap they will apply to a request. After output-budget
// exhaustion the retry ladder must double that effective cap — reading
// req.MaxTokens alone is not enough because providers fill an unset value
// with their own default internally.
//
// OutputTokenCeiling reports the largest cap the provider considers safe
// for the request, or 0 when it cannot say. Providers with a known-safe
// floor (native Anthropic) return it so the retry cannot raise the cap past
// what older models accept.
type OutputBudgetProvider interface {
	EffectiveMaxTokens(req types.ChatRequest) int
	OutputTokenCeiling(req types.ChatRequest) int
}

// raisedOutputBudget returns the output cap to use for the single
// budget-raising retry. ok is false when the effective cap is unknown or
// already at its ceiling: without a known starting point, an explicit
// floor could actually ask for fewer tokens than the attempt that failed.
func raisedOutputBudget(provider Provider, req types.ChatRequest) (int, bool) {
	current := req.MaxTokens
	if current <= 0 {
		obp, ok := provider.(OutputBudgetProvider)
		if !ok {
			return 0, false
		}
		current = obp.EffectiveMaxTokens(req)
		if current <= 0 {
			return 0, false
		}
	}
	next := current * 2
	if obp, ok := provider.(OutputBudgetProvider); ok {
		if ceiling := obp.OutputTokenCeiling(req); ceiling > 0 && next > ceiling {
			next = ceiling
		}
	}
	if next > outputBudgetRetryCeiling {
		next = outputBudgetRetryCeiling
	}
	if next <= current {
		return 0, false
	}
	return next, true
}

// swapToFallback rotates the client to its fallback provider/model once,
// swapping identity labels in lockstep. The previous provider becomes the
// fallback so a later swap can return to it.
func (c *Client) swapToFallback(req *types.ChatRequest) {
	c.Provider, c.FallbackProvider = c.FallbackProvider, c.Provider
	c.ProviderName, c.FallbackProviderName = c.FallbackProviderName, c.ProviderName
	oldModel := c.Model
	if c.FallbackModel != "" {
		c.Model = c.FallbackModel
		req.Model = c.FallbackModel
	}
	c.FallbackModel = oldModel
}

// Call sends a chat request and returns the result. It handles retries,
// provider rotation on credential errors, and context compaction on overflow.
func (c *Client) Call(ctx context.Context, req types.ChatRequest) (CallResult, error) {
	// Inject session ID into context so providers can set affinity headers.
	// The injection function is supplied by the caller: this package does
	// not know which package owns the provider context key (yaah-9RCG).
	if c.SessionIDFn != nil {
		ctx = c.SessionIDFn(ctx, c.SessionID)
	}

	var lastResult CallResult
	var lastErr error
	var lastClassified errorclassify.ClassifiedError
	compactAttempts := 0
	stripAttempts := 0
	providerSwapped := false
	// swapTrimmed bounds the yaah-1109 history trim to one per Call: a
	// provider still rejecting the trimmed payload cannot be served from
	// this session at all, and the replay would only re-send the same
	// request.
	swapTrimmed := false
	respFormatDropped := false
	outputBudgetRaised := false
	var outputBudgetErr error
	c.replayCount = 0
	c.prematureCount = 0

	// Overflow-recovery compaction/trim replaces req.Messages in place;
	// the final slice is attached to every CallResult (success or error)
	// so the loop adopts it at its defined compaction point (B6).
	var compactedMessages []types.Message
	var recoveryUsage types.Usage
	compacted := false
	attach := func(r CallResult) CallResult {
		r.Compacted = compacted
		r.CompactedMessages = compactedMessages
		r.RecoveryUsage = recoveryUsage
		return r
	}

	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		// Re-evaluate health on every attempt: a fallback swap changes the
		// credential that will serve this request, and a cooldown may elapse
		// while an earlier attempt is backing off (yaah-mwfn.5).
		healthKey := breakerKey(c.Provider, c.ProviderName)
		healthPermit, healthAllowed := c.admitBreaker(healthKey)
		if !healthAllowed {
			if c.FallbackProvider != nil && !providerSwapped {
				slog.Debug("llm breaker: provider open; swapping to fallback",
					"provider", c.ProviderName, "fallback", c.FallbackProviderName)
				c.swapToFallback(&req)
				providerSwapped = true
				c.swappedFromPrimary = true
				attempt--
				continue
			}
			// Never return an empty ordering: with no eligible alternative,
			// one more attempt is preferable to stalling the engine. Force
			// supplies a permit unless an active half-open probe already owns
			// the health decision; that probe must not be overwritten.
			slog.Debug("llm breaker: no eligible provider; admitting one attempt",
				"provider", c.ProviderName)
			healthPermit = c.forceBreaker(healthKey)
		}

		// Per-attempt liveness ping marks the attempt boundary; the wait
		// ticker (startWaitHeartbeat) covers the long silent windows
		// within an attempt (yaah-1ep).
		c.beat(ctx)

		var result CallResult
		var err error

		if sp, ok := c.Provider.(StreamProvider); ok && c.OnToken != nil {
			var msg types.Message
			var finishReason, responseModel string
			var streamUsage types.Usage
			msg, finishReason, responseModel, streamUsage, err = c.runStream(ctx, sp, req)
			result = CallResult{
				Message:       msg,
				Streamed:      true,
				Usage:         streamUsage,
				FinishReason:  finishReason,
				ResponseModel: responseModel,
			}
		} else {
			stopHB := c.startWaitHeartbeat(ctx)
			var resp *types.ChatResponse
			resp, err = c.Provider.Send(ctx, req)
			stopHB()
			if err == nil {
				result.Usage = captureUsage(resp)
				result.Streamed = false
				if len(resp.Choices) == 0 {
					err = fmt.Errorf("no choices in response")
				} else {
					msg := resp.Choices[0].Message
					result.FinishReason = resp.Choices[0].FinishReason
					result.ResponseModel = resp.Model

					if msg.Content == "" && msg.Refusal != "" {
						msg.Content = msg.Refusal
					}

					if msg.ReasoningContent != "" && c.OnThinking != nil {
						c.OnThinking(msg.ReasoningContent)
					}

					finalMsg, ferr := finalizeMessage(msg, resp.Choices[0].FinishReason, &c.dialectSeq, req.Tools, "non-streaming")
					if ferr != nil {
						err = ferr
					} else {
						result.Message = finalMsg
					}
				}
			}
		}

		if err == nil {
			// An HTTP-successful refusal is still neutral health evidence: it
			// must not reset a transient streak or clear a half-open breaker.
			// It does fail over for this call when an alternative exists; with
			// no fallback the historical refusal response is returned unchanged.
			if result.Message.Refusal != "" {
				c.recordBreakerNeutral(healthPermit)
				if c.FallbackProvider != nil && !providerSwapped {
					c.swapToFallback(&req)
					providerSwapped = true
					c.swappedFromPrimary = true
					attempt--
					continue
				}
			} else {
				c.recordBreakerSuccess(ctx, healthPermit)
			}
			return attach(result), nil
		}

		lastResult = result
		lastErr = err

		// StatusCode is extracted inside Classify from typed provider
		// errors (providers.APIError); string parsing is gone.
		meta := errorclassify.ErrorMeta{
			NumMessages: len(req.Messages),
			Provider:    c.ProviderName,
			Model:       req.Model,
			// yaah-31j: a thinking-mode endpoint demanding replayed thinking
			// blocks cannot consume history produced by the swapped-out
			// primary. The classifier splits its advice on the swap state,
			// which persists across turns on the client.
			ProviderSwapped: c.swappedFromPrimary,
		}
		classified := errorclassify.Classify(err, meta)
		lastClassified = classified
		// The classified retry ladder is the single health writer. Record
		// against the provider that served this attempt, before any fallback
		// swap changes c.Provider and c.ProviderName.
		c.recordBreakerFailure(ctx, healthPermit, err, classified)

		// A repeated-token loop is deterministic, not a flake: the same model
		// handed the same prompt runs the same loop, so an unchanged replay
		// only buys another 40 minutes of wall clock (yaah-wbew). Allow the
		// one recovery that can actually help — swapping to the fallback
		// provider — and otherwise surface the typed error with the repeated
		// token and count. Handled before the empty-degenerate and
		// premature-close ladders, which would replay on the same provider.
		if errors.Is(err, ErrDegenerateRepetition) {
			if c.FallbackProvider != nil && !providerSwapped {
				c.swapToFallback(&req)
				providerSwapped = true
				c.swappedFromPrimary = true
				attempt--
				continue
			}
			return attach(result), err
		}

		if isDegenerateStream(err) && c.replayCount < 2 {
			c.replayCount++
			attempt--
			continue
		}

		if isDegenerateStream(err) && c.FallbackProvider != nil && !providerSwapped {
			c.swapToFallback(&req)
			providerSwapped = true
			c.swappedFromPrimary = true
			attempt--
			continue
		}

		// Premature stream close: the connection was cut before the
		// finish_reason chunk, so the partial response was discarded.
		// Replay the unchanged request immediately (a fresh connection
		// usually succeeds), then rotate to the fallback provider once —
		// the same ladder as degenerate streams. Remaining failures fall
		// through to the classified retry path below.
		if errors.Is(err, ErrPrematureStreamClose) && c.prematureCount < 2 {
			c.prematureCount++
			attempt--
			continue
		}
		if errors.Is(err, ErrPrematureStreamClose) && c.FallbackProvider != nil && !providerSwapped {
			c.swapToFallback(&req)
			providerSwapped = true
			c.swappedFromPrimary = true
			attempt--
			continue
		}

		// yaah-1109: the swap moved the session onto a thinking-mode endpoint
		// that cannot consume the swapped-out primary's history. Its assistant
		// turns carry no reasoning signature, so the request omits the thinking
		// blocks the endpoint demands and it answers 400 asking for them back.
		// Neither remedy the classifier knows helps: stripping is the opposite
		// of what it asks, and no config change applies once thinking is already
		// on. The one recovery that needs no provider cooperation is to stop
		// replaying the foreign turns — a turn that is never sent needs no
		// reasoning replayed with it — so the request is cut back to the current
		// user turn and replayed. Trimming beats dead-ending the session: a
		// fallback that cannot be used is worth little, and the current user
		// message is all the new provider needs. The trimmed baseline is reported
		// through Compacted so the loop adopts it and later turns do not fail
		// this way once per turn. When there is nothing to trim (no assistant
		// turns, or no user turn to cut back to) the swap cannot be rescued and
		// the abort below surfaces the swap diagnosis.
		//
		// Two further conditions gate the adoption. The cut lands on the
		// operator's own request, located against canonical history because a
		// transient wrap-up/budget notice is a user-role message sitting after
		// it, and the trimmed history must be one the endpoint can actually
		// replay: a swap that fired mid-tool-loop keeps the current turn's own
		// unsigned assistant turns, so that payload would be refused for the
		// same reason and adopting it would replace the session baseline with a
		// history that still cannot be served, hiding the swap diagnosis behind
		// a second identical 400. Both refusals fall through to the abort
		// below.
		if classified.Reason == errorclassify.ReasonThinkingModeRequired && c.swappedFromPrimary && !swapTrimmed &&
			hasUnsignedAssistantTurns(req.Messages) {
			var canonical []types.Message
			if c.CanonicalMessages != nil {
				canonical = c.CanonicalMessages()
			}
			trimmed, ok := agentctx.TrimToCurrentUserTurn(req.Messages, canonical)
			if ok && !hasUnsignedAssistantTurns(trimmed) {
				// Loud, in the same channel as the response_format drop: silently
				// discarding turns changes what the model can see.
				fmt.Fprintf(os.Stderr, "warning: provider swap replayed history from a non-thinking provider; dropped %d earlier message(s) so the fallback can serve this turn\n",
					len(req.Messages)-len(trimmed))
				req.Messages = trimmed
				compacted = true
				compactedMessages = req.Messages
				// The loop adopts this baseline at its defined compaction
				// point, so the persisted transcript and cursor must be rebased
				// to it here — otherwise the discarded rows stay in the DB and
				// a resumed session reloads exactly the foreign history this
				// trim dropped (review B7).
				if c.OnMessagesReplaced != nil {
					c.OnMessagesReplaced(trimmed)
				}
				swapTrimmed = true
				// Recovery replay, not a retry: no MaxRetries slot and no backoff.
				attempt--
				continue
			}
		}

		// Content-policy refusals fail over for the current call but were
		// recorded as neutral above: the request, not the provider's health,
		// caused the refusal (yaah-mwfn.5). With no fallback the existing
		// ShouldAbort path below still surfaces the refusal diagnosis.
		if classified.Reason == errorclassify.ReasonContentPolicyBlocked && c.FallbackProvider != nil && !providerSwapped {
			c.swapToFallback(&req)
			providerSwapped = true
			c.swappedFromPrimary = true
			attempt--
			continue
		}

		switch {
		case classified.ShouldDropResponseFormat && req.ResponseFormat != nil && !respFormatDropped:
			// Provider rejects response_format (e.g. LM Studio only accepts
			// json_schema/text, not json_object). Drop it and replay once;
			// the prompt still requests JSON and callers parse leniently.
			// The drop is loud: a json_mode role silently producing
			// freeform output would otherwise be undiagnosable in the
			// field. The raw error, not the canned classification label,
			// carries the provider's own message — that is the part
			// worth reading when a new provider dialect shows up.
			fmt.Fprintf(os.Stderr, "warning: provider rejected response_format (%v); retrying without it — structured output now relies on the prompt alone\n",
				err)
			req.ResponseFormat = nil
			respFormatDropped = true
			// The decrement avoids consuming a retry slot — the replay is a
			// recovery, not a retry — and the continue skips the backoff
			// (which is only computed after this switch falls through).
			attempt--
			continue

		case classified.ShouldStripReasoning && stripAttempts < maxStripReasoningAttempts:
			req.Messages = stripReasoningContent(req.Messages)
			// Suppress the field on the wire, not just in the history: a
			// thinking-capable model would otherwise have it re-emitted as
			// "" and draw the same rejection again.
			req.SuppressReasoning = true
			if c.StripReasoning != nil {
				c.StripReasoning()
			}
			c.replayCount = 0
			stripAttempts++
			attempt--
			// Continue immediately: attempt is now negative, so the
			// exponential backoff below (1 << attempt) must not run.
			continue

		case classified.ShouldCompress && isDegenerateStream(err) && c.Trim != nil && compactAttempts < 3:
			beforeCount := len(req.Messages)
			req.Messages = c.Trim(ctx, req.Messages)
			compacted = true
			compactedMessages = req.Messages
			compactAttempts++
			if len(req.Messages) < beforeCount {
				attempt--
				continue
			}

		case classified.ShouldCompress && c.Compact != nil && compactAttempts < 3:
			beforeCount := len(req.Messages)
			req.Messages = c.Compact(ctx, req.Messages, 0.4)
			compacted = true
			compactedMessages = req.Messages
			compactAttempts++
			if len(req.Messages) < beforeCount {
				attempt--
				continue
			}

		case classified.ShouldRotateCred && c.FallbackProvider != nil && !providerSwapped:
			c.swapToFallback(&req)
			providerSwapped = true
			c.swappedFromPrimary = true
			attempt--
			continue

		case classified.Reason == errorclassify.ReasonOutputBudget:
			// The model spent the whole output budget on reasoning before
			// emitting content. Replaying unchanged is deterministic
			// failure, but doubling the cap once gives a reasoning-heavy
			// model the room it needed. If the raised cap is exhausted
			// too, surface the actionable diagnosis instead of looping.
			if !outputBudgetRaised {
				if next, ok := raisedOutputBudget(c.Provider, req); ok {
					// The exhausted attempt was billable even though it
					// produced no content. Preserve it for session totals;
					// the loop accounts for it without touching the context
					// occupancy derived from the final attempt.
					accumulateUsage(&recoveryUsage, result.Usage)
					outputBudgetErr = err
					req.MaxTokens = next
					outputBudgetRaised = true
					// Recovery replay, not a retry: do not consume a
					// MaxRetries slot and skip the backoff.
					attempt--
					continue
				}
			}
			logTerminalFailure(classified, err)
			if classified.Message != "" {
				return attach(result), fmt.Errorf("%s: %w", classified.Message, err)
			}
			return attach(result), err

		case classified.ShouldAbort:
			logTerminalFailure(classified, err)
			// Surface the actionable diagnosis: the classification explains
			// WHAT to change, the provider error is the cause. Returning err
			// alone discards the guidance entirely.
			if outputBudgetErr != nil {
				return attach(result), recoveryFailure(classified.Message, outputBudgetErr, req.MaxTokens, err)
			}
			if classified.Message != "" {
				return attach(result), fmt.Errorf("%s: %w", classified.Message, err)
			}
			return attach(result), err
		}

		if classified.Retryable && attempt < c.MaxRetries {
			backoff := c.RetryBackoff
			if backoff == 0 {
				backoff = time.Second
			}
			backoff *= time.Duration(1 << attempt)
			// Honor the provider's Retry-After when it asks for longer
			// than the exponential step: a per-minute rate window cannot
			// be waited out with a one-second step, and replaying inside
			// the window only burns quota (yaah-mwfn.4).
			if classified.RetryAfter > backoff {
				backoff = classified.RetryAfter
			}
			stopHB := c.startWaitHeartbeat(ctx)
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				stopHB()
				return attach(result), ctx.Err()
			}
			stopHB()
		} else if !classified.Retryable {
			logTerminalFailure(classified, err)
			if outputBudgetErr != nil {
				return attach(result), recoveryFailure(classified.Message, outputBudgetErr, req.MaxTokens, err)
			}
			return attach(result), err
		}
	}
	// Retries exhausted (or the loop exited): log the final classified
	// failure so the raw provider body is never silently discarded.
	if lastErr != nil {
		logTerminalFailure(lastClassified, lastErr)
	}
	if outputBudgetErr != nil {
		return attach(lastResult), recoveryFailure("", outputBudgetErr, req.MaxTokens, lastErr)
	}
	return attach(lastResult), lastErr
}

// logTerminalFailure records the raw provider error plus its classification at
// the point the client gives up and returns the failure to the caller. The
// classification carries the recovery action; the raw error carries the
// provider's own message (e.g. deepseek's response body), which is exactly the
// part that is otherwise lost when only the canned summary is surfaced.
func logTerminalFailure(classified errorclassify.ClassifiedError, err error) {
	if err == nil {
		return
	}
	slog.Error("llm call failed",
		"reason", classified.Reason.String(),
		"classification", classified.Message,
		"status", classified.Meta.StatusCode,
		"provider", classified.Meta.Provider,
		"model", classified.Meta.Model,
		"messages", classified.Meta.NumMessages,
		"provider_swapped", classified.Meta.ProviderSwapped,
		"error", err,
	)
}

// beat reports one liveness heartbeat through the injected Heartbeat, if any.
// A nil Heartbeat (no sub-agent dispatch, or a bare test client) is a no-op.
func (c *Client) beat(ctx context.Context) {
	if c.Heartbeat != nil {
		c.Heartbeat(ctx)
	}
}

func (c *Client) heartbeatInterval() time.Duration {
	if c.HeartbeatInterval > 0 {
		return c.HeartbeatInterval
	}
	return 5 * time.Second
}

// startWaitHeartbeat beats the sub-agent liveness heartbeat every
// heartbeatInterval until the returned stop function is called or ctx
// ends. It covers the silent waits where no stream chunk — the normal
// heartbeat source — can arrive: time-to-first-token, blocking
// non-streaming calls, and retry backoff. Without it those waits starve
// the stuck-child watchdog and healthy sub-agents are cancelled mid-call
// (yaah-1ep). stop is idempotent.
func (c *Client) startWaitHeartbeat(ctx context.Context) (stop func()) {
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(c.heartbeatInterval())
		defer t.Stop()
		for {
			select {
			case <-t.C:
				c.beat(ctx)
			case <-done:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}

// isDegenerateStream returns true if the error is from a model that produced
// a stream or non-streaming response with no content or tool calls.
func isDegenerateStream(err error) bool {
	var empty *EmptyResponseError
	if !errors.As(err, &empty) {
		return false
	}
	// finish_reason=length is deterministic output-budget exhaustion:
	// replaying the identical request cannot succeed. Let classification
	// surface an actionable max_tokens error instead of burning two
	// replays and a fallback swap.
	return empty.Finish != "length"
}

// hasUnsignedAssistantTurns reports whether the history carries assistant turns
// without a reasoning signature — the shape a non-thinking provider produces and
// a swapped-to thinking-mode endpoint refuses to replay (yaah-1109). Signed
// history needs no trim: the swap is not what the 400 is about, and the
// classifier's config advice applies.
func hasUnsignedAssistantTurns(messages []types.Message) bool {
	for _, m := range messages {
		if m.Role == "assistant" && m.ReasoningSignature == "" {
			return true
		}
	}
	return false
}

func stripReasoningContent(messages []types.Message) []types.Message {
	out := make([]types.Message, len(messages))
	for i, m := range messages {
		out[i] = m
		if m.Role == "assistant" {
			out[i].ReasoningContent = ""
		}
	}
	return out
}

// captureUsage extracts token usage from a response.
func captureUsage(resp *types.ChatResponse) types.Usage {
	return resp.Usage
}

// accumulateUsage folds one exhausted attempt's usage into the recovery
// total, preserving reasoning details and normalizing cache reads through
// CacheTokens so aggregate shapes are not double-counted. The fold itself
// is Usage.Accumulate.
func accumulateUsage(total *types.Usage, u types.Usage) {
	total.Accumulate(u)
}

// recoveryFailure preserves the original output-budget diagnosis when the
// raised-cap retry fails for a different reason (for example a provider
// rejecting the larger max_tokens). Without this, the actionable budget error
// is replaced by a generic "bad request format" abort.
func recoveryFailure(classifiedMsg string, budgetErr error, maxTokens int, retryErr error) error {
	if classifiedMsg == "" {
		return fmt.Errorf("%w (raised max_tokens to %d; retry failed: %w)", budgetErr, maxTokens, retryErr)
	}
	return fmt.Errorf("%s: %w (raised max_tokens to %d; retry failed: %w)",
		classifiedMsg, budgetErr, maxTokens, retryErr)
}
