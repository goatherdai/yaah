package providers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/goatherdai/yaah/internal/types"
)

func TestAPIError_withRetryAfter(t *testing.T) {
	h := http.Header{"Retry-After": []string{"7"}}
	e := newAPIError(429, []byte(`{"error":{"message":"rate limit"}}`)).withRetryAfter(h)
	if e.RetryAfter != "7" {
		t.Errorf("RetryAfter = %q, want %q", e.RetryAfter, "7")
	}
	if e.RetryAfterHeader() != "7" {
		t.Errorf("RetryAfterHeader() = %q, want %q", e.RetryAfterHeader(), "7")
	}
	// An absent header leaves the field empty.
	if got := newAPIError(429, nil).withRetryAfter(http.Header{}).RetryAfter; got != "" {
		t.Errorf("absent header: RetryAfter = %q, want empty", got)
	}
}

// TestSend_capturesRetryAfter pins the OpenAI-compatible path: the raw
// header survives from the HTTP response into the structured error
// (yaah-mwfn.4).
func TestSend_capturesRetryAfter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	}))
	t.Cleanup(srv.Close)

	c := NewOpenAIClient(srv.URL, "sk-test", 30)
	_, err := c.Send(t.Context(), types.ChatRequest{
		Model:    "m",
		Messages: []types.Message{{Role: "user", Content: "hi"}},
	})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("Send() error = %v, want *APIError", err)
	}
	if apiErr.RetryAfter != "7" {
		t.Errorf("RetryAfter = %q, want %q", apiErr.RetryAfter, "7")
	}
}

// TestAnthropicAPIError_capturesRetryAfter pins the native path: the SDK
// keeps the raw response, and the conversion carries the header over.
func TestAnthropicAPIError_capturesRetryAfter(t *testing.T) {
	resp := &http.Response{Header: http.Header{"Retry-After": []string{"5"}}}
	err := anthropicAPIError(&anthropic.Error{StatusCode: 429, Response: resp})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("anthropicAPIError() = %v, want *APIError", err)
	}
	if apiErr.RetryAfter != "5" {
		t.Errorf("RetryAfter = %q, want %q", apiErr.RetryAfter, "5")
	}

	// No response attached: no header, and no panic.
	err = anthropicAPIError(&anthropic.Error{StatusCode: 429})
	if !errors.As(err, &apiErr) {
		t.Fatalf("anthropicAPIError() = %v, want *APIError", err)
	}
	if apiErr.RetryAfter != "" {
		t.Errorf("no response: RetryAfter = %q, want empty", apiErr.RetryAfter)
	}
}
