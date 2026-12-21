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

// ModelInfo is one model a provider lists, with the context window the
// provider reports alongside it. Zero means the provider did not report one;
// callers then fall back to the pinned catalog (see ResolveWindow).
type ModelInfo struct {
	ID            string
	ContextWindow int
}

// ModelInfoLister is the optional richer form of ModelLister. A lister that
// implements it learns the context window in the SAME discovery request, so
// no second network round is needed. OpenAIClient implements it for providers
// whose /models response carries max_context_length (Mistral, Z.AI, ...);
// listers without it keep the ID-only path.
type ModelInfoLister interface {
	ListModelInfo(ctx context.Context) ([]ModelInfo, error)
}

// maxConcurrentListings bounds the live-discovery fan-out: an uncapped
// goroutine + HTTP listing per provider could exhaust sockets or trip rate
// limits on a many-provider config (Robin #654 r1).
const maxConcurrentListings = 8

// FetchAllModels gathers model IDs from all configured providers. It is the
// ID-only view of FetchAllModelInfo, kept for callers that need no metadata.
func FetchAllModels(ctx context.Context, cfg *config.Config,
	makeLister func(name string, p config.Provider) (ModelLister, bool),
) []string {
	ids, _ := FetchAllModelInfo(ctx, cfg, makeLister)
	return ids
}

// FetchAllModelInfo gathers model IDs and the context windows providers
// report for them, keyed by "provider/model". A provider that reports no
// window simply contributes no entry to windows, and the caller falls back to
// the pinned catalog for that model.
//
// If a provider has a models: override in config, those are used — the
// override is a curated whitelist and suppresses live discovery for that
// provider. Otherwise the lister is called; the richer ModelInfoLister form
// is preferred so the window arrives in the same request as the IDs.
// The makeLister callback constructs a ModelLister from a config entry
// (returning nil, false when the provider is unavailable or doesn't support
// model listing).
//
// Live listings run CONCURRENTLY, one goroutine per provider, each with the
// full ctx budget (yaah-5p7y): sequentially, one slow or failing provider
// early in alphabetical order consumed the shared discovery budget and
// silently starved every provider after it — a triple-404 probe chain alone
// can outlast the whole budget. Slots are concatenated in provider-name
// order, so the result stays deterministic regardless of completion order.
func FetchAllModelInfo(ctx context.Context, cfg *config.Config,
	makeLister func(name string, p config.Provider) (ModelLister, bool),
) ([]string, map[string]int) {
	names := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		names = append(names, name)
	}
	sort.Strings(names)

	type listing struct {
		ids     []string
		windows map[string]int
	}
	entries := make([]listing, len(names))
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
			entries[i] = listing{ids: static}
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
			var models []ModelInfo
			if rich, ok := lister.(ModelInfoLister); ok {
				var err error
				models, err = rich.ListModelInfo(ctx)
				if err != nil {
					slog.Warn("fetch models failed", "provider", name, "error", err)
					return
				}
			} else {
				ids, err := lister.ListModels(ctx)
				if err != nil {
					slog.Warn("fetch models failed", "provider", name, "error", err)
					return
				}
				for _, id := range ids {
					models = append(models, ModelInfo{ID: id})
				}
			}
			ids := make([]string, 0, len(models))
			windows := make(map[string]int)
			for _, m := range models {
				if m.ID == "" {
					continue
				}
				id := name + "/" + m.ID
				ids = append(ids, id)
				if m.ContextWindow > 0 {
					windows[id] = m.ContextWindow
				}
			}
			entries[i] = listing{ids: ids, windows: windows}
		}(i, name, lister)
	}
	wg.Wait()

	var all []string
	windows := make(map[string]int)
	for _, e := range entries {
		all = append(all, e.ids...)
		for id, window := range e.windows {
			windows[id] = window
		}
	}
	return all, windows
}
