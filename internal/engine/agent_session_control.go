// agent_session_control.go holds the session-side half of the control plane:
// the bounded control-channel send every surface shares, and the sub-agent
// approval bridge the run context carries.

package engine

import (
	"context"
	"time"

	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/jobs"
)

// SendCtrlMsg delivers one control-plane prompt onto a consumer's channel,
// bounded by wait and, when done is non-nil, by that consumer going away. It
// reports false when the prompt could not be handed over, which is the caller's
// cue to fall back instead of waiting. Callers pick the bound: the bridge's
// control.SendTimeout for a surface that may be slow to attach, a shorter one
// for a channel that is drained for the life of the process.
func SendCtrlMsg(ch chan<- control.Msg, done <-chan struct{}, msg control.Msg, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case ch <- msg:
		return true
	case <-done:
		return false
	case <-timer.C:
		return false
	}
}

// TuiSendTimeout bounds how long the TUI surface waits for the tview loop to
// take a prompt. The bridge's shared SendTimeout is sized for a surface that
// can legitimately be slow to attach (a browser stream still being set up);
// this one is drained continuously for the life of the process, so a channel
// that stays full is a wedged UI, and a prompt that cannot be shown is not
// worth parking the turn behind for thirty seconds. Five seconds is already
// more forgiving than the fail-fast send this replaced, and it keeps a stall
// from holding the agent for the whole bridge bound.
const TuiSendTimeout = 5 * time.Second

// CtrlSurface is control.Surface over a channel that lives as long as the
// surface does — the TUI's shape. The channel is created once and drained by
// the tview loop until the process exits, so it never goes away and the
// delivery bound is the only thing that can end a send.
type CtrlSurface struct {
	Ch   chan<- control.Msg
	Wait time.Duration // zero means TuiSendTimeout
}

// Send implements control.Surface: the TUI's channel stays answerable for the
// life of the process, so it reports no teardown channel.
func (s CtrlSurface) Send(msg control.Msg) (<-chan struct{}, bool) {
	return nil, SendCtrlMsg(s.Ch, nil, msg, s.bound())
}

func (s CtrlSurface) bound() time.Duration {
	if s.Wait > 0 {
		return s.Wait
	}
	return TuiSendTimeout
}

// DispatchApproveCtx is the runPrompt seam for the sub-agent approval bridge:
// it snapshots the session's own approval state (the installed call-id bridge
// and the approval mode) and installs the external-agent hook on the run
// context. The seam exists so the session-level wiring — not just the helper —
// is pinnable by a test with a hand-built session (yaah-mow8).
func (s *AgentSession) DispatchApproveCtx(ctx context.Context) context.Context {
	s.mu.RLock()
	call := s.approveCallFn
	mode := s.approvalMode
	s.mu.RUnlock()
	if mode == "" {
		mode = "ask"
	}
	return subAgentApproveCtx(ctx, call, mode)
}

// subAgentApproveCtx installs the sub-agent approval bridge on the run
// context: an external ACP agent's permission request rides the session's
// call-id-aware approval seam to the surface with
// control.ExternalAgentAskCallID — a reserved id, never a provider
// tool_call, so a surface renders the ask standalone and the ACP server
// treats it as per-request: no session permission memory consulted or
// written, and no persistent option offered (yaah-mow8). Only an ask
// session installs it; allow and deny leave the dispatch context bare,
// and acpclient's bare posture is deny unless the agent opted into
// auto_approve. args is bounded to the abbreviation the loop applies to a
// yaah tool ask so one oversized raw input cannot bloat control messages
// and approval prompts.
func subAgentApproveCtx(ctx context.Context, apprCall func(ctx context.Context, callID, name, args string) bool, mode string) context.Context {
	if apprCall == nil || mode != "ask" {
		return ctx
	}
	return jobs.WithSubAgentApprove(ctx, func(ctx context.Context, tool, args string) bool {
		return apprCall(ctx, control.ExternalAgentAskCallID, tool, abbreviateApprovalArgs(args))
	})
}

// approvalAskArgsLimit is the argument bound an external agent's raw tool
// input is clipped to before it reaches an approval surface — the same
// 120-rune cap the agent loop applies to a yaah tool ask.
const approvalAskArgsLimit = 120

// abbreviateApprovalArgs mirrors the agent loop's abbreviateArgs: the
// result never exceeds the cap in runes, ellipsis included, so one
// oversized raw input cannot bloat control messages and approval prompts.
func abbreviateApprovalArgs(args string) string {
	runes := []rune(args)
	if len(runes) <= approvalAskArgsLimit {
		return args
	}
	return string(runes[:approvalAskArgsLimit-3]) + "..."
}
