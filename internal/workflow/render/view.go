package render

// The display-model types are the JSON shapes `yaah workflow explain --json`
// prints: the node survey, the edge list, and the fan-out survey. Their tags
// are part of the report contract (kind yaah.workflow.explain.v1), so the
// field names and omitempty rules stay exactly as the report states them.

// GraphView is the resolved graph's size: top-level steps, every node in
// document order, and the nodes the authority union left out.
type GraphView struct {
	Steps       int `json:"steps"`
	Nodes       int `json:"nodes"`
	Unreachable int `json:"unreachable_nodes"`
}

// NodeView is one node's row in the survey.
type NodeView struct {
	Path    string   `json:"path"`
	ID      string   `json:"id,omitempty"`
	Kind    string   `json:"kind"`
	Needs   []string `json:"needs,omitempty"`
	Role    string   `json:"role,omitempty"`
	Lane    string   `json:"lane,omitempty"`
	Network string   `json:"network,omitempty"`
	World   string   `json:"world,omitempty"`
	// WorldInherited and NetworkInherited are separate flags: the two columns
	// inherit independently, and one shared flag let a declared network ride
	// on an inherited world's star (and vice versa).
	WorldInherited   bool        `json:"world_inherited,omitempty"`
	NetworkInherited bool        `json:"network_inherited,omitempty"`
	Grants           []GrantView `json:"grants,omitempty"`
	Notes            []string    `json:"notes,omitempty"`
	ProducesProposal bool        `json:"produces_proposal,omitempty"`
}

// GrantView is one declared filesystem grant.
type GrantView struct {
	Path   string `json:"path"`
	Access string `json:"access"`
}

// EdgeView is one step reference drawn as a graph edge. Via is one of needs,
// body, case, default, on_pass, on_fail — the six step references the
// vocabulary has. An edge is emitted only when the reference names a step the
// graph actually carries; a dangling name is reported by WF002 or WF001, not
// drawn here.
type EdgeView struct {
	From string `json:"from"`
	To   string `json:"to"`
	Via  string `json:"via"`
}

// FanoutView is the repetition survey: the widest declared concurrency and
// every container that declares a bound.
type FanoutView struct {
	MaxItems   int              `json:"max_items"`
	MaxNodes   []string         `json:"max_nodes"`
	Containers []FanoutInstance `json:"containers"`
}

// FanoutInstance is one repetition container in the survey.
type FanoutInstance struct {
	Path string `json:"path"`
	// Kind is "fanout" or "loop": a fan-out's bound is parallel width, a
	// loop's is sequential iterations — the same survey, different units,
	// and the report must not blur them.
	Kind        string `json:"kind"`
	MaxParallel *int   `json:"max_parallel,omitempty"`
	Items       string `json:"items"`
	// Literal is the statically known item count for a fan-out, or the
	// declared max_iterations for a loop.
	Literal int  `json:"literal_items,omitempty"`
	RunTime bool `json:"run_time_list,omitempty"`
}
