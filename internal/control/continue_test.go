package control

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// continue_test.go — yaah-3p8y: the max-iterations continue prompt rides the
// same bridge policy an approval does (one decision bound, the run's context as
// a release, Done closed on every exit path so the surface can dismiss it), and
// every failure stops.

// lastContinue polls until the surface has been handed a prompt and returns it.
func lastContinue(t *testing.T, s *expirySurface) *Continue {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if m := s.last(); m != nil {
			c, ok := m.(*Continue)
			if !ok {
				t.Fatalf("surface received %T, want *Continue", m)
			}
			return c
		}
		if time.Now().After(deadline) {
			t.Fatal("continue prompt was never delivered to the surface")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestAskContinueAnswered pins the answered path in both directions: the
// prompt carries the loop's effective cap, and the decision is returned as-is.
func TestAskContinueAnswered(t *testing.T) {
	for _, want := range []bool{true, false} {
		t.Run(fmt.Sprintf("decision %v", want), func(t *testing.T) {
			surface := fakeSurface{onSend: func(msg Msg) bool {
				c, ok := msg.(*Continue)
				if !ok {
					t.Errorf("surface received %T, want *Continue", msg)
					return false
				}
				if c.MaxIter != 7 {
					t.Errorf("MaxIter = %d, want the loop's cap 7", c.MaxIter)
				}
				c.AnswerCh <- want
				return true
			}}
			if got := AskContinue(context.Background(), surface, 7, 2*time.Second); got != want {
				t.Fatalf("AskContinue = %v, want %v", got, want)
			}
		})
	}
}

// TestAskContinueClosesDoneOnAnswer pins the dismissal signal on the answered
// path: a surface that keeps a prompt up until Done cannot be left with one
// after the user answered.
func TestAskContinueClosesDoneOnAnswer(t *testing.T) {
	s := &expirySurface{ok: true}
	got := make(chan bool, 1)
	go func() { got <- AskContinue(context.Background(), s, 3, 2*time.Second) }()

	m := lastContinue(t, s)
	m.AnswerCh <- true
	select {
	case v := <-got:
		if !v {
			t.Fatal("AskContinue = false for a continue decision")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AskContinue never returned the decision")
	}
	waitDoneClosed(t, m.Done, "answered continue")
}

// TestAskContinueTimeoutStops pins the expiry default: a decision that never
// arrives stops the run, and Done closes so the prompt is dismissed.
func TestAskContinueTimeoutStops(t *testing.T) {
	s := &expirySurface{ok: true}
	if AskContinue(context.Background(), s, 3, 10*time.Millisecond) {
		t.Fatal("a decision that never arrived must stop the run")
	}
	waitDoneClosed(t, s.last().(*Continue).Done, "continue timeout")
}

// TestAskContinueUndeliverableStops pins the undelivered-prompt fallback and
// that it returns promptly rather than waiting out the bound.
func TestAskContinueUndeliverableStops(t *testing.T) {
	s := &expirySurface{ok: false}
	begin := time.Now()
	if AskContinue(context.Background(), s, 3, time.Minute) {
		t.Fatal("an undeliverable continue prompt must stop the run")
	}
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Fatalf("AskContinue waited %v on a prompt that was never delivered", elapsed)
	}
	waitDoneClosed(t, s.last().(*Continue).Done, "undeliverable continue")
}

// TestAskContinueSurfaceGoneStops pins the torn-down-surface path: the run
// stops instead of waiting out the decision bound.
func TestAskContinueSurfaceGoneStops(t *testing.T) {
	gone := make(chan struct{})
	close(gone)
	surface := fakeSurface{gone: gone, onSend: func(Msg) bool { return true }}

	begin := time.Now()
	if AskContinue(context.Background(), surface, 3, time.Minute) {
		t.Fatal("a surface that went away must stop the run")
	}
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Fatalf("AskContinue waited %v after the surface went away", elapsed)
	}
}

// TestAskContinueGoneHonorsBufferedDecision is the user-protective half of the
// boundary policy: a decision that landed at the instant the surface went away
// is still the user's answer, so it is honored (control.awaitAnswer's
// post-select drain, shared with approvals).
func TestAskContinueGoneHonorsBufferedDecision(t *testing.T) {
	gone := make(chan struct{})
	close(gone)
	surface := fakeSurface{gone: gone, onSend: func(msg Msg) bool {
		msg.(*Continue).AnswerCh <- true
		return true
	}}
	if !AskContinue(context.Background(), surface, 3, time.Minute) {
		t.Fatal("a decision that landed before the surface went away must be honored")
	}
}

// TestAskContinueCancelledRunStops pins the release the run context adds: an
// abandoned run stops instead of parking the loop on a prompt nobody will
// answer, and the surface is still told to dismiss it.
//
// The ctx branch deliberately does not drain a buffered decision (a cancelled
// run must not act on an answer it stopped waiting for); that half of the policy
// lives in control.awaitAnswer and is pinned by
// TestAwaitAnswerCancelledRunDenies.
func TestAskContinueCancelledRunStops(t *testing.T) {
	s := &expirySurface{ok: true}
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan bool, 1)
	go func() { got <- AskContinue(ctx, s, 3, time.Minute) }()

	m := lastContinue(t, s)
	cancel()
	select {
	case v := <-got:
		if v {
			t.Fatal("a cancelled run must stop")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AskContinue kept waiting after its run was cancelled")
	}
	waitDoneClosed(t, m.Done, "cancelled continue")
}
