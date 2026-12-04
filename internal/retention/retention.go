// Package retention implements the caller's half of the owner-scoped
// eviction design for session deletion: the kernel-first ordering
// (docs/retention-gc.md §5) and the coalesced garbage-collection sweep
// (§6, decision 6). The kernel side — EvictOwnerPath / CollectGarbage and
// their laws — lives in goatherd-kernel (v0.20.0); this package only
// sequences it against the state model.
package retention

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"sync"
	"time"

	kerneltrace "github.com/goatherdai/goatherd-kernel"
	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/memory"
	"github.com/goatherdai/yaah/internal/residue"
	"github.com/goatherdai/yaah/internal/tracestore"
)

// Evictor is the kernel-first half of session deletion, wired on a
// sessions.Registry via WithEvictor at any entry point that knows the
// trace store backend. A registry without one keeps Delete's plain state
// cascade — the pre-retention behavior.
type Evictor struct {
	trace tracestore.Config
	// residueRepo, when set, is the repository whose durable residue ledger
	// (internal/residue) records the worktrees this eviction orphans. Empty
	// leaves the pre-ledger behaviour: the trace paths are evicted and the
	// worktrees they named are left with no surviving record anywhere.
	residueRepo string
}

// WithResidueRepo names the repository an eviction records orphaned worktrees
// into, and returns the evictor for chaining. Callers that know which
// repository this process dispatches from pass it (config
// retained_repo_path, else the working directory — the same resolution
// `yaah janitor scan` uses, so the ledger the delete writes is the ledger the
// scan reads).
func (e *Evictor) WithResidueRepo(repoPath string) *Evictor {
	e.residueRepo = repoPath
	return e
}

// NewEvictor builds the evictor for the trace store named by cfg
// (config.Defaults.TraceStoreConfig: the yaah-home trace file or the
// goatherd_trace override).
func NewEvictor(cfg tracestore.Config) *Evictor {
	return &Evictor{trace: cfg}
}

// storeKey identifies this evictor's store in the sweep bookkeeping maps:
// backend and DSN, since a DSN alone cannot disambiguate backends.
func (e *Evictor) storeKey() string {
	return e.trace.Backend + "|" + e.trace.DSN
}

// EvictSession evicts every trace owner path carrying the session's facts,
// before any state row is touched:
//
//  1. the recorded worktree addresses are copied into the repository's residue
//     ledger first (recordResidue) — the trace is the only place a worktree's
//     path is written down, so a path not copied before eviction can never be
//     named again;
//  2. the owner ids are collected next — the trace_owners mapping is the
//     only record of the sub-* synthetic owner ids, and the cascade deletes
//     it last, so reading first is what makes a crashed delete retry-able;
//  3. each path is evicted with the frontier ack, because the session's own
//     cut rows die with the session (design §5);
//
// A nil db (a registry over a view fake) still evicts the session's own
// path: the mapping only adds the sub-owner ids. Tolerances, both
// deliberate: a missing trace database means this process never traced
// anything and evicts nothing (nil); an already-evicted path (a delete
// that crashed after eviction, before the cascade — the safe direction)
// is skipped, so the retry completes instead of failing forever.
func (e *Evictor) EvictSession(db *memory.DB, sessionID string) error {
	// A missing trace file means this process never traced anything and
	// evicts nothing. Server backends have no file to miss: the store open
	// below reports reachability, and the owner probes report emptiness.
	if e.trace.IsSQLite() {
		if _, err := os.Stat(e.trace.DSN); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("stat trace store: %w", err)
		}
	}

	var owners []string
	if db != nil {
		var err error
		owners, err = db.TraceOwnersForSession(sessionID)
		if err != nil {
			return fmt.Errorf("read trace owners: %w", err)
		}
	}
	// The main agent's trace owner is the session id itself; the mapping
	// covers the sub-agents. Evict both, deduplicated.
	candidates := make([]string, 0, 1+len(owners))
	candidates = append(candidates, sessionID)
	for _, owner := range owners {
		if owner != sessionID {
			candidates = append(candidates, owner)
		}
	}

	ctx := context.Background()
	store, err := tracestore.Open(e.trace)
	if err != nil {
		return fmt.Errorf("open trace store (%s): %w", e.trace.Describe(), err)
	}
	defer store.Close(ctx)

	// Residue ledger BEFORE eviction. The fork record's sandbox_path is the only
	// place a worktree's address is written down, so once the owner path is
	// evicted nothing can name the directory again: recovery finds no record,
	// the janitor never classifies it, and the worktree stays on disk forever.
	// Copying the addresses out first is what keeps them reclaimable (yaah-8esy
	// PR-B). This is NOT a teardown: deletion stays a pure trace operation, and
	// the janitor reclaims under its own ownership/liveness guards.
	e.recordResidue(ctx, store, sessionID, candidates)

	for _, owner := range candidates {
		// Evict only paths with retained content: an unknown path must not
		// gain a tombstone because of a spelling mismatch, and an empty
		// path has nothing of the session's to make unreachable.
		//
		// through=0 answers existence with one row: whole-path eviction is
		// the only v1 eviction (no partial-ordinal windows), so every
		// non-empty path retains its ordinal-0 entry — and the tombstone
		// check inside the read still fires ErrOwnerEvicted before the
		// entries query runs.
		prefix, err := store.ReadOwnerPrefix(ctx, kerneltrace.TrustedReadContext, owner, 0, kerneltrace.ModeBoth)
		if err != nil {
			if errors.Is(err, kerneltrace.ErrOwnerEvicted) {
				continue // a prior delete attempt already evicted this path
			}
			return fmt.Errorf("probe trace path: %w", err)
		}
		if len(prefix.FactIDs()) == 0 {
			continue
		}

		if _, err := store.EvictOwnerPath(ctx, kerneltrace.TrustedAppendContext, owner, true); err != nil {
			if errors.Is(err, kerneltrace.ErrOwnerEvicted) {
				continue // raced a concurrent delete of the same session
			}
			return fmt.Errorf("evict trace owner %s: %w", owner, err)
		}
	}
	return nil
}

// recordResidue copies the candidates' recorded worktree addresses into the
// repository's residue ledger, so they survive the eviction that follows.
//
// Every failure is logged, never returned: refusing to delete a session
// because bookkeeping failed would trade the user's explicit action for a
// reclaimability nicety, and the loss is always the safe direction (an
// unrecorded worktree stays on disk and unreclaimable, exactly as before this
// ledger existed).
func (e *Evictor) recordResidue(ctx context.Context, store *kerneltrace.SQLiteTraceStore, sessionID string, owners []string) {
	if e.residueRepo == "" {
		return
	}
	paths, err := recovery.RecordedWorktreesFor(ctx, store, e.residueRepo, owners)
	if err != nil {
		slog.Warn("retention: read recorded worktrees for the residue ledger; orphaned worktrees will not be reclaimable",
			"session", sessionID, "repo", e.residueRepo, "err", err)
		return
	}
	now := time.Now().UTC()
	entries := make([]residue.Entry, 0, len(owners))
	for _, owner := range owners {
		info, ok := paths[owner]
		if !ok {
			continue
		}
		// A worktree that is already gone is nothing to reclaim; recording it
		// would only add a report line that outlives its subject.
		if _, statErr := os.Stat(info.Path); statErr != nil {
			continue
		}
		entries = append(entries, residue.Entry{
			Owner:      owner,
			Path:       info.Path,
			Repo:       info.Repo,
			SessionID:  sessionID,
			RecordedAt: now,
		})
	}
	if len(entries) == 0 {
		return
	}
	if err := residue.Append(e.residueRepo, entries); err != nil {
		slog.Warn("retention: residue ledger write failed; orphaned worktrees stay on disk unreclaimable",
			"session", sessionID, "repo", e.residueRepo, "err", err)
	}
}

// AfterDelete schedules the garbage-collection sweep for this trace store.
// It runs after the state cascade committed, so a crash before it only
// leaves already-unreachable records behind — the next sweep claims them.
func (e *Evictor) AfterDelete() {
	scheduleSweep(e.storeKey(), e.trace)
}

// SweepNow runs one CollectGarbage synchronously, under the same
// single-flight guard the scheduler uses: if another sweep of this store is
// in flight, this call defers to it (the guard's re-run latch covers the
// work) instead of opening a concurrent `CollectGarbage` against the same
// store. Exported so a short-lived CLI can reclaim before exit and a
// future retention-policy janitor can sweep on demand.
func (e *Evictor) SweepNow() error {
	claimed, done := markSweepRunning(e.storeKey(), e.trace)
	if !claimed {
		// Another sweep is in flight; its re-run latch covers this work.
		return nil
	}
	defer done()

	if e.trace.IsSQLite() {
		if _, err := os.Stat(e.trace.DSN); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	store, err := tracestore.Open(e.trace)
	if err != nil {
		return fmt.Errorf("open trace store (%s): %w", e.trace.Describe(), err)
	}
	defer store.Close(context.Background())

	receipt, err := store.CollectGarbage(context.Background(), kerneltrace.TrustedAppendContext)
	if err != nil {
		return err
	}
	if receipt.DeletedRecords > 0 || receipt.DeletedContexts > 0 || receipt.DeletedAppendIntents > 0 {
		slog.Info("retention sweep reclaimed trace records",
			"records", receipt.DeletedRecords,
			"contexts", receipt.DeletedContexts,
			"intents", receipt.DeletedAppendIntents,
			"witnesses", len(receipt.ReclaimedWitnessIDs))
	}
	return nil
}

// sweepDelay is the delete-burst coalescing window: deletes landing inside
// it share one sweep of the (global) store.
const sweepDelay = 5 * time.Second

// sweepTimers holds one pending debounce timer per trace store, guarded by
// sweepMu. sweepRunning marks a sweep in flight for a path — scheduled or
// synchronous, both go through markSweepRunning — and sweepRerun latches
// delete requests that arrived during one: the in-flight sweep drains the
// latch when it completes, so a burst of deletes yields at most one
// follow-up sweep and two `CollectGarbage` calls never run concurrently
// against the same store.
var (
	sweepMu      sync.Mutex
	sweepTimers  = map[string]*time.Timer{}
	sweepRunning = map[string]bool{}
	sweepRerun   = map[string]bool{}
)

// markSweepRunning claims a store's sweep slot. ok=false means a sweep is
// already in flight and this request was latched onto its re-run; ok=true
// comes with a done func that releases the slot and, if requests arrived
// meanwhile, schedules the follow-up sweep.
func markSweepRunning(key string, cfg tracestore.Config) (claimed bool, done func()) {
	sweepMu.Lock()
	defer sweepMu.Unlock()
	if sweepRunning[key] {
		sweepRerun[key] = true
		return false, func() {}
	}
	sweepRunning[key] = true
	return true, func() {
		sweepMu.Lock()
		sweepRunning[key] = false
		reRun := sweepRerun[key]
		sweepRerun[key] = false
		sweepMu.Unlock()
		if reRun {
			scheduleSweep(key, cfg)
		}
	}
}

// scheduleSweep coalesces deletes into one sweep per trace store: while a
// sweep for a store is pending or running, more deletes are absorbed (a
// running sweep drains its latch and re-runs at most once). The sweep is
// global (§6), so per-delete sweeps would waste the store's write lock.
// Best-effort by design: eviction already made the content unreachable, so
// a sweep that never runs (a CLI exiting first) only defers reclamation.
func scheduleSweep(key string, cfg tracestore.Config) {
	sweepMu.Lock()
	defer sweepMu.Unlock()
	if sweepRunning[key] {
		sweepRerun[key] = true
		return
	}
	if _, pending := sweepTimers[key]; pending {
		return
	}
	sweepTimers[key] = time.AfterFunc(sweepDelay, func() {
		sweepMu.Lock()
		delete(sweepTimers, key)
		sweepMu.Unlock()

		e := &Evictor{trace: cfg}
		if err := e.SweepNow(); err != nil {
			slog.Warn("retention sweep failed; records stay unreachable until the next sweep", "trace", cfg.Describe(), "err", err)
		}
	})
}
