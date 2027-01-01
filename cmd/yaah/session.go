package yaah

// UI Driver Pattern
//
// To attach a new UI to a session:
//
//  1. Create a chan control.Msg and call sess.SetCtrlCh(ch).
//     This wires todos and status messages to your channel.
//
//  2. Implement agent.View (HandleEvent) and call sess.SetView(your view).
//     Events: TokenDelta, Thinking, Flush, ToolStart, ToolEnd,
//             SubAgentStart, SubAgentEnd, Wake, Done.
//
//  3. Read from the control channel in a goroutine and dispatch
//     CtrlStatus, CtrlError, CtrlQuestion, CtrlApproval,
//     CtrlModelList, CtrlTodos, CtrlContextInfo, CtrlDone.
//
//  4. Call sess.Start() once the view and control channel are installed.
//     It re-arms durable watches; an interactive driver may also call
//     sess.SetWakeTurnRequester(sess.StartWakeTurn) to let a watch start a
//     turn while the session is idle. Headless drivers leave the requester
//     unset, so a wake queues as a follow-up.
//
//  5. Call sess.RunPrompt(ctx, text) for each turn.
//     ctx cancellation aborts the in-flight agent loop.
//
// See: terminalView (REPL), agentViewFwd (Bubble Tea TUI).

import (
	"context"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/mcp"
	"github.com/goatherdai/yaah/internal/worldinfo"
)

// Session is the stable contract between UI drivers and the shared

// agent session. Any driver (TUI, REPL, web, gRPC) should depend only
// on this interface, not on *agentSession directly.
type Session interface {
	RunPrompt(ctx context.Context, prompt string) (string, bool, error)
	// Compact reports whether compaction started; false means a prompt
	// run holds the session's run gate.
	Compact() bool
	// Steer queues a mid-turn steering message, reporting whether it was
	// enqueued: a full queue drops it (the drop is reported to the operator).
	Steer(string) bool
	// FollowUp queues a follow-up, reporting whether it was enqueued; a full
	// queue drops it.
	FollowUp(string) bool
	SetView(agent.View)
	// Start completes construction after the driver has installed its
	// view/control surface: it re-arms persisted watches. Safe to call more
	// than once; every driver calls it exactly once.
	Start()
	// SetWakeTurnRequester installs the driver's policy for a watch that
	// fires while the session is idle. The digest text is the model-facing
	// prompt; the summary is the compact fired-predicate line a driver can
	// surface to the user (the ACP server sends it in the yaah/wake
	// notification so a client need not render the whole digest).
	// Returning true means the driver started a turn for it; false queues
	// the digest as a follow-up. Headless drivers leave it unset.
	SetWakeTurnRequester(func(text, summary string) bool)
	// StartWakeTurn is the session-backed requester interactive drivers
	// install. It claims the run gate and runs the wake prompt on its own
	// goroutine, reporting false when a turn already holds the gate.
	// The summary is accepted for seam parity and unused: the turn's
	// prompt is the digest.
	StartWakeTurn(text, summary string) bool
	// IdleWakeTurnsEnabled reports whether the configured policy allows a
	// watch to start a turn while the session is idle.
	IdleWakeTurnsEnabled() bool
	SetCtrlCh(chan<- control.Msg)
	SetApproveFn(func(name, args string) bool)
	// SetModel re-points the session's routing; the bool reports whether
	// the switch landed (a provider that is undefined or unconstructible
	// leaves the session untouched — SetModel's refuse-and-warn guard).
	// contextWindow is the provider-reported window for the pick, or 0.
	SetModel(providerName, modelName string, contextWindow int) bool
	ProviderName() string
	ModelName() string
	Mode() string
	// IsReadOnly reports the session's mode axis: whether this session
	// may mutate the workspace. Independent of the persona.
	IsReadOnly() bool
	// SetReadOnly switches the mode axis; effective at the next loop
	// build.
	SetReadOnly(readOnly bool)
	// ApprovalMode reports the session's approval axis
	// ("allow"/"ask"/"deny").
	ApprovalMode() string
	// SetApprovalMode switches the approval axis; an invalid value is
	// refused with an error.
	SetApprovalMode(mode string) error
	// PersonaName reports the persona the session runs as; the web
	// switch notice names it.
	PersonaName() string
	// SetPersona switches the persona the session runs as; effective at
	// the next loop build. An invalid name is refused with an error.
	SetPersona(name string) error
	MCPInfos() []mcp.ServerInfo
	// WorldStatus reports the session's workspace and dispatch-world
	// posture for display. The zero value means it was never derived;
	// surfaces hide the World section in that case.
	WorldStatus() worldinfo.Status
	Close()
}

// agentSession is the engine's session type. The composition root works
// through this alias: every field and helper stays unexported behind
// engine.NewAgentSession, and only the exported surface below is reachable.
type agentSession = engine.AgentSession
