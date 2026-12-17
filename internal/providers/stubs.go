package providers

import (
	"context"
	"fmt"

	"github.com/goatherdai/yaah/internal/types"
)

// NoProviderStub is returned when the configured provider is unusable (or no
// provider is configured at all). It satisfies the Provider interface but
// returns a helpful error on every Send call, so a session that would
// otherwise misroute its request to the wrong endpoint fails clearly instead.
type NoProviderStub struct {
	// Provider is the configured provider name the session asked for but could
	// not use. Empty means no provider is configured at all.
	Provider string
}

// Send implements the Provider interface with an error directing the
// user to configure a provider.
func (s *NoProviderStub) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	if s.Provider == "" {
		return nil, fmt.Errorf("no provider configured — run 'yaah config edit' to add one")
	}
	return nil, fmt.Errorf("provider %q is not usable (missing or unresolved API key) — set its credential and retry, or run 'yaah config edit' to fix ~/.yaah/config.yaml", s.Provider)
}

// OAuthErrorStub is returned when an OAuth provider has no stored token.
// It satisfies the provider interface but returns an authentication error
// on every Send call.
type OAuthErrorStub struct {
	Provider string
	Err      error
}

// Send implements the Provider interface with an OAuth authentication error.
func (s *OAuthErrorStub) Send(ctx context.Context, req types.ChatRequest) (*types.ChatResponse, error) {
	if s.Err != nil {
		return nil, fmt.Errorf("provider %q: %w", s.Provider, s.Err)
	}
	return nil, fmt.Errorf("provider %q not authenticated — run 'yaah login %s'", s.Provider, s.Provider)
}
