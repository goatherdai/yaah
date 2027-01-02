// session_port.go holds the session ports every driver programs against: the
// cross-driver Session core plus the narrow capability interfaces a driver
// composes on top of it. *AgentSession is the one implementation; the ports
// exist so the composition root, the web driver, the ACP server and the tests
// can name what they need instead of depending on the concrete session's
// unexported fields.
//
// Every method here already exists on *AgentSession: the ports add no
// behaviour. The static assertions at the bottom of the file hold them to
// that, so a signature that drifts is a compile error here rather than a
// surprise at a driver.

package engine

import (
	"context"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/config"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/subagent"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// Session is the contract every driver shares with an agent session: the
// lifecycle, the run, the view/control wiring, and the identity a surface
// renders. It is what the TUI, the REPL, the web UI and the ACP server each
// declared for themselves before this port existed, so a driver depends on the
// one port instead of on *AgentSession.
//
// Anything a driver may need but not every driver does is a narrow capability
// interface below (Steerable, Compactor, ModeSwitcher, ...): a surface
// states the capabilities it uses, and a session that lacks an OPTIONAL one
// still answers the "not supported" fallback instead of being forced to fake
// it.
type Session interface {
	// RunPrompt runs one turn. The bool reports whether the answer was
	// streamed through the view.
	RunPrompt(ctx context.Context, prompt string) (string, bool, error)
	SetView(agent.View)
	// SetCtrlCh wires the control channel the session sends todos, status
	// and dialog messages on.
	SetCtrlCh(chan<- control.Msg)
	// Start completes construction after the driver has installed its
	// view/control surface: it re-arms persisted watches. Safe to call more
	// than once; every driver calls it exactly once.
	Start()
	// SetWakeTurnRequester installs the driver's policy for a watch that
	// fires while the session is idle. The digest text is the model-facing
	// prompt; the summary is the compact fired-predicate line a driver can
	// surface to the user. Returning true means the driver started a turn for
	// it; false queues the digest as a follow-up. Headless drivers leave it
	// unset.
	SetWakeTurnRequester(func(text, summary string) bool)
	// SetModel re-points the session's routing; the bool reports whether the
	// switch landed (a provider that is undefined or unconstructible leaves
	// the session untouched — SetModel's refuse-and-warn guard).
	// contextWindow is the provider-reported window for the pick, or 0.
	SetModel(providerName, modelName string, contextWindow int) bool
	ProviderName() string
	ModelName() string
	// Mode reports the mode axis as the ACP vocabulary value ("build" or
	// "plan").
	Mode() string
	// PersonaName reports the persona the session runs as.
	PersonaName() string
	// RoleRegistry returns this session's own role registry — the roles its
	// dispatch path uses and the persona/role view every surface renders. It
	// may be nil on a session built without one; every reader treats nil as
	// "no registry" (the zero role profile, the shipped built-in personas).
	RoleRegistry() *subagent.RoleRegistry
	// WorldStatus reports the session's workspace and dispatch-world posture
	// for display. The zero value means it was never derived; surfaces hide
	// the World section in that case.
	WorldStatus() worldinfo.Status
	Close()
}

// Steerable is the bool-returning steering pair: a driver echoes pending
// input only when the session accepted it. A full queue drops the message (the
// session reports the drop to the operator), so false means "not enqueued".
type Steerable interface {
	// Steer queues a mid-turn steering message.
	Steer(text string) bool
	// FollowUp queues a follow-up.
	FollowUp(text string) bool
}

// Compactor is the compaction capability. A driver that offers manual
// compaction states it; a session without it answers the "not supported"
// fallback rather than being forced to fake the run-gate race.
type Compactor interface {
	// Compact reports whether compaction started; false means a prompt run
	// holds the session's run gate.
	Compact() bool
}

// ModeSwitcher is the mode axis: whether this session may mutate the
// workspace. Independent of the persona; a switch lands at the next loop
// build.
type ModeSwitcher interface {
	// Mode reports the ACP vocabulary value ("build" or "plan") the axis
	// derives to.
	Mode() string
	// IsReadOnly reports whether the session may mutate the workspace.
	IsReadOnly() bool
	// SetReadOnly switches the mode axis.
	SetReadOnly(readOnly bool)
}

// PersonaSwitcher is the persona axis. A switch is effective at the next loop
// build; an invalid name is refused with an error naming the miss reason.
type PersonaSwitcher interface {
	// PersonaName reports the persona the session runs as.
	PersonaName() string
	// SetPersona switches the persona.
	SetPersona(name string) error
}

// ApprovalSwitcher is the approval axis ("allow"/"ask"/"deny"). An invalid
// value is refused with an error.
type ApprovalSwitcher interface {
	ApprovalMode() string
	SetApprovalMode(mode string) error
}

// ReasoningSwitcher is the reasoning-effort axis (""/low/medium/high; empty
// means the provider default). An invalid value is refused with an error.
type ReasoningSwitcher interface {
	ReasoningEffort() string
	SetReasoningEffort(effort string) error
}

// Configurer exposes the session's construction-frozen configuration, which
// the composition root and the interactive drivers read to render pickers and
// run OAuth flows.
type Configurer interface {
	Cfg() *config.Config
}

// ControlBridgeSession is what the shared question/approval bridge installer
// (cmd/yaah/control_driver.go) needs: the control surface the bridges ride and
// the tool registry whose question tool they bind. Every UI surface uses the
// one installer, so it programs against this port rather than the concrete
// session.
type ControlBridgeSession interface {
	// SetPromptSurface records the control surface the question and approval
	// bridges ride. The continue ask reuses it, so every prompt shares one
	// transport.
	SetPromptSurface(surface control.Surface)
	// ToolReg returns the session's tool registry (the question tool's
	// handler and the workflow_run progress sink are installed through it).
	ToolReg() *tools.Registry
	// SetApproveCallFn installs the call-id-aware approval bridge, so a
	// decision travels with the provider's tool_call id all the way to the
	// surface.
	SetApproveCallFn(fn func(ctx context.Context, callID, name, args string) bool)
}

// MCPReporter reports the session's configured MCP servers — the facts the
// TUI's info pane and the web header render, and ACP's yaah session/mcp
// extension serves.
//
// It is a capability rather than part of Session on purpose: session/mcp is an
// OPTIONAL ACP extension, and the server answers method-not-found for a
// session that cannot report its servers. Requiring MCPInfos on the core port
// would make that refusal unreachable.
type MCPReporter interface {
	MCPInfos() []mcp.ServerInfo
}

var _ Session = (*AgentSession)(nil)
var _ Steerable = (*AgentSession)(nil)
var _ Compactor = (*AgentSession)(nil)
var _ ModeSwitcher = (*AgentSession)(nil)
var _ PersonaSwitcher = (*AgentSession)(nil)
var _ ApprovalSwitcher = (*AgentSession)(nil)
var _ ReasoningSwitcher = (*AgentSession)(nil)
var _ Configurer = (*AgentSession)(nil)
var _ ControlBridgeSession = (*AgentSession)(nil)
var _ MCPReporter = (*AgentSession)(nil)
