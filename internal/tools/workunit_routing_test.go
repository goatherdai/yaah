package tools

import (
	"errors"
	"testing"

	"github.com/goatherdai/yaah/internal/dispatch"
)

func routingManager(t *testing.T) *dispatch.WorkUnitManager {
	t.Helper()
	m := dispatch.NewWorkUnitManager()
	for _, id := range []string{"wu:alpha", "wu:beta"} {
		if err := m.Register(id, "scope:"+id, dispatch.NewProposalRegistry(), &dispatch.RetainedRuntime{RepoPath: "/w/" + id}); err != nil {
			t.Fatalf("Register %s: %v", id, err)
		}
	}
	return m
}

func TestDelegateToolSelectWorkUnit(t *testing.T) {
	m := routingManager(t)
	tool := &DelegateTool{WorkUnits: m}

	if unit, err := tool.selectWorkUnit(""); err != nil || unit == nil || unit.UnitID != "wu:alpha" {
		t.Fatalf("default selection = %#v, %v", unit, err)
	}
	unit, err := tool.selectWorkUnit("wu:beta")
	if err != nil || unit.Retained.RepoPath != "/w/wu:beta" {
		t.Fatalf("explicit selection = %#v, %v", unit, err)
	}
	if _, err := tool.selectWorkUnit("wu:missing"); !errors.Is(err, dispatch.ErrWorkUnitNotFound) {
		t.Fatalf("unknown selection = %v, want ErrWorkUnitNotFound", err)
	}

	// No manager: single-unit behavior is unchanged.
	if unit, err := (&DelegateTool{}).selectWorkUnit("wu:beta"); err != nil || unit != nil {
		t.Fatalf("no-manager selection = %#v, %v", unit, err)
	}
}
