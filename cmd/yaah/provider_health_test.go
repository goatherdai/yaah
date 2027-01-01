package yaah

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/providerhealth"
)

func TestProviderBreakerSharedPerYaahHome(t *testing.T) {
	homeA := t.TempDir()
	t.Setenv("YAAH_HOME", homeA)
	a := engine.ProviderBreaker()
	if again := engine.ProviderBreaker(); again != a {
		t.Fatal("same YAAH_HOME returned different breaker registries")
	}

	p, ok := a.Admit("wiring-test-credential")
	if !ok {
		t.Fatal("Admit denied a new wiring-test credential")
	}
	a.RecordFailure(p, providerhealth.FailureHard)
	if _, err := os.Stat(filepath.Join(homeA, "provider-health.json")); err != nil {
		t.Fatalf("breaker did not persist under YAAH_HOME: %v", err)
	}

	homeB := t.TempDir()
	t.Setenv("YAAH_HOME", homeB)
	b := engine.ProviderBreaker()
	if b == a {
		t.Fatal("different YAAH_HOME values share one breaker registry")
	}
	if state := b.Snapshot("wiring-test-credential"); state.Open {
		t.Fatal("health state leaked across YAAH_HOME values")
	}
}
