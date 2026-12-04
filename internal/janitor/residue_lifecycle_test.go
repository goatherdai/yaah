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

// yaah-8esy: residue that a settlement left behind but that must remain
// reclaimable rather than stuck report-only forever.

// TestCollectorReclaimsStrandedSettledUnadopted pins finding 1: a settled
// proposal whose worktree was never torn down and is no longer a registered
// worktree (recovery's Unadopted bucket, i.e. no live scope can settle through
// it) is reclaimable past the age threshold — previously it fell into generic
// unsealed residue and could never be reclaimed.
func TestCollectorReclaimsStrandedSettledUnadopted(t *testing.T) {
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	wt := filepath.Join(dir, "wt-stranded")
	makeRealWorktree(t, repo, wt)
	deregisterWorktree(t, repo, wt) // registry no longer lists it → Unadopted
	ageWorktree(t, wt, 72*time.Hour)

	appendProposalFact(t, store, "scope:proposal:4242:1", dispatch.SchemaProposalSealed, "proposal:4242:1")
	appendProposalFact(t, store, "scope:proposal:4242:1", dispatch.SchemaProposalSettled, "proposal:4242:1")

	registry := &recovery.Report{
		Unadopted: []recovery.Unadopted{{ScopeID: "scope:proposal:4242:1", Path: wt, Repo: repo}},
	}
	c := NewCollector(store, registry, repo, SweepOptions{
		Now:                time.Now,
		SettledWorktreeAge: 24 * time.Hour,
	})

	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 1 || targets[0].Kind != KindStrandedSettled {
		t.Fatalf("targets = %#v, want one stranded-settled target", targets)
	}
	res := c.Execute(context.Background(), targets)
	if res.DeletedWorktrees != 1 || len(res.Failed) != 0 {
		t.Fatalf("execute = %+v, want one clean worktree deletion", res)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("stranded worktree still exists after reclaim: %v", err)
	}
}

// TestCollectorStrandedSettledAgeGate pins the age gate: a stranded settled
// worktree younger than the threshold is left alone (the human-review window).
func TestCollectorStrandedSettledAgeGate(t *testing.T) {
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	wt := filepath.Join(dir, "wt-fresh")
	makeRealWorktree(t, repo, wt)
	deregisterWorktree(t, repo, wt) // fresh mtime — inside the window

	appendProposalFact(t, store, "scope:proposal:4343:1", dispatch.SchemaProposalSealed, "proposal:4343:1")
	appendProposalFact(t, store, "scope:proposal:4343:1", dispatch.SchemaProposalSettled, "proposal:4343:1")

	registry := &recovery.Report{
		Unadopted: []recovery.Unadopted{{ScopeID: "scope:proposal:4343:1", Path: wt, Repo: repo}},
	}
	c := NewCollector(store, registry, repo, SweepOptions{SettledWorktreeAge: 24 * time.Hour})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 0 {
		t.Fatalf("targets = %#v, want 0 — a fresh stranded worktree is inside the review window", targets)
	}
}

// TestScanAndReclaimProposalArtifacts pins finding 2: a settled artifact
// directory under .yaah/proposals is residue (reclaimable past the age
// threshold), an interrupted apply is visible but only force-reclaimable, and
// an open proposal (neither marker) is never reported as residue.
func TestScanAndReclaimProposalArtifacts(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir)
	settled := filepath.Join(root, "proposal-settled")
	interrupted := filepath.Join(root, "proposal-interrupted")
	open := filepath.Join(root, "proposal-open")
	for _, d := range []string{settled, interrupted, open} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "meta.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(settled, proposalSettledMarker), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(interrupted, proposalApplyingMarker), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	findings := ScanProposalArtifacts(repo)
	if len(findings) != 2 {
		t.Fatalf("findings = %#v, want 2 (settled + interrupted; open skipped)", findings)
	}
	byPath := map[string]Finding{}
	for _, f := range findings {
		if f.Kind != KindProposalArtifact {
			t.Errorf("finding kind = %q, want proposal-artifact", f.Kind)
		}
		byPath[f.Path] = f
	}
	if f, ok := byPath[settled]; !ok || !f.SafeToDelete {
		t.Errorf("settled artifact finding = %+v, want reclaimable", f)
	}
	if f, ok := byPath[interrupted]; !ok || f.SafeToDelete {
		t.Errorf("interrupted artifact finding = %+v, want report-only", f)
	}
	if _, ok := byPath[open]; ok {
		t.Errorf("open proposal was reported as residue")
	}

	// Collector: settled artifact reclaimed age-gated; interrupted left alone
	// without force; open never touched.
	store := newTestStore(t)
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(settled, old, old); err != nil {
		t.Fatal(err)
	}
	c := NewCollector(store, &recovery.Report{}, repo, SweepOptions{
		Now:                time.Now,
		SettledWorktreeAge: 24 * time.Hour,
	})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 1 || targets[0].Kind != KindProposalArtifact || targets[0].Path != settled {
		t.Fatalf("targets = %#v, want exactly the settled artifact dir", targets)
	}
	res := c.Execute(context.Background(), targets)
	if res.DeletedArtifacts != 1 || len(res.Failed) != 0 {
		t.Fatalf("execute = %+v, want one clean artifact deletion", res)
	}
	if _, err := os.Stat(settled); !os.IsNotExist(err) {
		t.Errorf("settled artifact still exists after reclaim: %v", err)
	}
	if _, err := os.Stat(interrupted); err != nil {
		t.Errorf("interrupted artifact was touched without force: %v", err)
	}
	if _, err := os.Stat(open); err != nil {
		t.Errorf("open proposal was deleted: %v", err)
	}
}

// TestScanAndRemoveRefuseSymlinkedProposalRoot pins the symlink-escape guard
// (yaah-8esy review HIGH): a .yaah/proposals that resolves outside the
// repository is not traversed, and a delete routed through it is refused — the
// resolved root must sit inside the repository, so os.RemoveAll can never reach
// host data outside the repo. Skipped where symlinks are unsupported.
func TestScanAndRemoveRefuseSymlinkedProposalRoot(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.MkdirAll(victim, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(victim, proposalSettledMarker), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(victim, "precious.txt"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, proposalArtifactsSubdir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir)); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}

	// The scan must not traverse the escaping root.
	if findings := ScanProposalArtifacts(repo); len(findings) != 0 {
		t.Fatalf("scan traversed a symlinked root outside the repo: %#v", findings)
	}

	// A delete targeted through the symlinked root is refused, and the outside
	// directory survives.
	store := newTestStore(t)
	c := NewCollector(store, &recovery.Report{}, repo, SweepOptions{Force: true})
	throughLink := filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir, "victim")
	res := c.Execute(context.Background(), []SweepTarget{{Kind: KindProposalArtifact, Path: throughLink}})
	if res.DeletedArtifacts != 0 || len(res.Failed) != 1 {
		t.Fatalf("execute(symlinked root) = %+v; want the escape refused", res)
	}
	if _, err := os.Stat(filepath.Join(victim, "precious.txt")); err != nil {
		t.Errorf("outside data destroyed through a symlinked artifact root: %v", err)
	}
}

// TestScanSkipsSymlinkedEntryOutsideRoot pins the per-entry guard: a symlinked
// entry inside a real .yaah/proposals that points outside the repository is not
// reported, and a forced delete of it is refused — the resolved target must sit
// inside the resolved root.
func TestScanSkipsSymlinkedEntryOutsideRoot(t *testing.T) {
	repo := t.TempDir()
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.MkdirAll(victim, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(victim, proposalSettledMarker), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "proposal-evil")
	if err := os.Symlink(victim, link); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}

	if findings := ScanProposalArtifacts(repo); len(findings) != 0 {
		t.Fatalf("scan followed a symlinked entry out of the repo: %#v", findings)
	}

	store := newTestStore(t)
	c := NewCollector(store, &recovery.Report{}, repo, SweepOptions{Force: true})
	res := c.Execute(context.Background(), []SweepTarget{{Kind: KindProposalArtifact, Path: link}})
	if res.DeletedArtifacts != 0 || len(res.Failed) != 1 {
		t.Fatalf("execute(symlinked entry) = %+v; want the escape refused", res)
	}
	if _, err := os.Stat(filepath.Join(victim, proposalSettledMarker)); err != nil {
		t.Errorf("outside data destroyed through a symlinked entry: %v", err)
	}
}

// TestCollectorSkipsStrandedWithoutRepo pins the provenance gate: an
// unadopted settled worktree with no recorded repository is never selected —
// unverifiable provenance never deletes — and the classifier must not count
// it as reclaimable either (yaah-8esy review, F4).
func TestCollectorSkipsStrandedWithoutRepo(t *testing.T) {
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	wt := filepath.Join(dir, "wt-norepo")
	makeRealWorktree(t, repo, wt)
	deregisterWorktree(t, repo, wt)
	ageWorktree(t, wt, 72*time.Hour)

	appendProposalFact(t, store, "scope:proposal:5151:1", dispatch.SchemaProposalSealed, "proposal:5151:1")
	appendProposalFact(t, store, "scope:proposal:5151:1", dispatch.SchemaProposalSettled, "proposal:5151:1")

	registry := &recovery.Report{
		// Repo intentionally empty: the collector cannot prove provenance.
		Unadopted: []recovery.Unadopted{{ScopeID: "scope:proposal:5151:1", Path: wt}},
	}
	c := NewCollector(store, registry, repo, SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 0 {
		t.Fatalf("targets = %#v, want 0 — no recorded repo means unverifiable provenance", targets)
	}

	// The scan's reclaimable total must not count an unprovable stranded tree.
	report, err := Classify(context.Background(), store, registry)
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if report.ReclaimableBytes != 0 {
		t.Errorf("ReclaimableBytes = %d, want 0 for an unverifiable stranded worktree", report.ReclaimableBytes)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("worktree removed despite missing provenance: %v", err)
	}
}

// TestCollectorRefusesSquatterWorktree pins the delete-time ownership re-check:
// a directory that merely LOOKS like a worktree (has a .git entry) but is not
// owned by the recorded repo is refused, recorded as a failure, and survives.
func TestCollectorRefusesSquatterWorktree(t *testing.T) {
	store := newTestStore(t)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	gitRepo(t, repo)
	squat := filepath.Join(dir, "wt-squat")
	// .git DIRECTORY: worktree shape, but not a linked worktree of repo.
	makeWorktree(t, squat, 0)
	if err := os.WriteFile(filepath.Join(squat, "precious.txt"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	ageWorktree(t, squat, 72*time.Hour)

	appendProposalFact(t, store, "scope:proposal:5252:1", dispatch.SchemaProposalSealed, "proposal:5252:1")
	appendProposalFact(t, store, "scope:proposal:5252:1", dispatch.SchemaProposalSettled, "proposal:5252:1")

	registry := &recovery.Report{
		Unadopted: []recovery.Unadopted{{ScopeID: "scope:proposal:5252:1", Path: squat, Repo: repo}},
	}
	c := NewCollector(store, registry, repo, SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	res := c.Execute(context.Background(), targets)
	if res.DeletedWorktrees != 0 || len(res.Failed) != 1 {
		t.Fatalf("execute = %+v; want the squatter refused at delete time", res)
	}
	if _, err := os.Stat(filepath.Join(squat, "precious.txt")); err != nil {
		t.Errorf("the squatter's data was destroyed: %v", err)
	}
}

// TestCollectorRefusesProposalArtifactOutsideRoot pins the path-containment
// guard: an artifact target outside <repo>/.yaah/proposals, or the root
// directory itself, is refused even when it carries a settled marker.
func TestCollectorRefusesProposalArtifactOutsideRoot(t *testing.T) {
	store := newTestStore(t)
	repo := t.TempDir()
	outside := filepath.Join(repo, "outside-settled")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, proposalSettledMarker), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := NewCollector(store, &recovery.Report{}, repo, SweepOptions{Force: true})

	res := c.Execute(context.Background(), []SweepTarget{{Kind: KindProposalArtifact, Path: outside}})
	if res.DeletedArtifacts != 0 || len(res.Failed) != 1 {
		t.Fatalf("execute(outside root) = %+v; want the out-of-root artifact refused", res)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("out-of-root artifact deleted: %v", err)
	}

	root := filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	res = c.Execute(context.Background(), []SweepTarget{{Kind: KindProposalArtifact, Path: root}})
	if res.DeletedArtifacts != 0 || len(res.Failed) != 1 {
		t.Fatalf("execute(root itself) = %+v; want the root refused", res)
	}
	if _, err := os.Stat(root); err != nil {
		t.Errorf("the artifact root itself was deleted: %v", err)
	}
}

// TestCollectorInterruptedArtifactForceOnly pins the force-only rule for an
// interrupted (applying-only) artifact: it is never selected without force,
// and Execute refuses a target for it even when one is forced through.
func TestCollectorInterruptedArtifactForceOnly(t *testing.T) {
	store := newTestStore(t)
	repo := t.TempDir()
	interrupted := filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir, "proposal-interrupted")
	if err := os.MkdirAll(interrupted, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(interrupted, proposalApplyingMarker), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(interrupted, old, old); err != nil {
		t.Fatal(err)
	}

	c := NewCollector(store, &recovery.Report{}, repo, SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 0 {
		t.Fatalf("targets = %#v, want 0 — an interrupted apply is force-only", targets)
	}

	res := c.Execute(context.Background(), []SweepTarget{{Kind: KindProposalArtifact, Path: interrupted}})
	if res.DeletedArtifacts != 0 || len(res.Failed) != 1 {
		t.Fatalf("execute = %+v; want the interrupted artifact refused without force", res)
	}
	if _, err := os.Stat(interrupted); err != nil {
		t.Errorf("interrupted artifact deleted without force: %v", err)
	}
}

// TestClassifyProposalArtifactSettledWinsOverApplying pins the F1 fix: a
// completed container settle whose directory removal failed leaves BOTH
// markers (applying.json is removed only on the failure path; the final
// RemoveAll clears both). That residue is settled — age-gated reclaimable —
// not force-only interrupted, matching the production rehydrate classifier.
func TestClassifyProposalArtifactSettledWinsOverApplying(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, proposalArtifactsSubdir, proposalArtifactsDir, "proposal-both")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{proposalApplyingMarker, proposalSettledMarker} {
		if err := os.WriteFile(filepath.Join(dir, m), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := classifyProposalArtifact(dir); got != artifactSettled {
		t.Fatalf("classifyProposalArtifact(both markers) = %v, want artifactSettled", got)
	}

	findings := ScanProposalArtifacts(repo)
	if len(findings) != 1 || !findings[0].SafeToDelete {
		t.Fatalf("findings = %#v, want one reclaimable settled artifact", findings)
	}

	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	store := newTestStore(t)
	c := NewCollector(store, &recovery.Report{}, repo, SweepOptions{Now: time.Now, SettledWorktreeAge: 24 * time.Hour})
	targets, err := c.Targets(context.Background())
	if err != nil {
		t.Fatalf("Targets: %v", err)
	}
	if len(targets) != 1 || targets[0].Kind != KindProposalArtifact {
		t.Fatalf("targets = %#v, want the both-marker artifact selected without force", targets)
	}
	res := c.Execute(context.Background(), targets)
	if res.DeletedArtifacts != 1 || len(res.Failed) != 0 {
		t.Fatalf("execute = %+v, want one clean artifact deletion", res)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("both-marker artifact still exists after age-gated reclaim: %v", err)
	}
}
