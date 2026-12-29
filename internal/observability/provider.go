package observability

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/goatherdai/yaah/internal/types"
)

// LLMProvider is the subset of agent.Provider + agent.StreamProvider
// that InstrumentedProvider delegates to. It avoids importing the
// agent package directly so the dependency is one-way.
type LLMProvider interface {
	Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error)
	SendStream(ctx context.Context, req types.ChatRequest) (<-chan types.StreamChunk, <-chan error)
}

// InstrumentedProvider wraps an LLMProvider with OpenTelemetry spans
// on every non-streaming Send call. Streaming calls pass through
// directly since the stream lifetime is managed by the agent loop.
type InstrumentedProvider struct {
	Inner LLMProvider
	// Verbose enables recording the full response content, reasoning,
	// and tool calls on the llm.chat span. Mirrors the Loop's OtelVerbose
	// flag so the non-streaming fallback path is traced with the same
	// detail as the streaming path.
	Verbose bool
}

// Send wraps the inner Send call in an "llm.send" span with duration
// and token usage attributes.
func (p *InstrumentedProvider) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	ctx, span := StartLLM(ctx, req.Model)
	defer span.End()
	start := time.Now()

	resp, err := p.Inner.Send(ctx, req)
	dur := time.Since(start)
	span.SetAttributes(attribute.Int64("llm.duration_ms", dur.Milliseconds()))

	if err != nil {
		RecordError(span, err)
		return nil, err
	}

	system := SystemContent(req.Messages)
	FinishLLM(span, len(req.Messages), len(system), resp.Usage)

	if p.Verbose {
		RecordSystemPrompt(span, system)
		if len(resp.Choices) > 0 {
			c := resp.Choices[0]
			RecordAssistantResponse(span, c.Message, c.FinishReason)
		}
	}

	return resp, nil
}

// SendStream passes through to the inner provider.
func (p *InstrumentedProvider) SendStream(ctx context.Context, req types.ChatRequest) (<-chan types.StreamChunk, <-chan error) {
	return p.Inner.SendStream(ctx, req)
}

// EffectiveMaxTokens forwards the optional output-cap capability to the
// wrapped provider. Without this, OTel instrumentation would hide the
// capability from the llm retry ladder and output-budget recovery would lose
// the provider's effective default.
func (p *InstrumentedProvider) EffectiveMaxTokens(req types.ChatRequest) int {
	if inner, ok := p.Inner.(interface {
		EffectiveMaxTokens(types.ChatRequest) int
	}); ok {
		return inner.EffectiveMaxTokens(req)
	}
	return 0
}

// OutputTokenCeiling forwards the provider's safe output-cap bound, if the
// wrapped provider exposes one.
func (p *InstrumentedProvider) OutputTokenCeiling(req types.ChatRequest) int {
	if inner, ok := p.Inner.(interface {
		OutputTokenCeiling(types.ChatRequest) int
	}); ok {
		return inner.OutputTokenCeiling(req)
	}
	return 0
}

// CredentialKey forwards the provider's safe health identity. Without this,
// enabling OTel would hide the fingerprint and split one credential's breaker
// state between wrapped and unwrapped clients.
func (p *InstrumentedProvider) CredentialKey() string {
	if inner, ok := p.Inner.(interface{ CredentialKey() string }); ok {
		return inner.CredentialKey()
	}
	return ""
}

// SupportsCacheControl forwards the provider's opt-in to cache_control
// breakpoints. Without this, wrapping a provider for tracing would make it
// look not-opted-in: the capability is read off the session's provider, and
// the wrapper is what the session holds. The assertion is declared inline,
// like CredentialKey above, so observability stays free of the agent family.
func (p *InstrumentedProvider) SupportsCacheControl() bool {
	if inner, ok := p.Inner.(interface{ SupportsCacheControl() bool }); ok {
		return inner.SupportsCacheControl()
	}
	return false
}
