package observability

import (
	"context"
	"testing"

	"github.com/goatherdai/yaah/internal/providers"
	"github.com/goatherdai/yaah/internal/types"
)

type healthIdentityProvider struct {
	key string
}

func (p healthIdentityProvider) Send(context.Context, types.ChatRequest) (*types.ChatResponse, error) {
	return nil, nil
}

func (p healthIdentityProvider) SendStream(context.Context, types.ChatRequest) (<-chan providers.StreamChunk, <-chan error) {
	return nil, nil
}

func (p healthIdentityProvider) CredentialKey() string { return p.key }

func TestInstrumentedProviderForwardsCredentialKey(t *testing.T) {
	inner := healthIdentityProvider{key: "credential-fingerprint"}
	wrapped := &InstrumentedProvider{Inner: inner}
	if got := wrapped.CredentialKey(); got != inner.key {
		t.Fatalf("CredentialKey() = %q, want %q", got, inner.key)
	}
}
