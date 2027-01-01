// control_driver.go holds the cmd-side half of the control-plane bridge in
// internal/control: the transport adapters that turn a surface's channel or
// SSE stream into a control.Surface, and the installer that wires the shared
// question and approval bridges onto a session.
//
// The prompt policy itself — what is sent, how long a round-trip may take,
// what happens when nobody answers — lives in internal/control, so the TUI,
// the web UI and the ACP server cannot each grow their own copy of it.
package yaah

import (
	"context"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/engine"
	"github.com/goatherdai/yaah/internal/toolcontract"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/workflow/exec"
)

// sendCtrlMsg delivers one control-plane prompt onto a consumer's channel,
// bounded by wait and, when done is non-nil, by that consumer going away. It
// reports false when the prompt could not be handed over, which is the caller's
// cue to fall back instead of waiting. Callers pick the bound: the bridge's
// control.SendTimeout for a surface that may be slow to attach, a shorter one
// for a channel that is drained for the life of the process. The bounded send
// lives in internal/engine so the session's own notices and every driver share
// one implementation.
func sendCtrlMsg(ch chan<- control.Msg, done <-chan struct{}, msg control.Msg, wait time.Duration) bool {
	return engine.SendCtrlMsg(ch, done, msg, wait)
}

// tuiSendTimeout bounds how long the TUI surface waits for the tview loop to
// take a prompt. The bridge's shared SendTimeout is sized for a surface that
// can legitimately be slow to attach (a browser stream still being set up);
// this one is drained continuously for the life of the process, so a channel
// that stays full is a wedged UI, and a prompt that cannot be shown is not
// worth parking the turn behind for thirty seconds. Five seconds is already
// more forgiving than the fail-fast send this replaced, and it keeps a stall
// from holding the agent for the whole bridge bound. It is the engine's shared
// constant so the session's own notices and the drivers cannot drift apart.
const tuiSendTimeout = engine.TuiSendTimeout

// installControlBridges wires the shared question and approval bridges onto
// sess for one surface. Every UI surface uses this one installer; only the
// transport differs.
//
// sess is the engine's ControlBridgeSession port — the three seams the
// installer writes (the prompt surface, the tool registry, the call-id-aware
// approval bridge) — so the installer works on any session that offers them
// instead of on the concrete session type.
//
// Both bridges are call-id aware: the approval bridge is the Session's
// SetApproveCallFn seam, so a decision travels with the provider's tool_call
// id all the way to the surface instead of being reduced to name+args.
func installControlBridges(sess engine.ControlBridgeSession, surface control.Surface) {
	// The continue ask rides the same surface (runPrompt), so record it
	// before any run can start: one transport for every prompt, including
	// the web's teardown-aware sseSurface (yaah-3p8y).
	sess.SetPromptSurface(surface)
	if reg := sess.ToolReg(); reg != nil {
		if qt, ok := reg.Get("question").(tools.QuestionHandlerSetter); ok {
			qt.SetHandler(func(ctx context.Context, entries []toolcontract.QuestionEntry) []string {
				return control.AskQuestions(ctx, surface, entries)
			})
		}
		// The workflow_run tool projects each committed lifecycle event onto the
		// control surface so the TUI can show per-node progress live instead of
		// only the report at completion (workflow-in-session Scope B). A
		// background run (bead yaah-w0bd) projects from the job's own goroutine:
		// it outlives this call, not the surface, and the surface's channel is
		// bounded per send rather than per call.
		if wt, ok := reg.Get(toolcontract.ToolWorkflowRun).(*WorkflowRunTool); ok {
			wt.progress = func(p exec.ProgressEvent) {
				if msg := engine.WorkflowProgressMsg(p); msg != nil {
					surface.Send(msg)
				}
			}
		}
	}
	// The run's ctx reaches the bridge so an aborted turn releases a parked
	// prompt instead of running out AnswerTimeout.
	sess.SetApproveCallFn(func(ctx context.Context, callID, name, args string) bool {
		return control.Approve(ctx, surface, callID, name, args)
	})
}
