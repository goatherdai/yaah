package exec

// commit_head_race_test.go pins the mid-cycle-envelope discipline (uwgz,
// Robin r1 on PR #633). The real door consumes a wake generation on every
// stored Completed read, so an envelope landing between the commit loop's
// head check and its deadline polls retires its own wake: nextDeadline then
// skips the head it completed, and Block would arm on a channel nothing
// will ever close — a hang with a completed head, worse than the abort the
// uwgz fix set out to kill. The driver must re-sample the head after its
// last poll and commit it there. The runtime here models the real door's
// two facts the stock FakeRuntime does not: the envelope becomes visible on
// the SECOND read (it lands right after the head check), and Block with no
// unconsumed wake and no deadline WAITS instead of returning nil.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// midCycleYAML is one delegate with a generous bound, so the only thing that
// can end the attempt is its own completion.
const midCycleYAML = specHead + `  steps:
  - id: slow
    kind: delegate
    role: developer
    prompt: do work
    timeout_seconds: 60
`

// midCycleEnvelope models the real door's consume-on-read around one
// envelope with the read ORDER the driver performs: the first three polls —
// the commit loop's head check, timedOut's poll, nextDeadline's poll — all
// miss it, and it becomes visible only on the fourth read, the post-poll
// re-sample, exactly where a driver that re-samples too early would still
// find nothing and hand a consumed wake to Block. A Block with nothing left
// to report waits for ctx like an armed channel nothing will close.
type midCycleEnvelope struct {
	*FakeRuntime
	polls int
}

func (m *midCycleEnvelope) Completed(h Handle) (Completion, bool) {
	m.polls++
	if m.polls < 4 {
		// Head check, then the two deadline polls: the envelope has not
		// landed yet.
		return Completion{}, false
	}
	return m.FakeRuntime.Completed(h)
}

func (m *midCycleEnvelope) Block(ctx context.Context, _ time.Time) error {
	// The head's wake was consumed by the deadline polls' reads and the fake
	// clock charged its completion, so no deadline arms either: a wait the
	// driver should not make waits forever. Waiting for ctx keeps the test
	// bounded and makes the wrong outcome — a run stopped by its own context
	// instead of committing the head — observable.
	<-ctx.Done()
	return ctx.Err()
}

// TestCommitHeadResamplesHeadAfterDeadlinePolls drives the sequence the
// flake hid in: an attempt whose envelope lands between the head check and
// the timedOut/nextDeadline polls. With the re-sample, the head is committed
// before Block arms; without it, the run hangs on the consumed wake and ends
// cancelled by its own context.
func TestCommitHeadResamplesHeadAfterDeadlinePolls(t *testing.T) {
	g := graphFromYAML(t, fmt.Sprintf(midCycleYAML, "block-race"))
	fake := NewFakeRuntime(time.Unix(0, 0))
	fake.Script = map[string][]Completion{"steps.slow": {Report("landed mid-cycle", 3*time.Second)}}
	rt := &midCycleEnvelope{FakeRuntime: fake}
	r, err := New(g, rt, Config{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	for cycle := 0; !r.finished; cycle++ {
		if cycle >= 60 {
			t.Fatalf("run made %d cycles without terminating:\n%s", cycle, strings.Join(r.Events(), "\n"))
		}
		progressed, err := r.Advance(ctx)
		if err != nil {
			t.Fatalf("Advance: %v\nlog:\n%s", err, strings.Join(r.Events(), "\n"))
		}
		if !progressed {
			t.Fatalf("Advance made no progress with the run unfinished:\n%s", strings.Join(r.Events(), "\n"))
		}
	}
	res := r.Result()

	if res.Status != RunSucceeded {
		t.Fatalf("status = %s, want succeeded (reason %q): the mid-cycle envelope stranded the head on a consumed wake\nlog:\n%s",
			res.Status, res.Reason, eventLog(res))
	}
	if got := len(fake.Cancels()); got != 0 {
		t.Errorf("the door was asked to cancel %d attempt(s); a committed head needs none\nlog:\n%s", got, eventLog(res))
	}
	if strings.Contains(eventLog(res), "no completable attempt") {
		t.Errorf("the run reported a door malfunction on a healthy head:\n%s", eventLog(res))
	}
}
