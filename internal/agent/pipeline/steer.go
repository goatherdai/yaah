package pipeline

import (
	"context"

	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/types"
)

// SteerMiddleware drains high-priority mid-turn steering messages.
// It does NOT own a Compactor: when steering messages were drained, it
// invokes the OnDrain hook (wired at pipeline-assembly time to the
// compaction middleware), keeping steer→compaction knowledge out of
// this file (finding D4).
type SteerMiddleware struct {
	ch      <-chan string
	queue   *promptqueue.Queue
	onDrain DrainFunc
	// onIngest, when non-nil, is invoked once per drain pass that took at
	// least one message, with every entry taken. It is how the session learns
	// the steer was ingested — the notice views settle a pending steer echo on
	// (yaah-1616.7). Delivery semantics are untouched: the drain timing,
	// order, and channel behaviour are exactly what they were.
	onIngest IngestFunc
}

// DrainFunc is invoked after at least one steering message was drained.
type DrainFunc func(ctx context.Context, messages []types.Message) []types.Message

// IngestFunc is invoked once per drain pass that took at least one message,
// with all entries taken in delivery order. Channel-sourced entries have an
// empty ID; user-typed queue entries carry their addressable id.
type IngestFunc func(entries []promptqueue.Entry)

func (m *SteerMiddleware) Name() string { return "steer" }

func (m *SteerMiddleware) PrepareStep(ctx context.Context, step *Step) (*Step, error) {
	if m.ch == nil && m.queue == nil {
		return step, nil
	}
	// Channel input keeps its existing priority over user-typed queue input.
	entries := drainChannel(m.ch, step, "[STEER] ")
	entries = append(entries, drainQueue(m.queue, step, "[STEER] ")...)
	m.finish(ctx, step, entries)
	return step, nil
}

// drainChannel drains the legacy string channel without blocking. Empty
// messages remain ignored, as they were before entries carried ids.
func drainChannel(ch <-chan string, step *Step, prefix string) []promptqueue.Entry {
	if ch == nil {
		return nil
	}
	var entries []promptqueue.Entry
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return entries
			}
			if msg != "" {
				step.Messages = append(step.Messages, types.UserMsg(prefix+msg))
				entries = append(entries, promptqueue.Entry{Text: msg})
			}
		default:
			return entries
		}
	}
}

// drainQueue atomically takes the addressable user input and appends it after
// any channel-sourced input. Entry.Text stays unprefixed for the ingest notice;
// only the model-facing message receives prefix.
func drainQueue(queue *promptqueue.Queue, step *Step, prefix string) []promptqueue.Entry {
	if queue == nil {
		return nil
	}
	entries := queue.TakeAll()
	for _, entry := range entries {
		step.Messages = append(step.Messages, types.UserMsg(prefix+entry.Text))
	}
	return entries
}

// finish runs the post-drain work for one drain pass: the compaction hook, then
// the ingestion notice. Both use the same entry slice, so the hook runs exactly
// once when anything was taken and the notice describes the same delivery.
func (m *SteerMiddleware) finish(ctx context.Context, step *Step, entries []promptqueue.Entry) {
	if len(entries) == 0 {
		return
	}
	if m.onDrain != nil {
		step.Messages = m.onDrain(ctx, step.Messages)
	}
	if m.onIngest != nil {
		m.onIngest(entries)
	}
}

func (m *SteerMiddleware) PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error) {
	return step, nil
}

func (m *SteerMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	return step, nil
}
