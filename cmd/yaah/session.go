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
//     SubAgentStart, SubAgentEnd, Wake, Done.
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

import "github.com/goatherdai/yaah/internal/engine"

// Session is the stable contract between UI drivers and the shared agent
// session: the engine's cross-driver port (internal/engine/session_port.go),
// aliased here so the composition root's drivers can name it without reaching
// into the engine package at every seam. Any driver (TUI, REPL, web, gRPC)
// should depend only on this interface, not on *agentSession directly.
//
// A driver that needs more than the core — steering, the mode/persona/approval
// axes, the control-bridge seams — states the narrow engine capability
// interfaces it uses in its own view of the session (see webSession in web.go)
// rather than widening this alias for everyone.
type Session = engine.Session

// agentSession is the engine's session type. The composition root works
// through this alias: every field and helper stays unexported behind
// engine.NewAgentSession, and only the exported surface below is reachable.
type agentSession = engine.AgentSession
