package runner

import (
	"strings"
	"testing"
)

func TestCreateWorkUnitRootScopeReattachesOnlyMatchingRepo(t *testing.T) {
	mgr, _ := newScopeManagerForTest(t)
	repoA := newRunnerTestGitRepo(t)
	repoB := newRunnerTestGitRepo(t)
	if _, err := CreateWorkUnitRootScope(mgr, "wu:alpha", repoA); err != nil {
		t.Fatalf("first CreateWorkUnitRootScope: %v", err)
	}
	_, err := CreateWorkUnitRootScope(mgr, "wu:alpha", repoB)
	if err == nil || !strings.Contains(err.Error(), "different repository") {
		t.Fatalf("reattach with a different repo = %v, want mismatch error", err)
	}
}
