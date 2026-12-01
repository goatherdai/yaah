package control

import (
	"context"
	"time"
)

// ExternalAgentAskCallID is the call id an external ACP agent's permission
// request travels with on the approval bridge (yaah-mow8): it is never a
// provider tool_call id, so surfaces that correlate a decision with a tool
// row render it as a standalone ask. The ACP server treats it as an
// external ask — per-request only. No session permission memory is
// consulted or written and no persistent option is offered, because the
// tool belongs to an agent yaah cannot sandbox: an "always" answer must
// not outlive the one request the user saw.
const ExternalAgentAskCallID = "external-agent-ask"

// Approve asks the surface to allow one tool call and waits AnswerTimeout for
// the decision, which is the same bound the surfaces give a question. It
// returns as soon as ctx is cancelled, so an aborted run does not leave the
// tool goroutine parked on a prompt nobody is going to answer.
//
// Every failure — a prompt that cannot be delivered, a surface that goes away,
// a run that is abandoned, a decision that never arrives — denies. Denying is
// the safe direction for a call that may mutate the workspace, and it keeps the
// turn moving instead of parking it on a surface nobody is answering.
//
// callID is the provider's tool_call id when the loop has one (empty for asks
// that carry no call, such as an out-of-workspace path decision); it travels
// with the prompt so a surface can correlate the decision with the tool row
// it belongs to.
func Approve(ctx context.Context, s Surface, callID, name, args string) bool {
	return ApproveWithin(ctx, s, AnswerTimeout, callID, name, args)
}

// ApproveWithin is Approve with an explicit decision timeout. Production
// surfaces use Approve and therefore AnswerTimeout; the parameter exists so a
// test can exercise the timeout branch without waiting minutes for it.
func ApproveWithin(ctx context.Context, s Surface, timeout time.Duration, callID, name, args string) bool {
	decision := make(chan bool, 1)
	done := make(chan struct{})
	gone, ok := s.Send(&Approval{CallID: callID, Name: name, Args: args, ApproveCh: decision, Done: done})
	if !ok {
		close(done)
		return false
	}
	approved, answered := awaitAnswer(ctx, decision, gone, timeout)
	// Closed on every exit path so the surface dismisses the prompt it was
	// shown; a late decision is never read (yaah-i8a8).
	close(done)
	return answered && approved
}
