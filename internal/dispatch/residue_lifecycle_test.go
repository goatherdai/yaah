package dispatch

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	goatherd "github.com/goatherdai/goatherd-runtime"
)

// yaah-8esy: settlement teardown must not report success over on-disk
// residue. When the scope that owned a worktree is gone but the worktree still
// stands, the teardown reports a stranded-worktree error naming the path so the
// caller records it and the janitor can reclaim it.

// TestTeardownReleasedProposalStrandedWorktree pins finding 1: a gone
// parent/child scope plus a worktree still on disk is an error, not a silent
// nil.
func TestTeardownReleasedProposalStrandedWorktree(t *testing.T) {
	fx, _, _ := newSessionFixtures(t)
	workdir := t.TempDir()

	p := &retainedProposal{
		mgr:      fx.mgr,
		parentID: "owner:gone",
		scopeID:  "scope:gone",
		workdir:  workdir,
	}
	err := teardownReleasedProposal(p)
	var stranded *strandedWorktreeError
	if !errors.As(err, &stranded) {
		t.Fatalf("teardownReleasedProposal = %v, want a stranded-worktree error naming %s", err, workdir)
	}
	if stranded.path != workdir {
		t.Errorf("stranded path = %q, want %q", stranded.path, workdir)
	}

	// Idempotence: a missing worktree on disk is not residue — the teardown
	// reports success (nothing was stranded).
	gone := &retainedProposal{
		mgr:      fx.mgr,
		parentID: "owner:gone",
		scopeID:  "scope:gone",
		workdir:  filepath.Join(workdir, "does-not-exist"),
	}
	if err := teardownReleasedProposal(gone); err != nil {
		t.Errorf("teardownReleasedProposal with a gone worktree = %v, want nil", err)
	}

	// A nil manager is the container lane — nothing to tear down.
	if err := teardownReleasedProposal(&retainedProposal{workdir: workdir}); err != nil {
		t.Errorf("teardownReleasedProposal with no manager = %v, want nil", err)
	}
}

// TestClearFailedSealArtifactStrandedWorktree pins finding 3: a failed-seal
// discard whose owning scope is gone, but whose worktree still stands, records
// a stranded-path error and PRESERVES the handle instead of silently skipping
// teardown and consuming it.
func TestClearFailedSealArtifactStrandedWorktree(t *testing.T) {
	fx, _, _ := newSessionFixtures(t)
	workdir := t.TempDir()
	h := &goatherd.FailedSeal{ID: "art:stranded:1", ArtifactID: "art:stranded:1", ScopeID: "scope:gone:1"}

	reg := NewProposalRegistry()
	p := &retainedProposal{
		id:         h.ArtifactID,
		scopeID:    h.ScopeID,
		parentID:   "owner:gone",
		workdir:    workdir,
		mgr:        fx.mgr,
		failedSeal: h,
	}
	reg.add(p)

	err := clearFailedSealArtifact(context.Background(), fx.mgr, reg, p)
	var stranded *strandedWorktreeError
	if !errors.As(err, &stranded) {
		t.Fatalf("clearFailedSealArtifact = %v, want a stranded-worktree error naming %s", err, workdir)
	}
	if stranded.path != workdir {
		t.Errorf("stranded path = %q, want %q", stranded.path, workdir)
	}
	// The handle stays inspectable/retryable on a stranded teardown.
	if _, gerr := reg.get(h.ArtifactID); gerr != nil {
		t.Errorf("failed-seal handle was consumed despite stranded worktree: %v", gerr)
	}
}
