package llm

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent/errorclassify"
	"github.com/goatherdai/yaah/internal/providerhealth"
	"github.com/goatherdai/yaah/internal/types"
)

type breakerTestProvider struct {
	key string

	mu       sync.Mutex
	calls    int
	failErr  error
	failures int // negative means every call fails
	response *types.ChatResponse
}

func newBreakerTestProvider(key string, failErr error) *breakerTestProvider {
	p := &breakerTestProvider{key: key, failErr: failErr, failures: -1}
	if failErr == nil {
		p.failures = 0
		p.response = breakerTestResponse("ok")
	}
	return p
}

func breakerTestResponse(content string) *types.ChatResponse {
	return &types.ChatResponse{
		Model: "test-model",
		Choices: []types.Choice{{
			Message:      types.Message{Role: "assistant", Content: content},
			FinishReason: "stop",
		}},
	}
}

func (p *breakerTestProvider) CredentialKey() string { return p.key }

func (p *breakerTestProvider) Send(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	failErr := p.failErr
	failures := p.failures
	response := p.response
	p.mu.Unlock()
	if failErr != nil && (failures < 0 || call <= failures) {
		return nil, failErr
	}
	if response != nil {
		return response, nil
	}
	return breakerTestResponse("ok"), nil
}

func (p *breakerTestProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func newBreakerTestClient(r *providerhealth.Registry, primary, fallback Provider) *Client {
	c := &Client{
		Provider:         primary,
		FallbackProvider: fallback,
		Breaker:          r,
		ProviderName:     "primary",
		Model:            "test-model",
		MaxRetries:       0,
		RetryBackoff:     time.Millisecond,
	}
	if fallback != nil {
		c.FallbackProviderName = "fallback"
		c.FallbackModel = "test-model"
	}
	return c
}

func callBreakerTestClient(c *Client) (CallResult, error) {
	return c.Call(context.Background(), types.ChatRequest{
		Model:    "test-model",
		Messages: []types.Message{types.UserMsg("hello")},
	})
}

func openBreakerTestKey(t *testing.T, r *providerhealth.Registry, key string) {
	t.Helper()
	p, ok := r.Admit(key)
	if !ok {
		t.Fatalf("Admit(%q) denied a new key", key)
	}
	r.RecordFailure(p, providerhealth.FailureHard)
}

func TestCallBreakerSoftTripThenFallback(t *testing.T) {
	r := providerhealth.NewRegistry("")
	primary := newBreakerTestProvider("primary-credential", statusError{status: 500, msg: "internal server error"})
	fallback := newBreakerTestProvider("fallback-credential", nil)
	c := newBreakerTestClient(r, primary, fallback)

	for i := 1; i <= 3; i++ {
		if _, err := callBreakerTestClient(c); err == nil {
			t.Fatalf("call %d succeeded, want provider failure", i)
		}
		state := r.Snapshot(primary.key)
		if i < 3 && state.Open {
			t.Fatalf("call %d opened breaker early: state = %+v", i, state)
		}
		if i == 3 && (!state.Open || state.Trips != 1) {
			t.Fatalf("third failure state = %+v, want open trip 1", state)
		}
	}

	result, err := callBreakerTestClient(c)
	if err != nil {
		t.Fatalf("fallback call failed: %v", err)
	}
	if result.Message.Content != "ok" {
		t.Fatalf("fallback content = %q, want ok", result.Message.Content)
	}
	if got := primary.callCount(); got != 3 {
		t.Fatalf("primary calls = %d, want 3; open breaker sent another request", got)
	}
	if got := fallback.callCount(); got != 1 {
		t.Fatalf("fallback calls = %d, want 1", got)
	}
}

func TestCallBreakerHardStatus404ThenFallback(t *testing.T) {
	r := providerhealth.NewRegistry("")
	primary := newBreakerTestProvider("primary-404", statusError{status: 404, msg: "gateway route missing"})
	fallback := newBreakerTestProvider("fallback-404", nil)
	c := newBreakerTestClient(r, primary, fallback)

	if _, err := callBreakerTestClient(c); err == nil {
		t.Fatal("first call succeeded, want generic 404")
	}
	if state := r.Snapshot(primary.key); !state.Open || state.Trips != 1 {
		t.Fatalf("404 state = %+v, want immediate hard trip", state)
	}
	if _, err := callBreakerTestClient(c); err != nil {
		t.Fatalf("second call did not fail over: %v", err)
	}
	if got := primary.callCount(); got != 1 {
		t.Fatalf("primary calls = %d, want 1", got)
	}
	if got := fallback.callCount(); got != 1 {
		t.Fatalf("fallback calls = %d, want 1", got)
	}
}

func TestCallBreakerNeverEmptyWhenAllProvidersOpen(t *testing.T) {
	r := providerhealth.NewRegistry("")
	primary := newBreakerTestProvider("primary-open", statusError{status: 500, msg: "internal server error"})
	fallback := newBreakerTestProvider("fallback-open", statusError{status: 500, msg: "internal server error"})
	openBreakerTestKey(t, r, primary.key)
	openBreakerTestKey(t, r, fallback.key)
	c := newBreakerTestClient(r, primary, fallback)

	if _, err := callBreakerTestClient(c); err == nil {
		t.Fatal("call succeeded, want the forced attempt's provider error")
	}
	if got := primary.callCount() + fallback.callCount(); got != 1 {
		t.Fatalf("provider calls = %d, want exactly one never-empty attempt", got)
	}
	if state := r.Snapshot(fallback.key); !state.Open || state.Trips != 2 {
		t.Fatalf("forced failure state = %+v, want re-armed trip 2", state)
	}
}

func TestCallBreakerRecordsServingProviderAfterSwap(t *testing.T) {
	r := providerhealth.NewRegistry("")
	primary := newBreakerTestProvider("primary-before-swap", statusError{status: 500, msg: "internal server error"})
	fallback := newBreakerTestProvider("fallback-after-swap", statusError{status: 500, msg: "internal server error"})
	openBreakerTestKey(t, r, primary.key)
	c := newBreakerTestClient(r, primary, fallback)

	if _, err := callBreakerTestClient(c); err == nil {
		t.Fatal("call succeeded, want fallback failure")
	}
	if state := r.Snapshot(primary.key); state.Consecutive != 0 || state.Trips != 1 {
		t.Fatalf("failure was recorded against the wrong provider: primary state = %+v", state)
	}
	if state := r.Snapshot(fallback.key); state.Consecutive != 1 || state.Open {
		t.Fatalf("fallback state = %+v, want one transient failure", state)
	}
}

func TestCallBreakerHalfOpenSuccessClears(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	r := providerhealth.NewRegistryWithClock("", func() time.Time { return now })
	primary := newBreakerTestProvider("half-open-client", nil)
	openBreakerTestKey(t, r, primary.key)
	now = now.Add(time.Minute)
	c := newBreakerTestClient(r, primary, nil)

	if _, err := callBreakerTestClient(c); err != nil {
		t.Fatalf("half-open probe failed: %v", err)
	}
	if state := r.Snapshot(primary.key); state.Open || state.Trips != 0 {
		t.Fatalf("successful client probe did not clear breaker: state = %+v", state)
	}
}

func TestCallBreakerContentPolicyFailoverIsNeutral(t *testing.T) {
	t.Run("error response", func(t *testing.T) {
		r := providerhealth.NewRegistry("")
		primary := newBreakerTestProvider("policy-error", statusError{status: 400, msg: "Your request violates our usage policies"})
		fallback := newBreakerTestProvider("policy-fallback", nil)
		c := newBreakerTestClient(r, primary, fallback)

		result, err := callBreakerTestClient(c)
		if err != nil {
			t.Fatalf("content-policy failover failed: %v", err)
		}
		if result.Message.Content != "ok" || fallback.callCount() != 1 {
			t.Fatalf("result = %+v, fallback calls = %d; want fallback success", result, fallback.callCount())
		}
		if state := r.Snapshot(primary.key); state.Open || state.Consecutive != 0 || state.Trips != 0 {
			t.Fatalf("content policy changed health: state = %+v", state)
		}
	})

	t.Run("HTTP success refusal", func(t *testing.T) {
		r := providerhealth.NewRegistry("")
		primary := newBreakerTestProvider("policy-success", nil)
		primary.response = &types.ChatResponse{Choices: []types.Choice{{
			Message:      types.Message{Role: "assistant", Refusal: "I cannot help with that"},
			FinishReason: "stop",
		}}}
		fallback := newBreakerTestProvider("policy-success-fallback", nil)
		c := newBreakerTestClient(r, primary, fallback)

		result, err := callBreakerTestClient(c)
		if err != nil {
			t.Fatalf("refusal failover failed: %v", err)
		}
		if result.Message.Content != "ok" || fallback.callCount() != 1 {
			t.Fatalf("result = %+v, fallback calls = %d; want fallback success", result, fallback.callCount())
		}
		if state := r.Snapshot(primary.key); state.Open || state.Consecutive != 0 || state.Trips != 0 {
			t.Fatalf("HTTP refusal changed health: state = %+v", state)
		}
	})

	t.Run("no fallback preserves refusal", func(t *testing.T) {
		r := providerhealth.NewRegistry("")
		primary := newBreakerTestProvider("policy-no-fallback", nil)
		primary.response = &types.ChatResponse{Choices: []types.Choice{{
			Message:      types.Message{Role: "assistant", Refusal: "I cannot help with that"},
			FinishReason: "stop",
		}}}
		c := newBreakerTestClient(r, primary, nil)

		result, err := callBreakerTestClient(c)
		if err != nil {
			t.Fatalf("refusal returned an error without fallback: %v", err)
		}
		if result.Message.Content != "I cannot help with that" {
			t.Fatalf("refusal content = %q, want original refusal", result.Message.Content)
		}
	})
}

func TestCallBreakerCallerCancellationIsNeutral(t *testing.T) {
	r := providerhealth.NewRegistry("")
	primary := newBreakerTestProvider("canceled-key", statusError{status: 500, msg: "internal server error"})
	c := newBreakerTestClient(r, primary, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.Call(ctx, types.ChatRequest{Model: "test-model"})
	if err == nil {
		t.Fatal("canceled call succeeded, want provider error")
	}
	if state := r.Snapshot(primary.key); state.Consecutive != 0 || state.Open {
		t.Fatalf("caller cancellation poisoned health: state = %+v", state)
	}
}

func TestBreakerFailureKind(t *testing.T) {
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name string
		err  error
		meta errorclassify.ErrorMeta
		ctx  context.Context
		want providerhealth.FailureKind
	}{
		{name: "auth", err: statusError{status: 401, msg: "invalid api key"}, want: providerhealth.FailureHard},
		{name: "hard 402 even when transient wording", err: statusError{status: 402, msg: "usage limit exceeded. try again in 5 minutes"}, want: providerhealth.FailureHard},
		{name: "quota exhausted 429", err: statusError{status: 429, msg: "You have exceeded your current quota"}, want: providerhealth.FailureHard},
		{name: "transient 429", err: statusError{status: 429, msg: "Too many requests"}, want: providerhealth.FailureTransient},
		{name: "server error", err: statusError{status: 500, msg: "Internal Server Error"}, want: providerhealth.FailureTransient},
		{name: "overloaded", err: statusError{status: 503, msg: "Service Unavailable"}, want: providerhealth.FailureTransient},
		{name: "network", err: errors.New("connection refused"), want: providerhealth.FailureTransient},
		{name: "unknown stays neutral", err: errors.New("unclassified local failure"), want: providerhealth.FailureNeutral},
		{name: "content policy", err: statusError{status: 400, msg: "Your request violates our usage policies"}, want: providerhealth.FailureNeutral},
		{name: "404 model not found is hard status", err: statusError{status: 404, msg: "model not found"}, want: providerhealth.FailureHard},
		{name: "model not found without 404 is neutral", err: errors.New("model not found"), meta: errorclassify.ErrorMeta{StatusCode: 200}, want: providerhealth.FailureNeutral},
		{name: "overflow is request shape", err: statusError{status: 500, msg: "context length exceeded"}, want: providerhealth.FailureNeutral},
		{name: "premature stream ladder stays neutral", err: ErrPrematureStreamClose, want: providerhealth.FailureNeutral},
		{name: "caller cancellation", err: statusError{status: 500, msg: "Internal Server Error"}, ctx: canceledCtx, want: providerhealth.FailureNeutral},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			classified := errorclassify.Classify(tt.err, tt.meta)
			if got := breakerFailureKind(ctx, tt.err, classified); got != tt.want {
				t.Fatalf("breakerFailureKind() = %v, want %v (classification = %+v)", got, tt.want, classified)
			}
		})
	}
}

func TestBreakerKeyCredentialAndNameFallback(t *testing.T) {
	withCredential := newBreakerTestProvider("credential-fingerprint", nil)
	if got := breakerKey(withCredential, "alias"); got != "credential-fingerprint" {
		t.Fatalf("breakerKey() = %q, want credential fingerprint", got)
	}
	plain := &healingProvider{}
	if got := breakerKey(plain, "alias"); got != "name:alias" {
		t.Fatalf("name fallback = %q, want name:alias", got)
	}
	if got := breakerKey(plain, ""); got != "" {
		t.Fatalf("empty identity = %q, want health tracking disabled", got)
	}
}
