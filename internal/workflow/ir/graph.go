// Package ir resolves a decoded workflow spec into the immutable graph the
// validators and executor consume: defaults folded into dispatch nodes,
// fan-out/loop bodies expanded into stable node paths, templates compiled
// into segment lists, and structured selectors compiled into a small AST.
//
// Nothing here parses a template or selector string at run time: rendering
// walks pre-compiled segments against a Scope supplied by the scheduler.
// The graph is immutable once resolved; run state lives elsewhere.
package ir

import "github.com/goatherdai/yaah/internal/workflow/spec"

// Kind enumerates the resolved node kinds. The string values mirror the
// spec surface so node paths and goldens read identically.
type Kind = spec.NodeKind

// Node kinds.
const (
	KindDelegate  = spec.KindDelegate
	KindFanout    = spec.KindFanout
	KindBranch    = spec.KindBranch
	KindLoop      = spec.KindLoop
	KindGate      = spec.KindGate
	KindSettle    = spec.KindSettle
	KindSelect    = spec.KindSelect
	KindAggregate = spec.KindAggregate
	KindCall      = spec.KindCall
	KindEmit      = spec.KindEmit
	KindHuman     = spec.KindHuman
)

// Lane enumerates dispatch lanes.
type Lane = spec.Lane

// Dispatch lanes.
const (
	LaneReport   = spec.LaneReport
	LaneProposal = spec.LaneProposal
)

// NetworkMode enumerates network policies for dispatches.
type NetworkMode = spec.NetworkMode

// Network modes.
const (
	NetworkAllowAll = spec.NetworkAllowAll
	NetworkDenyAll  = spec.NetworkDenyAll
	NetworkBroker   = spec.NetworkBroker
)

// FailurePolicy is the per-node failure disposition.
type FailurePolicy = spec.FailurePolicy

// Failure policies.
const (
	OnFailureAbort    = spec.OnFailureAbort
	OnFailureContinue = spec.OnFailureContinue
	OnFailureSkip     = spec.OnFailureSkip
)

// ItemFailure is the per-fanout-item failure disposition.
type ItemFailure = spec.ItemFailure

// Item failure policies.
const (
	OnItemAbort           = spec.OnItemAbort
	OnItemContinue        = spec.OnItemContinue
	OnItemCollectFailures = spec.OnItemCollectFailures
)

// Join enumerates fan-out join semantics.
type Join = spec.Join

// Join kinds.
const (
	JoinAll    = spec.JoinAll
	JoinAny    = spec.JoinAny
	JoinQuorum = spec.JoinQuorum
)

// SettleAction enumerates the four settlement verbs.
type SettleAction = spec.SettleAction

// Settlement verbs.
const (
	SettleSelect  = spec.SettleSelect
	SettleApply   = spec.SettleApply
	SettleRelease = spec.SettleRelease
	SettleDiscard = spec.SettleDiscard
)

// ConflictPolicy decides what a settle does on a settlement conflict.
type ConflictPolicy = spec.ConflictPolicy

// Conflict policies.
const (
	OnConflictStop     = spec.OnConflictStop
	OnConflictSkip     = spec.OnConflictSkip
	OnConflictEscalate = spec.OnConflictEscalate
)

// EmptyPolicy decides what a settle does when where selects nothing.
type EmptyPolicy = spec.EmptyPolicy

// Empty policies.
const (
	OnEmptyPass = spec.OnEmptyPass
	OnEmptyFail = spec.OnEmptyFail
	OnEmptySkip = spec.OnEmptySkip
)

// SettleOrder enumerates settle processing orders.
type SettleOrder = spec.SettleOrder

// Settle orders.
const (
	OrderSmallestDiffFirst = spec.OrderSmallestDiffFirst
)

// SelectPolicy enumerates candidate-selection policies.
type SelectPolicy string

// Select policies.
const (
	SelectJudge        SelectPolicy = "judge"
	SelectFirstSuccess SelectPolicy = "first_success"
	SelectSmallestDiff SelectPolicy = "smallest_diff"
)

// SettlePolicy enumerates settlement policies: how a settle decides what it
// can land together. It is the settle's half of the one authoring `policy`
// key; SelectPolicy is the gate/select half. spec.Policy is the shared enum
// because the flat node cannot tell the two apart, and per-kind membership
// is decided here, at the conversion each kind owns.
type SettlePolicy string

// Settle policies.
const (
	SettlePathDisjoint SettlePolicy = "path_disjoint"
	SettleThreeWay     SettlePolicy = "three_way"
)

// AggregateStrategy enumerates combine strategies.
type AggregateStrategy = spec.AggregateStrategy

// Aggregate strategies.
const (
	AggregateConcat    = spec.AggregateConcat
	AggregateSummarize = spec.AggregateSummarize
	AggregateJSONMerge = spec.AggregateJSONMerge
)

// OutputType enumerates the value types a node output may declare.
type OutputType = spec.OutputType

// Output value types.
const (
	OutputReport   = spec.OutputReport
	OutputProposal = spec.OutputProposal
	OutputSettled  = spec.OutputSettled
	OutputVerdict  = spec.OutputVerdict
	OutputPlan     = spec.OutputPlan
	OutputArtifact = spec.OutputArtifact
)

// ParamType enumerates declared workflow parameter types.
type ParamType = spec.ParamType

// Parameter types.
const (
	ParamString  = spec.ParamString
	ParamInteger = spec.ParamInteger
	ParamNumber  = spec.ParamNumber
	ParamBoolean = spec.ParamBoolean
	ParamList    = spec.ParamList
	ParamMap     = spec.ParamMap
)

// GrantAccess enumerates grant access levels.
type GrantAccess = spec.GrantAccess

// Grant access levels.
const (
	AccessReadOnly  = spec.AccessReadOnly
	AccessReadWrite = spec.AccessReadWrite
)

// Grant scopes filesystem access for a dispatch to a world-relative path.
type Grant struct {
	Path   string      `json:"path"`
	Access GrantAccess `json:"access"`
}

// Retry bounds node retries.
type Retry struct {
	MaxAttempts    *int     `json:"max_attempts,omitempty"`
	BackoffSeconds *float64 `json:"backoff_seconds,omitempty"`
}

// OutputSpec declares a node output binding.
type OutputSpec struct {
	Name   string     `json:"name"`
	Type   OutputType `json:"type,omitempty"`
	Schema string     `json:"schema,omitempty"`
}

// Param is a resolved workflow parameter declaration.
type Param struct {
	Name       string    `json:"name"`
	Type       ParamType `json:"type"`
	Required   bool      `json:"required,omitempty"`
	HasDefault bool      `json:"has_default,omitempty"`
	Default    any       `json:"default,omitempty"`
}

// Budgets bound the cost of a workflow run.
type Budgets struct {
	MaxDispatches           *int `json:"max_dispatches,omitempty"`
	MaxWallClockSeconds     *int `json:"max_wall_clock_seconds,omitempty"`
	MaxTokens               *int `json:"max_tokens,omitempty"`
	MaxConcurrentDispatches *int `json:"max_concurrent_dispatches,omitempty"`
}

// Graph is the resolved, immutable workflow. Steps are top-level nodes in
// spec order; body nodes hang off their containers with stable paths
// ("steps.build.body[0]"). Build only via Resolve.
type Graph struct {
	Name    string           `json:"name"`
	Params  map[string]Param `json:"params,omitempty"`
	Budgets *Budgets         `json:"budgets,omitempty"`
	// OnAbort is the document-level abort-time disposition (yaah-0u0v.24).
	// An empty OnAbort means the policy is undeclared, which the executor
	// treats as halt; validation (WF025) demands a declaration wherever a
	// run can end with proposals open, so the graph carries what the
	// document said rather than a defaulted rewrite of it.
	OnAbort OnAbort `json:"on_abort,omitempty"`
	Steps   []*Node `json:"steps"`
}

// OnAbort is the resolved abort-time disposition: what a run that ends
// without succeeding does with the proposals it has not disposed of.
type OnAbort = spec.OnAbortPolicy

// Abort-time dispositions, in the spec's declaration order.
const (
	// AbortHalt leaves the open proposals open and reports them.
	AbortHalt = spec.OnAbortHalt
	// AbortReleaseAll releases every open proposal through the settlement
	// door.
	AbortReleaseAll = spec.OnAbortReleaseAll
	// AbortDiscardAll discards every open proposal through the settlement
	// door.
	AbortDiscardAll = spec.OnAbortDiscardAll
)

// Node is one resolved workflow node. Payload fields belong to their kind;
// unset fields stay zero. Path is the stable node path, ID the step id
// (empty for unnamed single-node bodies).
type Node struct {
	Path string `json:"path"`
	ID   string `json:"id,omitempty"`
	Kind Kind   `json:"kind"`

	Needs          []string      `json:"needs,omitempty"`
	When           *Selector     `json:"when,omitempty"`
	Retry          *Retry        `json:"retry,omitempty"`
	TimeoutSeconds *int          `json:"timeout_seconds,omitempty"`
	OnFailure      FailurePolicy `json:"on_failure,omitempty"`
	Output         *OutputSpec   `json:"output,omitempty"`

	// delegate.
	Role     string    `json:"role,omitempty"`
	Prompt   *Template `json:"prompt,omitempty"`
	Lane     Lane      `json:"lane,omitempty"`
	SeedFrom *Template `json:"seed_from,omitempty"`
	// IncludeDiff is the compiled template naming the sealed proposal whose
	// diff the door appends to this dispatch's prompt (yaah-rkmw).
	IncludeDiff  *Template   `json:"include_diff,omitempty"`
	ContinueFrom *Template   `json:"continue_from,omitempty"`
	ForkFrom     *Template   `json:"fork_from,omitempty"`
	Provider     string      `json:"provider,omitempty"`
	Model        string      `json:"model,omitempty"`
	MaxTurns     *int        `json:"max_turns,omitempty"`
	Grants       []Grant     `json:"grants,omitempty"`
	Network      NetworkMode `json:"network,omitempty"`
	World        string      `json:"world,omitempty"`

	// fanout.
	Over          *Over       `json:"over,omitempty"`
	As            string      `json:"as,omitempty"`
	MaxParallel   *int        `json:"max_parallel,omitempty"`
	Body          []*Node     `json:"body,omitempty"`
	Collect       string      `json:"collect,omitempty"`
	Join          Join        `json:"join,omitempty"`
	Quorum        *int        `json:"quorum,omitempty"`
	OnItemFailure ItemFailure `json:"on_item_failure,omitempty"`

	// branch.
	On      *Selector `json:"on,omitempty"`
	Cases   []Case    `json:"cases,omitempty"`
	Default string    `json:"default,omitempty"`

	// loop.
	Until         *Selector `json:"until,omitempty"`
	MaxIterations *int      `json:"max_iterations,omitempty"`

	// gate and select.
	Assert     *Assert      `json:"assert,omitempty"`
	Candidates *Selector    `json:"candidates,omitempty"`
	Judge      *Judge       `json:"judge,omitempty"`
	OnPass     string       `json:"on_pass,omitempty"`
	OnFail     string       `json:"on_fail,omitempty"`
	Policy     SelectPolicy `json:"policy,omitempty"`

	// settle.
	Proposals  *Selector      `json:"proposals,omitempty"`
	Where      *Selector      `json:"where,omitempty"`
	Action     SettleAction   `json:"action,omitempty"`
	Order      SettleOrder    `json:"order,omitempty"`
	OnConflict ConflictPolicy `json:"on_conflict,omitempty"`
	OnEmpty    EmptyPolicy    `json:"on_empty,omitempty"`
	// SettlePolicy is what a settle writes from the authoring `policy` key.
	// The graph key is settle_policy, not policy: ir.Node is one flat struct
	// and the select field above already owns `policy`, and encoding/json
	// silently drops every field sharing a tag at the same depth. Each kind
	// populates its own half of the one document key, so the resolved graph
	// can still be read kind by kind.
	SettlePolicy SettlePolicy `json:"settle_policy,omitempty"`

	// aggregate.
	Inputs   []*Selector       `json:"inputs,omitempty"`
	Strategy AggregateStrategy `json:"strategy,omitempty"`

	// call.
	Workflow   string                `json:"workflow,omitempty"`
	CallParams map[string]ParamValue `json:"call_params,omitempty"`
	MaxDepth   *int                  `json:"max_depth,omitempty"`

	// emit.
	Value        *Template `json:"value,omitempty"`
	ArtifactPath string    `json:"artifact_path,omitempty"`

	// human shares the delegate Prompt field (a template).
	OnTimeout FailurePolicy `json:"on_timeout,omitempty"`
}

// Over is a resolved fan-out source: literal values or a compiled selector.
type Over struct {
	Literals []any     `json:"literals,omitempty"`
	Selector *Selector `json:"selector,omitempty"`
}

// Case is one literal match arm of a branch node.
type Case struct {
	Value any    `json:"value"`
	Then  string `json:"then"`
}

// Assert is a named deterministic check with fixed arguments.
type Assert struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}

// Judge is a verdict-producing delegate sub-payload.
type Judge struct {
	Role   string    `json:"role"`
	Prompt *Template `json:"prompt"`
}

// ParamValue is one resolved call parameter: a constant or a compiled
// template.
type ParamValue struct {
	Const    any       `json:"const,omitempty"`
	Template *Template `json:"template,omitempty"`
}
