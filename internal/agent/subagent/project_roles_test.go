package subagent

import (
	"path/filepath"
	"slices"
	"testing"
)

// TestProjectRoleLaneInvariants pins the repo's own role files against
// the lane-routing contract (yaah-8hc2 / yaah-i04d): a report-shaped
// role must never seal a proposal, and the tester belt must match the
// advertised bash-only shell on POSIX. The eight roles checked here are
// the project's report deliverables in .agents/roles/*.md; they are
// loaded through the same registry API startup uses
// (NewRoleRegistry + LoadDir), so a role file that loses its
// `output: report` — or a tester belt that drifts to powershell —
// fails here instead of at dispatch time.
func TestProjectRoleLaneInvariants(t *testing.T) {
	reg := NewRoleRegistry()
	if err := reg.LoadDir(filepath.Join("..", "..", "..", ".agents", "roles")); err != nil {
		t.Fatalf("LoadDir(.agents/roles): %v", err)
	}

	// The tester belt is bash-only: golang-tester names bash (its shell
	// on POSIX) and must never carry powershell.
	t.Run("golang-tester belt is bash-only", func(t *testing.T) {
		p := reg.ProfileFor(SubAgentRole("golang-tester"))
		if len(p.Tools) == 0 {
			t.Fatal("golang-tester not discovered from .agents/roles — path wrong or file unparseable")
		}
		if !slices.Contains(p.Tools, "bash") {
			t.Errorf("golang-tester tools = %v; want \"bash\" in the belt", p.Tools)
		}
		if slices.Contains(p.Tools, "powershell") {
			t.Errorf("golang-tester tools = %v; must not carry \"powershell\" (bash-only tester on POSIX)", p.Tools)
		}
	})

	// Every report-shaped role resolves off the proposal lane. The
	// registry is installed as the default so DispatchLaneFor sees the
	// project definitions (the setLaneRegistry pattern); the previous
	// value is restored on cleanup.
	prev := DefaultRegistry()
	SetDefaultRoleRegistry(reg)
	t.Cleanup(func() { SetDefaultRoleRegistry(prev) })

	for _, role := range []SubAgentRole{
		"counter",
		"security-auditor",
		"goat-joke-teller",
		"grump",
		"external",
		"checker",
		"golang-tester",
		"consolidator",
	} {
		t.Run(string(role), func(t *testing.T) {
			p := reg.ProfileFor(role)
			if p.Output != "report" {
				t.Errorf("role %q Output = %q, want \"report\"", role, p.Output)
			}
			if lane := DispatchLaneFor(role); lane == LaneRetainedProposal {
				t.Errorf("DispatchLaneFor(%q) = %q; a report-shaped role must never seal a proposal", role, lane)
			}
		})
	}
}
