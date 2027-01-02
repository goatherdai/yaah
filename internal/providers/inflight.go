package providers

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/goatherdai/yaah/internal/providerhealth"
)

// InflightRegistry caps concurrent in-flight chat requests per credential.
// The cap is a property of the credential (base URL + API key), not of the
// client instance: yaah mints a fresh client per dispatch
// (internal/engine/provider.go makeProvider) and compaction calls providers
// directly (internal/agent/context_manager.go), while the provider-side
// concurrency limit — ZAI's 429 [1302], for one — applies to the key. An
// instance-keyed semaphore would therefore never aggregate a fan-out.
//
// The package default registry is process-wide infrastructure by design: tests
// inject an isolated registry through NewInflightRegistry.
type InflightRegistry struct {
	mu   sync.Mutex
	sems map[string]chan struct{}
}

// NewInflightRegistry returns an empty registry. Production clients share
// the package default unless they carry their own.
func NewInflightRegistry() *InflightRegistry {
	return &InflightRegistry{sems: make(map[string]chan struct{})}
}

// defaultInflight is the process-wide in-flight registry used by clients that
// do not carry their own (acquireInflight's nil fallback).
//
// It is PROCESS-WIDE BY DESIGN and is not per-session state: the cap it
// enforces is a property of the CREDENTIAL (base URL + API key), so requests
// minted by different sessions and different client instances must aggregate
// against the same registry for the provider-side limit to hold — that
// cross-client aggregation is the whole point of the type. A per-session
// registry would let a fan-out across sessions multiply past the limit.
// Tests that need an isolated registry inject one via NewInflightRegistry
// instead of resetting this (yaah-ioke).
var defaultInflight = NewInflightRegistry()

// inflightKey fingerprints the credential a client authenticates with. Only
// the digest is ever stored or logged; the raw key never leaves the client.
// The fingerprint has one owner so the in-flight limiter and circuit breaker
// aggregate exactly the same credential identity.
func inflightKey(baseURL, apiKey string) string {
	return providerhealth.Fingerprint(baseURL, apiKey)
}

// acquire takes one in-flight slot for key, blocking while the limit is
// reached until a slot frees or ctx ends. limit <= 0 means uncapped and
// returns a no-op release. A key's semaphore capacity is fixed at first
// use: keep MaxInflight consistent across config entries that share a
// credential. The returned release is idempotent.
func (r *InflightRegistry) acquire(ctx context.Context, key string, limit int) (release func(), err error) {
	if limit <= 0 {
		return func() {}, nil
	}
	r.mu.Lock()
	sem, ok := r.sems[key]
	if !ok {
		sem = make(chan struct{}, limit)
		r.sems[key] = sem
	}
	r.mu.Unlock()

	start := time.Now()
	select {
	case sem <- struct{}{}:
		if waited := time.Since(start); waited > 0 {
			// Only the digest prefix is logged; the raw key never leaves
			// the client. Debug level: waiting is normal under a cap, but
			// the wait is the first thing to check when a fan-out feels
			// serialized. Tests use short synthetic keys, so the prefix
			// is clamped rather than sliced blindly.
			prefix := key
			if len(prefix) > 12 {
				prefix = prefix[:12]
			}
			slog.Debug("inflight cap: request waited for a slot",
				"credential", prefix, "waited", waited.Round(time.Millisecond))
		}
		var once sync.Once
		return func() { once.Do(func() { <-sem }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// acquireInflight is the per-client entry point: a nil registry means the
// process-wide default.
func acquireInflight(ctx context.Context, reg *InflightRegistry, baseURL, apiKey string, limit int) (func(), error) {
	if reg == nil {
		reg = defaultInflight
	}
	return reg.acquire(ctx, inflightKey(baseURL, apiKey), limit)
}
