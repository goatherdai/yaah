package pipeline

import (
	"context"
	"fmt"
	"testing"

	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/types"
)

// ingest_test.go — the drain reports what it took, once per pass, without
// changing what it delivers (yaah-1616.7). The notice is what a view settles its
// pending steer/follow-up echo on.

func TestSteerMiddleware_IngestNoticePerNonEmptyDrain(t *testing.T) {
	ch := make(chan string, 4)
	ch <- "one"
	ch <- ""
	ch <- "two"
	var batches [][]promptqueue.Entry
	m := &SteerMiddleware{ch: ch, onIngest: func(entries []promptqueue.Entry) {
		batches = append(batches, entries)
	}}

	step := &Step{}
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(step.Messages) != 2 {
		t.Fatalf("drained messages = %d, want 2 (the empty entry is skipped)", len(step.Messages))
	}
	if len(batches) != 1 || len(batches[0]) != 2 {
		t.Fatalf("ingest notices = %v, want one notice of 2", batches)
	}
	for _, entry := range batches[0] {
		if entry.ID != "" {
			t.Fatalf("channel entry carried id %q, want empty", entry.ID)
		}
	}

	// A pass that drains nothing must not fire a notice.
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("an empty drain fired a notice: %v", batches)
	}
}

func TestSteerMiddleware_NoIngestNoticeOnEmptyClosedChannel(t *testing.T) {
	ch := make(chan string, 1)
	close(ch)
	var batches [][]promptqueue.Entry
	m := &SteerMiddleware{ch: ch, onIngest: func(entries []promptqueue.Entry) {
		batches = append(batches, entries)
	}}

	if _, err := m.PrepareStep(context.Background(), &Step{}); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(batches) != 0 {
		t.Fatalf("a closed empty channel fired a notice: %v", batches)
	}
}

func TestFollowupMiddleware_IngestNoticePerNonEmptyDrain(t *testing.T) {
	ch := make(chan string, 4)
	ch <- "a"
	ch <- "b"
	var batches [][]promptqueue.Entry
	m := &FollowupMiddleware{ch: ch, onIngest: func(entries []promptqueue.Entry) {
		batches = append(batches, entries)
	}}

	step := &Step{}
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(step.Messages) != 2 {
		t.Fatalf("drained messages = %d, want 2", len(step.Messages))
	}
	if len(batches) != 1 || len(batches[0]) != 2 {
		t.Fatalf("ingest notices = %v, want one notice of 2", batches)
	}
	if _, err := m.PrepareStep(context.Background(), step); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("an empty drain fired a notice: %v", batches)
	}
}

func TestMiddleware_QueueDrainPreservesOrderAndIDs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		wantPrefix string
		new        func(ch <-chan string, queue *promptqueue.Queue, ingest IngestFunc) Middleware
	}{
		{
			name:       "steer",
			wantPrefix: "[STEER] ",
			new: func(ch <-chan string, queue *promptqueue.Queue, ingest IngestFunc) Middleware {
				return &SteerMiddleware{ch: ch, queue: queue, onIngest: ingest}
			},
		},
		{
			name: "followup",
			new: func(ch <-chan string, queue *promptqueue.Queue, ingest IngestFunc) Middleware {
				return &FollowupMiddleware{ch: ch, queue: queue, onIngest: ingest}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := make(chan string, 1)
			ch <- "channel"
			seq := 0
			queue := promptqueue.New(2, func() string {
				seq++
				return fmt.Sprintf("q%d", seq)
			})
			first, _ := queue.Enqueue("first")
			second, _ := queue.Enqueue("second")
			var got []promptqueue.Entry
			m := tc.new(ch, queue, func(entries []promptqueue.Entry) { got = entries })
			step := &Step{}
			if _, err := m.PrepareStep(context.Background(), step); err != nil {
				t.Fatalf("PrepareStep: %v", err)
			}
			want := []promptqueue.Entry{{Text: "channel"}, first, second}
			if len(got) != len(want) {
				t.Fatalf("entries = %+v, want %+v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
				}
				wantText := tc.wantPrefix + want[i].Text
				if step.Messages[i].Content != wantText {
					t.Errorf("message %d = %q, want %q", i, step.Messages[i].Content, wantText)
				}
			}
			if queue.Len() != 0 {
				t.Fatalf("queue len = %d after drain, want 0", queue.Len())
			}
		})
	}
}

func TestSteerMiddleware_QueueOnlyDrainCompactsOnce(t *testing.T) {
	queue := promptqueue.New(1, func() string { return "q1" })
	queue.Enqueue("queued")
	drains := 0
	var got []promptqueue.Entry
	m := &SteerMiddleware{
		queue: queue,
		onDrain: func(ctx context.Context, messages []types.Message) []types.Message {
			drains++
			return messages
		},
		onIngest: func(entries []promptqueue.Entry) { got = entries },
	}
	if _, err := m.PrepareStep(context.Background(), &Step{}); err != nil {
		t.Fatalf("PrepareStep: %v", err)
	}
	if drains != 1 || len(got) != 1 || got[0].ID != "q1" {
		t.Fatalf("queue-only drain = drains %d entries %+v, want 1/q1", drains, got)
	}
}
