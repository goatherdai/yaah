// Package providerhealth tracks transient provider health independently of
// any one client instance. The registry is deliberately a leaf package: the
// LLM retry ladder owns classification and calls RecordFailure, while provider
// clients expose only a credential fingerprint through CredentialKey.
//
// Persistence is write-through on open/re-arm/clear transitions. The source
// design's asynchronous coalescing writer is not needed here: transitions are
// rare, and atomic write-through avoids losing a just-opened breaker when a
// short-lived process exits before a delayed flush. Only digests, timestamps,
// and trip counts reach disk; raw credentials never do.
package providerhealth

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// FailureKind is the health effect of one classified attempt. Neutral outcomes
// deliberately do not reset a streak or open a breaker; they only release a
// half-open permit so a refused or canceled probe cannot wedge the registry.
type FailureKind uint8

const (
	FailureNeutral FailureKind = iota
	FailureTransient
	FailureHard
)

const softTripStreak = 3

// Cooldown returns the cooling window for an open episode. The first trip
// cools for one minute, the second for five, and every later trip for thirty.
func Cooldown(trips int) time.Duration {
	switch {
	case trips <= 1:
		return time.Minute
	case trips == 2:
		return 5 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// Fingerprint returns the stable, non-reversible credential identifier shared
// by provider clients and the in-flight limiter. The raw API key is an input
// only; callers must never persist or log it.
func Fingerprint(baseURL, apiKey string) string {
	sum := sha256.Sum256([]byte(baseURL + "\x00" + apiKey))
	return hex.EncodeToString(sum[:])
}

// keyID hashes the already-safe key (a credential fingerprint or a name
// fallback) before it becomes a map or persistence key. This second digest
// keeps even a caller-supplied name or accidental raw value out of the file.
func keyID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

type state struct {
	consecutive       int
	trips             int
	openedAt          time.Time
	open              bool
	probe             bool
	forced            int
	forcedSuccess     bool
	forcedFailure     bool
	generation        uint64
	forcedOutstanding map[uint64]struct{}
}

// Permit is one admitted attempt. Its generation makes outcomes from earlier
// breaker episodes stale, so an old success cannot erase a newer hard trip.
// Forced permits share their open episode until the whole cohort reports.
type Permit struct {
	id         string
	generation uint64
	nonce      uint64
	probe      bool
	forced     bool
	valid      bool
}

// Valid reports whether the permit represents an admitted attempt. The zero
// permit is a no-op and is used when health tracking is disabled or no safe
// provider identity is available.
func (p Permit) Valid() bool { return p.valid }

// State is a read-only snapshot for tests and operational inspection. It never
// contains the provider credential or the registry's internal map key.
type State struct {
	Open        bool
	Consecutive int
	Trips       int
	OpenedAt    time.Time
	Probe       bool
	Remaining   time.Duration
}

// Registry holds health state for all provider keys in one process. Use
// NewRegistry for an isolated registry (tests or embedding), or Shared for the
// composition root's per-yaah-home process-wide registry.
type Registry struct {
	mu        sync.Mutex
	persistMu sync.Mutex
	states    map[string]*state
	path      string
	now       func() time.Time
	revision  uint64
	nextNonce uint64
}

// NewRegistry creates an isolated registry. An empty path disables persistence.
func NewRegistry(path string) *Registry {
	return NewRegistryWithClock(path, time.Now)
}

// NewRegistryWithClock is NewRegistry with an injectable clock for deterministic
// cooldown and restoration tests. A nil clock falls back to time.Now.
func NewRegistryWithClock(path string, now func() time.Time) *Registry {
	if now == nil {
		now = time.Now
	}
	r := &Registry{
		states: make(map[string]*state),
		path:   path,
		now:    now,
	}
	r.restore()
	return r
}

// shared registries are keyed by their persistence path. This gives all
// sessions and freshly-minted provider clients in one process the same health
// state without making a registry with a different YAAH_HOME share state.
var shared sync.Map

// Shared returns the process-wide registry for path. An empty path returns an
// isolated in-memory registry; production callers always supply a real path.
func Shared(path string) *Registry {
	if path == "" {
		return NewRegistry("")
	}
	if actual, ok := shared.Load(path); ok {
		return actual.(*Registry)
	}
	candidate := NewRegistry(path)
	actual, _ := shared.LoadOrStore(path, candidate)
	return actual.(*Registry)
}

func (r *Registry) timeNow() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

func (r *Registry) stateForLocked(id string) *state {
	if r.states == nil {
		r.states = make(map[string]*state)
	}
	s := r.states[id]
	if s == nil {
		s = &state{generation: 1}
		r.states[id] = s
	}
	if s.generation == 0 {
		s.generation = 1
	}
	return s
}

// Admit checks a provider key and, when its cooldown has elapsed, atomically
// issues the single half-open probe permit. The boolean is false while the
// breaker is open and no probe may be issued, including while a forced cohort
// is outstanding. An empty key is always allowed and returns the zero permit,
// disabling health accounting for that attempt.
func (r *Registry) Admit(key string) (Permit, bool) {
	if key == "" {
		return Permit{}, true
	}
	id := keyID(key)
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.stateForLocked(id)
	if !s.open {
		return Permit{id: id, generation: s.generation, valid: true}, true
	}
	if s.probe || s.forced > 0 || r.timeNow().Before(s.openedAt.Add(Cooldown(s.trips))) {
		return Permit{id: id, generation: s.generation}, false
	}
	s.probe = true
	s.generation++
	return Permit{id: id, generation: s.generation, probe: true, valid: true}, true
}

// Force returns a permit for the never-empty fallback path: when every
// alternative is open, the caller still gets one attempt rather than stalling
// the engine. Forced callers in one open episode join a cohort. A transient or
// hard failure re-arms the breaker; it clears only after every forced permit
// reports, with at least one success and no failure. Neutral outcomes alone do
// not clear it. If the cooldown has elapsed and no cohort is active, Force
// issues the normal single half-open probe instead. If a probe is already
// running, Force returns an invalid (unrecorded) permit: the caller still makes
// its never-empty attempt, but cannot overwrite the active probe's decision.
func (r *Registry) Force(key string) Permit {
	if key == "" {
		return Permit{}
	}
	id := keyID(key)
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.stateForLocked(id)
	if !s.open {
		return Permit{id: id, generation: s.generation, valid: true}
	}
	if s.probe {
		return Permit{id: id, generation: s.generation}
	}
	if s.forced == 0 && !r.timeNow().Before(s.openedAt.Add(Cooldown(s.trips))) {
		s.probe = true
		s.generation++
		return Permit{id: id, generation: s.generation, probe: true, valid: true}
	}
	if s.forced == 0 {
		s.forcedSuccess = false
		s.forcedFailure = false
	}
	r.nextNonce++
	nonce := r.nextNonce
	if s.forcedOutstanding == nil {
		s.forcedOutstanding = make(map[uint64]struct{})
	}
	s.forcedOutstanding[nonce] = struct{}{}
	s.forced++
	return Permit{id: id, generation: s.generation, nonce: nonce, forced: true, valid: true}
}

// RecordSuccess records a successful attempt. Ordinary success resets the
// consecutive transient streak; a half-open success clears an open breaker and
// removes its persisted row. Forced successes clear only when their whole
// cohort has reported without a failure. Stale permits are ignored.
func (r *Registry) RecordSuccess(p Permit) {
	if !p.valid {
		return
	}
	r.mu.Lock()
	s := r.states[p.id]
	if s == nil || s.generation != p.generation {
		r.mu.Unlock()
		return
	}
	dirty := false
	switch {
	case p.forced:
		if !s.open || s.forced == 0 {
			r.mu.Unlock()
			return
		}
		if !s.consumeForcedLocked(p.nonce) {
			r.mu.Unlock()
			return
		}
		s.forced--
		s.forcedSuccess = true
		if s.forced == 0 {
			dirty = s.finishForcedLocked()
		}
	case s.open:
		if !p.probe {
			r.mu.Unlock()
			return
		}
		s.generation++
		s.clearLocked()
		dirty = true
	default:
		s.consecutive = 0
	}
	rev, data := r.snapshotForWriteLocked(dirty)
	r.mu.Unlock()
	r.writeSnapshot(rev, data)
}

// RecordFailure applies one classified attempt outcome. Three consecutive
// transient failures open a closed breaker; a hard failure opens it immediately.
// A probe or forced failure re-arms an open breaker at the next cooldown rung.
// Neutral outcomes leave health unchanged, but release a probe or forced permit.
func (r *Registry) RecordFailure(p Permit, kind FailureKind) {
	if !p.valid {
		return
	}
	r.mu.Lock()
	s := r.states[p.id]
	if s == nil || s.generation != p.generation {
		r.mu.Unlock()
		return
	}
	dirty := false
	switch {
	case p.forced:
		if !s.open || s.forced == 0 {
			r.mu.Unlock()
			return
		}
		if !s.consumeForcedLocked(p.nonce) {
			r.mu.Unlock()
			return
		}
		s.forced--
		switch kind {
		case FailureTransient, FailureHard:
			s.forcedFailure = true
			s.trips++
			s.openedAt = r.timeNow()
			s.consecutive = 0
			s.open = true
			dirty = true
		case FailureNeutral:
			// Neutral outcomes complete the permit without health evidence.
		}
		if s.forced == 0 && s.finishForcedLocked() {
			dirty = true
		}
	case s.open:
		if !p.probe {
			r.mu.Unlock()
			return
		}
		s.probe = false
		s.generation++
		if kind != FailureNeutral {
			s.trips++
			s.openedAt = r.timeNow()
			s.consecutive = 0
			s.open = true
			dirty = true
		}
	default:
		switch kind {
		case FailureTransient:
			s.consecutive++
			if s.consecutive >= softTripStreak {
				s.open = true
				s.trips++
				s.openedAt = r.timeNow()
				s.consecutive = 0
				s.generation++
				dirty = true
			}
		case FailureHard:
			s.open = true
			s.trips++
			s.openedAt = r.timeNow()
			s.consecutive = 0
			s.generation++
			dirty = true
		case FailureNeutral:
			// Content shape, policy refusals, and caller cancellation are not
			// provider health signals; in particular, do not reset the streak.
		}
	}
	rev, data := r.snapshotForWriteLocked(dirty)
	r.mu.Unlock()
	r.writeSnapshot(rev, data)
}

// clearLocked resets health but retains the entry and its monotonic generation,
// so a permit from an earlier lifetime cannot match a freshly admitted attempt.
// The caller holds r.mu.
func (s *state) clearLocked() {
	s.consecutive = 0
	s.trips = 0
	s.openedAt = time.Time{}
	s.open = false
	s.probe = false
	s.forced = 0
	s.forcedSuccess = false
	s.forcedFailure = false
	s.forcedOutstanding = nil
}

// consumeForcedLocked marks a forced permit as reported exactly once. It
// returns false when the nonce is unknown, which means the same permit was
// already reported (or was never admitted); the caller must ignore such a
// duplicate report rather than decrement the outstanding count again. The
// caller holds r.mu.
func (s *state) consumeForcedLocked(nonce uint64) bool {
	if s.forcedOutstanding == nil {
		return false
	}
	if _, ok := s.forcedOutstanding[nonce]; !ok {
		return false
	}
	delete(s.forcedOutstanding, nonce)
	return true
}

// finishForcedLocked closes a completed forced cohort and advances its
// generation. It reports whether the cohort cleared the breaker: at least one
// success and no failure are required; neutral outcomes alone leave it open.
// The caller holds r.mu and has already reduced forced to zero.
func (s *state) finishForcedLocked() bool {
	s.generation++
	clear := s.forcedSuccess && !s.forcedFailure
	if clear {
		s.clearLocked()
		return true
	}
	s.forcedSuccess = false
	s.forcedFailure = false
	return false
}

// snapshotForWriteLocked captures a revisioned snapshot when a persisted
// transition occurred. The caller must hold r.mu. A zero revision and nil data
// mean there is nothing to write.
func (r *Registry) snapshotForWriteLocked(dirty bool) (uint64, []byte) {
	if !dirty || r.path == "" {
		return 0, nil
	}
	r.revision++
	return r.revision, r.marshalLocked()
}

// Snapshot returns the current state for key without admitting an attempt.
func (r *Registry) Snapshot(key string) State {
	if key == "" {
		return State{}
	}
	id := keyID(key)
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.states[id]
	if s == nil {
		return State{}
	}
	out := State{
		Open:        s.open,
		Consecutive: s.consecutive,
		Trips:       s.trips,
		OpenedAt:    s.openedAt,
		Probe:       s.probe,
	}
	if s.open {
		out.Remaining = s.openedAt.Add(Cooldown(s.trips)).Sub(r.timeNow())
		if out.Remaining < 0 {
			out.Remaining = 0
		}
	}
	return out
}
