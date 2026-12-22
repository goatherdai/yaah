package providerhealth

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newTestRegistry() (*Registry, *testClock) {
	clock := newTestClock()
	return NewRegistryWithClock("", clock.Now), clock
}

func recordTestFailure(t *testing.T, r *Registry, key string, kind FailureKind) Permit {
	t.Helper()
	p, ok := r.Admit(key)
	if !ok {
		t.Fatalf("Admit(%q) denied a closed breaker", key)
	}
	r.RecordFailure(p, kind)
	return p
}

func TestRegistrySoftTripAndCooldownLadder(t *testing.T) {
	r, clock := newTestRegistry()
	key := "credential-a"

	for i := 1; i <= 2; i++ {
		recordTestFailure(t, r, key, FailureTransient)
		state := r.Snapshot(key)
		if state.Open || state.Consecutive != i {
			t.Fatalf("after failure %d: state = %+v, want closed streak %d", i, state, i)
		}
	}
	recordTestFailure(t, r, key, FailureTransient)
	state := r.Snapshot(key)
	if !state.Open || state.Trips != 1 || state.Remaining != time.Minute {
		t.Fatalf("third transient failure: state = %+v, want open trip 1 with 1m cooldown", state)
	}
	if _, ok := r.Admit(key); ok {
		t.Fatal("Admit allowed a request during the first cooldown")
	}

	clock.Advance(time.Minute)
	probe, ok := r.Admit(key)
	if !ok {
		t.Fatal("Admit denied the first half-open probe after cooldown")
	}
	if _, ok := r.Admit(key); ok {
		t.Fatal("Admit issued a second concurrent half-open probe")
	}
	r.RecordFailure(probe, FailureTransient)
	state = r.Snapshot(key)
	if !state.Open || state.Trips != 2 || state.Remaining != 5*time.Minute {
		t.Fatalf("failed probe: state = %+v, want re-armed trip 2 with 5m cooldown", state)
	}

	clock.Advance(5 * time.Minute)
	probe, ok = r.Admit(key)
	if !ok {
		t.Fatal("Admit denied the second half-open probe")
	}
	r.RecordSuccess(probe)
	state = r.Snapshot(key)
	if state.Open || state.Trips != 0 || state.Consecutive != 0 {
		t.Fatalf("successful probe: state = %+v, want fully cleared breaker", state)
	}
}

func TestRegistryHardTripAndNeutralStreak(t *testing.T) {
	r, _ := newTestRegistry()

	hardKey := "hard-key"
	recordTestFailure(t, r, hardKey, FailureHard)
	if state := r.Snapshot(hardKey); !state.Open || state.Trips != 1 {
		t.Fatalf("hard failure: state = %+v, want immediate open trip 1", state)
	}

	neutralKey := "neutral-key"
	recordTestFailure(t, r, neutralKey, FailureTransient)
	recordTestFailure(t, r, neutralKey, FailureNeutral)
	if state := r.Snapshot(neutralKey); state.Consecutive != 1 || state.Open {
		t.Fatalf("neutral outcome changed health: state = %+v, want preserved streak 1", state)
	}
	recordTestFailure(t, r, neutralKey, FailureTransient)
	recordTestFailure(t, r, neutralKey, FailureTransient)
	if state := r.Snapshot(neutralKey); !state.Open {
		t.Fatal("three transient failures around a neutral outcome did not open the breaker")
	}
}

func TestRegistryNeutralProbeReleasesWithoutClearing(t *testing.T) {
	r, clock := newTestRegistry()
	key := "probe-key"
	recordTestFailure(t, r, key, FailureHard)
	clock.Advance(time.Minute)

	probe, ok := r.Admit(key)
	if !ok {
		t.Fatal("Admit denied half-open probe")
	}
	r.RecordFailure(probe, FailureNeutral)
	state := r.Snapshot(key)
	if !state.Open || state.Probe || state.Trips != 1 {
		t.Fatalf("neutral probe: state = %+v, want open, released, unchanged trip count", state)
	}
	// The cooldown has already elapsed, so releasing the neutral probe makes
	// the next probe immediately available rather than wedging half-open.
	next, ok := r.Admit(key)
	if !ok {
		t.Fatal("neutral probe left the breaker wedged half-open")
	}
	r.RecordSuccess(next)
	if state := r.Snapshot(key); state.Open {
		t.Fatal("successful replacement probe did not clear the breaker")
	}
}

func TestRegistryStaleSuccessCannotClearNewTrip(t *testing.T) {
	r, _ := newTestRegistry()
	key := "stale-key"
	permits := make([]Permit, softTripStreak)
	for i := range permits {
		p, ok := r.Admit(key)
		if !ok {
			t.Fatal("Admit denied closed breaker")
		}
		permits[i] = p
	}
	for _, p := range permits {
		r.RecordFailure(p, FailureTransient)
	}
	if state := r.Snapshot(key); !state.Open {
		t.Fatal("three concurrent transient failures did not open breaker")
	}
	r.RecordSuccess(permits[0])
	if state := r.Snapshot(key); !state.Open || state.Trips != 1 {
		t.Fatalf("stale in-flight success cleared new trip: state = %+v", state)
	}
}

func TestRegistryForceNeverEmpty(t *testing.T) {
	r, _ := newTestRegistry()
	key := "forced-key"
	recordTestFailure(t, r, key, FailureHard)
	if _, ok := r.Admit(key); ok {
		t.Fatal("Admit allowed during cooldown")
	}

	forced := r.Force(key)
	if !forced.Valid() {
		t.Fatal("Force returned an invalid permit; never-empty path would stall")
	}
	r.RecordFailure(forced, FailureTransient)
	if state := r.Snapshot(key); !state.Open || state.Trips != 2 || state.Remaining != 5*time.Minute {
		t.Fatalf("forced failure: state = %+v, want re-armed trip 2", state)
	}

	// A forced success is real recovery evidence even during the cooling
	// window, so it clears the row instead of leaving a dead key excluded.
	forced = r.Force(key)
	r.RecordSuccess(forced)
	if state := r.Snapshot(key); state.Open {
		t.Fatalf("forced success did not clear breaker: state = %+v", state)
	}
}

func TestRegistryForceDuringProbeCannotOverwriteProbe(t *testing.T) {
	r, clock := newTestRegistry()
	key := "probe-and-forced-key"
	recordTestFailure(t, r, key, FailureHard)
	clock.Advance(time.Minute)
	probe, ok := r.Admit(key)
	if !ok {
		t.Fatal("Admit denied half-open probe")
	}

	forced := r.Force(key)
	if forced.Valid() {
		t.Fatal("Force returned a tracked permit while a probe was active")
	}
	// The never-empty caller still sends this attempt, but its neutral outcome
	// is deliberately not recorded and cannot release the active probe.
	r.RecordFailure(forced, FailureNeutral)
	if state := r.Snapshot(key); !state.Probe {
		t.Fatal("forced neutral outcome released the active probe")
	}
	if _, ok := r.Admit(key); ok {
		t.Fatal("a second probe was admitted while the first was still running")
	}
	r.RecordSuccess(probe)
	if state := r.Snapshot(key); state.Open {
		t.Fatal("original probe success did not clear breaker")
	}
}

func TestRegistryHalfOpenAdmitsExactlyOneProbe(t *testing.T) {
	r, clock := newTestRegistry()
	key := "concurrent-key"
	recordTestFailure(t, r, key, FailureHard)
	clock.Advance(time.Minute)

	const goroutines = 32
	var allowed atomic.Int32
	var wg sync.WaitGroup
	permits := make(chan Permit, goroutines)
	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, ok := r.Admit(key)
			if ok {
				allowed.Add(1)
				permits <- p
			}
		}()
	}
	wg.Wait()
	close(permits)
	if got := allowed.Load(); got != 1 {
		t.Fatalf("half-open admitted %d probes, want exactly 1", got)
	}
	r.RecordSuccess(<-permits)
}

func TestRegistryLastCooldownRungRepeats(t *testing.T) {
	r, clock := newTestRegistry()
	key := "ladder-key"
	recordTestFailure(t, r, key, FailureHard)
	for wantTrip := 2; wantTrip <= 4; wantTrip++ {
		clock.Advance(Cooldown(wantTrip - 1))
		probe, ok := r.Admit(key)
		if !ok {
			t.Fatalf("trip %d: probe denied after prior cooldown", wantTrip)
		}
		r.RecordFailure(probe, FailureTransient)
		state := r.Snapshot(key)
		if state.Trips != wantTrip {
			t.Fatalf("trip count = %d, want %d", state.Trips, wantTrip)
		}
		wantCooldown := 30 * time.Minute
		if wantTrip == 2 {
			wantCooldown = 5 * time.Minute
		}
		if state.Remaining != wantCooldown {
			t.Fatalf("trip %d cooldown = %s, want %s", wantTrip, state.Remaining, wantCooldown)
		}
	}
}

func TestFingerprint(t *testing.T) {
	const baseURL = "https://provider.example/v1"
	const apiKey = "sk-test-secret"
	sum := sha256.Sum256([]byte(baseURL + "\x00" + apiKey))
	want := hex.EncodeToString(sum[:])
	if got := Fingerprint(baseURL, apiKey); got != want {
		t.Fatalf("Fingerprint() = %q, want %q", got, want)
	}
	if Fingerprint(baseURL, apiKey) == Fingerprint(baseURL, "sk-other") {
		t.Fatal("different credentials received the same fingerprint")
	}
	if Fingerprint(baseURL, apiKey) == Fingerprint("https://other.example/v1", apiKey) {
		t.Fatal("different endpoints received the same fingerprint")
	}
}

func TestRegistryConcurrentForceOutcomes(t *testing.T) {
	t.Run("success waits for the cohort and a failure keeps it open", func(t *testing.T) {
		r, _ := newTestRegistry()
		key := "forced-success-then-failure"
		recordTestFailure(t, r, key, FailureHard)
		first := r.Force(key)
		second := r.Force(key)
		if !first.Valid() || !second.Valid() {
			t.Fatal("Force returned an invalid permit for the never-empty path")
		}

		r.RecordSuccess(first)
		if state := r.Snapshot(key); !state.Open {
			t.Fatal("one forced success cleared the breaker while another forced attempt was outstanding")
		}
		r.RecordFailure(second, FailureHard)
		if state := r.Snapshot(key); !state.Open || state.Trips != 2 {
			t.Fatalf("forced success followed by hard failure: state = %+v, want open trip 2", state)
		}
	})

	t.Run("every forced hard failure advances the ladder", func(t *testing.T) {
		r, _ := newTestRegistry()
		key := "forced-failure-cohort"
		recordTestFailure(t, r, key, FailureHard)
		permits := []Permit{r.Force(key), r.Force(key), r.Force(key)}
		for _, permit := range permits {
			if !permit.Valid() {
				t.Fatal("Force returned an invalid permit for the never-empty path")
			}
			r.RecordFailure(permit, FailureHard)
		}
		if state := r.Snapshot(key); !state.Open || state.Trips != 4 {
			t.Fatalf("three forced hard failures: state = %+v, want open trip 4", state)
		}
	})

	t.Run("all successful outcomes clear after the final permit", func(t *testing.T) {
		r, _ := newTestRegistry()
		key := "forced-success-cohort"
		recordTestFailure(t, r, key, FailureHard)
		first := r.Force(key)
		second := r.Force(key)
		r.RecordSuccess(first)
		if state := r.Snapshot(key); !state.Open {
			t.Fatal("first success cleared the breaker before the cohort completed")
		}
		r.RecordSuccess(second)
		if state := r.Snapshot(key); state.Open || state.Trips != 0 {
			t.Fatalf("successful forced cohort: state = %+v, want fully cleared", state)
		}
	})

	t.Run("neutral outcomes alone do not clear", func(t *testing.T) {
		r, _ := newTestRegistry()
		key := "forced-neutral-cohort"
		recordTestFailure(t, r, key, FailureHard)
		first := r.Force(key)
		second := r.Force(key)
		r.RecordFailure(first, FailureNeutral)
		r.RecordFailure(second, FailureNeutral)
		if state := r.Snapshot(key); !state.Open || state.Trips != 1 {
			t.Fatalf("neutral forced cohort: state = %+v, want open trip 1", state)
		}
	})
}

func TestRegistryForceCohortBlocksHalfOpenProbe(t *testing.T) {
	r, clock := newTestRegistry()
	key := "forced-cohort-probe-exclusion"
	recordTestFailure(t, r, key, FailureHard)
	first := r.Force(key)
	clock.Advance(time.Minute)
	if _, ok := r.Admit(key); ok {
		t.Fatal("Admit issued a half-open probe while a forced cohort was outstanding")
	}
	second := r.Force(key)
	if !second.Valid() {
		t.Fatal("Force did not join the active cohort after its cooldown elapsed")
	}
	r.RecordSuccess(first)
	if state := r.Snapshot(key); !state.Open {
		t.Fatal("first cohort success cleared the breaker before the joined attempt completed")
	}
	r.RecordSuccess(second)
	if state := r.Snapshot(key); state.Open {
		t.Fatal("completed successful cohort did not clear the breaker")
	}
}

func TestRegistryPermitFromBeforeClearStaysStale(t *testing.T) {
	r, clock := newTestRegistry()
	key := "generation-after-clear"
	stale, ok := r.Admit(key)
	if !ok {
		t.Fatal("initial Admit denied a closed breaker")
	}
	trigger, ok := r.Admit(key)
	if !ok {
		t.Fatal("second initial Admit denied a closed breaker")
	}
	r.RecordFailure(trigger, FailureHard)
	clock.Advance(time.Minute)
	probe, ok := r.Admit(key)
	if !ok {
		t.Fatal("half-open probe was denied after cooldown")
	}
	r.RecordSuccess(probe)
	fresh, ok := r.Admit(key)
	if !ok {
		t.Fatal("fresh Admit denied a cleared breaker")
	}

	r.RecordFailure(stale, FailureHard)
	if state := r.Snapshot(key); state.Open || state.Consecutive != 0 || state.Trips != 0 {
		t.Fatalf("pre-clear failure affected the fresh state: %+v", state)
	}
	r.RecordFailure(fresh, FailureTransient)
	r.RecordSuccess(stale)
	if state := r.Snapshot(key); state.Consecutive != 1 {
		t.Fatalf("pre-clear success erased the fresh streak: %+v, want consecutive 1", state)
	}
}

func TestRegistryForcedDuplicateReportIsIgnored(t *testing.T) {
	r, _ := newTestRegistry()
	key := "credential-cohort"
	recordTestFailure(t, r, key, FailureHard) // open the breaker; cooldown 1m

	p1 := r.Force(key)
	p2 := r.Force(key)
	if !p1.Valid() || !p2.Valid() {
		t.Fatalf("Force returned an invalid permit: %+v, %+v", p1, p2)
	}

	r.RecordSuccess(p1)
	// A duplicate report of p1 must not decrement the outstanding cohort
	// count a second time: p2 is still outstanding, so the breaker must stay
	// open until p2 reports.
	r.RecordSuccess(p1)
	if state := r.Snapshot(key); !state.Open {
		t.Fatalf("breaker cleared before the whole cohort reported: state = %+v", state)
	}

	r.RecordSuccess(p2)
	if state := r.Snapshot(key); state.Open {
		t.Fatalf("breaker still open after the whole cohort reported success: state = %+v", state)
	}
}
