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
	var envelopes []json.RawMessage
	if err := json.Unmarshal([]byte(out), &envelopes); err != nil {
		t.Fatalf("list is not a JSON array: %v\n%s", err, out)
	}
	if len(envelopes) != 2 {
		t.Fatalf("list has %d unit envelopes, want 2", len(envelopes))
	}
	for _, env := range envelopes {
		var parsed map[string]any
		if err := json.Unmarshal(env, &parsed); err != nil {
			t.Errorf("unit envelope is not an object: %v\n%s", err, env)
		}
	}
}
