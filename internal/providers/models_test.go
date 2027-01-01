package providers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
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

// TestFetchAllModelInfo_ParallelUnderSharedBudget pins the scheduling fix: a
// failing provider early in alphabetical order must not consume the budget
// of the providers after it. Three 400ms probes exceed a 1s budget
// sequentially (1.2s) but fit concurrently (~400ms).
func TestFetchAllModelInfo_ParallelUnderSharedBudget(t *testing.T) {
	sources := []ModelSource{
		{Name: "a-fail", Lister: sleepLister(400*time.Millisecond, nil, errors.New("triple 404"))},
		{Name: "b-ok", Lister: sleepLister(400*time.Millisecond, []string{"m1"}, nil)},
		{Name: "c-ok", Lister: sleepLister(400*time.Millisecond, []string{"m2"}, nil)},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, _ := FetchAllModelInfo(ctx, sources)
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

// TestFetchAllModelInfo_DeterministicOrder pins that completion order never
// leaks into the result: slots concatenate in provider-name order.
func TestFetchAllModelInfo_DeterministicOrder(t *testing.T) {
	sources := []ModelSource{
		{Name: "z-fast", Lister: sleepLister(10*time.Millisecond, []string{"z"}, nil)},
		{Name: "a-slow", Lister: sleepLister(120*time.Millisecond, []string{"a"}, nil)},
		{Name: "m-mid", Lister: sleepLister(60*time.Millisecond, []string{"m"}, nil)},
	}
	got, _ := FetchAllModelInfo(context.Background(), sources)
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

// TestFetchAllModelInfo_StaticOverrideSkipsLister pins the curated-whitelist
// semantics: a source carrying a static id list suppresses live discovery
// for that provider — its lister is never called. Building listers is the
// caller's job now (the production caller hands one only to sources without
// a static list); this test holds the function to the other half of the rule.
func TestFetchAllModelInfo_StaticOverrideSkipsLister(t *testing.T) {
	// The empty Static entry mirrors a config models: entry with an empty
	// name, which FetchAllModelInfo filters out.
	var staticCalls, liveCalls atomic.Int64
	staticLister := listerFunc(func(context.Context) ([]string, error) {
		staticCalls.Add(1)
		return []string{"live"}, nil
	})
	liveLister := listerFunc(func(context.Context) ([]string, error) {
		liveCalls.Add(1)
		return []string{"live"}, nil
	})
	sources := []ModelSource{
		{Name: "s-static", Static: []string{"s-static/Curated", ""}, Lister: staticLister},
		{Name: "l-live", Lister: liveLister},
	}
	got, _ := FetchAllModelInfo(context.Background(), sources)
	want := []string{"l-live/live", "s-static/Curated"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if staticCalls.Load() != 0 {
		t.Error("a static id list must suppress live discovery — the static source's lister was called")
	}
	if liveCalls.Load() != 1 {
		t.Errorf("the live source's lister ran %d times, want 1", liveCalls.Load())
	}
}

// TestFetchAllModelInfo_BoundedConcurrency pins the fan-out cap (Robin #654):
// twelve live providers run at most eight listings at once, and every
// provider still lands in the result.
func TestFetchAllModelInfo_BoundedConcurrency(t *testing.T) {
	var cur, max atomic.Int64
	tracked := listerFunc(func(ctx context.Context) ([]string, error) {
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
	})
	sources := make([]ModelSource, 0, 12)
	for i := 0; i < 12; i++ {
		sources = append(sources, ModelSource{Name: fmt.Sprintf("p%02d", i), Lister: tracked})
	}
	got, _ := FetchAllModelInfo(context.Background(), sources)
	if len(got) != 12 {
		t.Fatalf("expected 12 listings, got %d: %v", len(got), got)
	}
	if max.Load() > 8 {
		t.Errorf("concurrency cap exceeded: %d > 8", max.Load())
	}
}

// TestFetchAllModelInfo_DeadlineDoesNotHang pins the deadline contract on the
// concurrent path (Robin #654 r2): a lister blocking past ctx cancellation
// must be abandoned at the deadline, and the round returns promptly with the
// other providers' results.
func TestFetchAllModelInfo_DeadlineDoesNotHang(t *testing.T) {
	sources := []ModelSource{
		{Name: "fast", Lister: sleepLister(time.Millisecond, []string{"m"}, nil)},
		{Name: "slow", Lister: sleepLister(time.Hour, []string{"never"}, nil)},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	got, _ := FetchAllModelInfo(ctx, sources)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("discovery hung past the deadline: %v", elapsed)
	}
	if len(got) != 1 || got[0] != "fast/m" {
		t.Fatalf("got %v, want [fast/m] — the slow provider must be abandoned, the fast one kept", got)
	}
}

// infoLister is a ModelLister that also implements ModelInfoLister, so the
// context window arrives in the same discovery round as the ids.
type infoLister struct{ info []ModelInfo }

func (l infoLister) ListModels(context.Context) ([]string, error) {
	ids := make([]string, 0, len(l.info))
	for _, m := range l.info {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

func (l infoLister) ListModelInfo(context.Context) ([]ModelInfo, error) { return l.info, nil }

// TestFetchAllModelInfoWindows pins that provider-reported windows are keyed
// by the same "provider/model" id the picker uses, and that a lister without
// the richer capability still contributes ids with no window entry.
func TestFetchAllModelInfoWindows(t *testing.T) {
	windowed := infoLister{info: []ModelInfo{
		{ID: "mistral-5-flash", ContextWindow: 1048576},
		{ID: "no-window"},
	}}
	idOnly := listerFunc(func(context.Context) ([]string, error) {
		return []string{"plain-model"}, nil
	})
	sources := []ModelSource{
		{Name: "mistral", Lister: windowed},
		{Name: "plain", Lister: idOnly},
	}

	ids, windows := FetchAllModelInfo(context.Background(), sources)
	wantIDs := []string{"mistral/mistral-5-flash", "mistral/no-window", "plain/plain-model"}
	if len(ids) != len(wantIDs) {
		t.Fatalf("ids = %v, want %v", ids, wantIDs)
	}
	for i, id := range wantIDs {
		if ids[i] != id {
			t.Fatalf("ids = %v, want %v", ids, wantIDs)
		}
	}
	if got := windows["mistral/mistral-5-flash"]; got != 1048576 {
		t.Errorf("window for mistral-5-flash = %d, want 1048576", got)
	}
	if _, ok := windows["mistral/no-window"]; ok {
		t.Error("a model reporting no window must not get a windows entry")
	}
	if _, ok := windows["plain/plain-model"]; ok {
		t.Error("an ID-only lister must not invent a window")
	}
}

// TestFetchAllModelInfo_InputOrderDoesNotMatter pins that determinism comes
// from the sources' names, not their order: the same sources handed over in
// two different orders must produce identical ids and windows.
func TestFetchAllModelInfo_InputOrderDoesNotMatter(t *testing.T) {
	windowed := infoLister{info: []ModelInfo{{ID: "m", ContextWindow: 4096}}}
	plain := listerFunc(func(context.Context) ([]string, error) { return []string{"m"}, nil })
	first := []ModelSource{
		{Name: "b-mid", Lister: plain},
		{Name: "a-first", Lister: windowed},
		{Name: "c-last", Lister: plain},
	}
	second := []ModelSource{
		{Name: "c-last", Lister: plain},
		{Name: "b-mid", Lister: plain},
		{Name: "a-first", Lister: windowed},
	}
	ids1, windows1 := FetchAllModelInfo(context.Background(), first)
	ids2, windows2 := FetchAllModelInfo(context.Background(), second)
	want := []string{"a-first/m", "b-mid/m", "c-last/m"}
	if len(ids1) != len(want) || len(ids2) != len(want) {
		t.Fatalf("ids = %v / %v, want %v", ids1, ids2, want)
	}
	for i, id := range want {
		if ids1[i] != id || ids2[i] != id {
			t.Fatalf("ids = %v / %v, want %v", ids1, ids2, want)
		}
	}
	wantWindows := map[string]int{"a-first/m": 4096}
	if !maps.Equal(windows1, wantWindows) || !maps.Equal(windows2, wantWindows) {
		t.Fatalf("windows = %v / %v, want %v", windows1, windows2, wantWindows)
	}
}

// TestFetchAllModelInfo_DoesNotMutateSources pins that the caller's slice is
// input, not scratch: FetchAllModelInfo sorts its own copy, so a caller can
// hand sources over in the order it built them and find them unchanged —
// including any Static backing array it shares with the call.
func TestFetchAllModelInfo_DoesNotMutateSources(t *testing.T) {
	sources := []ModelSource{
		{Name: "z-fast", Static: []string{"z-fast/curated"}, Lister: sleepLister(time.Millisecond, []string{"z"}, nil)},
		{Name: "a-slow", Static: []string{"a-slow/one", "a-slow/two"}, Lister: sleepLister(time.Millisecond, []string{"a"}, nil)},
	}
	// The snapshot drops the listers (funcs never compare equal under
	// reflect.DeepEqual) and deep-copies Static, so the comparison covers
	// every field but the lister itself — including writes through the
	// backing array the call shares with the caller.
	before := make([]ModelSource, len(sources))
	for i, s := range sources {
		s.Lister = nil
		s.Static = append([]string(nil), s.Static...)
		before[i] = s
	}
	FetchAllModelInfo(context.Background(), sources)
	for i := range sources {
		got := sources[i]
		got.Lister = nil
		if !reflect.DeepEqual(got, before[i]) {
			t.Fatalf("caller's source changed at %d: got %#v, want %#v", i, got, before[i])
		}
	}
}

// TestFetchAllModelInfo_NilListerContributesNothing pins the nil-lister
// branch: a source that carries neither a static list nor a lister (the
// provider is unavailable or cannot list) contributes no ids and no
// windows, and the round still returns normally.
func TestFetchAllModelInfo_NilListerContributesNothing(t *testing.T) {
	sources := []ModelSource{
		{Name: "silent"},
		{Name: "talkative", Lister: sleepLister(time.Millisecond, []string{"m"}, nil)},
	}
	ids, windows := FetchAllModelInfo(context.Background(), sources)
	want := []string{"talkative/m"}
	if len(ids) != len(want) || ids[0] != want[0] {
		t.Fatalf("ids = %v, want %v — the nil-lister source must contribute nothing", ids, want)
	}
	if len(windows) != 0 {
		t.Fatalf("windows = %v, want none", windows)
	}
}
