package providers

import (
	"context"
	"log/slog"
	"sort"
	"sync"
)

// ModelLister is the narrow capability FetchAllModelInfo needs.
// OpenAIClient and AnthropicClient satisfy this interface.
// ListModels MUST honor ctx cancellation: FetchAllModelInfo waits for every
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

// ModelSource is one provider's contribution to a model listing, described
// without any config type: the provider's name, the full "provider/model"
// ids its configuration declares (its static `models:` list, already
// qualified by the caller), and — when it has no static list — the lister
// to ask. Callers build this from whatever they know about providers; the
// providers package then never needs to learn what a config is (yaah-k08m).
type ModelSource struct {
	// Name qualifies the ids the Lister returns as "provider/model" and is
	// the sort key for the merged result. Static ids bypass it: they are
	// used verbatim.
	Name string
	// Static holds the ids the configuration declares, already in
	// "provider/model" form, and they are used verbatim — a caller that put
	// bare model names here would get un-prefixed ids in the merged result
	// (and the context-window map is keyed by the full id). Non-empty means
	// Lister is not called. Empty strings are dropped when the ids are
	// emitted; a slice holding only empty strings still counts as an
	// override: it suppresses the Lister and contributes nothing.
	Static []string
	// Lister serves live discovery when Static is empty; nil contributes
	// nothing.
	Lister ModelLister
}

// FetchAllModelInfo gathers model IDs and the context windows providers
// report for them, keyed by "provider/model". A provider that reports no
// window simply contributes no entry to windows, and the caller falls back to
// the pinned catalog for that model.
//
// A source with a static id list (a config models: override — a curated
// whitelist) suppresses live discovery for that provider: its static ids are
// its whole contribution. Otherwise the source's Lister is called; the
// richer ModelInfoLister form is preferred so the window arrives in the same
// request as the IDs. A source with no lister (the provider is unavailable
// or doesn't support model listing) contributes nothing.
//
// Live listings run CONCURRENTLY, one goroutine per source, each with the
// full ctx budget (yaah-5p7y): sequentially, one slow or failing provider
// early in alphabetical order consumed the shared discovery budget and
// silently starved every provider after it — a triple-404 probe chain alone
// can outlast the whole budget. Slots are concatenated in sorted-Name
// order, so the result stays deterministic regardless of completion order
// or source order. Names are assumed unique (the sole production caller
// builds sources from the config's provider map); if two sources shared a
// Name their results would be merged in input order (their listers still
// run concurrently; only the merge order is defined).
func FetchAllModelInfo(ctx context.Context, sources []ModelSource) ([]string, map[string]int) {
	// Sort a copy: the caller's slice is input, not scratch, and the result
	// must not depend on the order sources arrive in.
	sorted := make([]ModelSource, len(sources))
	copy(sorted, sources)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	type listing struct {
		ids     []string
		windows map[string]int
	}
	entries := make([]listing, len(sorted))
	var wg sync.WaitGroup
	// Bound the fan-out (Robin #654): maxConcurrentListings concurrent listings
	// keep the parallel win while bounding peak load; slot writes stay
	// per-source so order remains deterministic. Limitation: slots are handed
	// out in sorted-Name order, so with MORE than maxConcurrentListings
	// providers and the first batch slow, later providers start with whatever
	// budget remains — the cap bounds load, the deadline bounds latency, and a
	// large config of slow providers can still starve its tail (Robin #654 r2).
	sem := make(chan struct{}, maxConcurrentListings)
	for i, s := range sorted {
		if len(s.Static) > 0 {
			static := make([]string, 0, len(s.Static))
			for _, id := range s.Static {
				if id != "" {
					static = append(static, id)
				}
			}
			entries[i] = listing{ids: static}
			continue
		}
		if s.Lister == nil {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, s ModelSource) {
			defer wg.Done()
			defer func() { <-sem }()
			var models []ModelInfo
			if rich, ok := s.Lister.(ModelInfoLister); ok {
				var err error
				models, err = rich.ListModelInfo(ctx)
				if err != nil {
					slog.Warn("fetch models failed", "provider", s.Name, "error", err)
					return
				}
			} else {
				ids, err := s.Lister.ListModels(ctx)
				if err != nil {
					slog.Warn("fetch models failed", "provider", s.Name, "error", err)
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
				id := s.Name + "/" + m.ID
				ids = append(ids, id)
				if m.ContextWindow > 0 {
					windows[id] = m.ContextWindow
				}
			}
			entries[i] = listing{ids: ids, windows: windows}
		}(i, s)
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
