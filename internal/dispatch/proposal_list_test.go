package dispatch

import (
	"context"
	"encoding/json"
	"testing"
)

func TestProposalToolListMultipleUnitsIsValidJSON(t *testing.T) {
	m := NewWorkUnitManager()
	for _, id := range []string{"wu:alpha", "wu:beta"} {
		reg := NewProposalRegistry()
		reg.add(&retainedProposal{id: "proposal:" + id})
		if err := m.Register(id, "scope:"+id, reg, nil); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	tool := &ProposalTool{WorkUnits: m}
	out, err := tool.Execute(context.Background(), `{"action":"list"}`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	var payload struct {
		Status string `json:"status"`
		Units  []struct {
			WorkUnit string          `json:"work_unit"`
			Envelope json.RawMessage `json:"envelope"`
		} `json:"units"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("list is not a JSON object with units: %v\n%s", err, out)
	}
	if payload.Status != "open" || len(payload.Units) != 2 {
		t.Fatalf("list = %+v, want status open and 2 units", payload)
	}
	for _, unit := range payload.Units {
		if unit.WorkUnit == "" {
			t.Error("unit envelope is missing work_unit")
		}
		var parsed map[string]any
		if err := json.Unmarshal(unit.Envelope, &parsed); err != nil {
			t.Errorf("unit envelope is not an object: %v\n%s", err, unit.Envelope)
		}
	}
}
