package dispatch

import "testing"

func TestProposalBelongsToUnit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		meta   retainedProposalMeta
		unitID string
		want   bool
	}{
		{"no unit filter", retainedProposalMeta{}, "", true},
		{"matching work unit", retainedProposalMeta{WorkUnitID: "wu:alpha"}, "wu:alpha", true},
		{"other work unit", retainedProposalMeta{WorkUnitID: "wu:beta"}, "wu:alpha", false},
		{"legacy seal in this root", retainedProposalMeta{ParentScopeID: "scope:wu:alpha"}, "wu:alpha", true},
		{"legacy seal in other root", retainedProposalMeta{ParentScopeID: "scope:wu:beta"}, "wu:alpha", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := proposalBelongsToUnit(tc.meta, "scope:wu:alpha", tc.unitID); got != tc.want {
				t.Errorf("proposalBelongsToUnit = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestProposalToolSelectProposalUnit(t *testing.T) {
	m := NewWorkUnitManager()
	alpha := NewProposalRegistry()
	alpha.add(&retainedProposal{id: "proposal:alpha"})
	beta := NewProposalRegistry()
	beta.add(&retainedProposal{id: "proposal:beta"})
	if err := m.Register("wu:alpha", "scope:wu:alpha", alpha, &RetainedRuntime{RepoPath: "/w/a"}); err != nil {
		t.Fatalf("Register alpha: %v", err)
	}
	if err := m.Register("wu:beta", "scope:wu:beta", beta, &RetainedRuntime{RepoPath: "/w/b"}); err != nil {
		t.Fatalf("Register beta: %v", err)
	}
	tool := &ProposalTool{WorkUnits: m}
	for _, tc := range []struct{ id, unit string }{
		{"proposal:alpha", "wu:alpha"},
		{"proposal:beta", "wu:beta"},
	} {
		unit, err := tool.selectProposalUnit(tc.id)
		if err != nil || unit.UnitID != tc.unit {
			t.Fatalf("%s -> %#v, %v; want %s", tc.id, unit, err, tc.unit)
		}
	}
	if _, err := tool.selectProposalUnit("proposal:missing"); err == nil {
		t.Error("missing proposal should fail")
	}
	if unit, err := (&ProposalTool{Proposals: alpha}).selectProposalUnit("proposal:alpha"); err != nil || unit != nil {
		t.Fatalf("single-unit fallback = %#v, %v", unit, err)
	}
}
