package dispatch

import (
	"errors"
	"testing"
)

func TestWorkUnitManager(t *testing.T) {
	m := NewWorkUnitManager()
	if got := m.DefaultID(); got != "" {
		t.Fatalf("empty manager default = %q", got)
	}
	if _, err := m.Lookup(""); err == nil {
		t.Error("Lookup with no units should fail")
	}

	first := NewProposalRegistry()
	first.add(&retainedProposal{id: "proposal:first"})
	second := NewProposalRegistry()
	second.add(&retainedProposal{id: "proposal:second"})

	if err := m.Register("wu:alpha", "scope:wu:alpha", first, nil); err != nil {
		t.Fatalf("Register alpha: %v", err)
	}
	if err := m.Register("wu:beta", "scope:wu:beta", second, nil); err != nil {
		t.Fatalf("Register beta: %v", err)
	}
	if got := m.DefaultID(); got != "wu:alpha" {
		t.Errorf("default = %q, want wu:alpha", got)
	}
	got, err := m.Lookup("")
	if err != nil || got.UnitID != "wu:alpha" {
		t.Fatalf("default lookup = %#v, %v", got, err)
	}
	got, err = m.Lookup("wu:beta")
	if err != nil || got.RootScopeID != "scope:wu:beta" {
		t.Fatalf("explicit lookup = %#v, %v", got, err)
	}
	if _, err := m.Lookup("wu:missing"); !errors.Is(err, ErrWorkUnitNotFound) {
		t.Errorf("unknown lookup = %v, want ErrWorkUnitNotFound", err)
	}
	if err := m.SetDefault("wu:beta"); err != nil {
		t.Fatalf("SetDefault: %v", err)
	}
	if got, err := m.Lookup(""); err != nil || got.UnitID != "wu:beta" {
		t.Fatalf("new default lookup = %#v, %v", got, err)
	}

	if unit, err := m.FindProposal("proposal:first"); err != nil || unit.UnitID != "wu:alpha" {
		t.Errorf("FindProposal(first) = %#v, %v", unit, err)
	}
	if unit, err := m.FindProposal("proposal:second"); err != nil || unit.UnitID != "wu:beta" {
		t.Errorf("FindProposal(second) = %#v, %v", unit, err)
	}
	if _, err := m.FindProposal("proposal:missing"); err == nil {
		t.Error("missing proposal should fail")
	}

	if err := m.Register("wu:alpha", "scope:other", NewProposalRegistry(), nil); err == nil {
		t.Error("duplicate registration should fail")
	}
	if err := m.Register("bad", "scope:bad", NewProposalRegistry(), nil); err == nil {
		t.Error("non-wu ID should fail")
	}
	if err := m.Register("wu:no-root", "", NewProposalRegistry(), nil); err == nil {
		t.Error("missing root scope should fail")
	}
	if err := m.Register("wu:no-registry", "scope:x", nil, nil); err == nil {
		t.Error("missing registry should fail")
	}

	rt := &RetainedRuntime{RepoPath: "/w"}
	if err := m.SetRuntime("wu:alpha", rt); err != nil {
		t.Fatalf("SetRuntime: %v", err)
	}
	unit, err := m.Lookup("wu:alpha")
	if err != nil || unit.Retained != rt {
		t.Fatalf("SetRuntime did not attach runtime: %#v, %v", unit, err)
	}
	list := m.List()
	if len(list) != 2 || list[0].UnitID != "wu:alpha" || list[1].UnitID != "wu:beta" {
		t.Errorf("List = %#v", list)
	}
	wantIDs := []string{"wu:alpha", "wu:beta"}
	ids := m.SortedIDs()
	if len(ids) != len(wantIDs) || ids[0] != wantIDs[0] || ids[1] != wantIDs[1] {
		t.Errorf("SortedIDs = %v, want %v", ids, wantIDs)
	}
}
