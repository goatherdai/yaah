package runner

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/goatherdai/yaah/internal/agent/events"
	"github.com/goatherdai/yaah/internal/jobs"
)

// collectSink returns a sink bound to a locked recording slice, plus an
// accessor for the delivered events.
func collectSink() (*jobs.RunnerEventSink, func() []events.Event) {
	var mu sync.Mutex
	var got []events.Event
	sink := &jobs.RunnerEventSink{}
	sink.Set(func(e events.Event) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, e)
	})
	return sink, func() []events.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]events.Event(nil), got...)
	}
}

// noopRunner stands in for makeTaskRunner's closure; the decorator treats it
// opaquely.
func noopRunner(res string, err error) func(context.Context, string, jobs.SubAgentParams) (string, error) {
	return func(context.Context, string, jobs.SubAgentParams) (string, error) {
		return res, err
	}
}

func TestDecorateRunnerEventsEmitsPairedStartEnd(t *testing.T) {
	sink, snapshot := collectSink()
	runner := decorateRunnerEvents(noopRunner("the report", nil), sink)

	res, err := runner(context.Background(), "review this diff", jobs.SubAgentParams{Role: "reviewer"})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if res != "the report" {
		t.Errorf("res = %q, want the base result passed through", res)
	}

	evts := snapshot()
	if len(evts) != 2 {
		t.Fatalf("got %d events, want exactly a start/end pair", len(evts))
	}
	start, ok := evts[0].(*events.SubAgentStartEvent)
	if !ok {
		t.Fatalf("first event is %T, want *events.SubAgentStartEvent", evts[0])
	}
	end, ok := evts[1].(*events.SubAgentEndEvent)
	if !ok {
		t.Fatalf("second event is %T, want *events.SubAgentEndEvent", evts[1])
	}
	if !strings.HasPrefix(start.SubAgentID, "rt-") {
		t.Errorf("start.SubAgentID = %q, want the rt-N convention", start.SubAgentID)
	}
	if start.Role != "reviewer" || start.Prompt != "review this diff" {
		t.Errorf("start = %+v, want role and unclipped prompt carried", start)
	}
	if end.SubAgentID != start.SubAgentID {
		t.Errorf("end.SubAgentID = %q, want it paired with start %q", end.SubAgentID, start.SubAgentID)
	}
	if end.Error != "" || end.Result != "the report" {
		t.Errorf("end = %+v, want empty error and the full result", end)
	}
	if end.Duration <= 0 {
		t.Errorf("end.Duration = %v, want positive", end.Duration)
	}
}

func TestDecorateRunnerEventsSilentWhenCallerReports(t *testing.T) {
	sink, snapshot := collectSink()
	runner := decorateRunnerEvents(noopRunner("ok", nil), sink)

	ctx := jobs.WithRunnerLifecycleReported(context.Background())
	if _, err := runner(ctx, "p", jobs.SubAgentParams{Role: "developer"}); err != nil {
		t.Fatalf("err = %v", err)
	}
	if got := snapshot(); len(got) != 0 {
		t.Fatalf("got %d events on a marked context, want none: the caller owns the lifecycle", len(got))
	}
}

func TestDecorateRunnerEventsErrorCarriesNoResult(t *testing.T) {
	sink, snapshot := collectSink()
	runner := decorateRunnerEvents(noopRunner("", context.DeadlineExceeded), sink)

	if _, err := runner(context.Background(), "p", jobs.SubAgentParams{Role: "tester"}); err == nil {
		t.Fatal("err = nil, want the base error passed through")
	}

	evts := snapshot()
	if len(evts) != 2 {
		t.Fatalf("got %d events, want the pair even on error", len(evts))
	}
	end, ok := evts[1].(*events.SubAgentEndEvent)
	if !ok {
		t.Fatalf("second event is %T, want *events.SubAgentEndEvent", evts[1])
	}
	if end.Error == "" || end.Result != "" {
		t.Errorf("end = %+v, want the error carried and no result", end)
	}
}

func TestDecorateRunnerEventsClipsPromptAndResult(t *testing.T) {
	sink, snapshot := collectSink()
	runner := decorateRunnerEvents(
		noopRunner(strings.Repeat("r", eventResultClip+500), nil), sink)

	runner(context.Background(), strings.Repeat("p", eventPromptClip+500), jobs.SubAgentParams{Role: "reviewer"})

	evts := snapshot()
	start := evts[0].(*events.SubAgentStartEvent)
	end := evts[1].(*events.SubAgentEndEvent)
	// Head keeps max bytes and appends the marker when it cuts, so the
	// total must stay within max+len(marker): a panel pass prompt carries
	// the sealed diff and the pane wants a label, not the payload.
	if len(start.Prompt) > eventPromptClip+len("…") {
		t.Errorf("prompt len = %d, want clipped to %d", len(start.Prompt), eventPromptClip)
	}
	if !strings.HasSuffix(start.Prompt, "…") {
		t.Errorf("prompt = %q…, want a cut marker", start.Prompt[:20])
	}
	if len(end.Result) > eventResultClip+len("…") {
		t.Errorf("result len = %d, want clipped to %d", len(end.Result), eventResultClip)
	}
}

func TestDecorateRunnerEventsUnboundSinkDropsQuietly(t *testing.T) {
	// No Set: the composition root has not bound a view yet. The runner
	// must not panic and must still return the base result.
	runner := decorateRunnerEvents(noopRunner("ok", nil), &jobs.RunnerEventSink{})
	res, err := runner(context.Background(), "p", jobs.SubAgentParams{Role: "analyst"})
	if err != nil || res != "ok" {
		t.Fatalf("res=%q err=%v, want a clean passthrough", res, err)
	}

	// A nil sink must behave the same.
	nilSink := decorateRunnerEvents(noopRunner("ok", nil), nil)
	if res, err := nilSink(context.Background(), "p", jobs.SubAgentParams{}); err != nil || res != "ok" {
		t.Fatalf("res=%q err=%v, want a clean passthrough with no sink", res, err)
	}
}

func TestDecorateRunnerEventsConcurrentIDsUnique(t *testing.T) {
	// The review panel fans out five passes at once; the ids they draw must
	// all differ or the pane pairs starts with the wrong ends.
	sink, snapshot := collectSink()
	runner := decorateRunnerEvents(noopRunner("ok", nil), sink)

	const n = 5
	var wg sync.WaitGroup
	wg.Add(n)
	for range n {
		go func() {
			defer wg.Done()
			if _, err := runner(context.Background(), "p", jobs.SubAgentParams{Role: "reviewer"}); err != nil {
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()

	evts := snapshot()
	if len(evts) != 2*n {
		t.Fatalf("got %d events, want %d (one pair per pass)", len(evts), 2*n)
	}
	// Per dispatch the start and end share the id (the pane pairs on it),
	// so the invariants are: every dispatch drew a distinct id, and each id
	// carries exactly one start and exactly one end — a repeated start (or
	// a start paired with the wrong end) is the mispairing this test hunts.
	starts, ends := map[string]bool{}, map[string]bool{}
	for _, e := range evts {
		switch evt := e.(type) {
		case *events.SubAgentStartEvent:
			if starts[evt.SubAgentID] {
				t.Fatalf("two starts for id %q under concurrency", evt.SubAgentID)
			}
			starts[evt.SubAgentID] = true
		case *events.SubAgentEndEvent:
			if ends[evt.SubAgentID] {
				t.Fatalf("two ends for id %q under concurrency", evt.SubAgentID)
			}
			ends[evt.SubAgentID] = true
		}
	}
	if len(starts) != n || len(ends) != n {
		t.Fatalf("got %d distinct start ids and %d end ids, want %d each", len(starts), len(ends), n)
	}
	for id := range starts {
		if !ends[id] {
			t.Fatalf("id %q started but never ended", id)
		}
	}
}

func TestRunnerEventSinkNextIDMonotonic(t *testing.T) {
	sink := &jobs.RunnerEventSink{}
	first, second := sink.NextID(), sink.NextID()
	if first == second {
		t.Fatalf("ids %q and %q collide", first, second)
	}
}
