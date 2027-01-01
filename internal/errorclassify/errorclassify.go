// Package errorclassify provides structured error classification for
// LLM provider failures. It replaces ad-hoc string matching with a
// taxonomy mirroring hermes-agent's error_classifier.py.
package errorclassify

import (
	"fmt"
	"time"
)

// ErrorReason identifies the category of a provider failure.
type ErrorReason int

const (
	ReasonUnknown                 ErrorReason = iota // unclassifiable — retry with backoff
	ReasonAuth                                       // 401/403 — refresh/rotate credentials
	ReasonAuthPermanent                              // auth failed after rotation — abort
	ReasonBilling                                    // 402/credit exhaustion — rotate immediately
	ReasonRateLimit                                  // 429/quota — backoff then rotate
	ReasonOverloaded                                 // 503/529 — provider overloaded, backoff
	ReasonServerError                                // 500/502 — internal server error, retry
	ReasonTimeout                                    // connection/read timeout — retry
	ReasonContextOverflow                            // context window exceeded — compress
	ReasonOutputBudget                               // max_tokens exhausted before content — raise cap
	ReasonPayloadTooLarge                            // 413 — compress payload
	ReasonModelNotFound                              // 404/invalid model — fallback to different model
	ReasonContentPolicyBlocked                       // safety filter — do NOT retry unchanged
	ReasonProviderPolicyBlocked                      // aggregator data/privacy block
	ReasonFormatError                                // 400 bad request — abort or strip+retry
	ReasonReasoningContentMissing                    // reasoning_content rejected — strip and retry
	ReasonThinkingModeRequired                       // thinking mode required but reasoning_content omitted — set thinking: true
)

func (r ErrorReason) String() string {
	switch r {
	case ReasonUnknown:
		return "unknown"
	case ReasonAuth:
		return "auth"
	case ReasonAuthPermanent:
		return "auth_permanent"
	case ReasonBilling:
		return "billing"
	case ReasonRateLimit:
		return "rate_limit"
	case ReasonOverloaded:
		return "overloaded"
	case ReasonServerError:
		return "server_error"
	case ReasonTimeout:
		return "timeout"
	case ReasonContextOverflow:
		return "context_overflow"
	case ReasonOutputBudget:
		return "output_budget"
	case ReasonPayloadTooLarge:
		return "payload_too_large"
	case ReasonModelNotFound:
		return "model_not_found"
	case ReasonContentPolicyBlocked:
		return "content_policy_blocked"
	case ReasonProviderPolicyBlocked:
		return "provider_policy_blocked"
	case ReasonFormatError:
		return "format_error"
	case ReasonReasoningContentMissing:
		return "reasoning_content_missing"
	case ReasonThinkingModeRequired:
		return "thinking_mode_required"
	default:
		return fmt.Sprintf("ErrorReason(%d)", r)
	}
}

// ErrorMeta is the context available to the classifier at the call site.
type ErrorMeta struct {
	StatusCode  int    // HTTP status code (0 if unknown)
	Provider    string // e.g. "openrouter", "anthropic"
	Model       string // e.g. "claude-sonnet-4"
	NumMessages int    // number of messages in the request

	// ProviderSwapped reports that a fallback swap occurred earlier in
	// this run. A thinking-mode endpoint demanding replayed thinking
	// blocks cannot consume history produced by a different provider —
	// reasoning_content-bearing turns from the primary are absent, and on
	// the OpenAI-compatible path signatures are never captured at all —
	// so the classifier must not hand out the config-fix advice for a
	// failure that only a session restart on the swapped-in provider can
	// fix (yaah-31j).
	ProviderSwapped bool
}

// ClassifiedError is the result of error classification with concrete
// recovery hints. The retry loop acts on these hints — it never
// re-classifies the raw error.
type ClassifiedError struct {
	Reason ErrorReason
	Meta   ErrorMeta

	// Recovery hints
	Retryable                bool // can safely retry after backoff
	ShouldCompress           bool // compress context before retrying
	ShouldRotateCred         bool // switch to a different credential / fallback provider
	ShouldStripReasoning     bool // strip ReasoningContent from all assistant messages and retry
	ShouldDropResponseFormat bool // provider rejects response_format — drop it and retry
	ShouldAbort              bool // surface error to user immediately (no fallback)

	// RetryAfter is the provider's own requested wait, parsed from the
	// Retry-After response header when the error carries one. The retry
	// ladder waits at least this long before replaying a rate-limited
	// request (yaah-mwfn.4). Zero means the provider said nothing.
	RetryAfter time.Duration

	Message string // human-readable classification summary (for logs)
}

func (c ClassifiedError) Error() string { return fmt.Sprintf("%s: %s", c.Reason, c.Message) }
