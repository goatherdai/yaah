package providers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/config"
)

type listerFunc func(ctx context.Context) ([]string, error)

func (f listerFunc) ListModels(ctx context.Context) ([]string, error) { return f(ctx) }

// sleepLister waits like a real network probe, honoring cancellation so a
// starved provider fails the way it does in production (yaah-5p7y).
func sleepLister(d time.Duration, ids []string, err error) listerFunc {
	return func(ctx context.Context) ([]string, error) {
		select {
		case <-time.After(d):
			return ids, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// TestFetchAllModels_ParallelUnderSharedBudget pins the scheduling fix: a
// failing provider early in alphabetical order must not consume the budget
// of the providers after it. Three 400ms probes exceed a 1s budget
// sequentially (1.2s) but fit concurrently (~400ms).
func TestFetchAllModels_ParallelUnderSharedBudget(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{
		"a-fail": {BaseURL: "https://fail.example"},
		"b-ok":   {BaseURL: "https://b.example"},
		"c-ok":   {BaseURL: "https://c.example"},
	}}
	lister := func(name string, _ config.Provider) (ModelLister, bool) {
		switch name {
		case "a-fail":
			return sleepLister(400*time.Millisecond, nil, errors.New("triple 404")), true
		case "b-ok":
			return sleepLister(400*time.Millisecond, []string{"m1"}, nil), true
		case "c-ok":
			return sleepLister(400*time.Millisecond, []string{"m2"}, nil), true
		}
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got := FetchAllModels(ctx, cfg, lister)
	want := []string{"b-ok/m1", "c-ok/m2"}
	if len(got) != len(want) {
		t.Fatalf("starved providers: got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// TestFetchAllModels_DeterministicOrder pins that completion order never
// leaks into the result: slots concatenate in provider-name order.
func TestFetchAllModels_DeterministicOrder(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{
		"z-fast": {BaseURL: "https://z.example"},
		"a-slow": {BaseURL: "https://a.example"},
		"m-mid":  {BaseURL: "https://m.example"},
	}}
	lister := func(name string, _ config.Provider) (ModelLister, bool) {
		switch name {
		case "z-fast":
			return sleepLister(10*time.Millisecond, []string{"z"}, nil), true
		case "a-slow":
			return sleepLister(120*time.Millisecond, []string{"a"}, nil), true
		case "m-mid":
			return sleepLister(60*time.Millisecond, []string{"m"}, nil), true
		}
		return nil, false
	}
	got := FetchAllModels(context.Background(), cfg, lister)
	want := []string{"a-slow/a", "m-mid/m", "z-fast/z"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// TestFetchAllModels_StaticOverrideSkipsLister pins the owner's whitelist
// semantics: a config models: block suppresses live discovery for that
// provider entirely — the lister is never even constructed for it.
func TestFetchAllModels_StaticOverrideSkipsLister(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{
		"s-static": {BaseURL: "https://s.example", Models: []config.ModelEntry{{Name: "Curated"}, {Name: ""}}},
		"l-live":   {BaseURL: "https://l.example"},
	}}
	var mu sync.Mutex
	constructed := map[string]bool{}
	lister := func(name string, _ config.Provider) (ModelLister, bool) {
		mu.Lock()
		constructed[name] = true
		mu.Unlock()
		return sleepLister(time.Millisecond, []string{"live"}, nil), true
	}
	got := FetchAllModels(context.Background(), cfg, lister)
	want := []string{"l-live/live", "s-static/Curated"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if constructed["s-static"] {
		t.Error("a config models: override must suppress live discovery — the lister was constructed")
	}
}

// TestFetchAllModels_BoundedConcurrency pins the fan-out cap (Robin #654):
// twelve live providers run at most eight listings at once, and every
// provider still lands in the result.
func TestFetchAllModels_BoundedConcurrency(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{}}
	for i := 0; i < 12; i++ {
		cfg.Providers[fmt.Sprintf("p%02d", i)] = config.Provider{BaseURL: "https://p.example"}
	}
	var cur, max atomic.Int64
	lister := func(name string, _ config.Provider) (ModelLister, bool) {
		return listerFunc(func(ctx context.Context) ([]string, error) {
			n := cur.Add(1)
			for {
				m := max.Load()
				if n <= m || max.CompareAndSwap(m, n) {
					break
				}
			}
			select {
			case <-time.After(20 * time.Millisecond):
			case <-ctx.Done():
				cur.Add(-1)
				return nil, ctx.Err()
			}
			cur.Add(-1)
			return []string{"m"}, nil
		}), true
	}
	got := FetchAllModels(context.Background(), cfg, lister)
	if len(got) != 12 {
		t.Fatalf("expected 12 listings, got %d: %v", len(got), got)
	}
	if max.Load() > 8 {
		t.Errorf("concurrency cap exceeded: %d > 8", max.Load())
	}
}

// TestFetchAllModels_DeadlineDoesNotHang pins the deadline contract on the
// concurrent path (Robin #654 r2): a lister blocking past ctx cancellation
// must be abandoned at the deadline, and the round returns promptly with the
// other providers' results.
func TestFetchAllModels_DeadlineDoesNotHang(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{
		"fast": {BaseURL: "https://fast.example"},
		"slow": {BaseURL: "https://slow.example"},
	}}
	lister := func(name string, _ config.Provider) (ModelLister, bool) {
		if name == "slow" {
			return sleepLister(time.Hour, []string{"never"}, nil), true
		}
		return sleepLister(time.Millisecond, []string{"m"}, nil), true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := FetchAllModels(ctx, cfg, lister)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("discovery hung past the deadline: %v", elapsed)
	}
	if len(got) != 1 || got[0] != "fast/m" {
		t.Fatalf("got %v, want [fast/m] — the slow provider must be abandoned, the fast one kept", got)
	}
}
