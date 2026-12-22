package errorclassify

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// statusCoder is implemented by structured provider errors (notably
// providers.APIError). Classification reads these typed fields instead
// of parsing Error() strings, so reworded provider messages can never
// silently break retry/fallback classification. Defined consumer-side
// to keep this package dependency-free.
type statusCoder interface {
	HTTPStatus() int
	ProviderCode() string
}

// retryAfterer is implemented by structured provider errors that carry
// the raw Retry-After response header (providers.APIError). Defined
// consumer-side to keep this package dependency-free, like statusCoder.
type retryAfterer interface {
	RetryAfterHeader() string
}

func statusCodeFrom(err error) int {
	var sc statusCoder
	if errors.As(err, &sc) {
		return sc.HTTPStatus()
	}
	return 0
}

func providerCode(err error) string {
	var sc statusCoder
	if errors.As(err, &sc) {
		return sc.ProviderCode()
	}
	return ""
}

// Classify maps a provider error to a ClassifiedError with recovery hints.
// Priority order: typed status/code → status code → error-code string → message patterns → transport heuristics → unknown.
func Classify(err error, meta ErrorMeta) ClassifiedError {
	if err == nil {
		return ClassifiedError{
			Reason:    ReasonUnknown,
			Meta:      meta,
			Retryable: true,
			Message:   "nil error",
		}
	}

	// Typed provider errors carry the structured status — prefer it over
	// whatever the caller extracted from strings.
	if sc := statusCodeFrom(err); sc != 0 {
		meta.StatusCode = sc
	}

	msg := strings.ToLower(err.Error())
	// Structured codes previously only appeared inside raw response bodies
	// embedded in the error string; keep them searchable now that the
	// rendered message carries the parsed text instead.
	if code := providerCode(err); code != "" {
		msg += " " + strings.ToLower(code)
	}

	c := ClassifiedError{
		Meta:      meta,
		Retryable: true, // default: unknown errors are retryable
		Message:   msg,
	}

	// ── 0. Semantic checks that outrank the status code ───────────
	// Scoped to 400/422 (and unknown status): a transient 429/5xx whose body
	// merely contains this wording must still back off and retry. 422 matters
	// for strict OpenAI-compatible endpoints (Mistral, ZAI/GLM) that reject an
	// unknown message field as `extra_forbidden` rather than with a 400.
	if meta.StatusCode == 400 || meta.StatusCode == http.StatusUnprocessableEntity || meta.StatusCode == 0 {
		// A provider in thinking mode demanding the content be replayed.
		// Checked first: when a message carries both signals, replay is the
		// remedy that matches, because stripping is its exact opposite.
		// Requires the replay wording AND a thinking-mode signal. The signal
		// must be the mode word itself, not "reasoning": every message in
		// this branch names the reasoning_content field, so a bare
		// "reasoning" substring would satisfy the check unconditionally and
		// let unrelated provider prose ("...must be provided" in a
		// tool-support error) be misread as a replay demand.
		if matchAny(msg, reasoningContentReplayPatterns) && isThinkingModeComplaint(msg) {
			c.Reason = ReasonThinkingModeRequired
			c.Retryable = false
			c.ShouldAbort = true
			if meta.ProviderSwapped {
				// Case (b) of the two distinct failures this reason covers
				// (yaah-31j): the replayed history originates from the
				// swapped-out primary, so the thinking blocks a thinking-
				// mode endpoint demands are absent and cannot be fabricated
				// (on the OpenAI-compatible path signatures are never
				// captured at all). No config fix applies — the mid-session
				// swap is the cause, and the advice must say so.
				c.Message = fmt.Sprintf("model %q requires thinking blocks on replayed assistant turns, but the history originates from the swapped-out primary provider (mid-session fallback swap) — restart the session on this provider or disable thinking for it; the existing history cannot be replayed here", meta.Model)
			} else {
				// Case (a): the session has always run on this thinking
				// model and the response omitted reasoning — the config
				// fix applies.
				c.Message = fmt.Sprintf("model %q requires thinking mode but reasoning_content was omitted — set `thinking: true` for this model in config", meta.Model)
			}
			return c
		}
		// A provider that does not understand the field at all is worth
		// STRIPPING it for. Both the field name and an explicit
		// unknown/unsupported phrase are required: "reasoning_content is
		// not supported" strips, while prose that merely mentions the
		// field does not.
		if strings.Contains(msg, "reasoning_content") || strings.Contains(msg, "content[].thinking") {
			if matchAny(msg, reasoningContentUnsupportedPatterns) {
				c.Reason = ReasonReasoningContentMissing
				c.ShouldStripReasoning = true
				c.Message = "reasoning_content rejected — strip and retry"
				return c
			}
		}
		// Same rejection class for response_format itself (yaah-n7k, the
		// #747 sibling): strict OpenAI-compatible endpoints reject
		// {"type":"json_object"} with a 422 extra_forbidden naming
		// ["body","response_format"] in loc. Both the field name (either
		// the underscore or spaced form) and an explicit unsupported phrase
		// are required — prose that merely mentions response_format does
		// not strip. Overflow and content-policy signals outrank the drop:
		// they are the more specific remedies, matching the 400 branch's
		// precedence below.
		fieldMentioned := strings.Contains(msg, "response_format") || strings.Contains(msg, "response format")
		// The overflow/content-policy remedies outrank the drop wherever they
		// can still be reached: the 400 branch applies them directly, and a
		// status-0 streaming failure falls through to the status-agnostic
		// section 2 which applies them too. Only 422 returns early — the
		// default 4xx branch aborts before section 2 — so there, and only
		// there, the drop must not yield (yaah-n7k review).
		on422 := meta.StatusCode == http.StatusUnprocessableEntity
		if fieldMentioned && matchAny(msg, responseFormatUnsupportedPatterns) &&
			(on422 || (!matchAny(msg, contextOverflowPatterns) && !matchAny(msg, contentPolicyPatterns))) {
			c.Reason = ReasonFormatError
			c.Retryable = false
			c.ShouldDropResponseFormat = true
			c.Message = "response_format rejected — strip and retry"
			return c
		}
	}

	// ── 1. Status-code-driven classification ──────────────────────
	switch meta.StatusCode {
	case http.StatusUnauthorized: // 401
		// A request that cannot authenticate can never authenticate on
		// retry — the client holds the key immutably, so the ladder
		// replays the identical doomed request (yaah-gkll.1: ~65s of
		// backoff per 401 in the PR #1573 run). Fail the attempt
		// immediately; ShouldRotateCred stays set so a configured
		// fallback still fires before the abort (the client checks
		// rotation first).
		c.Reason = ReasonAuth
		c.ShouldRotateCred = true
		c.Retryable = false
		c.ShouldAbort = true
		c.Message = "authentication failed — rotate credentials"
		return c
	case http.StatusForbidden: // 403
		// OpenRouter 403 "key limit exceeded" or "spending limit" is billing.
		// Other providers also use 403 for account-plan/credit exhaustion.
		if strings.Contains(msg, "key limit exceeded") ||
			strings.Contains(msg, "spending limit") ||
			matchAny(msg, billingPatterns) {
			c.Reason = ReasonBilling
			c.ShouldRotateCred = true
			c.Message = "billing exhausted (403 variant) — rotate"
			return c
		}
		// A policy refusal is about the request, not the credential's health:
		// some gateways surface content/provider-policy refusals as 403. These
		// must stay health-neutral rather than hard-tripping as auth.
		if matchAny(msg, providerPolicyPatterns) {
			c.Reason = ReasonProviderPolicyBlocked
			c.Retryable = false
			c.ShouldAbort = true
			c.Message = "provider policy blocked — abort"
			return c
		}
		if matchAny(msg, contentPolicyPatterns) {
			c.Reason = ReasonContentPolicyBlocked
			c.Retryable = false
			c.ShouldAbort = true
			c.Message = "content policy blocked — do not retry unchanged"
			return c
		}
		// Same fail-fast rationale as 401: access denied for this
		// credential is not a transient condition.
		c.Reason = ReasonAuth
		c.ShouldRotateCred = true
		c.Retryable = false
		c.ShouldAbort = true
		c.Message = "access forbidden — rotate credentials"
		return c
	case http.StatusPaymentRequired: // 402
		if hasUsageLimit(msg) && hasTransientSignal(msg) {
			c.Reason = ReasonRateLimit
			c.ShouldRotateCred = true
			c.Message = "transient usage limit — backoff then rotate"
			return withRetryAfter(c, err)
		}
		c.Reason = ReasonBilling
		c.ShouldRotateCred = true
		c.Message = "billing exhausted — rotate provider"
		return c
	case http.StatusTooManyRequests: // 429
		// Body inspection (yaah-mwfn.4): a 429 is not one condition.
		// Explicit balance/billing/credit exhaustion markers mean
		// replaying this key cannot succeed this window — rotate now, no
		// backoff, and do not retry (the fail-fast philosophy 401/403
		// already follow in yaah-gkll.1; the source rewrites such a 429
		// to 402 for the same effect). Transient rate-limit phrasing
		// (rpm/tpm, "rate limit", "too many requests", concurrency
		// windows) explicitly excludes exhaustion, so Google-style
		// "quota exceeded" that is really a rate limit stays a rate
		// limit; a bare 429 with neither signal also stays a rate limit.
		// This reverses the classifier's original 429-always-rate-limit
		// pin (57b0a53e) by owner decision on yaah-mwfn.4.
		if matchAny(msg, billingPatterns) && !hasTransientSignal(msg) && !matchAny(msg, rateLimitPatterns) {
			c.Reason = ReasonBilling
			c.ShouldRotateCred = true
			c.Retryable = false
			c.Message = "quota exhausted (429) — rotate now, no retry"
			return c
		}
		c.Reason = ReasonRateLimit
		c.ShouldRotateCred = true
		c.Message = "rate limited — backoff then rotate"
		return withRetryAfter(c, err)
	case http.StatusRequestEntityTooLarge: // 413
		c.Reason = ReasonPayloadTooLarge
		c.ShouldCompress = true
		c.Message = "payload too large — compress and retry"
		return c
	case http.StatusNotFound: // 404
		if matchAny(msg, billingPatterns) {
			c.Reason = ReasonBilling
			c.ShouldRotateCred = true
			c.Message = "billing exhausted (404 variant) — rotate"
			return c
		}
		if matchAny(msg, providerPolicyPatterns) {
			c.Reason = ReasonProviderPolicyBlocked
			c.Retryable = false
			c.ShouldAbort = true
			c.Message = "provider policy blocked — abort"
			return c
		}
		if matchAny(msg, modelNotFoundPatterns) {
			c.Reason = ReasonModelNotFound
			c.ShouldRotateCred = true
			c.Message = "model not found — fallback to different model"
			return c
		}
		// Generic 404 — unknown, retryable
		c.Reason = ReasonUnknown
		c.Message = "generic 404 — retry"
		return c
	case http.StatusBadRequest: // 400
		// Overflow and content-policy run before the response_format
		// check: those patterns are specific, while responseFormatPatterns
		// is a broad substring match that a gateway echoing the request
		// can trip for an unrelated 400. A genuine response_format
		// rejection matches neither of the earlier sets, so the ordering
		// only decides the ambiguous messages — and for those,
		// compress-and-retry or a loud abort are the right recoveries,
		// not a pointless format drop.
		if matchAny(msg, contextOverflowPatterns) {
			c.Reason = ReasonContextOverflow
			c.ShouldCompress = true
			c.Message = "context overflow — compress and retry"
			return c
		}
		if matchAny(msg, contentPolicyPatterns) {
			c.Reason = ReasonContentPolicyBlocked
			c.Retryable = false
			c.ShouldAbort = true
			c.Message = "content policy blocked — do not retry unchanged"
			return c
		}
		if matchAny(msg, responseFormatPatterns) {
			c.Reason = ReasonFormatError
			c.Retryable = false
			c.ShouldDropResponseFormat = true
			c.Message = "response_format unsupported — drop and retry"
			return c
		}
		c.Reason = ReasonFormatError
		c.Retryable = false
		c.ShouldAbort = true
		c.Message = "bad request format — abort"
		return c
	case 502, 500:
		// Detect request-validation errors returned as 5xx by some gateways
		if matchAny(msg, requestValidationPatterns) {
			c.Reason = ReasonFormatError
			c.Retryable = false
			c.ShouldAbort = true
			c.Message = "request validation error (5xx) — fast fail"
			return c
		}
		// Ollama and llama.cpp return 500 for context overflow
		if matchAny(msg, contextOverflowPatterns) {
			c.Reason = ReasonContextOverflow
			c.ShouldCompress = true
			c.Message = "context overflow (5xx variant) — compress and retry"
			return c
		}
		c.Reason = ReasonServerError
		c.Message = "server error — retry"
		return c
	case 503, 529:
		c.Reason = ReasonOverloaded
		c.Message = "provider overloaded — backoff"
		return c
	default:
		// Other 4xx — non-retryable
		if meta.StatusCode >= 400 && meta.StatusCode < 500 {
			c.Reason = ReasonFormatError
			c.Retryable = false
			c.ShouldAbort = true
			c.Message = "client error — abort"
			return c
		}
		// Other 5xx — retryable
		if meta.StatusCode >= 500 && meta.StatusCode < 600 {
			c.Reason = ReasonServerError
			c.Message = "server error — retry"
			return c
		}
	}

	// ── 2. Status-code-agnostic pattern matching ──────────────────

	// Output-budget exhaustion: the model spent the entire max_tokens
	// budget (reasoning models bill thinking tokens against it) before
	// emitting any content. This is not context overflow — compaction
	// cannot reclaim output budget, so retrying unchanged only repeats
	// the failure. The retry ladder doubles the cap once before giving
	// up with this diagnosis.
	if strings.Contains(msg, "produced no content") &&
		(strings.Contains(msg, "finish_reason=length") || strings.Contains(msg, "output token budget")) {
		c.Reason = ReasonOutputBudget
		c.Retryable = false
		c.Message = "output token budget exhausted — raise max_tokens for this call (provider default or caller cap; reasoning may consume the whole budget)"
		return c
	}

	// Empty streamed/non-streamed response with known finish_reason — the
	// model may be hitting a context limit without returning a clear error
	// code (DeepSeek v4-pro is known to do this).
	if strings.Contains(msg, "produced no content") {
		c.Reason = ReasonContextOverflow
		c.ShouldCompress = true
		c.Message = "empty response — likely context overflow, compress and retry"
		return c
	}

	if matchAny(msg, contextOverflowPatterns) {
		c.Reason = ReasonContextOverflow
		c.ShouldCompress = true
		c.Message = "context overflow — compress and retry"
		return c
	}
	if matchAny(msg, billingPatterns) {
		c.Reason = ReasonBilling
		c.ShouldRotateCred = true
		c.Message = "billing/credit exhausted — rotate"
		return c
	}
	if matchAny(msg, rateLimitPatterns) {
		c.Reason = ReasonRateLimit
		c.ShouldRotateCred = true
		c.Message = "rate limited — backoff then rotate"
		return withRetryAfter(c, err)
	}
	if matchAny(msg, authPatterns) {
		c.Reason = ReasonAuth
		c.ShouldRotateCred = true
		c.Message = "auth failure — rotate credentials"
		return c
	}
	if matchAny(msg, modelNotFoundPatterns) {
		c.Reason = ReasonModelNotFound
		c.ShouldRotateCred = true
		c.Message = "model not found — fallback"
		return c
	}
	if matchAny(msg, contentPolicyPatterns) {
		c.Reason = ReasonContentPolicyBlocked
		c.Retryable = false
		c.ShouldAbort = true
		c.Message = "content policy blocked — abort"
		return c
	}
	if matchAny(msg, providerPolicyPatterns) {
		c.Reason = ReasonProviderPolicyBlocked
		c.Retryable = false
		c.ShouldAbort = true
		c.Message = "provider policy blocked — abort"
		return c
	}
	if matchAny(msg, timeoutPatterns) {
		c.Reason = ReasonTimeout
		c.Message = "request timed out — retry"
		return c
	}
	if matchAny(msg, serverDisconnectPatterns) {
		// Large session + disconnect → possible context overflow
		if meta.NumMessages > 20 {
			c.Reason = ReasonContextOverflow
			c.ShouldCompress = true
			c.Message = "server disconnect with large session — compress"
			return c
		}
		c.Reason = ReasonTimeout
		c.Message = "server disconnected — retry"
		return c
	}
	if matchAny(msg, sslTransientPatterns) {
		c.Reason = ReasonTimeout
		c.Message = "SSL transient failure — retry"
		return c
	}
	if matchAny(msg, payloadTooLargePatterns) {
		c.Reason = ReasonPayloadTooLarge
		c.ShouldCompress = true
		c.Message = "payload too large (message pattern) — compress"
		return c
	}

	// ── 3. Transport error type names ─────────────────────────────
	lowerMsg := strings.ToLower(msg)
	for _, t := range transportErrorTypes {
		if strings.Contains(lowerMsg, strings.ToLower(t)) {
			c.Reason = ReasonTimeout
			c.Message = "transport error — retry"
			return c
		}
	}

	// ── 4. Fallback ───────────────────────────────────────────────
	c.Reason = ReasonUnknown
	c.Message = "unclassified error — retry with backoff"
	return c
}

// IsContextOverflow is a convenience wrapper that classifies an error and
// returns true if the reason is ReasonContextOverflow.
func IsContextOverflow(err error, meta ErrorMeta) bool {
	if err == nil {
		return false
	}
	return Classify(err, meta).Reason == ReasonContextOverflow
}

func matchAny(msg string, patterns []string) bool {
	for _, p := range patterns {
		if strings.Contains(msg, p) {
			return true
		}
	}
	return false
}

// hasUsageLimit returns true if message contains a usage-limit pattern.
func hasUsageLimit(msg string) bool {
	return matchAny(msg, usageLimitPatterns)
}

// hasTransientSignal returns true if message contains a transient signal.
func hasTransientSignal(msg string) bool {
	return matchAny(msg, usageLimitTransientSignals)
}

// maxRetryAfterWait caps how long the ladder honors a provider's
// Retry-After: long enough for per-minute rate windows, bounded so an
// absurd header cannot stall a run for hours. webfetch keeps its own
// tighter bound for fetch retries — same header, different policy.
const maxRetryAfterWait = 60 * time.Second

// parseRetryAfter interprets a Retry-After header value as delay-seconds
// or an HTTP-date, returned as a duration from now clamped to
// maxRetryAfterWait. ok=false means absent or unparseable.
func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs < 0 {
			return 0, false
		}
		// Clamp before multiplying so a huge seconds value cannot
		// overflow time.Duration and wrap negative.
		if int64(secs) > int64(maxRetryAfterWait/time.Second) {
			return maxRetryAfterWait, true
		}
		return time.Duration(secs) * time.Second, true
	}
	if date, err := http.ParseTime(v); err == nil {
		if d := date.Sub(now); d > 0 {
			if d > maxRetryAfterWait {
				return maxRetryAfterWait, true
			}
			return d, true
		}
		return 0, true
	}
	return 0, false
}

// withRetryAfter parses the error's Retry-After header, when the error
// carries one and the classification is a rate limit, into the result so
// the retry ladder honors the provider's own wait (yaah-mwfn.4).
func withRetryAfter(c ClassifiedError, err error) ClassifiedError {
	if c.Reason != ReasonRateLimit {
		return c
	}
	var ra retryAfterer
	if !errors.As(err, &ra) {
		return c
	}
	if d, ok := parseRetryAfter(ra.RetryAfterHeader(), time.Now()); ok {
		c.RetryAfter = d
	}
	return c
}

// ── Pattern catalogs (derived from hermes-agent error_classifier.py) ─────

var contextOverflowPatterns = []string{
	"context length",
	"context size",
	"maximum context",
	"token limit",
	"tokens limit",
	"too many tokens",
	"reduce the length",
	"exceeds the limit",
	"context window",
	"prompt is too long",
	"prompt exceeds max length",
	"max tokens",
	"max_tokens",
	"maximum number of tokens",
	// vLLM / local inference server patterns
	"exceeds the max_model_len",
	"max_model_len",
	"prompt length",
	"input is too long",
	"maximum model length",
	// Ollama patterns
	"context length exceeded",
	"truncating input",
	// llama.cpp / llama-server patterns
	"slot context",
	"n_ctx_slot",
	// Chinese error messages
	"超过最大长度",
	"上下文长度",
	// AWS Bedrock Converse API
	"max input token",
	"input token",
	"exceeds the maximum number of input tokens",
	"requested token count",
}

var billingPatterns = []string{
	"insufficient credits",
	"insufficient_quota",
	"insufficient balance",
	"credit balance",
	"credits exhausted",
	"credits have been exhausted",
	"no usable credits",
	"top up your credits",
	"payment required",
	"billing hard limit",
	"exceeded your current quota",
	"account is deactivated",
	"plan does not include",
	"out of funds",
	"run out of funds",
	"balance_depleted",
	"model_not_supported_on_free_tier",
	"not available on the free tier",
	"key limit exceeded",
	"spending limit",
}

var rateLimitPatterns = []string{
	"rate limit",
	"rate_limit",
	"too many requests",
	"throttled",
	"requests per minute",
	"tokens per minute",
	"requests per day",
	"try again in",
	"please retry after",
	"resource_exhausted",
	"rate increased too quickly",
	"throttlingexception",
	"too many concurrent requests",
	"servicequotaexceededexception",
}

var usageLimitPatterns = []string{
	"usage limit",
	"quota",
	"limit exceeded",
	"key limit exceeded",
}

var usageLimitTransientSignals = []string{
	"try again",
	"retry",
	"resets at",
	"reset in",
	"wait",
	"requests remaining",
	"periodic",
	"window",
}

var payloadTooLargePatterns = []string{
	"request entity too large",
	"payload too large",
	"error code: 413",
}

var authPatterns = []string{
	"invalid api key",
	"invalid_api_key",
	"authentication",
	"unauthorized",
	"forbidden",
	"invalid token",
	"token expired",
	"token revoked",
	"access denied",
}

var modelNotFoundPatterns = []string{
	"is not a valid model",
	"invalid model",
	"model not found",
	"model_not_found",
	"does not exist",
	"no such model",
	"unknown model",
	"unsupported model",
}

var contentPolicyPatterns = []string{
	"flagged for possible cybersecurity risk",
	"trusted access for cyber",
	"violates our usage policies",
	"violates openai's usage policies",
	"your request was flagged by",
	"prompt was flagged by our safety",
	"responses cannot be generated due to safety",
	"content_filter",
	"responsibleaipolicyviolation",
}

// reasoningContentReplayPatterns match the ways a provider in thinking mode
// says the reasoning must be echoed back on assistant messages. These outrank
// the unsupported-field patterns: replaying and stripping are opposite
// remedies, so a message carrying both signals must not be resolved by
// stripping.
var reasoningContentReplayPatterns = []string{
	"must be passed back",
	"must be provided",
	"must be sent back",
	"must be supplied",
}

// reasoningContentUnsupportedPatterns match the common ways OpenAI-compatible
// servers reject a field they do not know. Only these warrant stripping it —
// the caller additionally requires the message to mention the field.
var reasoningContentUnsupportedPatterns = []string{
	"not supported",
	"unknown parameter",
	"unknown field",
	"unrecognized request argument",
	"unrecognized",
	"extra inputs are not permitted",
	// phrasings used by gateways and OpenAI-strict servers when they reject
	// the field outright rather than tolerating it.
	"unsupported parameter",
	"unsupported field",
	"not allowed",
	"is not permitted",
	"unexpected field",
	"unexpected parameter",
	"unknown argument",
	"invalid parameter",
	"extra field",
}

// responseFormatPatterns match providers that reject the response_format
// parameter outright. LM Studio, for example, only accepts
// {"type":"json_schema"} or {"type":"text"} and returns 400 for
// {"type":"json_object"}. Recovered by dropping response_format and
// replaying — the prompt still requests JSON and callers parse leniently.
var responseFormatPatterns = []string{
	"response_format",
	"response format",
}

// responseFormatUnsupportedPatterns pair with the response_format field
// name: BOTH must match before the classifier strips the parameter, so a
// gateway merely echoing the request cannot trigger a format drop. The
// 422 extra_forbidden entries are the pydantic/fastapi dialect strict
// OpenAI-compatible endpoints return for {"type":"json_object"} — the
// #747 sibling class (yaah-n7k).
var responseFormatUnsupportedPatterns = []string{
	"extra_forbidden",
	"extra inputs are not permitted",
	// Compound field-word forms, mirroring the sibling reasoning list —
	// bare "unsupported"/"invalid type" against a whole fastapi detail
	// array would false-positive on unrelated field errors that merely
	// mention response_format elsewhere in the body.
	"unsupported parameter",
	"unsupported field",
	"unknown parameter",
	"unknown field",
	"unexpected parameter",
	"unexpected field",
	"unexpected reserved field",
	"invalid parameter",
	"not allowed",
	"is not permitted",
}

var providerPolicyPatterns = []string{
	"no endpoints available matching your guardrail",
	"no endpoints available matching your data policy",
	"no endpoints found matching your data policy",
}

var timeoutPatterns = []string{
	"timed out",
	"turn timed out",
	"request timed out",
	"deadline exceeded",
	"operation timed out",
	"upstream timed out",
}

var serverDisconnectPatterns = []string{
	"server disconnected",
	"peer closed connection",
	"connection reset by peer",
	"connection was closed",
	"network connection lost",
	"unexpected eof",
	"incomplete chunked read",
}

var sslTransientPatterns = []string{
	"bad record mac",
	"ssl alert",
	"tls alert",
	"ssl handshake failure",
	"tlsv1 alert",
	"sslv3 alert",
	"bad_record_mac",
	"ssl_alert",
	"tls_alert",
	"tls_alert_internal_error",
	"[ssl:",
}

var requestValidationPatterns = []string{
	"unknown parameter",
	"unsupported parameter",
	"unrecognized request argument",
	"invalid_request_error",
	"unknown_parameter",
	"unsupported_parameter",
}

var transportErrorTypes = []string{
	"ReadTimeout", "ConnectTimeout", "PoolTimeout",
	"ConnectError", "RemoteProtocolError",
	"ConnectionError", "ConnectionResetError",
	"ConnectionAbortedError", "BrokenPipeError",
	"TimeoutError", "ReadError",
	"ServerDisconnectedError",
	"SSLError", "SSLZeroReturnError", "SSLWantReadError",
	"SSLWantWriteError", "SSLEOFError", "SSLSyscallError",
	"APIConnectionError", "APITimeoutError",
	// Go-specific transport error fragments
	"connection refused",
	"connection reset",
	"broken pipe",
	"no such host",
	"tls:",
	"i/o timeout",
	"context deadline exceeded",
}

// isThinkingModeComplaint reports whether a message is talking about thinking
// mode rather than merely naming the reasoning_content field. The distinction
// matters because every message reaching the replay check mentions the field,
// so matching on "reasoning" would make the check unconditional.
func isThinkingModeComplaint(msg string) bool {
	if strings.Contains(msg, "thinking") {
		return true
	}
	// Providers that describe the demand as "reasoning" without using the
	// word thinking always qualify it with a modal verb.
	for _, phrase := range []string{"reasoning must", "reasoning is required", "reasoning content must"} {
		if strings.Contains(msg, phrase) {
			return true
		}
	}
	return false
}
