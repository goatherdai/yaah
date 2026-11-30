// Package joinwait owns the one cancel-then-bounded-join helper shared by
// the ACP server teardown and the background-jobs manager. Three call
// sites previously carried the same cancel/wait-with-timer shape: the two
// ACP sites shared the timeout and log line, the jobs manager supplied its
// own bound with no logging (yaah-70ay.9).
package joinwait

import "time"

// JoinBounded cancels (when cancel is non-nil), then waits for done to
// close, bounded by timeout. It reports whether done closed within the
// bound; on expiry it logs the shared unwind warning through sink when
// sink is non-nil. A nil done needs no join and reports true immediately.
//
// Callers that join multiple targets under one total bound must compute a
// deadline once and pass time.Until(deadline) per target: a wedged target
// consumes the remaining bound instead of extending the total wait. A
// non-positive timeout fires immediately, so a done that is not already
// closed reports false without waiting.
func JoinBounded(cancel func(), done <-chan struct{}, timeout time.Duration, sink func(format string, args ...any)) bool {
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return true
	}
	if timeout <= 0 {
		// An expired bound must stay deterministic: with the bound
		// spent, both select cases could be ready for an already-closed
		// done and Go may pick the timer. Probe the channel
		// non-blockingly instead.
		select {
		case <-done:
			return true
		default:
			if sink != nil {
				sink("prompt goroutine did not unwind within %s; proceeding with teardown", timeout)
			}
			return false
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		if sink != nil {
			sink("prompt goroutine did not unwind within %s; proceeding with teardown", timeout)
		}
		return false
	}
}
