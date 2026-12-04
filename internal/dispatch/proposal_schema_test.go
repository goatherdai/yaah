package dispatch

// proposal_schema_test.go pins the action-description contract: every value in
// the action enum must be named in the action description, so a new verb
// (recover, and any future one) cannot ship without being explained in the
// schema the model reads. The description lives in a Go raw string, where a
// literal backtick would terminate the literal, so a verb is required as a
// delimited `verb:` token instead of a backticked one.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProposalSchema_EveryEnumActionNamedInDescription(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Enum        []string `json:"enum"`
			Description string   `json:"description"`
		} `json:"properties"`
	}
	if err := json.Unmarshal((&ProposalTool{}).Schema(), &schema); err != nil {
		t.Fatalf("proposal schema is not valid JSON: %v", err)
	}
	action, ok := schema.Properties["action"]
	if !ok {
		t.Fatal("proposal schema has no action property")
	}
	if len(action.Enum) == 0 {
		t.Fatal("proposal action enum is empty")
	}
	for _, verb := range action.Enum {
		if !strings.Contains(action.Description, verb+":") {
			t.Errorf("action %q is not named as a verb: token in action.description; document the verb or drop it", verb)
		}
	}
}
