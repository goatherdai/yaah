package errorclassify

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		meta     ErrorMeta
		want     ErrorReason
		wantHint string // which recovery hint should be set
	}{
		{
			name: "context overflow — max tokens",
			err:  errors.New("This request exceeds the maximum number of tokens allowed"),
			meta: ErrorMeta{StatusCode: 400, NumMessages: 10},
			want: ReasonContextOverflow, wantHint: "compress",
		},
		{
			name: "context overflow — context length",
			err:  errors.New("context length exceeded: 200k tokens, max is 128k"),
			meta: ErrorMeta{StatusCode: 400},
			want: ReasonContextOverflow, wantHint: "compress",
		},
		{
			name: "context overflow — Ollama",
			err:  errors.New("slot context: 4096 tokens, prompt 8192 tokens"),
			meta: ErrorMeta{StatusCode: 500},
			want: ReasonContextOverflow, wantHint: "compress",
		},
		{
			name: "billing — insufficient credits",
			err:  errors.New("You have insufficient credits to use this model"),
			meta: ErrorMeta{StatusCode: 402},
			want: ReasonBilling, wantHint: "rotate",
		},
		{
			name: "quota exhausted — 429 with explicit markers fails fast (yaah-mwfn.4; reverses the 57b0a53e pin by owner decision)",
			err:  errors.New("You have exceeded your current quota"),
			meta: ErrorMeta{StatusCode: 429},
			want: ReasonBilling, wantHint: "rotate",
		},
		{
			name: "rate limit — 429",
			err:  errors.New("Too many requests"),
			meta: ErrorMeta{StatusCode: 429},
			want: ReasonRateLimit, wantHint: "rotate",
		},
		{
			name: "rate limit — message pattern",
			err:  errors.New("you have hit your rate limit. try again in 30s"),
			meta: ErrorMeta{StatusCode: 200},
			want: ReasonRateLimit, wantHint: "rotate",
		},
		{
			name: "auth — 401",
			err:  errors.New("Unauthorized"),
			meta: ErrorMeta{StatusCode: 401},
			want: ReasonAuth, wantHint: "rotate",
		},
		{
			name: "auth — 403",
			err:  errors.New("Forbidden"),
			meta: ErrorMeta{StatusCode: 403},
			want: ReasonAuth, wantHint: "rotate",
		},
		{
			name: "auth — invalid key message",
			err:  errors.New("invalid_api_key: the api key is not valid"),
			meta: ErrorMeta{StatusCode: 200},
			want: ReasonAuth, wantHint: "rotate",
		},
		{
			name: "server error — 500",
			err:  errors.New("Internal Server Error"),
			meta: ErrorMeta{StatusCode: 500},
			want: ReasonServerError, wantHint: "retry",
		},
		{
			name: "server error — 502",
			err:  errors.New("Bad Gateway"),
			meta: ErrorMeta{StatusCode: 502},
			want: ReasonServerError, wantHint: "retry",
		},
		{
			name: "overloaded — 503",
			err:  errors.New("Service Unavailable"),
			meta: ErrorMeta{StatusCode: 503},
			want: ReasonOverloaded, wantHint: "retry",
		},
		{
			name: "overloaded — 529",
			err:  errors.New("overloaded"),
			meta: ErrorMeta{StatusCode: 529},
			want: ReasonOverloaded, wantHint: "retry",
		},
		{
			name: "model not found — 404",
			err:  errors.New("model not found: gpt-5"),
			meta: ErrorMeta{StatusCode: 404},
			want: ReasonModelNotFound, wantHint: "rotate",
		},
		{
			name: "model not found — message only",
			err:  errors.New("The model 'bogus' does not exist"),
			meta: ErrorMeta{StatusCode: 200},
			want: ReasonModelNotFound, wantHint: "rotate",
		},
		{
			name: "payload too large — 413",
			err:  errors.New("Request Entity Too Large"),
			meta: ErrorMeta{StatusCode: 413},
			want: ReasonPayloadTooLarge, wantHint: "compress",
		},
		{
			name: "format error — 400",
			err:  errors.New("unknown parameter: top_k"),
			meta: ErrorMeta{StatusCode: 400},
			want: ReasonFormatError, wantHint: "abort",
		},
		{
			name: "response_format rejected — LM Studio",
			err:  errors.New(`'response_format.type' must be 'json_schema' or 'text'`),
			meta: ErrorMeta{StatusCode: 400},
			want: ReasonFormatError, wantHint: "drop_response_format",
		},
		{
			name: "response format rejected — spaced variant",
			err:  errors.New("the response format parameter is not supported on this model"),
			meta: ErrorMeta{StatusCode: 400},
			want: ReasonFormatError, wantHint: "drop_response_format",
		},
		{
			name: "response_format mentioned inside a context overflow is not a format rejection",
			err:  errors.New("request exceeds maximum context: response_format, messages, and tools were echoed; reduce the length"),
			meta: ErrorMeta{StatusCode: 400, NumMessages: 10},
			want: ReasonContextOverflow, wantHint: "compress",
		},
		{
			name: "content policy — OpenAI",
			err:  errors.New("Your request violates our usage policies"),
			meta: ErrorMeta{StatusCode: 400},
			want: ReasonContentPolicyBlocked, wantHint: "abort",
		},
		{
			name: "content policy — Anthropic safety",
			err:  errors.New("prompt was flagged by our safety system"),
			meta: ErrorMeta{StatusCode: 200},
			want: ReasonContentPolicyBlocked, wantHint: "abort",
		},
		{
			name: "provider policy — OpenRouter",
			err:  errors.New("no endpoints available matching your data policy"),
			meta: ErrorMeta{StatusCode: 200},
			want: ReasonProviderPolicyBlocked, wantHint: "abort",
		},
		{
			name: "timeout — message",
			err:  errors.New("request timed out after 30s"),
			meta: ErrorMeta{StatusCode: 0},
			want: ReasonTimeout, wantHint: "retry",
		},
		{
			name: "timeout — context deadline",
			err:  errors.New("context deadline exceeded"),
			meta: ErrorMeta{StatusCode: 0},
			want: ReasonTimeout, wantHint: "retry",
		},
		{
			name: "server disconnect — large session",
			err:  errors.New("connection reset by peer"),
			meta: ErrorMeta{StatusCode: 0, NumMessages: 30},
			want: ReasonContextOverflow, wantHint: "compress",
		},
		{
			name: "server disconnect — small session",
			err:  errors.New("connection reset by peer"),
			meta: ErrorMeta{StatusCode: 0, NumMessages: 5},
			want: ReasonTimeout, wantHint: "retry",
		},
		{
			name: "nil error",
			err:  nil,
			meta: ErrorMeta{},
			want: ReasonUnknown, wantHint: "",
		},
		{
			name: "billing — OpenRouter spending limit 403",
			err:  errors.New("spending limit exceeded"),
			meta: ErrorMeta{StatusCode: 403},
			want: ReasonBilling, wantHint: "rotate",
		},
		{
			name: "content policy — surfaced as 403",
			err:  errors.New("Your request violates our usage policies"),
			meta: ErrorMeta{StatusCode: 403},
			want: ReasonContentPolicyBlocked, wantHint: "abort",
		},
		{
			name: "billing — Nous 404 credit depletion",
			err:  errors.New("model_not_supported_on_free_tier: please upgrade"),
			meta: ErrorMeta{StatusCode: 404},
			want: ReasonBilling, wantHint: "rotate",
		},
		{
			name: "context overflow — AWS Bedrock",
			err:  errors.New("exceeds the maximum number of input tokens"),
			meta: ErrorMeta{StatusCode: 400},
			want: ReasonContextOverflow, wantHint: "compress",
		},
		{
			name: "transient usage limit — 402",
			err:  errors.New("usage limit exceeded. try again in 5 minutes"),
			meta: ErrorMeta{StatusCode: 402},
			want: ReasonRateLimit, wantHint: "rotate",
		},
		{
			name: "request validation — 502 from gateway",
			err:  errors.New("unknown_parameter: top_p is not supported"),
			meta: ErrorMeta{StatusCode: 502},
			want: ReasonFormatError, wantHint: "abort",
		},
		{
			name: "SSLError transport",
			err:  errors.New("SSLError: bad record mac"),
			meta: ErrorMeta{StatusCode: 0},
			want: ReasonTimeout, wantHint: "retry",
		},
		{
			name: "other 4xx — 422",
			err:  errors.New("Unprocessable Entity"),
			meta: ErrorMeta{StatusCode: 422},
			want: ReasonFormatError, wantHint: "abort",
		},
		{
			name: "other 5xx — 504",
			err:  errors.New("Gateway Timeout"),
			meta: ErrorMeta{StatusCode: 504},
			want: ReasonServerError, wantHint: "retry",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Classify(tt.err, tt.meta)
			if c.Reason != tt.want {
				t.Errorf("reason = %v, want %v", c.Reason, tt.want)
			}
			switch tt.wantHint {
			case "compress":
				if !c.ShouldCompress {
					t.Error("ShouldCompress not set")
				}
			case "rotate":
				if !c.ShouldRotateCred {
					t.Error("ShouldRotateCred not set")
				}
			case "abort":
				if !c.ShouldAbort {
					t.Error("ShouldAbort not set")
				}
			case "drop_response_format":
				if !c.ShouldDropResponseFormat {
					t.Error("ShouldDropResponseFormat not set")
				}
				if c.ShouldAbort {
					t.Error("ShouldDropResponseFormat must not abort — recovery is possible")
				}
			case "retry":
				if !c.Retryable {
					t.Error("Retryable not set")
				}
			case "":
				// no specific hint expected
			}
		})
	}
}

func TestClassify_OutputBudgetExhausted(t *testing.T) {
	err := errors.New("streamed response produced no content (finish_reason=length): output token budget exhausted before any content — the model may have spent max_tokens on reasoning; raise max_tokens")
	c := Classify(err, ErrorMeta{})
	if c.Reason != ReasonOutputBudget {
		t.Errorf("reason = %v, want %v", c.Reason, ReasonOutputBudget)
	}
	if c.Retryable {
		t.Error("output-budget exhaustion must not retry unchanged")
	}
	if c.ShouldCompress {
		t.Error("compaction cannot reclaim output budget")
	}
}

func TestClassify_priority(t *testing.T) {
	// Status code beats message pattern: 429 overrides any billing text in body
	err := errors.New("insufficient credits for model. rate limit exceeded")
	c := Classify(err, ErrorMeta{StatusCode: 429})
	if c.Reason != ReasonRateLimit {
		t.Errorf("status 429 should win over billing pattern, got %v", c.Reason)
	}

	// Context overflow takes priority over generic 400
	err = errors.New("request exceeds the maximum context length of 128k tokens")
	c = Classify(err, ErrorMeta{StatusCode: 400})
	if c.Reason != ReasonContextOverflow {
		t.Errorf("context overflow pattern should win over generic 400, got %v", c.Reason)
	}
}

func TestIsContextOverflow(t *testing.T) {
	err := errors.New("context length exceeded")
	if !IsContextOverflow(err, ErrorMeta{}) {
		t.Error("expected IsContextOverflow = true")
	}
	err = errors.New("random error")
	if IsContextOverflow(err, ErrorMeta{}) {
		t.Error("expected IsContextOverflow = false")
	}
	err = nil
	if IsContextOverflow(err, ErrorMeta{}) {
		t.Error("expected IsContextOverflow = false for nil")
	}
}

func TestErrorReasonString(t *testing.T) {
	tests := map[ErrorReason]string{
		ReasonUnknown:               "unknown",
		ReasonAuth:                  "auth",
		ReasonAuthPermanent:         "auth_permanent",
		ReasonBilling:               "billing",
		ReasonRateLimit:             "rate_limit",
		ReasonOverloaded:            "overloaded",
		ReasonServerError:           "server_error",
		ReasonTimeout:               "timeout",
		ReasonContextOverflow:       "context_overflow",
		ReasonOutputBudget:          "output_budget",
		ReasonPayloadTooLarge:       "payload_too_large",
		ReasonModelNotFound:         "model_not_found",
		ReasonContentPolicyBlocked:  "content_policy_blocked",
		ReasonProviderPolicyBlocked: "provider_policy_blocked",
		ReasonFormatError:           "format_error",
	}
	for reason, want := range tests {
		got := reason.String()
		if got != want {
			t.Errorf("ErrorReason(%d).String() = %q, want %q", reason, got, want)
		}
	}
}

func TestClassifiedError_Error(t *testing.T) {
	ce := ClassifiedError{Reason: ReasonBilling, Message: "out of credits"}
	if ce.Error() != "billing: out of credits" {
		t.Errorf("Error() = %q, want %q", ce.Error(), "billing: out of credits")
	}
}

// fakeAPIError mirrors providers.APIError's typed surface without
// importing it — this package stays dependency-free.
type fakeAPIError struct {
	status int
	code   string
}

func (e *fakeAPIError) Error() string        { return "provider returned trouble" }
func (e *fakeAPIError) HTTPStatus() int      { return e.status }
func (e *fakeAPIError) ProviderCode() string { return e.code }

// TestClassify_typedStatusBeatsStringParsing verifies a structured error
// is classified by its HTTP status even when the message text would
// classify differently (or not at all).
func TestClassify_typedStatusBeatsStringParsing(t *testing.T) {
	// Message text says nothing classifiable; the typed 401 must win.
	err := &fakeAPIError{status: 401, code: "invalid_api_key"}
	c := Classify(err, ErrorMeta{})
	if c.Reason != ReasonAuth {
		t.Errorf("Reason = %v, want auth", c.Reason)
	}
	if !c.ShouldRotateCred {
		t.Error("expected ShouldRotateCred for typed 401")
	}
	if c.Retryable {
		t.Error("a 401 must not be retried — the identical request cannot authenticate")
	}
	if !c.ShouldAbort {
		t.Error("expected ShouldAbort for typed 401 so the diagnosis surfaces when no fallback fires")
	}

	// Wrapped typed errors must be found through errors.As.
	wrapped := fmt.Errorf("call failed: %w", &fakeAPIError{status: 429})
	c = Classify(wrapped, ErrorMeta{})
	if c.Reason != ReasonRateLimit {
		t.Errorf("Reason = %v, want rate_limit", c.Reason)
	}
}

// TestClassify_authErrorsFailFast pins yaah-gkll.1: an auth-classified
// status (401, 403) is never retryable — the request carries the same
// credential on every replay, so the backoff ladder only burns wall clock —
// but rotation (fallback) stays armed for the one recovery that can work.
func TestClassify_authErrorsFailFast(t *testing.T) {
	tests := []struct {
		name string
		err  error
		meta ErrorMeta
	}{
		{"status-driven 401", errors.New("request failed"), ErrorMeta{StatusCode: 401}},
		{"status-driven 403 access denied", errors.New("access denied"), ErrorMeta{StatusCode: 403}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Classify(tt.err, tt.meta)
			if c.Reason != ReasonAuth {
				t.Fatalf("Reason = %v, want auth", c.Reason)
			}
			if c.Retryable {
				t.Error("Retryable must be false — no replay can fix the credential")
			}
			if !c.ShouldAbort {
				t.Error("ShouldAbort must be true — surface the diagnosis instead of backing off")
			}
			if !c.ShouldRotateCred {
				t.Error("ShouldRotateCred must stay true — a configured fallback fires before the abort")
			}
		})
	}
}

// The 403 billing variant keeps the pre-existing posture: quota and credit
// exhaustion can clear on its own (top-up, window reset), so backoff stays
// armed there. Only the auth class fails fast.
func TestClassify_403BillingStaysBackable(t *testing.T) {
	c := Classify(errors.New("spending limit exceeded"), ErrorMeta{StatusCode: 403})
	if c.Reason != ReasonBilling {
		t.Fatalf("Reason = %v, want billing", c.Reason)
	}
	if !c.Retryable {
		t.Error("billing exhaustion stays retryable — it can clear without a config change")
	}
	if c.ShouldAbort {
		t.Error("billing exhaustion must not abort — backoff then rotate")
	}
	if !c.ShouldRotateCred {
		t.Error("billing exhaustion should rotate")
	}
}

// TestClassify_providerCodeIsSearchable verifies a structured code that
// previously only lived inside raw response bodies still drives
// classification when the rendered message omits it.
func TestClassify_providerCodeIsSearchable(t *testing.T) {
	// Status 0 (transport-level): message patterns decide, so the
	// appended provider code must be searchable.
	err := &fakeAPIError{status: 0, code: "insufficient_quota"}
	c := Classify(err, ErrorMeta{})
	if c.Reason != ReasonBilling {
		t.Errorf("Reason = %v, want billing from provider code", c.Reason)
	}
}

// The provider is in thinking mode and requires reasoning_content be replayed.
// yaah-31j: the same replay demand after a mid-session fallback swap —
// the history originates from the swapped-out primary, so no config fix
// applies and the advice must name the swap.
func TestClassify_thinkingModeReplayWithForeignHistoryGetsSwapAdvice(t *testing.T) {
	err := errors.New("The `content[].thinking` in the thinking mode must be passed back to the API.")
	c := Classify(err, ErrorMeta{StatusCode: 400, Model: "deepseek-flash", NumMessages: 5, ProviderSwapped: true})

	if c.Reason != ReasonThinkingModeRequired {
		t.Fatalf("reason = %v, want %v", c.Reason, ReasonThinkingModeRequired)
	}
	if !c.ShouldAbort {
		t.Error("ShouldAbort must be true — foreign history cannot be replayed")
	}
	if strings.Contains(c.Message, "set `thinking: true`") {
		t.Fatalf("config advice must not be given for foreign history: %s", c.Message)
	}
	if !strings.Contains(c.Message, "swapped-out primary") {
		t.Fatalf("message should name the swap cause: %s", c.Message)
	}
}

// Regression guard for the inverted rule that stripped it instead — which
// guaranteed the identical 400 on every retry.
func TestClassify_thinkingModeRequiredIsActionable(t *testing.T) {
	err := errors.New("The `content[].thinking` in the thinking mode must be passed back to the API.")
	c := Classify(err, ErrorMeta{StatusCode: 400, Model: "deepseek-flash", NumMessages: 5})

	if c.Reason != ReasonThinkingModeRequired {
		t.Fatalf("reason = %v, want %v", c.Reason, ReasonThinkingModeRequired)
	}
	if c.ShouldStripReasoning {
		t.Error("ShouldStripReasoning must be false — stripping is the opposite of the remedy")
	}
	if c.Retryable {
		t.Error("Retryable must be false — the request cannot succeed unchanged")
	}
	if !strings.Contains(c.Message, "thinking: true") {
		t.Errorf("message must name the config knob, got %q", c.Message)
	}
}

// A provider that genuinely does not understand the field is still worth
// stripping it for — that path must survive the split. Note the message is
// deliberately free of "invalid request", which classifies as format_error
// earlier in the chain.
func TestClassify_reasoningContentUnsupportedStillStrips(t *testing.T) {
	err := errors.New("reasoning_content is not supported by this model")
	c := Classify(err, ErrorMeta{StatusCode: 400})

	if c.Reason != ReasonReasoningContentMissing {
		t.Fatalf("reason = %v, want %v", c.Reason, ReasonReasoningContentMissing)
	}
	if !c.ShouldStripReasoning {
		t.Error("ShouldStripReasoning should be set for an unsupported field")
	}
}

// Strict OpenAI-compatible endpoints (Mistral, ZAI/GLM) reject an unknown
// message field with 422 extra_forbidden, not 400. The strip-and-retry path
// must cover that status too: the body still names reasoning_content and an
// unsupported-field phrase.
func TestClassify_reasoningContentRejectedWith422(t *testing.T) {
	err := errors.New(`provider returned 422: {"detail":[{"type":"extra_forbidden","loc":["body","messages",2,"assistant","reasoning_content"],"msg":"Extra inputs are not permitted"}]}`)
	c := Classify(err, ErrorMeta{StatusCode: 422, Model: "zai-glm-5-3", NumMessages: 4})

	if c.Reason != ReasonReasoningContentMissing {
		t.Fatalf("reason = %v, want %v", c.Reason, ReasonReasoningContentMissing)
	}
	if !c.ShouldStripReasoning {
		t.Error("ShouldStripReasoning should be set for a 422 extra_forbidden rejection")
	}
	if c.ShouldAbort {
		t.Error("ShouldAbort must be false - stripping and retrying is a recovery")
	}
}

func TestClassify_responseFormatRejectedWith422(t *testing.T) {
	err := errors.New(`provider returned 422: {"detail":[{"type":"extra_forbidden","loc":["body","response_format","type"],"msg":"Extra inputs are not permitted"}]}`)
	c := Classify(err, ErrorMeta{StatusCode: 422, Model: "mistral-large", NumMessages: 4})

	if c.Reason != ReasonFormatError {
		t.Fatalf("reason = %v, want %v", c.Reason, ReasonFormatError)
	}
	if !c.ShouldDropResponseFormat {
		t.Error("ShouldDropResponseFormat should be set for a 422 extra_forbidden rejection naming response_format")
	}
	if c.ShouldAbort {
		t.Error("ShouldAbort must be false - dropping and replaying is a recovery")
	}
}

// A 422 message that merely MENTIONS response_format without an
// unsupported phrase must not strip — the both-conditions rule keeps a
// gateway echo from triggering a format drop on the semantic path (the
// broad 400 substring match is pre-existing deliberate behavior).
func TestClassify_responseFormatProseOnlyDoesNotDrop(t *testing.T) {
	err := errors.New(`provider returned 422: request echoed — response_format was accepted by the upstream queue`)
	c := Classify(err, ErrorMeta{StatusCode: 422, Model: "m", NumMessages: 4})

	if c.ShouldDropResponseFormat {
		t.Fatalf("prose mentioning response_format must not drop the parameter: %+v", c)
	}
}

// On 422 the overflow/content-policy remedies are never reached (they live
// in the 400 branch), so a body mixing an overflow phrase with the
// response_format extra_forbidden rejection must still drop — the yield
// only applies on 400 (yaah-n7k review follow-up).
func TestClassify_responseFormat422OverridesOverflowPhrase(t *testing.T) {
	err := errors.New(`provider returned 422: {"detail":[{"type":"extra_forbidden","loc":["body","response_format","type"],"msg":"Extra inputs are not permitted"},{"type":"value_error","msg":"the model context length is 8192 tokens"}]}`)
	c := Classify(err, ErrorMeta{StatusCode: 422, Model: "m", NumMessages: 4})

	if !c.ShouldDropResponseFormat {
		t.Fatalf("422 mixed overflow+response_format must still drop (no 400-branch remedy exists): %+v", c)
	}
}

// A message carrying BOTH signals must resolve to replay, not strip. The two
// remedies are opposites, so the ordering is load-bearing: "thinking is not
// supported" (a genuine strip case) must still classify as strip while a
// message that also says the content must be passed back resolves to replay.
func TestClassify_replayOutranksStripWhenBothSignalsPresent(t *testing.T) {
	err := errors.New("reasoning_content is not supported unless content[].thinking in the thinking mode must be passed back to the API")
	c := Classify(err, ErrorMeta{StatusCode: 400, Model: "deepseek-flash", NumMessages: 3})

	if c.Reason != ReasonThinkingModeRequired {
		t.Fatalf("reason = %v, want %v", c.Reason, ReasonThinkingModeRequired)
	}
	if c.ShouldStripReasoning {
		t.Error("ShouldStripReasoning must be false — replay and strip are opposite remedies")
	}

	// The remediation suffix must not trip the replay branch on its own.
	strip := Classify(errors.New("No endpoints found that support tool use. To learn more, see our docs: reasoning_content must be provided"), ErrorMeta{StatusCode: 400})
	if strip.Reason == ReasonThinkingModeRequired {
		t.Error("replay patterns alone must not match without a thinking/reasoning token")
	}
}

// The unsupported-field branch must catch the phrasings gateways and
// OpenAI-strict servers actually use, not just "not supported".
func TestClassify_unsupportedFieldPhrasings(t *testing.T) {
	for _, msg := range []string{
		"Unsupported parameter: 'reasoning_content' is not supported with this model.",
		"reasoning_content is not allowed for this model",
		"unexpected field reasoning_content",
		"Unknown argument 'reasoning_content'",
	} {
		t.Run(msg[0:20], func(t *testing.T) {
			c := Classify(errors.New(msg), ErrorMeta{StatusCode: 400, NumMessages: 2})
			if !c.ShouldStripReasoning {
				t.Errorf("ShouldStripReasoning = false for %q (reason=%v)", msg, c.Reason)
			}
		})
	}
}

// retryAfterError is a structured provider error carrying an HTTP status
// and a raw Retry-After header value, exercising errorclassify's
// consumer-side interfaces without importing providers.
type retryAfterError struct {
	status int
	header string
	msg    string
}

func (e *retryAfterError) Error() string            { return e.msg }
func (e *retryAfterError) HTTPStatus() int          { return e.status }
func (e *retryAfterError) ProviderCode() string     { return "" }
func (e *retryAfterError) RetryAfterHeader() string { return e.header }

// TestClassify_retryAfter pins yaah-mwfn.4: a rate-limit classification
// honors the provider's own Retry-After wait (delta-seconds or HTTP-date,
// clamped to maxRetryAfterWait), and no other classification does.
func TestClassify_retryAfter(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name        string
		err         error
		meta        ErrorMeta
		wantReason  ErrorReason
		wantRA      time.Duration
		raTolerance time.Duration
	}{
		{"delta-seconds honored", &retryAfterError{status: 429, header: "30", msg: "rate limit"}, ErrorMeta{}, ReasonRateLimit, 30 * time.Second, 0},
		{"http-date honored", &retryAfterError{status: 429, header: now.Add(20 * time.Second).UTC().Format(http.TimeFormat), msg: "rate limit"}, ErrorMeta{}, ReasonRateLimit, 20 * time.Second, 5 * time.Second},
		{"clamped to the cap", &retryAfterError{status: 429, header: "3600", msg: "rate limit"}, ErrorMeta{}, ReasonRateLimit, maxRetryAfterWait, 0},
		{"negative ignored", &retryAfterError{status: 429, header: "-5", msg: "rate limit"}, ErrorMeta{}, ReasonRateLimit, 0, 0},
		{"unparseable ignored", &retryAfterError{status: 429, header: "soon", msg: "rate limit"}, ErrorMeta{}, ReasonRateLimit, 0, 0},
		{"absent header", &retryAfterError{status: 429, msg: "rate limit"}, ErrorMeta{}, ReasonRateLimit, 0, 0},
		{"non-rate-limit reason ignores the header", &retryAfterError{status: 401, header: "30", msg: "unauthorized"}, ErrorMeta{}, ReasonAuth, 0, 0},
		{"wrapped error still parsed", fmt.Errorf("call failed: %w", &retryAfterError{status: 429, header: "10", msg: "rate limit"}), ErrorMeta{}, ReasonRateLimit, 10 * time.Second, 0},
		{"plain error without the interface", errors.New("rate limit exceeded"), ErrorMeta{StatusCode: 429}, ReasonRateLimit, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Classify(tt.err, tt.meta)
			if c.Reason != tt.wantReason {
				t.Errorf("Reason = %v, want %v", c.Reason, tt.wantReason)
			}
			if tt.raTolerance == 0 {
				if c.RetryAfter != tt.wantRA {
					t.Errorf("RetryAfter = %v, want %v", c.RetryAfter, tt.wantRA)
				}
			} else if d := c.RetryAfter - tt.wantRA; d < -tt.raTolerance || d > tt.raTolerance {
				t.Errorf("RetryAfter = %v, want %v +/- %v", c.RetryAfter, tt.wantRA, tt.raTolerance)
			}
		})
	}
}

// TestClassify_quotaExhausted429FailFast pins yaah-mwfn.4 (owner decision
// reversing the 57b0a53e pin): a 429 whose body carries explicit
// balance/billing/credit exhaustion markers and no transient phrasing is
// NOT retried — replaying the identical request against an exhausted key
// only burns wall clock and quota, the same fail-fast philosophy 401/403
// follow (yaah-gkll.1). Transient phrasing explicitly excludes
// exhaustion, and a bare 429 or Google-style "quota exceeded" with no
// explicit markers stays a rate limit.
func TestClassify_quotaExhausted429FailFast(t *testing.T) {
	tests := []struct {
		name       string
		msg        string
		wantReason ErrorReason
		wantRetry  bool
	}{
		{"insufficient balance", "Insufficient balance, please top up", ReasonBilling, false},
		{"exceeded current quota", "You have exceeded your current quota", ReasonBilling, false},
		{"payment required text", "payment required: add a payment method", ReasonBilling, false},
		{"transient phrasing excludes exhaustion", "You have exceeded your current quota, please retry after 60s", ReasonRateLimit, true},
		{"rpm window is transient", "Rate limit reached for requests per minute (RPM)", ReasonRateLimit, true},
		{"concurrency window is transient", "too many concurrent requests", ReasonRateLimit, true},
		{"google-style quota exceeded stays rate limit", "quota exceeded", ReasonRateLimit, true},
		{"bare 429 stays rate limit", "too many requests", ReasonRateLimit, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Classify(errors.New(tt.msg), ErrorMeta{StatusCode: 429})
			if c.Reason != tt.wantReason {
				t.Errorf("Reason = %v, want %v", c.Reason, tt.wantReason)
			}
			if c.Retryable != tt.wantRetry {
				t.Errorf("Retryable = %v, want %v", c.Retryable, tt.wantRetry)
			}
			if !c.ShouldRotateCred {
				t.Error("rotation must stay armed for the one recovery that can work")
			}
		})
	}
}
