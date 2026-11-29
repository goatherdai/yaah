package pipeline

import (
	"context"

	"github.com/goatherdai/yaah/internal/types"
)

// FollowupMiddleware drains queued follow-up messages between turns.
type FollowupMiddleware struct {
	ch <-chan string
	// onIngest, when non-nil, is invoked once per drain pass that took at
	// least one message, with the count — the notice a view settles its pending
	// follow-up echo on (yaah-1616.7). Delivery semantics are untouched.
	onIngest IngestFunc
}

func (m *FollowupMiddleware) Name() string { return "followup" }

func (m *FollowupMiddleware) PrepareStep(ctx context.Context, step *Step) (*Step, error) {
	if m.ch == nil {
		return step, nil
	}
	// Drain all queued follow-up messages to avoid wakeup lag.
	ingested := 0
	notify := func() {
		if ingested > 0 && m.onIngest != nil {
			m.onIngest(ingested)
		}
	}
	for {
		select {
		case msg, ok := <-m.ch:
			if !ok {
				notify()
				return step, nil
			}
			if msg != "" {
				step.Messages = append(step.Messages, types.UserMsg(msg))
				ingested++
			}
		default:
			notify()
			return step, nil
		}
	}
}

func (m *FollowupMiddleware) PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error) {
	return step, nil
}

func (m *FollowupMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	return step, nil
}
