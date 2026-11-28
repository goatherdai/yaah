package pipeline

import (
	"context"
	"fmt"

	"github.com/goatherdai/yaah/internal/types"
)

// InlineLimitMiddleware caps the number of tool calls dispatched per
// turn. Dropped calls receive synthesized results via
// step.SynthesizedResults so every tool_call_id on the assistant
// message is answered. max <= 0 means unlimited.
type InlineLimitMiddleware struct{ max int }

func NewInlineLimitMiddleware(max int) *InlineLimitMiddleware {
	return &InlineLimitMiddleware{max: max}
}

func (m *InlineLimitMiddleware) Name() string { return "inline_limit" }

func (m *InlineLimitMiddleware) PrepareStep(ctx context.Context, step *Step) (*Step, error) {
	return step, nil
}

func (m *InlineLimitMiddleware) PostModel(ctx context.Context, msg *types.Message, step *Step) (*Step, error) {
	if m.max <= 0 || len(msg.ToolCalls) <= m.max {
		return step, nil
	}
	reason := fmt.Sprintf(
		"[dropped: this call exceeded the inline tool limit (%d per turn) and was not executed. "+
			"Break large batches into smaller turns or use the delegate tool for batch work.]",
		m.max)
	step.InlineDropped = stripCalls(msg, step, func(i int, _ types.ToolCall) stripDecision {
		if i < m.max {
			return stripDecision{keep: true}
		}
		// The call never ran and nothing was wrong with it: the engine
		// dropped it for capacity, so it is cancelled rather than failed.
		// The model still receives the explanatory result, and a replay of
		// that row settles the same way a cancelled row does.
		return stripDecision{reason: reason, outcome: types.ToolOutcomeCancelled}
	}, nil)
	return step, nil
}

func (m *InlineLimitMiddleware) PostTool(ctx context.Context, results []ToolResult, step *Step) (*Step, error) {
	return step, nil
}
