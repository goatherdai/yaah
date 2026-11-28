package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestCreateWorkUnitRootScope pins the M2 contract: a work unit owns a root
// scope distinct from the session's and from every other work unit's, with
// its own git baseline; calling it again for the same owner reattaches
// instead of colliding.
func TestCreateWorkUnitRootScope(t *testing.T) {
	mgr, _ := newScopeManagerForTest(t)
	repoA := newRunnerTestGitRepo(t)
	repoB := newRunnerTestGitRepo(t)
	// Capture includes untracked, non-ignored files; give each work unit a
	// distinct tree so the baseline digests cannot coincide.
	if err := os.WriteFile(filepath.Join(repoA, "unit.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(alpha): %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoB, "unit.txt"), []byte("beta\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(beta): %v", err)
	}

	alpha, err := CreateWorkUnitRootScope(mgr, "wu:alpha", repoA)
	if err != nil {
		t.Fatalf("CreateWorkUnitRootScope(alpha): %v", err)
	}
	beta, err := CreateWorkUnitRootScope(mgr, "wu:beta", repoB)
	if err != nil {
		t.Fatalf("CreateWorkUnitRootScope(beta): %v", err)
	}
	if alpha.ID() == beta.ID() || alpha.ID() != "scope:wu:alpha" || beta.ID() != "scope:wu:beta" {
		t.Errorf("work unit scope IDs = %q, %q; want scope:wu:alpha / scope:wu:beta", alpha.ID(), beta.ID())
	}
	if got, ok := mgr.Get("scope:wu:alpha"); !ok || got != alpha {
		t.Errorf("alpha not addressable by its work-unit scope ID")
	}
	if alpha.Sandbox() == nil || alpha.Sandbox().Backend() != "git" {
		t.Errorf("alpha sandbox = %#v, want in-place git", alpha.Sandbox())
	}
	if beta.Sandbox() == nil || beta.Sandbox().Backend() != "git" {
		t.Errorf("beta sandbox = %#v, want in-place git", beta.Sandbox())
	}

	stateA, err := alpha.Sandbox().Capture(context.Background())
	if err != nil {
		t.Fatalf("Capture(alpha): %v", err)
	}
	stateB, err := beta.Sandbox().Capture(context.Background())
	if err != nil {
		t.Fatalf("Capture(beta): %v", err)
	}
	digestA, err := stateA.Digest()
	if err != nil {
		t.Fatalf("Digest(alpha): %v", err)
	}
	digestB, err := stateB.Digest()
	if err != nil {
		t.Fatalf("Digest(beta): %v", err)
	}
	if digestA == digestB {
		t.Error("two work units over different repos must have distinct baselines")
	}

	// Resume reattach: the same owner returns the same scope, not an error.
	reattached, err := CreateWorkUnitRootScope(mgr, "wu:alpha", repoA)
	if err != nil {
		t.Fatalf("reattach: %v", err)
	}
	if reattached != alpha {
		t.Errorf("reattach returned %p, want %p", reattached, alpha)
	}
}

func TestCreateWorkUnitRootScopeRejectsSessionOwner(t *testing.T) {
	mgr, _ := newScopeManagerForTest(t)
	if _, err := CreateWorkUnitRootScope(mgr, "sess-1", newRunnerTestGitRepo(t)); err == nil {
		t.Error("a session ID must not be accepted as a work-unit owner")
	}
}
