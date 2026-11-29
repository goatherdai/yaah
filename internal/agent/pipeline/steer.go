package pipeline

import (
	"context"

	"github.com/goatherdai/yaah/internal/types"
)

// SteerMiddleware drains high-priority mid-turn steering messages.
// It does NOT own a Compactor: when steering messages were drained, it
// invokes the OnDrain hook (wired at pipeline-assembly time to the
// compaction middleware), keeping steer→compaction knowledge out of
// this file (finding D4).
type SteerMiddleware struct {
	ch      <-chan string
	onDrain DrainFunc
	// onIngest, when non-nil, is invoked once per drain pass that took at
	// least one message, with the count. It is how the session learns the
	// steer was ingested — the notice views settle a pending steer echo on
	// (yaah-1616.7). Delivery semantics are untouched: the drain timing,
	// order, and channel behaviour are exactly what they were.
	onIngest IngestFunc
}

// DrainFunc is invoked after at least one steering message was drained.
type DrainFunc func(ctx context.Context, messages []types.Message) []types.Message

// IngestFunc is invoked once a drain pass took at least one queued message,
// with how many it took.
type IngestFunc func(count int)

func (m *SteerMiddleware) Name() string { return "steer" }

func (m *SteerMiddleware) PrepareStep(ctx context.Context, step *Step) (*Step, error) {
	if m.ch == nil {
		return step, nil
	}
	// Drain all queued steer messages to avoid wakeup lag.
	ingested := 0
	for {
		select {
		case msg, ok := <-m.ch:
			if !ok {
				m.finish(ctx, step, ingested)
				return step, nil
			}
			if msg != "" {
				step.Messages = append(step.Messages, types.UserMsg("[STEER] "+msg))
				ingested++
			}
		default:
			m.finish(ctx, step, ingested)
			return step, nil
		}
	}
}

// finish runs the post-drain work for one drain pass: the compaction hook, then
// the ingestion notice. The count replaces the old `drained` flag — "at least one
// message was taken" is the same condition, and it is also what the notice
// reports, so the two can never disagree about whether a drain ingested
// anything.
func (m *SteerMiddleware) finish(ctx context.Context, step *Step, ingested int) {
	if ingested == 0 {
		return
	}
	if m.onDrain != nil {
		step.Messages = m.onDrain(ctx, step.Messages)
	}
	if m.onIngest != nil {
		m.onIngest(ingested)
	}
}

func (m *SteerMiddleware) PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error) {
	return step, nil
}

func (m *SteerMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	return step, nil
}
