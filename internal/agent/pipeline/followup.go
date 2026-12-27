package pipeline

import (
	"context"

	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/types"
)

// FollowupMiddleware drains queued follow-up messages between turns.
type FollowupMiddleware struct {
	ch    <-chan string
	queue *promptqueue.Queue
	// onIngest, when non-nil, is invoked once per drain pass that took at
	// least one message, with every entry taken — the notice a view settles its
	// pending follow-up echo on (yaah-1616.7). Delivery semantics are untouched.
	onIngest IngestFunc
}

func (m *FollowupMiddleware) Name() string { return "followup" }

func (m *FollowupMiddleware) PrepareStep(ctx context.Context, step *Step) (*Step, error) {
	if m.ch == nil && m.queue == nil {
		return step, nil
	}
	// Drain all queued follow-up messages to avoid wakeup lag. Internal channel
	// producers retain their existing delivery path and precede user queue input.
	entries := drainChannel(m.ch, step, "")
	entries = append(entries, drainQueue(m.queue, step, "")...)
	if len(entries) > 0 && m.onIngest != nil {
		m.onIngest(entries)
	}
	return step, nil
}

func (m *FollowupMiddleware) PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error) {
	return step, nil
}

func (m *FollowupMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	return step, nil
}
