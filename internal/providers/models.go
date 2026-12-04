package providers

import (
	"context"
	"log/slog"
	"sort"
	"sync"

	"github.com/goatherdai/yaah/internal/config"
)

// ModelLister is the narrow capability FetchAllModels needs.
// OpenAIClient and AnthropicClient satisfy this interface.
// ListModels MUST honor ctx cancellation: FetchAllModels waits for every
// spawned listing, so a lister that ignores the discovery deadline would
// hang the whole round instead of being abandoned at it (Robin #654 r2).
type ModelLister interface {
	ListModels(ctx context.Context) ([]string, error)
}

// maxConcurrentListings bounds the live-discovery fan-out: an uncapped
// goroutine + HTTP listing per provider could exhaust sockets or trip rate
// limits on a many-provider config (Robin #654 r1).
const maxConcurrentListings = 8

// FetchAllModels gathers model IDs from all configured providers.
// If a provider has a models: override in config, those are used — the
// override is a curated whitelist and suppresses live discovery for that
// provider. Otherwise, ListModels is called. The makeLister callback
// constructs a ModelLister from a config entry (returning nil, false when the
// provider is unavailable or doesn't support model listing).
// Results are returned in "provider/model" format, sorted by provider.
//
// Live listings run CONCURRENTLY, one goroutine per provider, each with the
// full ctx budget (yaah-5p7y): sequentially, one slow or failing provider
// early in alphabetical order consumed the shared discovery budget and
// silently starved every provider after it — a triple-404 probe chain alone
// can outlast the whole budget. Slots are concatenated in provider-name
// order, so the result stays deterministic regardless of completion order.
func FetchAllModels(ctx context.Context, cfg *config.Config,
	makeLister func(name string, p config.Provider) (ModelLister, bool),
) []string {
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)

	entries := make([][]string, len(names))
	var wg sync.WaitGroup
	// Bound the fan-out (Robin #654): maxConcurrentListings concurrent listings
	// keep the parallel win while bounding peak load; slot writes stay
	// per-provider so order remains deterministic. Limitation: slots are handed
	// out in provider-name order, so with MORE than maxConcurrentListings
	// providers and the first batch slow, later providers start with whatever
	// budget remains — the cap bounds load, the deadline bounds latency, and a
	// large config of slow providers can still starve its tail (Robin #654 r2).
	sem := make(chan struct{}, maxConcurrentListings)
	for i, name := range names {
		p := cfg.Providers[name]
		if len(p.Models) > 0 {
			static := make([]string, 0, len(p.Models))
			for _, m := range p.Models {
				if m.Name != "" {
					static = append(static, name+"/"+m.Name)
				}
			}
			entries[i] = static
			continue
		}
		lister, ok := makeLister(name, p)
		if !ok {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, name string, lister ModelLister) {
			defer wg.Done()
			defer func() { <-sem }()
			models, err := lister.ListModels(ctx)
			if err != nil {
				slog.Warn("fetch models failed", "provider", name, "error", err)
				return
			}
			ids := make([]string, 0, len(models))
			for _, m := range models {
				ids = append(ids, name+"/"+m)
			}
			entries[i] = ids
		}(i, name, lister)
	}
	wg.Wait()

	var all []string
	for _, e := range entries {
		all = append(all, e...)
	}
	return all
}
