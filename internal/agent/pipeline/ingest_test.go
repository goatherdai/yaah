package pipeline

import (
	"context"
	"testing"
)

// ingest_test.go — the drain reports what it took, once per pass, without
// changing what it delivers (yaah-1616.7). The notice is what a view settles its
// pending steer/follow-up echo on.

func TestSteerMiddleware_IngestNoticePerNonEmptyDrain(t *testing.T) {
	ch := make(chan string, 4)
	ch <- "one"
	ch <- ""
	ch <- "two"
	var counts []int
	m := &SteerMiddleware{ch: ch, onIngest: func(n int) { counts = append(counts, n) }}

	step := &Step{}
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(step.Messages) != 2 {
		t.Fatalf("drained messages = %d, want 2 (the empty entry is skipped)", len(step.Messages))
	}
	if len(counts) != 1 || counts[0] != 2 {
		t.Fatalf("ingest notices = %v, want one notice of 2", counts)
	}

	// A pass that drains nothing must not fire a notice.
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(counts) != 1 {
		t.Fatalf("an empty drain fired a notice: %v", counts)
	}
}

func TestSteerMiddleware_NoIngestNoticeOnEmptyClosedChannel(t *testing.T) {
	ch := make(chan string, 1)
	close(ch)
	var counts []int
	m := &SteerMiddleware{ch: ch, onIngest: func(n int) { counts = append(counts, n) }}

	if _, err := m.PrepareStep(context.Background(), &Step{}); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(counts) != 0 {
		t.Fatalf("a closed empty channel fired a notice: %v", counts)
	}
}

func TestFollowupMiddleware_IngestNoticePerNonEmptyDrain(t *testing.T) {
	ch := make(chan string, 4)
	ch <- "a"
	ch <- "b"
	var counts []int
	m := &FollowupMiddleware{ch: ch, onIngest: func(n int) { counts = append(counts, n) }}

	step := &Step{}
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(step.Messages) != 2 {
		t.Fatalf("drained messages = %d, want 2", len(step.Messages))
	}
	if len(counts) != 1 || counts[0] != 2 {
		t.Fatalf("ingest notices = %v, want one notice of 2", counts)
	}
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(counts) != 1 {
		t.Fatalf("an empty drain fired a notice: %v", counts)
	}
}
