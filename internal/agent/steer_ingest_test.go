package agent

import (
	"context"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/pubsub"
)

// steer_ingest_test.go — the loop publishes the ingestion notices a view settles
// its pending steer/follow-up rows on, and publishes them must-deliver, because
// the drain is the only signal that the queued input reached the model
// (yaah-1616.7).

// subscribeIngestNotices gives a loop its own broker and a subscriber with room
// for every event the test publishes, so PublishMustDeliver never waits.
func subscribeIngestNotices(t *testing.T, loop *Loop) (*runState, <-chan Event) {
	t.Helper()
	rs := loop.newRunState()
	broker := pubsub.NewBroker[Event]()
	rs.broker = broker
	t.Cleanup(broker.Close)
	return rs, broker.Subscribe("test", 8)
}

// nextEvent reads one published event or fails the test.
func nextEvent(t *testing.T, sub <-chan Event) Event {
	t.Helper()
	select {
	case ev := <-sub:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("no event published")
		return nil
	}
}

// TestSteerIngestNoticesAreWired pins the composition seam: the notices are on
// the loop's PipelineConfig and reach the broker as their own event types.
func TestSteerIngestNoticesAreWired(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{CtxMgr: &ContextManager{}})
	rs, sub := subscribeIngestNotices(t, loop)

	cfg := rs.toPipelineConfig()
	if cfg.SteerIngested == nil {
		t.Fatal("SteerIngested is not wired into PipelineConfig")
	}
	if cfg.FollowUpIngested == nil {
		t.Fatal("FollowUpIngested is not wired into PipelineConfig")
	}

	steerEntries := []promptqueue.Entry{{ID: "q1", Text: "one"}, {ID: "q2", Text: "two"}}
	cfg.SteerIngested(steerEntries)
	if e, ok := nextEvent(t, sub).(*SteerIngestedEvent); !ok || e.Count != 2 || len(e.Entries) != 2 || e.Entries[0] != steerEntries[0] {
		t.Fatalf("steer notice = %#v, want count 2 and the supplied entries", e)
	}
	followUpEntries := []promptqueue.Entry{{ID: "q3", Text: "next"}}
	cfg.FollowUpIngested(followUpEntries)
	if e, ok := nextEvent(t, sub).(*FollowUpIngestedEvent); !ok || e.Count != 1 || len(e.Entries) != 1 || e.Entries[0] != followUpEntries[0] {
		t.Fatalf("follow-up notice = %#v, want count 1 and the supplied entries", e)
	}
}

// TestSteerIngestFlowsFromDrainToBroker is the end-to-end seam: a message queued
// on the loop's steer channel, drained by the steer middleware the loop's own
// pipeline builds, publishes SteerIngestedEvent on the loop's broker — which is
// what the TUI settles its pending row on. It uses Find("steer") rather than the
// whole pipeline so the assertion is about this seam, not about every other
// middleware's behaviour on a bare Step.
func TestSteerIngestFlowsFromDrainToBroker(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{CtxMgr: &ContextManager{}})
	rs, sub := subscribeIngestNotices(t, loop)

	ch := make(chan string, 2)
	ch <- "keep it short"
	loop.Steer = ch

	cfg := rs.toPipelineConfig()
	cfg.FollowUps = nil
	mw := pipeline.NewFromConfig(cfg).Find("steer")
	if mw == nil {
		t.Fatal("the loop's pipeline has no steer middleware")
	}
	step := &pipeline.Step{}
	if _, err := mw.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("steer PrepareStep: %v", err)
	}
	if len(step.Messages) != 1 {
		t.Fatalf("drained messages = %d, want 1", len(step.Messages))
	}
	if e, ok := nextEvent(t, sub).(*SteerIngestedEvent); !ok || e.Count != 1 {
		t.Fatalf("event published by the drain = %#v, want *SteerIngestedEvent{Count: 1}", e)
	}
}

// TestFollowUpIngestFlowsFromDrainToBroker is the follow-up counterpart.
func TestFollowUpIngestFlowsFromDrainToBroker(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{CtxMgr: &ContextManager{}})
	rs, sub := subscribeIngestNotices(t, loop)

	ch := make(chan string, 2)
	ch <- "and then check the logs"
	loop.FollowUps = ch

	cfg := rs.toPipelineConfig()
	cfg.Steer = nil
	mw := pipeline.NewFromConfig(cfg).Find("followup")
	if mw == nil {
		t.Fatal("the loop's pipeline has no followup middleware")
	}
	step := &pipeline.Step{}
	if _, err := mw.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("followup PrepareStep: %v", err)
	}
	if e, ok := nextEvent(t, sub).(*FollowUpIngestedEvent); !ok || e.Count != 1 {
		t.Fatalf("event published by the drain = %#v, want *FollowUpIngestedEvent{Count: 1}", e)
	}
}
