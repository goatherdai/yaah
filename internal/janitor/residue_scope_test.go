package janitor

import "testing"

// TestResidueFindingsScopedToOwner pins the session-isolation boundary of the
// model-facing `residue` action (yaah-8esy PR-B review MEDIUM): a live-scope
// finding is shown only to the trace owner it belongs to, so a model in one
// session cannot read another LIVE session's worktree path, scope id or
// proposal id. Deleted-session residue and repo-level proposal-artifact
// directories carry no other live session's private state, so they survive the
// filter.
func TestResidueFindingsScopedToOwner(t *testing.T) {
	findings := []Finding{
		// Two live sessions' worktree residue, each owned by a different scope.
		{Kind: KindSettledWorktree, Path: "/repo/.yaah/goatherd-worktrees/sess-a", ScopeID: "scope:sess-a", ProposalID: "proposal:a"},
		{Kind: KindSettledWorktree, Path: "/repo/.yaah/goatherd-worktrees/sess-b", ScopeID: "scope:sess-b", ProposalID: "proposal:b"},
		// Sub-agent owner of session A (recorded in trace_owners).
		{Kind: KindStrandedSettled, Path: "/repo/.yaah/goatherd-worktrees/sub-a", ScopeID: "scope:sub-a"},
		// Deleted-session residue: owner gone from the trace, no live session owns it.
		{Kind: KindDeletedSessionResidue, Path: "/repo/.yaah/goatherd-worktrees/gone", ScopeID: "sub-gone"},
		// Repo-level proposal artifact dir: filesystem janitor residue.
		{Kind: KindProposalArtifact, Path: "/repo/.yaah/proposals/proposal-x"},
		// Ownerless live finding: cannot be attributed to the caller, dropped when scoped.
		{Kind: KindAdopted, Path: "/repo/.yaah/goatherd-worktrees/adopted"},
	}

	// Session A sees itself and its sub-agent, plus the shared classes.
	ownersA := map[string]bool{"sess-a": true, "sub-a": true}
	got := filterFindingsToOwners(findings, ownersA)
	seen := map[string]bool{}
	for _, f := range got {
		seen[f.Path] = true
	}
	if !seen["/repo/.yaah/goatherd-worktrees/sess-a"] {
		t.Error("session A did not see its OWN worktree residue")
	}
	if !seen["/repo/.yaah/goatherd-worktrees/sub-a"] {
		t.Error("session A did not see its sub-agent's worktree residue")
	}
	if seen["/repo/.yaah/goatherd-worktrees/sess-b"] {
		t.Error("session A saw ANOTHER live session's worktree residue — cross-session leak")
	}
	if !seen["/repo/.yaah/goatherd-worktrees/gone"] {
		t.Error("deleted-session residue (owned by no live session) was hidden from the caller")
	}
	if !seen["/repo/.yaah/proposals/proposal-x"] {
		t.Error("repo-level proposal-artifact residue was hidden from the caller")
	}
	if seen["/repo/.yaah/goatherd-worktrees/adopted"] {
		t.Error("an ownerless live finding was shown despite being unattributable to the caller")
	}

	// Session B's view is the mirror: it sees B, not A.
	ownersB := map[string]bool{"sess-b": true}
	gotB := filterFindingsToOwners(findings, ownersB)
	for _, f := range gotB {
		if f.Path == "/repo/.yaah/goatherd-worktrees/sess-a" {
			t.Error("session B saw session A's worktree residue — cross-session leak")
		}
	}

	// An empty-but-non-nil owner set (no resolvable session identity) still
	// keeps only the shared classes — never another session's private residue.
	gotEmpty := filterFindingsToOwners(findings, map[string]bool{})
	for _, f := range gotEmpty {
		switch f.Kind {
		case KindDeletedSessionResidue, KindProposalArtifact:
		default:
			t.Errorf("empty owner set leaked a live finding: %s %s", f.Kind, f.Path)
		}
	}
}
