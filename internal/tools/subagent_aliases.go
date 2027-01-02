// subagent_aliases.go re-exports the sub-agent I/O contract from internal/jobs
// so existing consumers keep compiling while the implementation lives in the
// jobs package.
package tools

import (
	"github.com/goatherdai/yaah/internal/jobs"
)

type (
	TaskRunner          = jobs.TaskRunner
	SubAgentParams      = jobs.SubAgentParams
	SubAgentRun         = jobs.SubAgentRun
	SubAgentResult      = jobs.SubAgentResult
	Escalation          = jobs.Escalation
	SubAgentWorld       = jobs.SubAgentWorld
	SubAgentStop        = jobs.SubAgentStop
	SubAgentDenial      = jobs.SubAgentDenial
	SubAgentConfinement = jobs.SubAgentConfinement
	// SubAgentIntervention is one supervision intervention the settling run was
	// subject to — a decision or a rules action, taken or dropped, in tick
	// order (aliased from the supervision vocabulary so the envelope and the
	// batch name one record shape; yaah-vaxv).
	SubAgentIntervention = jobs.SubAgentIntervention
)

const (
	EscalationBlocker = jobs.EscalationBlocker
)

// ErrStuckChild stays a variable alias so errors.Is identity is preserved.
var ErrStuckChild = jobs.ErrStuckChild

// ErrDispatchStartup is the dispatch-startup counterpart of ErrStuckChild:
// the world was provisioned but the child never heartbeat, so the dispatch
// never started rather than hanging mid-run.
var ErrDispatchStartup = jobs.ErrDispatchStartup

// ErrScopeExhausted is a variable alias of jobs.ErrScopeExhausted (same
// rule as above: variable alias so errors.Is identity is preserved).
var ErrScopeExhausted = jobs.ErrScopeExhausted

func ParseSubAgentOutput(output string, runErr error) *jobs.SubAgentOutput {
	return jobs.ParseSubAgentOutput(output, runErr)
}
