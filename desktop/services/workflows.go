package services

import (
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type WorkflowGraphNode struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Role  string `json:"role,omitempty"`
	Depth int    `json:"depth"`
}

type WorkflowGraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type WorkflowGraph struct {
	Name  string              `json:"name"`
	Nodes []WorkflowGraphNode `json:"nodes"`
	Edges []WorkflowGraphEdge `json:"edges"`
}

type rawWorkflowStep struct {
	ID    string            `yaml:"id"`
	Kind  string            `yaml:"kind"`
	Role  string            `yaml:"role"`
	Needs []string          `yaml:"needs"`
	Body  []rawWorkflowStep `yaml:"body"`
}

type rawWorkflowDoc struct {
	Metadata struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Steps []rawWorkflowStep `yaml:"steps"`
	} `yaml:"spec"`
}

// LoadWorkflowGraph parses a workflow spec (YAML or JSON) into a flattened
// node/edge graph for display. Nested loop/branch bodies are prefixed with
// their parent id (e.g. "repair/fix").
func LoadWorkflowGraph(path string) (WorkflowGraph, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return WorkflowGraph{}, err
	}
	return ParseWorkflowGraph(data, filepath.Base(path))
}

func ParseWorkflowGraph(data []byte, fallbackName string) (WorkflowGraph, error) {
	var doc rawWorkflowDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return WorkflowGraph{}, err
	}
	graph := WorkflowGraph{
		Name:  doc.Metadata.Name,
		Nodes: []WorkflowGraphNode{},
		Edges: []WorkflowGraphEdge{},
	}
	if graph.Name == "" {
		graph.Name = fallbackName
	}
	type pendingEdge struct {
		prefix string
		to     string
		raw    string
	}
	var pending []pendingEdge
	var collect func(steps []rawWorkflowStep, prefix, parent string, depth int)
	collect = func(steps []rawWorkflowStep, prefix, parent string, depth int) {
		for _, step := range steps {
			if step.ID == "" {
				continue
			}
			full := step.ID
			if prefix != "" {
				full = prefix + "/" + step.ID
			}
			graph.Nodes = append(graph.Nodes, WorkflowGraphNode{
				ID:    full,
				Kind:  step.Kind,
				Role:  step.Role,
				Depth: depth,
			})
			needs := step.Needs
			if len(needs) == 0 && parent != "" {
				needs = []string{parent}
			}
			for _, need := range needs {
				pending = append(pending, pendingEdge{prefix: prefix, to: full, raw: need})
			}
			collect(step.Body, full, full, depth+1)
		}
	}
	collect(doc.Spec.Steps, "", "", 0)

	exists := make(map[string]bool, len(graph.Nodes))
	for _, node := range graph.Nodes {
		exists[node.ID] = true
	}
	for _, edge := range pending {
		from := edge.raw
		if edge.prefix != "" && exists[edge.prefix+"/"+edge.raw] {
			from = edge.prefix + "/" + edge.raw
		}
		if exists[from] && from != edge.to {
			graph.Edges = append(graph.Edges, WorkflowGraphEdge{From: from, To: edge.to})
		}
	}
	return graph, nil
}
