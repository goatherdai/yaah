package exec

// abandon_head_cascade_test.go pins the late-envelope cancel on the abandon
// path (yaah-wcem). abandonHead fires on a genuine door malfunction — a Block
// that errors, or one that returns with nothing completable — and until the fix
// it popped the head without cancelling it. The abandoned attempt's goroutine
// was still running; when dispatch.Run finally returned, the real door recorded
// a WAKABLE envelope for a handle nobody polled anymore, and the next head's
// Block consumed that stale wake and aborted TOO — with the same misleading
// "no completable attempt" message, on a head the malfunction never touched.
// The stock FakeRuntime cannot show this: it never blocks, never wakes, and its
// Cancel has no generation to mis-account. lateEnvelopeDoor models the real
// door's three facts around one scripted malfunction: the first Block errors,
// the abandoned attempt's envelope lands after the abandon (a goroutine still
// running), and a store records a cancelled handle's envelope without waking
// anybody — the host's own store discipline (host.Runtime.store).

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/workflow/trace"
)

// abandonCascadeYAML puts both delegates in flight at once, so the second head
// is already outstanding when the first is abandoned: the cascade the bead
// describes is the stale wake aborting that second head. The flaky head runs
// under on_failure: continue, so the genuine malfunction is exposed rather than
// aborting the run before the second head is ever polled.
const abandonCascadeYAML = specHead + `  steps:
    - id: flaky
      kind: delegate
      role: developer
      prompt: do work
      on_failure: continue
    - id: steady
      kind: delegate
      role: developer
      prompt: do more work
`

// lateEnvelopeDoor wraps FakeRuntime with the host's wake discipline for one
// scripted run: Block errors once (the malfunction that abandons the head),
// the abandoned head's envelope lands on the first door call after that Block,
// and the steady head's envelope lands during a later Block wait — the shape a
// real adapter produces, where goroutines finish while the door waits. Stores
// carry the host's generation accounting: storeSeq counts landed wakes,
// Completed consumes on read (uwgz), Block consumes before arming, and a
// cancelled handle's envelope is recorded without waking anyone.
type lateEnvelopeDoor struct {
	*FakeRuntime
	headID, steadyID string
	late, steady     Completion

	stuck     bool // the first Block errored: the head was abandoned
	landed    bool // the abandoned attempt's late envelope has arrived
	stored    map[string]bool
	cancelled map[string]bool
	storeSeq  int
	seenSeq   int
}

// land records one envelope arriving from a running goroutine. A cancelled
// handle is recorded but never wakes a Block — the host's store rule — so the
// abandon path's Cancel is what keeps the late envelope quiet.
func (l *lateEnvelopeDoor) land(id string, c Completion) {
	l.stored[id] = true
	l.FakeRuntime.solved[id] = c
	if l.cancelled[id] {
		return
	}
	l.storeSeq++
}

// landLate delivers the abandoned attempt's envelope once, on the first door
// call after the Block that errored — the goroutine the malfunction left
// running. Whether that call is the fix's Cancel (the envelope lands as the
// stop is asked) or a poll of the next head makes no difference to the door;
// only whether the handle was cancelled first does.
func (l *lateEnvelopeDoor) landLate() {
	if !l.stuck || l.landed {
		return
	}
	l.landed = true
	l.land(l.headID, l.late)
}

func (l *lateEnvelopeDoor) Start(ctx context.Context, d Dispatch) (Handle, error) {
	h, err := l.FakeRuntime.Start(ctx, d)
	if err != nil {
		return h, err
	}
	// Neither envelope has landed yet: the fake's instant completion would
	// hand both to the scheduler at Start, and there would be nothing in
	// flight for the malfunction to strand.
	delete(l.FakeRuntime.solved, h.DispatchID)
	return h, nil
}

func (l *lateEnvelopeDoor) Completed(h Handle) (Completion, bool) {
	l.landLate()
	if !l.stored[h.DispatchID] {
		return Completion{}, false
	}
	c, ok := l.FakeRuntime.Completed(h)
	if ok {
		l.seenSeq = l.storeSeq
	}
	return c, ok
}

func (l *lateEnvelopeDoor) Cancel(h Handle) error {
	// The stop is asked before the late envelope is delivered, so a cancel
	// that races the goroutine's finish still lands on a cancelled handle.
	l.cancelled[h.DispatchID] = true
	l.landLate()
	return l.FakeRuntime.Cancel(h)
}

func (l *lateEnvelopeDoor) Block(_ context.Context, _ time.Time) error {
	l.landLate()
	if !l.stuck {
		l.stuck = true
		return errors.New("door stuck")
	}
	if l.storeSeq > l.seenSeq {
		l.seenSeq = l.storeSeq
		return nil
	}
	// Nothing pending: a real door waits, and the steady head's goroutine
	// finishes while it waits. That envelope is the wake this Block reports.
	l.land(l.steadyID, l.steady)
	return nil
}

// TestAbandonHeadCancelsTheAttemptItsLateEnvelopeCannotAbortTheNextHead drives
// the bead's sequence: a genuine Block error abandons the first head with its
// goroutine still running, that goroutine's envelope lands while the second
// head is in flight, and the second head must commit on its own completion —
// never on the abandoned one's stale wake. Without the Cancel on the abandon
// path, the late envelope is WAKABLE, the second head's Block reports it with
// nothing completable, and the second head aborts with the same malfunction
// message the first earned and it did not.
func TestAbandonHeadCancelsTheAttemptItsLateEnvelopeCannotAbortTheNextHead(t *testing.T) {
	res, fake := runAbandonCascade(t, nil)

	if n := nodeOf(t, res, "steps.flaky"); n.State != StateFailed {
		t.Errorf("flaky state = %s, want failed: the genuine door error stands (reason %q)", n.State, n.Reason)
	} else if !strings.Contains(n.Reason, "Runtime.Block: door stuck") {
		t.Errorf("flaky reason = %q, want it to report the Block malfunction", n.Reason)
	} else if !n.Attempts[0].Cancelled {
		t.Errorf("the abandoned attempt is not marked cancelled: its late envelope would be committed as news if it were polled again")
	}
	if n := nodeOf(t, res, "steps.steady"); n.State != StateSucceeded {
		t.Errorf("steady state = %s, want succeeded: the abandoned head's late envelope aborted a head the malfunction never touched\nlog:\n%s",
			n.State, eventLog(res))
	}
	if strings.Contains(eventLog(res), "no completable attempt") {
		t.Errorf("the run reported a door malfunction on a head that never saw one:\n%s", eventLog(res))
	}
	if got := fake.Cancels(); len(got) != 1 || got[0] != "steps.flaky#1" {
		t.Errorf("door cancels = %v, want exactly the abandoned head: without the cancel its late envelope stays wakable\nlog:\n%s",
			got, eventLog(res))
	}
}

// TestAbandonHeadCancelErrorIsCarriedStructurally pins the other half of the
// abandon discipline: a door that cannot stop the abandoned attempt is named
// the way the timeout and cancellation paths name it — in the node's structured
// CancelErr, not folded into the runtime-error prose. The stop the run could
// not get does not change the abandon's protection: the late envelope stays
// quiet and the steady head still commits on its own completion.
func TestAbandonHeadCancelErrorIsCarriedStructurally(t *testing.T) {
	res, fake := runAbandonCascade(t, map[string]error{"steps.flaky#1": errors.New("door lost the handle")})
	if got := fake.Cancels(); len(got) != 1 || got[0] != "steps.flaky#1" {
		t.Errorf("door cancels = %v, want exactly the abandoned head\nlog:\n%s", got, eventLog(res))
	}

	if n := nodeOf(t, res, "steps.flaky"); n.State != StateFailed {
		t.Errorf("flaky state = %s, want failed: the door malfunction is terminal either way (reason %q)", n.State, n.Reason)
	} else if n.CancelErr != "door lost the handle" {
		t.Errorf("flaky CancelErr = %q, want the door's cancel error: an attempt the run could not stop may still be running", n.CancelErr)
	} else if strings.Contains(n.Reason, "door lost the handle") {
		t.Errorf("flaky reason = %q, want the runtime error alone: the cancel failure travels in CancelErr", n.Reason)
	}
	var traced string
	for _, rec := range res.Records {
		if rec.Kind == trace.KindDispatch && rec.NodePath == "steps.flaky" {
			traced = rec.Reason
		}
	}
	if !strings.Contains(traced, "(cancel failed: door lost the handle)") {
		t.Errorf("dispatch trace reason = %q, want the cancel failure stated the way the cancellation record states it", traced)
	}
	if n := nodeOf(t, res, "steps.steady"); n.State != StateSucceeded {
		t.Errorf("steady state = %s, want succeeded: a cancel the door refused must not re-wake the late envelope\nlog:\n%s",
			n.State, eventLog(res))
	}
	if strings.Contains(eventLog(res), "no completable attempt") {
		t.Errorf("the run reported a door malfunction on a head that never saw one:\n%s", eventLog(res))
	}
}

// runAbandonCascade executes the two-head abandon scenario on a fresh
// lateEnvelopeDoor, with the scripted door-level cancel errors the caller wants
// in play. The run is driven to completion; its result and the underlying fake
// are the assertion surface.
func runAbandonCascade(t *testing.T, cancelErr map[string]error) (Result, *FakeRuntime) {
	t.Helper()
	g := graphFromYAML(t, strings.Replace(abandonCascadeYAML, "%s", "abandon-cascade", 1))
	fake := NewFakeRuntime(time.Unix(0, 0))
	fake.CancelErr = cancelErr
	rt := &lateEnvelopeDoor{
		FakeRuntime: fake,
		headID:      "steps.flaky#1",
		steadyID:    "steps.steady#1",
		late:        Report("landed late", 2*time.Second),
		steady:      Report("steady done", 3*time.Second),
		stored:      map[string]bool{},
		cancelled:   map[string]bool{},
	}
	r, err := New(g, rt, Config{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := r.Execute(context.Background())
	if err != nil {
		t.Fatalf("Execute: %v\nlog:\n%s", err, strings.Join(r.Events(), "\n"))
	}
	return res, fake
}
