package tools

import "github.com/goatherdai/yaah/internal/toolcontract"

// capability.go re-exports the capability vocabulary that lives in the neutral
// package internal/toolcontract. The policy table is the single source of
// truth for what each built-in tool does and how it reaches the approval gate;
// the name-keyed sets elsewhere (permissions' mutating-file set, the agent's
// inspection set and alwaysDangerous, and LeafToolUsesHostNetwork) are derived
// from it. capability_test.go enforces completeness and consistency.

// Effect is what a tool does. It is an alias for toolcontract.Effect.
type Effect = toolcontract.Effect

// DangerPolicy is how a tool call reaches the approval gate. It is an alias
// for toolcontract.DangerPolicy.
type DangerPolicy = toolcontract.DangerPolicy

// Policy is one tool's declared capability and danger policy. It is an alias
// for toolcontract.Policy.
type Policy = toolcontract.Policy

// Effect constants re-exported from toolcontract.
const (
	EffectRead    = toolcontract.EffectRead
	EffectMutate  = toolcontract.EffectMutate
	EffectExec    = toolcontract.EffectExec
	EffectNetwork = toolcontract.EffectNetwork
)

// DangerPolicy constants re-exported from toolcontract.
const (
	DangerPolicyNone       = toolcontract.DangerPolicyNone
	DangerPolicyClassifier = toolcontract.DangerPolicyClassifier
	DangerPolicyAlways     = toolcontract.DangerPolicyAlways
	DangerPolicySafe       = toolcontract.DangerPolicySafe
)

// PolicyFor returns the declared policy for a tool.
func PolicyFor(name string) (Policy, bool) { return toolcontract.PolicyFor(name) }

// Policies returns a copy of the policy table.
func Policies() map[string]Policy { return toolcontract.Policies() }

// InspectionPolicyNames returns the tools the table marks as part of the
// read-only inspection surface.
func InspectionPolicyNames() []string { return toolcontract.InspectionPolicyNames() }
