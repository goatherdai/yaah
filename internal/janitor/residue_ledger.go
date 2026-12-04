package janitor

// The deleted-session residue class (yaah-8esy PR-B): worktrees that a
// session deletion orphaned.
//
// A retained dispatch records its worktree only in the trace, on the child's
// owner path. Session deletion evicts those paths (retention.EvictSession), so
// afterwards recovery's scan returns nothing for the owner and the janitor
// never classifies the directory — it is not Adopted, Orphans, Unadopted or
// Missing, it is simply invisible forever, and it may hold the only copy of
// unmerged work.
//
// The residue ledger closes that window: the evictor copies each recorded
// worktree address, with the trusted repository it was cut from, into
// <repo>/.yaah/janitor-residue.json BEFORE evicting the trace path. An entry
// whose owner no longer has facts in the trace is residue — the normal
// classification already speaks for every owner that is still there, so this
// class must never claim one.
//
// It is REPORT-FIRST by the same discipline as stranded-settled: a finding is
// reclaimable-in-principle only when the ledger recorded a repository, and the
// collector then re-proves ownership (WorktreeOwnedBy) and liveness (git's
// registry) before anything is removed. An entry with no repository is
// report-only, because unverifiable provenance never deletes.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	shepherdtrace "github.com/goatherdai/goatherd-kernel"

	"github.com/goatherdai/yaah/internal/residue"
)

// orphanedResidue returns the ledger entries whose owning trace owner is gone
// and whose path still exists: the worktrees nothing else can name.
//
// A nil store verifies nothing, so it reports nothing — this class exists to
// speak for owners the trace can no longer answer for, and without a trace the
// only safe answer is silence.
func orphanedResidue(ctx context.Context, store *shepherdtrace.SQLiteTraceStore, repoPath string) []residue.Entry {
	if store == nil || strings.TrimSpace(repoPath) == "" {
		return nil
	}
	entries, err := residue.Load(repoPath)
	if err != nil {
		slog.Warn("janitor: residue ledger unreadable; orphaned worktrees are not reported", "repo", repoPath, "err", err)
		return nil
	}
	var out []residue.Entry
	for _, e := range entries {
		if !ownerGone(ctx, store, e.Owner) {
			continue
		}
		if _, statErr := os.Stat(e.Path); statErr != nil {
			continue // gone: nothing to reclaim
		}
		out = append(out, e)
	}
	return out
}

// ownerGone reports whether the trace holds no facts for owner. An evicted
// owner answers ErrOwnerEvicted and an owner that never traced answers an
// empty path — both mean gone. Any OTHER read error is unverifiable, and an
// unverifiable owner is not residue: the class would otherwise report a live
// scope's worktree as orphaned.
func ownerGone(ctx context.Context, store *shepherdtrace.SQLiteTraceStore, owner string) bool {
	if owner == "" {
		return false
	}
	prefix, err := store.ReadOwnerPrefix(ctx, shepherdtrace.TrustedReadContext, owner, 0, shepherdtrace.ModeBoth)
	if err != nil {
		return errors.Is(err, shepherdtrace.ErrOwnerEvicted)
	}
	return len(prefix.FactIDs()) == 0
}

// ScanDeletedSessionResidue reports the worktrees a session deletion
// orphaned: ledger entries whose owning trace owner is gone from the trace and
// whose directory still stands.
//
// SafeToDelete is the provenance verdict only (a recorded repository), exactly
// as stranded-settled reports it: the age gate and the ownership/liveness
// re-checks are the collector's, so a scan's reclaimable-now total — which is
// reconciled against Collector.Targets — is what `janitor run` would really
// act on. The VISIBILITY is unconditional: a ledger worktree is reported here
// even while it is still a live, registered git worktree. RECLAMATION is not:
// the collector's liveness gate refuses a worktree that is still owned AND
// registered, so a registered orphan must be deregistered (`git worktree
// remove`, or the runtime teardown) before `janitor run` will reclaim it.
// This class guarantees the directory is SEEN; it does not make live work
// deletable (yaah-8esy PR-B review MEDIUM).
func ScanDeletedSessionResidue(ctx context.Context, store *shepherdtrace.SQLiteTraceStore, repoPath string) []Finding {
	return deletedSessionResidueFindings(orphanedResidue(ctx, store, repoPath))
}

// deletedSessionResidueFindings turns already-resolved orphaned-residue ledger
// entries into findings. Split out so a scan resolves the ledger and its
// per-entry owner check ONCE and shares the result with the collector's target
// pass (yaah-8esy PR-B review LOW: no duplicate ledger read per scan).
func deletedSessionResidueFindings(entries []residue.Entry) []Finding {
	var out []Finding
	for _, e := range entries {
		// Bytes is left at 0 here: the scan reports the entry without walking
		// the directory. A live registered worktree must not be walked just to
		// report a size, so the size is filled lazily by Scan from the
		// collector's age/provenance/liveness-gated target set — 0 only for a
		// report-only (live/unproven) row (yaah-8esy PR-B review LOW).
		f := Finding{
			Kind:    KindDeletedSessionResidue,
			Path:    e.Path,
			ScopeID: e.Owner,
			ModTime: modTime(e.Path),
			Repo:    e.Repo,
			Reason: fmt.Sprintf("the session that recorded this worktree was deleted, so its trace owner %s no longer exists — %s",
				e.Owner, residueProvenance(e.Repo)),
		}
		if e.Repo != "" {
			f.SafeToDelete = true
			f.Reason += "; reclaimable once past the age threshold, after the collector re-proves the worktree is still owned by that repository and is no longer live"
		}
		out = append(out, f)
	}
	sortFindings(out)
	return out
}

// residueProvenance names what the ledger recorded about a residue entry's
// origin.
func residueProvenance(repo string) string {
	if repo == "" {
		return "the ledger recorded no repository for it, so its provenance cannot be proven — report-only"
	}
	return "the ledger recorded repository " + repo
}
