// Package residue is the durable ledger of dispatch worktrees that a session
// deletion orphans (yaah-8esy PR-B).
//
// A retained dispatch records its worktree ONLY in the trace: the fork
// record's sandbox_path is the one place the address is written down.
// Session deletion evicts those trace paths (retention.EvictSession), after
// which nothing can name the directory again — recovery's scan finds no
// record, so the janitor never classifies it, and a worktree that may hold
// the only copy of unmerged work becomes permanently unreclaimable.
//
// This ledger closes that window. The evictor copies each recorded worktree
// here BEFORE eviction; the janitor then classifies the entries whose owner
// is gone from the trace as deleted-session-residue, reclaimable only after
// re-proving provenance and liveness. The order is the whole point: after
// the eviction the path exists nowhere else.
//
// The file is per repository and lives beside the other local runtime state
// (<repo>/.yaah/janitor-residue.json), matching .yaah/work-units.json. Every
// entry carries the repository the worktree was cut from — recorded from the
// trusted repository, never derived from the directory's current occupant —
// because that recorded provenance is what the delete-time ownership check
// is made against; an entry with no repository is report-only.
package residue

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/goatherdai/yaah/internal/atomicfile"
)

const (
	// Dir is the local runtime-state directory inside a repository.
	Dir = ".yaah"
	// LedgerName is the residue ledger's file name inside Dir.
	LedgerName = "janitor-residue.json"
	// maxEntries bounds the ledger. A ledger is provenance, not a history: the
	// oldest entries are dropped first, and a dropped entry only means that
	// orphaned worktree stays unreclaimable (the safe direction).
	maxEntries = 1000
)

// Entry is one orphaned worktree.
type Entry struct {
	// Owner is the trace owner (the dispatch child's synthetic owner id) that
	// recorded the worktree. Its absence from the trace is what makes the entry
	// residue: while the owner still has facts, recovery classifies the path
	// through its normal buckets and this ledger must never be the reason it is
	// reclaimed.
	Owner string `json:"owner"`
	// Path is the recorded worktree address.
	Path string `json:"path"`
	// Repo is the repository the worktree was cut from, recorded before
	// eviction. Empty means the writer could not prove it; such an entry is
	// report-only and is never reclaimed.
	Repo string `json:"repo,omitempty"`
	// SessionID names the session whose deletion wrote the entry, for reporting.
	SessionID string `json:"session_id,omitempty"`
	// RecordedAt is when the eviction recorded the entry.
	RecordedAt time.Time `json:"recorded_at"`
}

// LedgerPath is the residue ledger's path for a repository.
func LedgerPath(repoPath string) string {
	return filepath.Join(repoPath, Dir, LedgerName)
}

// Load reads a repository's ledger. A missing file is an empty ledger; a
// corrupt one is an error, so broken provenance never silently reads as "no
// orphaned worktrees".
func Load(repoPath string) ([]Entry, error) {
	if repoPath == "" {
		return nil, nil
	}
	data, err := os.ReadFile(LedgerPath(repoPath))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read residue ledger: %w", err)
	}
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("parse residue ledger %s: %w", LedgerPath(repoPath), err)
	}
	kept := entries[:0]
	for _, e := range entries {
		if e.Owner == "" || e.Path == "" {
			continue // an entry that names nothing reclaimable is not an entry
		}
		kept = append(kept, e)
	}
	return kept, nil
}

// ledgerMu serializes this process's read-modify-write cycles. Two
// concurrent deletes in one process therefore do not lose each other's
// entries; a concurrent process is a last-writer-wins race, whose worst case
// is a lost entry — residue that stays unreclaimable, never a wrong deletion.
var ledgerMu sync.Mutex

// Append records entries, replacing any existing entry for the same path.
// The write is atomic (temp file + replace) and creates <repo>/.yaah.
//
// A CORRUPT ledger is overwritten rather than refused: the alternative is a
// ledger that can never be written again, which re-opens the very window this
// file exists to close. What is lost is provenance, whose loss only leaves
// worktrees unreclaimable.
func Append(repoPath string, entries []Entry) error {
	if repoPath == "" || len(entries) == 0 {
		return nil
	}
	ledgerMu.Lock()
	defer ledgerMu.Unlock()

	existing, err := Load(repoPath)
	if err != nil {
		existing = nil
	}
	byPath := make(map[string]Entry, len(existing)+len(entries))
	for _, e := range existing {
		byPath[e.Path] = e
	}
	for _, e := range entries {
		if e.Owner == "" || e.Path == "" {
			continue
		}
		if e.RecordedAt.IsZero() {
			e.RecordedAt = time.Now().UTC()
		}
		byPath[e.Path] = e
	}
	merged := make([]Entry, 0, len(byPath))
	for _, e := range byPath {
		merged = append(merged, e)
	}
	if len(merged) > maxEntries {
		sort.Slice(merged, func(i, j int) bool { return merged[i].RecordedAt.After(merged[j].RecordedAt) })
		merged = merged[:maxEntries]
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Path < merged[j].Path })
	return write(repoPath, merged)
}

// Prune drops the entries naming the given paths — what a reclamation removes
// once the worktree is gone, so the ledger does not report a dead path
// forever.
func Prune(repoPath string, paths []string) error {
	if repoPath == "" || len(paths) == 0 {
		return nil
	}
	ledgerMu.Lock()
	defer ledgerMu.Unlock()

	existing, err := Load(repoPath)
	if err != nil {
		return err
	}
	drop := make(map[string]bool, len(paths))
	for _, p := range paths {
		drop[p] = true
	}
	kept := make([]Entry, 0, len(existing))
	for _, e := range existing {
		if drop[e.Path] {
			continue
		}
		kept = append(kept, e)
	}
	if len(kept) == len(existing) {
		return nil
	}
	return write(repoPath, kept)
}

// write replaces the ledger atomically, creating <repo>/.yaah when missing.
func write(repoPath string, entries []Entry) error {
	path := LedgerPath(repoPath)
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("encode residue ledger: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create residue ledger dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".janitor-residue-*.tmp")
	if err != nil {
		return fmt.Errorf("create residue ledger temp: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write residue ledger: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("close residue ledger: %w", err)
	}
	if err := atomicfile.Replace(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace residue ledger: %w", err)
	}
	return nil
}
