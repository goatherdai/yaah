package llm

import (
	"context"

	"github.com/goatherdai/yaah/internal/types"
)

// Provider is the interface for synchronous model backends.
type Provider interface {
	Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error)
}

// StreamProvider is a provider that supports streaming responses.
type StreamProvider interface {
	Provider
	SendStream(ctx context.Context, req types.ChatRequest) (<-chan types.StreamChunk, <-chan error)
}

// CacheControlProvider is a provider that emits Anthropic-style
// cache_control breakpoints when the pipeline marks messages with them.
//
// The capability is opt-in and default-deny: a provider that does not
// implement this interface is treated as NOT opted in, so a prompt_caching
// config on a client that would never send the breakpoints warns instead of
// silently caching nothing. That is the safe direction — most
// OpenAI-compatible endpoints reject cache_control outright (422
// extra_forbidden), and only the clients that know they accept it (explicit
// config, Copilot, the native Anthropic Messages API) claim the capability.
type CacheControlProvider interface {
	SupportsCacheControl() bool
}

// TokenCallback is called for each streamed token.
type TokenCallback func(token string)

// ThinkingCallback is called when the model outputs reasoning text.
type ThinkingCallback func(text string)

// StreamUsageCallback is called after each provider usage chunk is folded
// into the stream aggregate. It is observation only: the value is the
// aggregate so far, not a delta to accumulate again.
type StreamUsageCallback func(usage types.Usage)

// CompactFunc is called to reduce context size when token overflow is detected.
type CompactFunc func(ctx context.Context, messages []types.Message, threshold float64) []types.Message

// TrimFunc is called with the current messages when a degenerate empty
// stream is received. It should reduce the context deterministically
// (no LLM call) so the next attempt has a smaller prompt.
type TrimFunc func(ctx context.Context, messages []types.Message) []types.Message
