package yaah

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
)

// TestModelCatalogDiscover_ConfigOverridesOnly exercises the real discover
// with no network: every provider declares a models: override, so
// modelSourceFor returns early for each and no lister is ever built or
// called. The expected ids follow sortedProviderNames order (alphabetical
// provider keys) and, within one provider, declaration order.
func TestModelCatalogDiscover_ConfigOverridesOnly(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{
		"zeta": {
			Models: []config.ModelEntry{{Name: "shared"}, {Name: "z1"}},
		},
		"alpha": {
			Models: []config.ModelEntry{{Name: ""}, {Name: "a1"}, {Name: "shared"}},
		},
		"mid": {
			Name:   "Mid Labs",
			Models: []config.ModelEntry{{Name: "m1"}},
		},
	}}
	catalog := &modelCatalog{
		cfg:    cfg,
		logf:   func(string, ...any) {},
		budget: time.Second,
		retry:  modelCatalogRetry,
	}

	snap, complete := catalog.discover(context.Background())

	if !complete {
		t.Fatalf("discover reported complete = false, want true")
	}
	want := []string{"alpha/a1", "alpha/shared", "mid/m1", "zeta/shared", "zeta/z1"}
	if !slices.Equal(snap.IDs, want) {
		t.Errorf("IDs = %v, want %v (alphabetical by provider, declaration order within a provider, prefixed so each provider's \"shared\" survives, empty name dropped)", snap.IDs, want)
	}
	if len(snap.ProviderNames) != 1 || snap.ProviderNames["mid"] != "Mid Labs" {
		t.Errorf("ProviderNames = %v, want exactly the mid display name", snap.ProviderNames)
	}
	if len(snap.Windows) != 0 {
		t.Errorf("Windows = %v, want none (static sources contribute no windows)", snap.Windows)
	}
}
