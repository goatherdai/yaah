// infrastructure.go holds the shared infrastructure seams the session loop
// and the composition-root drivers both resolve: the tool-result spill
// directory, the process-wide provider health registry, and the goatherd
// trace-store teardown.

package engine

import (
	"context"
	"log/slog"
	"path/filepath"

	kerneltrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/providerhealth"
)

// ToolSpillDir is the single source for the tool-result spill directory.
// Both the parent loop (build_loop.go) and every sub-agent loop inherit
// it so oversized tool results land in one place. Sub-agents receive it
// via DelegateToolOpts.ToolSpillDir — internal/agent never reads config
// paths directly (finding C4).
func ToolSpillDir() string {
	return filepath.Join(config.HomeDir(), "truncated")
}

// ProviderBreaker returns the process-wide health registry for this yaah home.
// Main loops, sibling sub-agent dispatches, standalone workflows, and the
// headless decider all use this same seam; freshly-minted provider clients thus
// share health by credential. The file contains digests and cooldown metadata
// only, never raw API keys.
func ProviderBreaker() *providerhealth.Registry {
	return providerhealth.Shared(filepath.Join(config.HomeDir(), "provider-health.json"))
}

// CloseGoatherdInfrastructure closes the session-wide goatherd trace store
// and its effect bus on a clean session end (plan 07, H2): the store first
// — no more publishes reach the bus — then the bus, whose Close stops its
// subscriber goroutines. Both are idempotent (the store's database Close
// and the bus's closed guard), so a close that already happened — the
// wiring's recovery-failure path closes the store it never hands over —
// is a no-op, not a fabricated failure. Failures warn rather than
// propagate: the clean-exit path reports its teardown failures the same
// way the workspace sandbox destroy does, and its callers have no error
// contract to join into.
func CloseGoatherdInfrastructure(store pipeline.TraceSink, bus *kerneltrace.EffectBus) {
	if !pipeline.SinkIsNil(store) {
		if err := store.Close(context.Background()); err != nil {
			slog.Warn("goatherd trace store close failed", "err", err)
		}
	}
	if bus != nil {
		bus.Close()
	}
}
