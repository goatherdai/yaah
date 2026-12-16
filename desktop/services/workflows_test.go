package services

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseWorkflowGraph(t *testing.T) {
	spec := `
apiVersion: yaah.workflow/v1
kind: Workflow
metadata:
  name: fix-bug
spec:
  steps:
    - id: triage
      kind: delegate
      role: analyst
    - id: implement
      kind: delegate
      role: developer
      needs: [triage]
    - id: repair
      kind: loop
      needs: [implement]
      body:
        - id: fix
          kind: delegate
          role: developer
        - id: check
          kind: delegate
          role: tester
          needs: [fix]
`
	graph, err := ParseWorkflowGraph([]byte(spec), "fallback.yaml")
	if err != nil {
		t.Fatalf("ParseWorkflowGraph: %v", err)
	}
	if graph.Name != "fix-bug" {
		t.Fatalf("name = %q", graph.Name)
	}
	ids := make([]string, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		ids = append(ids, node.ID)
	}
	wantIDs := []string{"triage", "implement", "repair", "repair/fix", "repair/check"}
	if len(ids) != len(wantIDs) {
		t.Fatalf("nodes = %v, want %v", ids, wantIDs)
	}
	for i := range wantIDs {
		if ids[i] != wantIDs[i] {
			t.Errorf("node[%d] = %q, want %q", i, ids[i], wantIDs[i])
		}
	}
	edges := map[string]bool{}
	for _, edge := range graph.Edges {
		edges[edge.From+"->"+edge.To] = true
	}
	for _, want := range []string{"triage->implement", "implement->repair", "repair->repair/fix", "repair/fix->repair/check"} {
		if !edges[want] {
			t.Errorf("missing edge %s in %v", want, edges)
		}
	}
}

func TestLoadWorkflowGraphFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wf.yaml")
	if err := os.WriteFile(path, []byte("metadata: {name: one}\nspec:\n  steps:\n    - {id: a, kind: delegate}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	graph, err := LoadWorkflowGraph(path)
	if err != nil || graph.Name != "one" || len(graph.Nodes) != 1 {
		t.Fatalf("graph = %+v, err=%v", graph, err)
	}
}
