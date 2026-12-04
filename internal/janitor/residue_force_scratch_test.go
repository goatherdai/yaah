package janitor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent/recovery"
	"github.com/goatherdai/yaah/internal/dispatch"
)

// TestScratchSweptInsideFreshStrandedSettled pins review finding M2: the
// confinement scratch inside a stranded settled worktree is swept
// age-independently, even while the worktree itself is still inside the review
// window — scratch is always safe (housekeeping redirect, not landed work).
// Previously only settled ORPHANS were scanned for scratch, so a fresh
// stranded worktree's scratch was never collected.
func TestScratchSweptInsideFreshStrandedSettled(t *testing.T) {
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	wt := filepath.Join(dir, "wt-fresh-stranded")
	makeRealWorktree(t, repo, wt)
	scratchDir := filepath.Join(wt, ScratchDirName)
	if err := os.MkdirAll(filepath.Join(scratchDir, "build-cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scratchDir, "build-cache", "cache.bin"), make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	deregisterWorktree(t, repo, wt) // stranded: no longer registered, still on disk
	// Deliberately fresh (no ageWorktree): the worktree is inside the review
	// window, so the worktree itself must not be selected — only its scratch.

	appendProposalFact(t, store, "scope:proposal:6262:1", dispatch.SchemaProposalSealed, "proposal:6262:1")
	appendProposalFact(t, store, "scope:proposal:6262:1", dispatch.SchemaProposalSettled, "proposal:6262:1")

	registry := &recovery.Report{
		Unadopted: []recovery.Unadopted{{ScopeID: "scope:proposal:6262:1", Path: wt, Repo: repo}},
	}
	c := NewCollector(store, registry, repo, SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 1 || targets[0].Kind != KindScratch || targets[0].Path != scratchDir {
		t.Fatalf("targets = %#v, want exactly the fresh stranded worktree's scratch", targets)
	}
	res := c.Execute(context.Background(), targets)
	if res.DeletedScratch != 1 || len(res.Failed) != 0 {
		t.Fatalf("execute = %+v, want one clean scratch deletion", res)
	}
	if _, err := os.Stat(scratchDir); !os.IsNotExist(err) {
		t.Errorf("scratch still exists after sweep: %v", err)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("the fresh stranded worktree was deleted inside its review window: %v", err)
	}
}

// TestCollectorForceRefusesFreshApplyingArtifact pins review finding M3: force
// lifts the age gate, but it must not delete an applying-only artifact whose
// marker is still fresh — a concurrent settlement may be reading it. A stale
// marker (a crashed apply) is force-reclaimable.
func TestCollectorForceRefusesFreshApplyingArtifact(t *testing.T) {
	store := newTestStore(t)
	repo := t.TempDir()
	root := filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir)
	fresh := filepath.Join(root, "proposal-fresh")
	stale := filepath.Join(root, "proposal-stale")
	for _, d := range []string{fresh, stale} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, proposalApplyingMarker), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// fresh keeps its just-written marker; stale is old.
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(filepath.Join(stale, proposalApplyingMarker), old, old); err != nil {
		t.Fatal(err)
	}

	c := NewCollector(store, &recovery.Report{}, repo, SweepOptions{Now: time.Now, Force: true})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 1 || targets[0].Path != stale {
		t.Fatalf("targets = %#v, want only the stale applying artifact", targets)
	}

	// Execute refuses the fresh one even when forced through directly.
	res := c.Execute(context.Background(), []SweepTarget{{Kind: KindProposalArtifact, Path: fresh}})
	if res.DeletedArtifacts != 0 || len(res.Failed) != 1 {
		t.Fatalf("execute(fresh) = %+v; want the fresh applying artifact refused under force", res)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("fresh applying artifact deleted under force: %v", err)
	}

	// The stale one is reclaimable.
	res = c.Execute(context.Background(), targets)
	if res.DeletedArtifacts != 1 || len(res.Failed) != 0 {
		t.Fatalf("execute(stale) = %+v, want one clean deletion", res)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale applying artifact still exists after force: %v", err)
	}
}

// TestScratchNotDoubleSelectedWhenWorktreeRemoved pins the collector's scratch
// selection guard: when a settled worktree is itself reclaimed this run, its
// scratch goes with it and is NOT selected as a second target (which would
// double-count the bytes and, after the worktree is gone, fail the run).
func TestScratchNotDoubleSelectedWhenWorktreeRemoved(t *testing.T) {
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	wt := filepath.Join(dir, "wt-settled")
	makeRealWorktree(t, repo, wt)
	if err := os.MkdirAll(filepath.Join(wt, ScratchDirName, "build-cache"), 0o700); err != nil {
		t.Fatal(err)
	}
	deregisterWorktree(t, repo, wt)
	ageWorktree(t, wt, 72*time.Hour)

	appendProposalFact(t, store, "scope:proposal:6363:1", dispatch.SchemaProposalSealed, "proposal:6363:1")
	appendProposalFact(t, store, "scope:proposal:6363:1", dispatch.SchemaProposalSettled, "proposal:6363:1")

	registry := &recovery.Report{
		Orphans: []recovery.Orphan{{ScopeID: "scope:proposal:6363:1", Path: wt, Repo: repo}},
	}
	c := NewCollector(store, registry, repo, SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 1 || targets[0].Kind != KindSettledWorktree {
		t.Fatalf("targets = %#v, want only the settled worktree (its scratch goes with it)", targets)
	}
	res := c.Execute(context.Background(), targets)
	if res.DeletedWorktrees != 1 || res.DeletedScratch != 0 || len(res.Failed) != 0 {
		t.Fatalf("execute = %+v, want one clean worktree deletion and no separate scratch target", res)
	}
}
