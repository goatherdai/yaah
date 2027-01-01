package yaah

import (
	"context"
	"slices"
	"testing"

	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/providers"
)

// stubModelLister is a non-nil providers.ModelLister, so the override cases
// can prove modelSourceFor never even asks for one. The interface has a
// single method; the return values do not matter, because nothing may call
// it.
type stubModelLister struct{}

func (stubModelLister) ListModels(context.Context) ([]string, error) {
	return []string{"listed"}, nil
}

// TestModelSourceFor pins the per-provider decision discover makes: a
// `models:` override contributes exactly the ids it declares and never
// builds a lister — not even when every declared entry has an empty name,
// so a misconfigured override cannot silently fall through to the network —
// while a provider without an override gets its lister when one can be
// built and contributes nothing otherwise.
func TestModelSourceFor(t *testing.T) {
	// listers counts how often the listerFor hook ran, so the override
	// cases can prove no lister was attempted, not merely that none was
	// kept. countingListerFor hands back a real lister when it is asked;
	// refusingListerFor mirrors a provider that cannot list at all.
	listers := 0
	countingListerFor := func(string, config.Provider) (providers.ModelLister, bool) {
		listers++
		return stubModelLister{}, true
	}
	refusingListerFor := func(string, config.Provider) (providers.ModelLister, bool) {
		listers++
		return nil, false
	}

	tests := []struct {
		name       string
		models     []config.ModelEntry
		listerFor  func(string, config.Provider) (providers.ModelLister, bool)
		wantCalls  int
		wantStatic []string
		wantLister bool
	}{
		{
			name:       "override contributes declared ids and never builds a lister",
			models:     []config.ModelEntry{{Name: "m1"}, {Name: "m2"}},
			listerFor:  countingListerFor,
			wantCalls:  0,
			wantStatic: []string{"name/m1", "name/m2"},
		},
		{
			name:       "override with all-empty names contributes nothing and still builds no lister",
			models:     []config.ModelEntry{{Name: ""}, {Name: ""}},
			listerFor:  countingListerFor,
			wantCalls:  0,
			wantStatic: nil,
		},
		{
			name:       "no override: builds the lister",
			listerFor:  countingListerFor,
			wantCalls:  1,
			wantStatic: nil,
			wantLister: true,
		},
		{
			name:       "no override and provider cannot list: contributes nothing",
			listerFor:  refusingListerFor,
			wantCalls:  1,
			wantStatic: nil,
		},
		{
			name:       "empty names inside a non-empty override are skipped",
			models:     []config.ModelEntry{{Name: "keep"}, {Name: ""}, {Name: "also"}},
			listerFor:  countingListerFor,
			wantCalls:  0,
			wantStatic: []string{"name/keep", "name/also"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listers = 0
			got := modelSourceFor("name", config.Provider{Models: tt.models}, tt.listerFor)
			if got.Name != "name" {
				t.Errorf("Name = %q, want %q", got.Name, "name")
			}
			if !slices.Equal(got.Static, tt.wantStatic) {
				t.Errorf("Static = %v, want %v", got.Static, tt.wantStatic)
			}
			if (got.Lister != nil) != tt.wantLister {
				t.Errorf("Lister built = %v, want %v", got.Lister != nil, tt.wantLister)
			}
			if listers != tt.wantCalls {
				t.Errorf("listerFor ran %d times, want %d", listers, tt.wantCalls)
			}
		})
	}
}
