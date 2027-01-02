package jobs

import (
	"context"
	"errors"

	"github.com/goatherdai/yaah/internal/supervisionapi"
	"github.com/goatherdai/yaah/internal/types"
)

// SubAgentRun is the explicit contract between a sub-agent caller and the
// runner. Nil/zero collaborators mean "none installed" (the runner drops that
// report), EXCEPT Approve, where nil is the deny posture.
type SubAgentRun struct {
	Approve       SubAgentApproveFn
	ModelWriter   func(string)
	ModelTap      func(string)
	StartNotifier func(model string)
	World         *SubAgentWorld
	WorldWriter   func(SubAgentWorld)
	WorldTap      func(SubAgentWorld)
	Usage         *types.Usage
	UsageObserver func(types.Usage)
	Heartbeat     chan struct{}
	Ready         func()
}

// ReportModel fires ModelTap then ModelWriter (tap first, so a tap-only
// envelope still sees the model and the parent's writer still fires).
func (r SubAgentRun) ReportModel(model string) {
	if r.ModelTap != nil {
		r.ModelTap(model)
	}
	if r.ModelWriter != nil {
		r.ModelWriter(model)
	}
}

// ReportWorld writes *World (if set), then fires WorldTap then WorldWriter.
func (r SubAgentRun) ReportWorld(w SubAgentWorld) {
	if r.World != nil {
		*r.World = w
	}
	if r.WorldTap != nil {
		r.WorldTap(w)
	}
	if r.WorldWriter != nil {
		r.WorldWriter(w)
	}
}

// NotifyStart fires StartNotifier, when one is installed.
func (r SubAgentRun) NotifyStart(model string) {
	if r.StartNotifier != nil {
		r.StartNotifier(model)
	}
}

// NotifyReady fires Ready, when one is installed.
func (r SubAgentRun) NotifyReady() {
	if r.Ready != nil {
		r.Ready()
	}
}

// Beat non-blocking-sends on Heartbeat (nil-safe).
func (r SubAgentRun) Beat() {
	if r.Heartbeat == nil {
		return
	}
	select {
	case r.Heartbeat <- struct{}{}:
	default:
	}
}

// AddUsage folds delta into Usage (if set) and fires UsageObserver (if set).
func (r SubAgentRun) AddUsage(delta types.Usage) {
	if r.Usage != nil {
		r.Usage.Accumulate(delta)
	}
	if r.UsageObserver != nil {
		r.UsageObserver(delta)
	}
}

// SubAgentApproveFn answers one permission request a sub-agent raised with its
// caller. A nil hook means no bridge is attached: the runner treats it as deny.
type SubAgentApproveFn func(ctx context.Context, tool, args string) bool

// SubAgentResult is the typed outcome of one run.
type SubAgentResult struct {
	Text          string
	Transcript    []types.Message
	Stop          SubAgentStop
	Denials       []SubAgentDenial
	Confinement   SubAgentConfinement
	Interventions []supervisionapi.InterventionRecord
}

// TaskRunner runs a sub-agent and returns its typed result.
type TaskRunner func(ctx context.Context, run SubAgentRun, prompt string, params SubAgentParams) (SubAgentResult, error)

// SubAgentWorld is the resolved dispatch world carried from the dispatch
// body (the retained runtime or the shared lane) to the event publishers.
// The zero value means no world was resolved, which every surface renders as
// nothing. It is a plain struct so events can carry it without importing
// internal/subagent.
type SubAgentWorld struct {
	// Resolved is the world kind: "worktree", "container", or "shared".
	Resolved string
	// Degraded reports that the request could not get its world.
	Degraded bool
	// Reason explains a degraded resolution.
	Reason string
}

// SubAgentStop is the typed outcome of one sub-agent run: why it ended, so a
// dispatch envelope can report a stop_reason instead of leaving the
// orchestrator to infer it from result prose.
type SubAgentStop struct {
	// TurnBudgetExhausted reports that the soft tool-turn cap stripped tools
	// and forced a text-only final turn.
	TurnBudgetExhausted bool
	// IterationBudgetExhausted reports a MaxIterationsError hard stop.
	IterationBudgetExhausted bool
	// HaltedBySupervisor reports a deliberate supervisor halt/cancel.
	HaltedBySupervisor bool
	// FinishReason is the provider's last finish reason, when known.
	FinishReason string
}

// SubAgentDenial is one supervisor-guard refusal a sub-agent run hit: the tool
// whose call was refused, the shell command it carried (empty for a call with
// no command), the reason the model was given, and the rule that refused it.
type SubAgentDenial struct {
	// Tool is the tool name whose call the guard refused.
	Tool string
	// Command is the shell command the call carried, when it carried one.
	Command string
	// Reason is the refusal reason the model was given in the synthesized
	// tool result, so the envelope cites the same cause.
	Reason string
	// Rule names the rule that refused the call. It is empty on the global
	// destructive guard's path, whose refusal needs no role rule to explain.
	Rule string
}

// SubAgentConfinement is the confinement a sub-agent run actually had: the jail
// the runner resolved, whether it was established, and whether it survived the
// run.
type SubAgentConfinement struct {
	// Requested is the configured agents.subagent.containment value.
	Requested string
	// Resolved is "paddock" when the run entered a syscall jail and "advisory"
	// when it ran on host paths. Empty means nothing was resolved.
	Resolved string
	// Backend and Tier name the enforcing backend when one was established.
	Backend string
	Tier    string
	// Enforced reports that a usable backend actually established the jail.
	Enforced bool
	// Degraded, when non-empty, says why a jail that resolved was lost at run
	// time — the reason the body ran unconfined anyway.
	Degraded string
}

// Jailed reports whether the run actually ran under a syscall jail.
func (c SubAgentConfinement) Jailed() bool {
	return c.Resolved == "paddock" && c.Enforced && c.Degraded == ""
}

// Refused reports that the run demanded a jail (containment: paddock) this host
// could not establish, so it refused to run rather than run unconfined.
func (c SubAgentConfinement) Refused() bool {
	return c.Resolved == "paddock" && !c.Enforced && c.Degraded == ""
}

// Reported reports whether the run resolved a confinement at all.
func (c SubAgentConfinement) Reported() bool { return c.Resolved != "" }

// SubAgentIntervention is one supervision intervention the settling run was
// subject to — a policy decision, a rules action, or the dispatching agent's
// own root action, taken or dropped, in tick order (yaah-vaxv, design §4.10).
type SubAgentIntervention = supervisionapi.InterventionRecord

// ErrStuckChild is returned when a sub-agent is cancelled by the parent
// watchdog after StuckChildTimeout elapses with no heartbeat from a child
// that had already reported at least one.
var ErrStuckChild = errors.New("sub-agent stuck: no heartbeat received within deadline")

// ErrDispatchStartup is returned when a dispatched sub-agent never started:
// its dispatch world became ready, but the child produced no heartbeat
// before the startup deadline.
var ErrDispatchStartup = errors.New("sub-agent dispatch failed to start: the child never produced a heartbeat after its dispatch world became ready")

// ErrScopeExhausted reports a dispatch refused because the session's
// dispatch-scope budget is spent (yaah-95ri.4).
var ErrScopeExhausted = errors.New("dispatch scope capacity exceeded: too many concurrently active dispatch scopes")
