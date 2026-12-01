package control

import (
	"context"
	"time"
)

// AskContinue asks the surface whether to continue a run that reached its
// iteration cap, and waits AnswerTimeout for the decision — the same bound a
// question and an approval get. It returns as soon as ctx is cancelled, so an
// aborted run does not leave the loop parked on a prompt nobody will answer.
//
// Every failure — a prompt that cannot be delivered, a surface that goes away,
// a run that is abandoned, a decision that never arrives — stops. Stopping is
// the safe direction: continuing spends another round of the user's budget on
// a run nobody is watching, and a run that was only paused can be resumed.
func AskContinue(ctx context.Context, s Surface, maxIter int, timeout time.Duration) bool {
	decision := make(chan bool, 1)
	done := make(chan struct{})
	gone, ok := s.Send(&Continue{MaxIter: maxIter, AnswerCh: decision, Done: done})
	if !ok {
		close(done)
		return false
	}
	cont, answered := awaitAnswer(ctx, decision, gone, timeout)
	// Closed on every exit path so the surface dismisses the prompt it was
	// shown; a late decision is never read (yaah-3p8y).
	close(done)
	return answered && cont
}
