package toolcontract

// capability.go declares, for every built-in and cmd-level tool, what it does
// to the world and how it reaches the approval gate. It is the single place a
// reviewer can answer "can this tool mutate/execute/network, and is that
// gated?" — and capability_test.go fails when a tool is added without an
// entry, when a mutating or executing tool has no danger policy, or when a
// policy claims a classifier the tool does not implement.
//
// The name-keyed policy sets elsewhere (permissions.MutatingFileTools,
// agent's inspection set and alwaysDangerous, tools.LeafToolUsesHostNetwork)
// are derived from this table rather than maintained beside it, so a new tool
// declares its capabilities once here.

// Effect is what a tool does. Read is the zero bit: a tool that only inspects
// the world declares no mutate/exec/network effect.
type Effect uint8

const (
	// EffectRead inspects files, memory, or process state.
	EffectRead Effect = 1 << iota
	// EffectMutate changes the workspace, harness configuration, or durable
	// session state (memory, todo, proposals).
	EffectMutate
	// EffectExec runs a process or spawns dispatch work.
	EffectExec
	// EffectNetwork reaches the network.
	EffectNetwork
)

// DangerPolicy is how a tool call reaches the approval gate.
type DangerPolicy uint8

const (
	// DangerPolicyNone is the zero value: nothing to gate.
	DangerPolicyNone DangerPolicy = iota
	// DangerPolicyClassifier means the tool implements tools.DangerPolicyClassifier and
	// decides per call (action- or argument-aware).
	DangerPolicyClassifier
	// DangerPolicyAlways means the call is gated even when the tool is absent from
	// the platform's registry (the shell tools exist on every platform in the
	// approval resolver's eyes).
	DangerPolicyAlways
	// DangerPolicySafe means a mutating/executing tool is deliberately ungated.
	// Reason must explain why.
	DangerPolicySafe
)

// Policy is one tool's declared capability and danger policy.
type Policy struct {
	Effects Effect
	Danger  DangerPolicy
	// Inspect marks a tool that is part of the read-only (plan-mode)
	// inspection surface. It is separate from Effects because git and plan
	// both inspect and mutate, and plan mode admits them for their
	// inspection/artifact actions.
	Inspect bool
	// Reason is required for DangerPolicySafe: the deliberate exception.
	Reason string
	// ExecutesCommands marks a tool that runs a caller-supplied shell line
	// through the shared command gate. Such a tool must implement
	// CommandAssessor; EffectExec alone also covers indirect executors such
	// as go test and git, which have their own argument-specific gates.
	ExecutesCommands bool
	// MutatesFiles marks a tool whose calls mutate the file tree: the
	// write/edit family, the move/copy family, and the bulk/patch/replace
	// forms. It is the set the delegate-inheritance ceiling (parity W5.7)
	// propagates: a deny rule on one of these binds every sub-agent dispatch.
	MutatesFiles bool
	// HostNetwork marks a built-in leaf tool whose PURPOSE is an outbound
	// network request made from THIS process, where a dispatch's egress
	// filter cannot govern it: the http client and webfetch run in yaah's
	// own goroutine rather than a sandboxed child, so a restrictive egress
	// posture omits them instead of pretending otherwise. It is not set for
	// a read-only tool that merely calls an embedder on the side
	// (memory_search and memory_search_sessions carry EffectNetwork only).
	HostNetwork bool
}

var toolPolicies = map[string]Policy{
	// Filesystem reads.
	"read":       {Effects: EffectRead, Inspect: true},
	"ls":         {Effects: EffectRead, Inspect: true},
	"file_info":  {Effects: EffectRead, Inspect: true},
	"tail":       {Effects: EffectRead, Danger: DangerPolicyClassifier},
	"checksum":   {Effects: EffectRead, Danger: DangerPolicyClassifier},
	"grep":       {Effects: EffectRead, Inspect: true},
	"glob":       {Effects: EffectRead, Inspect: true},
	"find":       {Effects: EffectRead, Danger: DangerPolicyClassifier},
	"json_query": {Effects: EffectRead, Danger: DangerPolicyClassifier},
	"calculate":  {Effects: EffectRead, Inspect: true},
	"go_outline": {Effects: EffectRead, Inspect: true},
	"diff":       {Effects: EffectRead, Inspect: true},
	"question":   {Effects: EffectRead, Inspect: true},

	// Filesystem and workspace mutation.
	"write":       {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"append":      {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"edit":        {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"patch":       {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"delete":      {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"mkdir":       {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"rmdir":       {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"move":        {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"move_tree":   {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"copy":        {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"copy_tree":   {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"replace":     {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"bulk_files":  {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"apply_out":   {Effects: EffectMutate, Danger: DangerPolicyClassifier, MutatesFiles: true},
	"go_refactor": {Effects: EffectRead | EffectMutate | EffectExec, Danger: DangerPolicyClassifier},

	// Harness configuration and plans.
	"role":  {Effects: EffectRead | EffectMutate, Danger: DangerPolicyClassifier},
	"skill": {Effects: EffectRead | EffectMutate, Danger: DangerPolicyClassifier},
	"plan":  {Effects: EffectMutate, Danger: DangerPolicyClassifier, Inspect: true},

	// Durable session state: deliberately ungated, but not silent.
	"memory_add":     {Effects: EffectMutate, Danger: DangerPolicySafe, Reason: "writes the session's memory database, not the workspace"},
	"memory_update":  {Effects: EffectMutate, Danger: DangerPolicySafe, Reason: "writes the session's memory database, not the workspace"},
	"memory_delete":  {Effects: EffectMutate, Danger: DangerPolicySafe, Reason: "writes the session's memory database, not the workspace"},
	"memory_promote": {Effects: EffectMutate, Danger: DangerPolicySafe, Reason: "writes the session's memory database, not the workspace"},
	"todowrite":      {Effects: EffectMutate, Danger: DangerPolicySafe, Reason: "session todo list and UI state only"},
	"subagent_jobs":  {Effects: EffectRead | EffectMutate, Danger: DangerPolicySafe, Reason: "control plane for dispatches already approved through delegate"},
	"scope_ops":      {Effects: EffectExec, Danger: DangerPolicySafe, Reason: "control plane for runs and scopes; halts/injections are explicit and traced"},
	"supervise":      {Effects: EffectExec, Danger: DangerPolicySafe, Reason: "control plane for one dispatch batch: every intervention reaches a run approved through delegate and is recorded as a decision with its outcome"},

	// Process execution.
	"bash":               {Effects: EffectExec, Danger: DangerPolicyAlways, ExecutesCommands: true},
	"powershell":         {Effects: EffectExec, Danger: DangerPolicyAlways},
	"background_process": {Effects: EffectExec, Danger: DangerPolicyClassifier, ExecutesCommands: true},
	"go_test":            {Effects: EffectRead | EffectExec, Danger: DangerPolicySafe, Reason: "runs the project's tests (an expected development action); writes only the Go build cache"},
	"staticcheck":        {Effects: EffectRead | EffectExec, Danger: DangerPolicyClassifier, Inspect: true},
	"go_mod":             {Effects: EffectRead | EffectMutate | EffectExec, Danger: DangerPolicyClassifier},
	"bisect":             {Effects: EffectRead | EffectMutate | EffectExec, Danger: DangerPolicyClassifier},
	"git":                {Effects: EffectRead | EffectMutate | EffectExec, Danger: DangerPolicyClassifier, Inspect: true},
	"delegate":           {Effects: EffectExec, Danger: DangerPolicySafe, Reason: "spawns a role-scoped sub-agent under its own approval and ruleset"},
	"review_panel":       {Effects: EffectExec, Danger: DangerPolicySafe, Reason: "fans out the built-in review roles over a sealed diff and returns one folded verdict"},

	// Network.
	"http":                   {Effects: EffectNetwork, Danger: DangerPolicyClassifier, HostNetwork: true},
	"webfetch":               {Effects: EffectNetwork, Danger: DangerPolicySafe, HostNetwork: true, Reason: "network read; SSRF guard applies and the result is text, with no local mutation or execution"},
	"memory_search":          {Effects: EffectRead | EffectNetwork, Danger: DangerPolicySafe, Reason: "read-only memory query; an embedding call reaches the configured embedder, nothing is written"},
	"memory_search_sessions": {Effects: EffectRead | EffectNetwork, Danger: DangerPolicySafe, Reason: "read-only session search; an embedding call reaches the configured embedder, nothing is written"},

	// Read-only metadata and waiting.
	"list_subagents": {Effects: EffectRead},
	"mcp":            {Effects: EffectRead},
	"toolbelt":       {Effects: EffectRead, Danger: DangerPolicySafe, Reason: "registration only: a mount adds schemas, never permission; every mounted call passes its own per-call gates"},
	"wait_for":       {Effects: EffectRead | EffectExec | EffectNetwork, Danger: DangerPolicyClassifier, ExecutesCommands: true},
	"watch":          {Effects: EffectRead | EffectExec | EffectNetwork, Danger: DangerPolicyClassifier, ExecutesCommands: true},

	// The coop relay (yaah-cny5): peer-to-peer notes inside one run, over a
	// host-owned in-process bus. No file, no process, no network, and the
	// orchestrator's registry never holds it — a role opts in and the runner
	// registers it only on the coop arm.
	"relay": {Effects: EffectRead | EffectMutate, Danger: DangerPolicySafe, Reason: "relayed notes stay inside this run's in-process bus; send mutates the session transcript, not files, processes, or the network"},

	// Retained proposals: settle/continue/fork mutate, list/show read.
	"proposal": {Effects: EffectRead | EffectMutate, Danger: DangerPolicyClassifier},

	// The workflow pair is registered by cmd/yaah rather than internal/tools
	// (the workflow host imports internal/tools, so a tool there would close
	// an import cycle), but its names still need rows here: danger
	// classification fails closed on any name the table does not declare.
	// workflow_list only reads the search directories; workflow_run executes
	// a validated document, which dispatches steps and writes run artifacts.
	"workflow_list": {Effects: EffectRead, Danger: DangerPolicyNone},
	"workflow_run":  {Effects: EffectRead | EffectMutate | EffectExec, Danger: DangerPolicySafe, Reason: "runs a validated workflow document the operator explicitly requested; each step is a role-scoped dispatch under its own approval, ruleset, and sandbox, and a document that fails validation dispatches nothing"},
}

// PolicyFor returns the declared policy for a tool.
func PolicyFor(name string) (Policy, bool) {
	p, ok := toolPolicies[name]
	return p, ok
}

// Policies returns a copy of the policy table.
func Policies() map[string]Policy {
	out := make(map[string]Policy, len(toolPolicies))
	for name, p := range toolPolicies {
		out[name] = p
	}
	return out
}

// InspectionPolicyNames returns the tools the table marks as part of the
// read-only inspection surface, sorted by the caller if needed.
func InspectionPolicyNames() []string {
	var names []string
	for name, p := range toolPolicies {
		if p.Inspect {
			names = append(names, name)
		}
	}
	return names
}
