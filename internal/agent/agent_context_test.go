package agent

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/agent/pipeline"
	"github.com/goatherdai/yaah/internal/tools"
	"github.com/goatherdai/yaah/internal/types"
)

func TestPreflightTokens_emptyMessages(t *testing.T) {
	got := agentctx.PreflightTokens(nil, nil, agentctx.DefaultEstimateFactor)
	if got != 0 {
		t.Errorf("agentctx.PreflightTokens(nil, nil) = %d, want 0", got)
	}
}

func TestPreflightTokens_messagesOnly(t *testing.T) {
	msgs := []types.Message{
		types.UserMsg("hello world"),
	}
	got := agentctx.PreflightTokens(msgs, nil, agentctx.DefaultEstimateFactor)
	if got <= 0 {
		t.Errorf("preflightTokens with messages = %d, want > 0", got)
	}
}

func TestPreflightTokens_withTools(t *testing.T) {
	msgs := []types.Message{
		types.UserMsg("hello"),
	}
	tools := []types.ToolDef{
		{
			Type: "function",
			Function: types.ToolFn{
				Name:        "read",
				Description: "Read a file from disk",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
			},
		},
	}
	withTools := agentctx.PreflightTokens(msgs, tools, agentctx.DefaultEstimateFactor)
	withoutTools := agentctx.PreflightTokens(msgs, nil, agentctx.DefaultEstimateFactor)
	if withTools <= withoutTools {
		t.Errorf("preflightTokens with tools (%d) should be > without tools (%d)", withTools, withoutTools)
	}
}

func TestPreflightTokens_1_3xMultiplier(t *testing.T) {
	msgs := []types.Message{
		types.UserMsg("hello world this is a test message with some content"),
	}
	raw := float64(agentctx.MessageTokens(msgs[0]))
	got := agentctx.PreflightTokens(msgs, nil, agentctx.DefaultEstimateFactor)
	expected := int(math.Ceil(raw * agentctx.DefaultEstimateFactor))
	if got != expected {
		t.Errorf("preflightTokens = %d, want %d (raw=%v * factor=%v)", got, expected, raw, agentctx.DefaultEstimateFactor)
	}
}

func TestPreflightTokens_customFactor(t *testing.T) {
	msgs := []types.Message{
		types.UserMsg("hello"),
	}
	f1x := agentctx.PreflightTokens(msgs, nil, 1.0)
	f2x := agentctx.PreflightTokens(msgs, nil, 2.0)
	if f2x <= f1x {
		t.Errorf("2x factor (%d) should be > 1x factor (%d)", f2x, f1x)
	}
}

func TestPreflightTokens_toolEstimate(t *testing.T) {
	tools := []types.ToolDef{
		{
			Type: "function",
			Function: types.ToolFn{
				Name:        "grep",
				Description: "Search file contents using regular expressions",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"},"path":{"type":"string"}}}`),
			},
		},
	}
	got := agentctx.PreflightTokens(nil, tools, 1.0)
	if got <= 0 {
		t.Errorf("preflightTokens for tools = %d, want > 0", got)
	}
}

func TestCompactContext_continuationGuard(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}},
	}
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  100,
		EstimateFactor: 1.3}, Provider: fp,
		CompactProvider: fp,
	})

	msgs := []types.Message{
		types.SystemMsg("sys"),
	}
	for i := 0; i < 30; i++ {
		msgs = append(msgs, types.UserMsg("msg "+strings.Repeat("x", 50)))
	}
	msgs = append(msgs, types.AssistantMsg("", []types.ToolCall{{
		ID:   "c1",
		Type: "function",
		Function: types.ToolCallFn{
			Name:      "read",
			Arguments: `{"path":"/tmp"}`,
		},
	}}))
	msgs = append(msgs, types.Message{Role: "tool", ToolCallID: "c1", Name: "read", Content: "result"})
	loop.State.Messages = msgs

	loop.compactContext(context.Background(), 0.25)

	// The tail holds the whole conversation, so there is nothing to
	// summarize: the compact provider is NOT called (asking it to
	// summarize the bare template is guaranteed junk output — the live
	// yaah-l12q shape), and the pass books as skipped instead (see
	// TestCompactContext_emptyOldFitsTail). Compaction itself still
	// fires during continuation, and linkage must survive it.
	if len(fp.requests) != 0 {
		t.Errorf("compact provider called with nothing to summarize: %d requests", len(fp.requests))
	}
	if loop.State.LastCompactionMethod != "skipped" {
		t.Errorf("LastCompactionMethod = %q; want %q", loop.State.LastCompactionMethod, "skipped")
	}
	// Verify tool linkage: every assistant tool_call id has a matching tool result.
	seen := make(map[string]bool)
	for _, m := range loop.State.Messages {
		if m.Role == "tool" {
			seen[m.ToolCallID] = true
		}
	}
	for _, m := range loop.State.Messages {
		for _, tc := range m.ToolCalls {
			if !seen[tc.ID] {
				t.Errorf("orphaned tool call %q after compaction during continuation", tc.ID)
			}
		}
	}
}

func TestCompactContext_preflightEstimate(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}},
	}
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  10000,
		EstimateFactor: 1.3}, Provider: fp,
		CompactProvider: fp,
	})

	msgs := []types.Message{
		types.SystemMsg("sys"),
	}
	for i := 0; i < 30; i++ {
		msgs = append(msgs, types.UserMsg("msg "+strings.Repeat("x", 400)))
	}
	msgs = append(msgs, types.AssistantMsg("final response", nil))
	loop.State.Messages = msgs

	if loop.State.LastPromptTokens != 0 {
		t.Fatalf("expected LastPromptTokens=0 for preflight test")
	}

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	if len(loop.State.Messages) >= before {
		t.Errorf("compactContext should have compacted: before=%d, after=%d", before, len(loop.State.Messages))
	}
}

func TestCompactContext_actualTokensPreferred(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}},
	}
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  100000,
		EstimateFactor: 1.3}, State: LoopState{LastPromptTokens: 500}, Provider: fp,
		CompactProvider: fp,
	})

	msgs := []types.Message{
		types.SystemMsg("sys"),
	}
	for i := 0; i < 30; i++ {
		msgs = append(msgs, types.UserMsg("msg "+strings.Repeat("x", 50)))
	}
	msgs = append(msgs, types.AssistantMsg("final", nil))
	loop.State.Messages = msgs

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	if len(loop.State.Messages) != before {
		t.Errorf("compactContext should NOT compact when LastPromptTokens (500) < target: before=%d, after=%d", before, len(loop.State.Messages))
	}
}

func TestCompactContext_customEstimateFactor(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}},
	}

	msgs := []types.Message{
		types.SystemMsg("sys"),
	}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, types.UserMsg("msg "+strings.Repeat("x", 50)))
	}
	msgs = append(msgs, types.AssistantMsg("final", nil))

	factor1x := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  500,
		EstimateFactor: 1.0}, State: LoopState{Messages: append([]types.Message{}, msgs...)}, Provider: fp,
		CompactProvider: fp,
	})
	factor2x := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  500,
		EstimateFactor: 2.0}, State: LoopState{Messages: append([]types.Message{}, msgs...)}, Provider: fp,
		CompactProvider: fp,
	})

	est1x := agentctx.PreflightTokens(factor1x.State.Messages, nil, factor1x.Config.EstimateFactor)
	est2x := agentctx.PreflightTokens(factor2x.State.Messages, nil, factor2x.Config.EstimateFactor)

	if est2x <= est1x {
		t.Errorf("2x factor estimate (%d) should be > 1x factor estimate (%d)", est2x, est1x)
	}
}

// --- agentctx.Turns() ---

func TestTurns(t *testing.T) {
	tests := []struct {
		name     string
		messages []types.Message
		want     []agentctx.TurnRange
	}{
		{
			name:     "empty",
			messages: nil,
			want:     nil,
		},
		{
			name:     "system_only_ignored",
			messages: []types.Message{types.SystemMsg("sys")},
			want:     nil,
		},
		{
			name: "system_at_zero_ignored",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("hi"),
			},
			want: []agentctx.TurnRange{{Start: 1, End: 2}},
		},
		{
			name: "multiple_users",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("a"),
				{Role: "assistant", Content: "b"},
				{Role: "tool", ToolCallID: "c1", Content: "r"},
				types.UserMsg("c"),
				{Role: "assistant", Content: "d"},
			},
			want: []agentctx.TurnRange{{Start: 1, End: 4}, {Start: 4, End: 6}},
		},
		{
			name: "tool_results_grouped_in_turn",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("a"),
				types.AssistantMsg("", []types.ToolCall{{
					ID: "c1", Type: "function",
					Function: types.ToolCallFn{Name: "read"},
				}}),
				{Role: "tool", ToolCallID: "c1", Content: "r1"},
				{Role: "tool", ToolCallID: "c2", Content: "r2"},
				types.UserMsg("b"),
			},
			want: []agentctx.TurnRange{{Start: 1, End: 5}, {Start: 5, End: 6}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := agentctx.Turns(tt.messages)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("agentctx.Turns() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

// --- agentctx.PreserveBudget() ---

func TestPreserveBudget(t *testing.T) {
	tests := []struct {
		window int
		want   int
	}{
		{128000, 8000},  // 25% = 32000, clamped to max
		{4000, 2000},    // 25% = 1000, clamped to min
		{100, 2000},     // tiny window -> min floor
		{1000000, 8000}, // huge window -> max cap
		{24000, 6000},   // 25% = 6000, within range
		{16000, 4000},   // 25% = 4000, within range
		{0, 2000},       // zero window -> min floor
	}
	for _, tt := range tests {
		got := agentctx.PreserveBudget(tt.window)
		if got != tt.want {
			t.Errorf("agentctx.PreserveBudget(%d) = %d, want %d", tt.window, got, tt.want)
		}
	}
}

// --- agentctx.SplitTail() / agentctx.SplitTurn() ---

func bigUserMsg(label string) types.Message {
	// ~100 tokens (400 chars / 4)
	return types.UserMsg(label + strings.Repeat("x", 400))
}

func TestSplitTail_keepsRecentTurns(t *testing.T) {
	// system + 5 user turns, each ~20 tokens (80 chars). budget fits 3 turns.
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < 5; i++ {
		msgs = append(msgs, types.UserMsg("u"+strings.Repeat("x", 76))) // ~19 tokens
	}
	split := agentctx.SplitTail(msgs, 60) // fits 3 turns
	// keepStart should land at the 3rd turn from the end: index 3.
	if split.KeepStart != 3 {
		t.Errorf("keepStart = %d, want 3 (3 most recent turns preserved)", split.KeepStart)
	}
}

func TestSplitTail_budgetExceeded(t *testing.T) {
	// system + 3 turns of (user + assistant), each ~100 tokens. budget fits ~1.5 turns.
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < 3; i++ {
		msgs = append(msgs, bigUserMsg("u"))                                   // ~100 tokens
		msgs = append(msgs, types.AssistantMsg(strings.Repeat("y", 400), nil)) // ~100 tokens
	}
	split := agentctx.SplitTail(msgs, 150)
	if split.KeepStart < 1 || split.KeepStart >= len(msgs) {
		t.Errorf("keepStart = %d out of expected range [1, %d)", split.KeepStart, len(msgs))
	}
	// The tail must be strictly smaller than the full conversation (something summarized).
	if split.KeepStart <= 1 {
		t.Errorf("keepStart = %d, expected some turns summarized", split.KeepStart)
	}
}

func TestSplitTail_toolCallLinkage(t *testing.T) {
	// Two turns. Turn 1 has a tool-call/result pair and is large; turn 2 is small.
	// Budget fits only turn 2, so the split lands at turn 2's user message — the
	// tool-call/result pair in turn 2 is never split.
	msgs := []types.Message{
		types.SystemMsg("sys"),
		bigUserMsg("u1"), // idx 1
		types.AssistantMsg(strings.Repeat("a", 400), []types.ToolCall{{ // idx 2
			ID: "c1", Type: "function", Function: types.ToolCallFn{Name: "read"},
		}}),
		{Role: "tool", ToolCallID: "c1", Content: strings.Repeat("r", 400)}, // idx 3
		types.UserMsg("u2"), // idx 4
		types.AssistantMsg("", []types.ToolCall{{ // idx 5
			ID: "c2", Type: "function", Function: types.ToolCallFn{Name: "write"},
		}}),
		{Role: "tool", ToolCallID: "c2", Content: "ok"}, // idx 6
	}
	split := agentctx.SplitTail(msgs, 100) // turn 2 (~30 tokens) fits, turn 1 (~300) does not
	if split.KeepStart != 4 {
		t.Fatalf("keepStart = %d, want 4 (turn 2 boundary)", split.KeepStart)
	}
	// Verify the kept tail has the tool-call AND its result together (no orphan).
	tail := msgs[split.KeepStart:]
	hasCall, hasResult := false, false
	for _, m := range tail {
		for _, tc := range m.ToolCalls {
			if tc.ID == "c2" {
				hasCall = true
			}
		}
		if m.Role == "tool" && m.ToolCallID == "c2" {
			hasResult = true
		}
	}
	if !hasCall || !hasResult {
		t.Errorf("tool-call/result pair split: hasCall=%v hasResult=%v", hasCall, hasResult)
	}
}

func TestSplitTail_userAnchor(t *testing.T) {
	// The most recent user message must always be in the preserved tail when it
	// fits within the budget.
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < 5; i++ {
		msgs = append(msgs, bigUserMsg("u"))
		msgs = append(msgs, types.AssistantMsg("ok", nil))
	}
	lastUserIdx := len(msgs) - 2            // last user before final assistant
	split := agentctx.SplitTail(msgs, 8000) // large budget keeps the last turn
	if split.KeepStart > lastUserIdx {
		t.Errorf("keepStart = %d > lastUserIdx %d: most recent user summarized away",
			split.KeepStart, lastUserIdx)
	}
}

func TestSplitTail_singleTurnTooLarge(t *testing.T) {
	// One turn (single user at idx 1) followed by large assistant messages.
	// splitTurn must find the earliest suffix that fits the budget.
	msgs := []types.Message{
		types.SystemMsg("sys"),                            // idx 0
		types.UserMsg("u"),                                // idx 1 (~10 tokens)
		types.AssistantMsg(strings.Repeat("a", 400), nil), // idx 2 (~100)
		types.AssistantMsg(strings.Repeat("b", 400), nil), // idx 3 (~100)
		types.AssistantMsg(strings.Repeat("c", 400), nil), // idx 4 (~100)
		types.AssistantMsg(strings.Repeat("d", 400), nil), // idx 5 (~100)
	}
	split := agentctx.SplitTail(msgs, 250) // fits last ~2.5 assistant messages
	if split.KeepStart <= 1 {
		t.Errorf("keepStart = %d, expected split within the oversized turn", split.KeepStart)
	}
}

func TestSplitTail_systemProtection(t *testing.T) {
	// Even with a budget of 0, keepStart must never drop below 1 (system prompt).
	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("u1"),
		types.AssistantMsg("a1", nil),
		types.UserMsg("u2"),
	}
	split := agentctx.SplitTail(msgs, 0)
	if split.KeepStart < 1 {
		t.Errorf("keepStart = %d, must be >= 1 (system protection)", split.KeepStart)
	}
}

func TestSplitTail_noUserMessages(t *testing.T) {
	// No user-role turn (a post-rollover transcript carries the task as a
	// system carrier) -> the non-system conversation is still the active
	// turn, so it all fits the budget and stays kept.
	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.AssistantMsg("a1", nil),
		types.AssistantMsg("a2", nil),
	}
	split := agentctx.SplitTail(msgs, 1000)
	if split.KeepStart != 1 {
		t.Errorf("keepStart = %d, want 1 (keep the whole non-system tail)", split.KeepStart)
	}
}

func TestSplitTurn_emptyOrSingleMessage(t *testing.T) {
	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("u"),
		types.AssistantMsg("a", nil),
	}
	if got := agentctx.SplitTurn(msgs, agentctx.TurnRange{Start: 1, End: 1}, 100); got != -1 {
		t.Errorf("agentctx.SplitTurn(empty turn) = %d, want -1", got)
	}
	if got := agentctx.SplitTurn(msgs, agentctx.TurnRange{Start: 1, End: 2}, 100); got != -1 {
		t.Errorf("agentctx.SplitTurn(single message turn) = %d, want -1", got)
	}
	if got := agentctx.SplitTurn(msgs, agentctx.TurnRange{Start: 1, End: 3}, 0); got != -1 {
		t.Errorf("agentctx.SplitTurn(zero budget) = %d, want -1", got)
	}
}

func TestSplitTurn_findsEarliestFittingSuffix(t *testing.T) {
	// Turn spans idx 1..6 (5 messages). Budget fits the last 3 messages (idx 3,4,5).
	msgs := []types.Message{
		types.SystemMsg("sys"),                            // idx 0
		types.UserMsg("u"),                                // idx 1 (turn start)
		types.AssistantMsg(strings.Repeat("a", 400), nil), // idx 2 (~100)
		types.AssistantMsg(strings.Repeat("b", 400), nil), // idx 3 (~100)
		types.AssistantMsg(strings.Repeat("c", 400), nil), // idx 4 (~100)
		types.AssistantMsg(strings.Repeat("d", 400), nil), // idx 5 (~100)
	}
	// Budget 300 fits exactly messages[3..6) (300 tokens) but not messages[2..6) (400).
	got := agentctx.SplitTurn(msgs, agentctx.TurnRange{Start: 1, End: 6}, 300)
	if got != 3 {
		t.Errorf("splitTurn = %d, want 3 (earliest fitting suffix)", got)
	}
}

// --- compactContext integration tests ---

// largeConversation builds a system + N user turns of ~2000 chars each
// (enough that n=30 exceeds the 8K-token preserve budget), ending with an
// assistant message so the conversation is not mid-tool-loop.
func largeConversation(n int) []types.Message {
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < n; i++ {
		// ~2000 chars per message so n=30 exceeds the 8K-token preserve
		// budget and SplitTail has older turns to summarize.
		msgs = append(msgs, types.UserMsg("msg "+strings.Repeat("x", 2000)))
	}
	msgs = append(msgs, types.AssistantMsg("final response", nil))
	return msgs
}

func TestCompactContext_structuredSummary(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "## Goal\n- do the thing"},
				FinishReason: "stop",
			}},
		}},
	}
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  10000,
		EstimateFactor: 1.3}, State: LoopState{Messages: largeConversation(30)}, Provider: fp,
		CompactProvider: fp,
	})
	// Seed a stale note so the pass-start reset is pinned, not just the
	// write paths (yaah-qar8): a new pass must clear what the last one
	// recorded.
	loop.State.LastCompactionNote = "stale note"

	loop.compactContext(context.Background(), 0.25)

	if len(fp.requests) == 0 {
		t.Fatal("expected compact provider to be called")
	}
	if loop.State.LastCompactionNote != "" {
		t.Errorf("LastCompactionNote = %q; a pass that produced a summary must record none (yaah-qar8)", loop.State.LastCompactionNote)
	}
	prompt := fp.requests[0].Messages[0].Content
	for _, want := range []string{"## Goal", "## Progress", "## Key Decisions", "## Next Steps", "## Relevant Files"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("compact prompt missing structured section %q", want)
		}
	}
}

func TestCompactContext_budgetSplit(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}},
	}
	msgs := largeConversation(30)
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  10000,       // preserveBudget = 2500
		EstimateFactor: 1.3}, State: LoopState{Messages: msgs}, Provider: fp,
		CompactProvider: fp,
	})

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	// Token-budgeted split must reduce the message count (not a fixed keepCount).
	if len(loop.State.Messages) >= before {
		t.Errorf("expected compaction to reduce messages: before=%d after=%d", before, len(loop.State.Messages))
	}
	// The preserved tail must be within the preserve budget (2500 tokens + overhead).
	// Allow generous slack for the summary system message and message flooring.
	tailTokens := 0
	for _, m := range loop.State.Messages {
		tailTokens += agentctx.MessageTokens(m)
	}
	if tailTokens > 4000 {
		t.Errorf("preserved tail too large: %d tokens (budget 2500)", tailTokens)
	}
}

func TestCompactContext_toolLinkagePreserved(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}},
	}
	// A conversation with several turns, the last two containing tool-call/result
	// pairs that must survive compaction intact.
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < 10; i++ {
		msgs = append(msgs, types.UserMsg(strings.Repeat("x", 400)))
		msgs = append(msgs, types.AssistantMsg(strings.Repeat("y", 400), nil))
	}
	// Last two turns carry tool calls.
	msgs = append(msgs, types.UserMsg("run the tests"))
	msgs = append(msgs, types.AssistantMsg("", []types.ToolCall{{
		ID: "t1", Type: "function", Function: types.ToolCallFn{Name: "bash", Arguments: `{}`},
	}}))
	msgs = append(msgs, types.Message{Role: "tool", ToolCallID: "t1", Name: "bash", Content: "all passed"})

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  10000,
		EstimateFactor: 1.3}, State: LoopState{Messages: msgs}, Provider: fp,
		CompactProvider: fp,
	})

	loop.compactContext(context.Background(), 0.25)

	// Every assistant tool_call id in the compacted messages must have a
	// matching tool result message after it.
	seen := make(map[string]bool)
	for _, m := range loop.State.Messages {
		if m.Role == "tool" {
			seen[m.ToolCallID] = true
		}
	}
	for _, m := range loop.State.Messages {
		for _, tc := range m.ToolCalls {
			if !seen[tc.ID] {
				t.Errorf("orphaned tool call %q: no matching tool result after compaction", tc.ID)
			}
		}
	}
}

func TestCompactContext_recompaction(t *testing.T) {
	fp := &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "updated summary"},
				FinishReason: "stop",
			}},
		}},
	}
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  10000,
		EstimateFactor: 1.3}, State: LoopState{PreviousSummary: "## Goal\n- prior goal",
		Messages: largeConversation(30)}, Provider: fp,
		CompactProvider: fp,
	})

	loop.compactContext(context.Background(), 0.25)

	if len(fp.requests) == 0 {
		t.Fatal("expected compact provider to be called")
	}
	prompt := fp.requests[0].Messages[0].Content
	for _, want := range []string{"Update the anchored summary", "<previous-summary>", "## Goal\n- prior goal"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("re-compaction prompt missing %q", want)
		}
	}
}

func TestCompactContext_cacheSubtraction(t *testing.T) {
	summary := func() *types.ChatResponse {
		return &types.ChatResponse{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}
	}
	msgs := largeConversation(30)

	// Loop WITHOUT cache: LastPromptTokens=3000 > target(2500) -> compacts.
	noCache := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow: 10000}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens: 3000}, Provider: &fakeProvider{responses: []*types.ChatResponse{summary()}},
	})
	// Loop WITH cache: effective = 2000-1500 = 500 < target(2500), and raw
	// = 2000 < target(2500) -> both triggers under threshold, skips.
	withCache := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow: 10000}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens:        2000,
		LastPromptIncludesCache: true, LastCachedPromptTokens: 1500}, Provider: &fakeProvider{responses: []*types.ChatResponse{summary()}},
	})

	noCache.compactContext(context.Background(), 0.25)
	withCache.compactContext(context.Background(), 0.25)

	if len(noCache.State.Messages) >= len(msgs) {
		t.Errorf("uncached loop should have compacted: before=%d after=%d",
			len(msgs), len(noCache.State.Messages))
	}
	if len(withCache.State.Messages) != len(msgs) {
		t.Errorf("cached loop should NOT have compacted: before=%d after=%d",
			len(msgs), len(withCache.State.Messages))
	}
}

// summaryProvider returns a fakeProvider that responds to compaction with a
// fixed summary, used by the dual-trigger tests below.
func summaryProvider() *fakeProvider {
	return &fakeProvider{
		responses: []*types.ChatResponse{{
			Choices: []types.Choice{{
				Message:      types.Message{Role: "assistant", Content: "summary"},
				FinishReason: "stop",
			}},
		}},
	}
}

func TestCompactContext_rawTriggerFires(t *testing.T) {
	// A heavily-cached conversation: effective tokens (10k) are well under the
	// cost target (64k floor), but raw tokens (60k) exceed the raw latency
	// target (50k = 0.5 * 100k). The raw trigger must fire compaction.
	msgs := largeConversation(30)
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow: 100000}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens:        60000,
		LastPromptIncludesCache: true, LastCachedPromptTokens: 50000}, Provider: summaryProvider(),

	// effective = 10000 < 64000 target
	})

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	if len(loop.State.Messages) >= before {
		t.Errorf("raw trigger should have compacted: before=%d after=%d", before, len(loop.State.Messages))
	}
}

func TestCompactContext_bothTriggersUnderThreshold(t *testing.T) {
	// Both effective tokens (5k) and raw tokens (20k) are under their targets
	// (64k cost floor, 25k raw = 0.25 * 100k). Compaction must be skipped.
	msgs := largeConversation(30)
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow: 100000}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens:        20000,
		LastPromptIncludesCache: true, LastCachedPromptTokens: 15000}, Provider: summaryProvider(),

	// effective = 5000
	})

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	if len(loop.State.Messages) != before {
		t.Errorf("neither trigger met; should NOT compact: before=%d after=%d", before, len(loop.State.Messages))
	}
}

func TestCompactContext_messageCountTrigger(t *testing.T) {
	// Token thresholds are NOT met, but message count exceeds
	// CompactMaxMessages. Compaction must fire via the message-count guard.
	msgs := largeConversation(60)
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:      100000,
		CompactMaxMessages: 50}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens: 10000}, Provider: summaryProvider(),

	// well under target (25000)
	})

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	if len(loop.State.Messages) >= before {
		t.Errorf("message-count trigger should compact: before=%d after=%d", before, len(loop.State.Messages))
	}
}

func TestCompactContext_messageCountDisabled(t *testing.T) {
	// CompactMaxMessages=0 disables the message-count guard. Even with many
	// messages, compaction must not fire when token thresholds are under.
	msgs := largeConversation(60)
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:      100000,
		CompactMaxMessages: 0}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens: 10000}, Provider: summaryProvider(),
	})

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	if len(loop.State.Messages) != before {
		t.Errorf("message-count disabled; should NOT compact: before=%d after=%d", before, len(loop.State.Messages))
	}
}

func TestCompactContext_latchSelfResetsOnGrowth(t *testing.T) {
	// Two prior ineffective compactions latched the guard off, and the last
	// attempt left context at lastCompactionTokens. The context has since
	// grown well beyond 1.5x, so the latch must self-reset and compaction
	// must proceed despite ineffectiveCompactions >= 2. Without the
	// self-reset the guard returns early and compaction stays dead — the
	// catch-22 seen in long sessions (0 compaction spans across 30 traces).
	msgs := largeConversation(30) // ~3k estimated tokens
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow: 100000}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens:       70000,                                                               // effective/raw well above targets
		LastCachedPromptTokens: 0, IneffectiveCompactions: 2, LastCompactionTokens: 1000}, Provider: summaryProvider(),

	// grew from 1k -> ~3k (>= 1.5x) → self-reset
	})

	before := len(loop.State.Messages)
	loop.compactContext(context.Background(), 0.25)

	if len(loop.State.Messages) >= before {
		t.Errorf("latch should self-reset on context growth and compact: before=%d after=%d", before, len(loop.State.Messages))
	}
	if loop.State.IneffectiveCompactions >= 2 {
		t.Errorf("ineffectiveCompactions should have been cleared, still %d", loop.State.IneffectiveCompactions)
	}
}

func TestCompactContext_rawThresholdConfigurable(t *testing.T) {
	// Same raw token count (60k) with two different RawCompactionThreshold
	// values. Default (0.5 -> target 50k) fires; a high threshold (0.9 ->
	// target 90k) does not. This proves the field controls the raw trigger.
	msgs := largeConversation(30)

	defaultThreshold := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow: 100000}, State: LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens:        60000,
		LastPromptIncludesCache: true, LastCachedPromptTokens: 55000}, Provider: summaryProvider(),

	// effective = 5000 < 64000
	})
	highThreshold := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:          100000,
		RawCompactionThreshold: 0.9}, State: // rawTarget = 90000
	LoopState{Messages: append([]types.Message{}, msgs...),
		LastPromptTokens:        60000,
		LastPromptIncludesCache: true, LastCachedPromptTokens: 55000}, Provider: summaryProvider(),
	})

	beforeDefault := len(defaultThreshold.State.Messages)
	beforeHigh := len(highThreshold.State.Messages)
	defaultThreshold.compactContext(context.Background(), 0.25)
	highThreshold.compactContext(context.Background(), 0.25)

	if len(defaultThreshold.State.Messages) >= beforeDefault {
		t.Errorf("default raw threshold (0.5) should fire: before=%d after=%d",
			beforeDefault, len(defaultThreshold.State.Messages))
	}
	if len(highThreshold.State.Messages) != beforeHigh {
		t.Errorf("high raw threshold (0.9) should NOT fire: before=%d after=%d",
			beforeHigh, len(highThreshold.State.Messages))
	}
}

// --- agentctx.EstimatePayloadBytes() / payload-size guard ---

func TestEstimatePayloadBytes_emptyIsZero(t *testing.T) {
	if got := agentctx.EstimatePayloadBytes(nil, nil); got != 0 {
		t.Errorf("agentctx.EstimatePayloadBytes(nil, nil) = %d, want 0", got)
	}
}

func TestEstimatePayloadBytes_accountsForAllFields(t *testing.T) {
	msgs := []types.Message{
		{
			Role:             "assistant",
			Content:          strings.Repeat("x", 100),
			ReasoningContent: strings.Repeat("x", 200),
			ToolCalls: []types.ToolCall{{
				ID:   "0123456789", // 10 chars
				Type: "function",
				Function: types.ToolCallFn{
					Name:      "read", // 4 chars
					Arguments: strings.Repeat("x", 50),
				},
			}},
		},
	}
	tools := []types.ToolDef{{
		Type: "function",
		Function: types.ToolFn{
			Name:        "read", // 4 chars
			Description: strings.Repeat("x", 30),
			Parameters:  json.RawMessage(strings.Repeat("x", 40)),
		},
	}}

	got := agentctx.EstimatePayloadBytes(msgs, tools)
	// message: 100 content + 200 reasoning + 50 args + 4 name + 10 id = 364
	// tools:   30 description + 40 parameters + 4 name = 74
	want := 364 + 74
	if got != want {
		t.Errorf("estimatePayloadBytes = %d, want %d", got, want)
	}
}

func TestPayloadGuard_oversizedPayloadCompacts(t *testing.T) {
	// Build a conversation whose serialized payload exceeds agentctx.MaxPayloadBytes,
	// then verify compaction (the guard's remediation) brings it back under.
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < 40; i++ {
		msgs = append(msgs, types.UserMsg(strings.Repeat("x", 40000)))
		msgs = append(msgs, types.AssistantMsg(strings.Repeat("y", 1000), nil))
	}

	before := agentctx.EstimatePayloadBytes(msgs, nil)
	if before <= agentctx.MaxPayloadBytes {
		t.Fatalf("test setup: payload %d should exceed agentctx.MaxPayloadBytes %d", before, agentctx.MaxPayloadBytes)
	}

	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow:  200000,
		EstimateFactor: 1.3}, State: LoopState{Messages: msgs}, Provider: summaryProvider(),
	})
	loop.compactContext(context.Background(), 0.25)

	after := agentctx.EstimatePayloadBytes(loop.State.Messages, nil)
	if after >= before {
		t.Errorf("compaction should reduce oversized payload: before=%d after=%d", before, after)
	}
	if after > agentctx.MaxPayloadBytes {
		t.Errorf("post-compaction payload %d still exceeds agentctx.MaxPayloadBytes %d", after, agentctx.MaxPayloadBytes)
	}
}

// --- prepareRequestMessages tests (merged from agent_reasoning_test.go) ---

func assistantWithReasoning(content, reasoning string) types.Message {
	return types.Message{Role: "assistant", Content: content, ReasoningContent: reasoning}
}

func TestPrepareRequestMessages_preservesReasoning(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{})
	loop.CtxMgr = &ContextManager{}
	loop.CtxMgr.EnsurePruner()

	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("u1"),
		assistantWithReasoning("a1", "reason-1"),
		types.UserMsg("u2"),
		assistantWithReasoning("a2", "reason-2"),
		types.UserMsg("u3"),
		assistantWithReasoning("a3", "reason-3"),
	}

	expected := map[string]string{}
	for _, m := range msgs {
		if m.Role == "assistant" {
			expected[m.Content] = m.ReasoningContent
		}
	}

	out := loop.prepareRequestMessages(msgs)

	for _, m := range out {
		if m.Role == "assistant" {
			want := expected[m.Content]
			if m.ReasoningContent != want {
				t.Errorf("assistant %q: reasoning = %q, want %q", m.Content, m.ReasoningContent, want)
			}
			delete(expected, m.Content)
		}
	}
	if len(expected) > 0 {
		t.Errorf("missing assistant messages in output: %v", contentKeys(expected))
	}
}

func TestPrepareRequestMessages_doesNotMutateInput(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{})
	loop.CtxMgr = &ContextManager{}
	loop.CtxMgr.EnsurePruner()

	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("u1"),
		assistantWithReasoning("a1", "reason-1"),
	}

	_ = loop.prepareRequestMessages(msgs)

	if msgs[2].ReasoningContent != "reason-1" {
		t.Errorf("stored history mutated: idx 2 reasoning = %q, want %q", msgs[2].ReasoningContent, "reason-1")
	}
}

func TestPrepareRequestMessages_toolLinkageUntouched(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{})
	loop.CtxMgr = &ContextManager{}
	loop.CtxMgr.EnsurePruner()

	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("u1"),
		types.Message{
			Role:             "assistant",
			ReasoningContent: "reason",
			ToolCalls: []types.ToolCall{{
				ID: "c1", Type: "function", Function: types.ToolCallFn{Name: "read"},
			}},
		},
		{Role: "tool", ToolCallID: "c1", Name: "read", Content: "result"},
		types.UserMsg("u2"),
	}

	out := loop.prepareRequestMessages(msgs)

	if len(out) != len(msgs) {
		t.Fatalf("message count changed: before=%d after=%d", len(msgs), len(out))
	}
	if out[2].ReasoningContent != "reason" {
		t.Errorf("reasoning should be preserved, got %q", out[2].ReasoningContent)
	}
	if len(out[2].ToolCalls) != 1 || out[2].ToolCalls[0].ID != "c1" {
		t.Errorf("tool call lost: %#v", out[2].ToolCalls)
	}
	if out[3].Role != "tool" || out[3].ToolCallID != "c1" {
		t.Errorf("tool result lost: %#v", out[3])
	}
}

func TestMessageTokens_countsReasoning(t *testing.T) {
	withoutReasoning := types.Message{Role: "assistant", Content: ""}
	withReasoning := types.Message{Role: "assistant", Content: "", ReasoningContent: repeatChars(400)}

	base := agentctx.MessageTokens(withoutReasoning)
	withR := agentctx.MessageTokens(withReasoning)

	if withR <= base {
		t.Errorf("messageTokens should count reasoning: without=%d with=%d", base, withR)
	}
	if withR != 100 {
		t.Errorf("messageTokens with 400 chars reasoning = %d, want 100", withR)
	}
}

func contentKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func repeatChars(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'x'
	}
	return string(b)
}

func TestProtectReasoningTurns(t *testing.T) {
	tests := []struct {
		name          string
		messages      []types.Message
		keepStart     int
		protectTurns  int
		wantKeepStart int
	}{
		{
			name: "no reasoning to protect",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				types.AssistantMsg("a1", nil),
				types.UserMsg("u2"),
				types.AssistantMsg("a2", nil),
			},
			keepStart:     3,
			protectTurns:  2,
			wantKeepStart: 3,
		},
		{
			name: "protects one reasoning message in oldMsgs",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.UserMsg("u2"),
				types.AssistantMsg("a2", nil),
			},
			keepStart:     4, // only last user turn is kept, a1's reasoning would be lost
			protectTurns:  1,
			wantKeepStart: 1, // must include the u1→a1 turn
		},
		{
			name: "window satisfied — older reasoning turns are droppable",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.UserMsg("u2"),
				assistantWithReasoning("a2", "reason-2"),
			},
			keepStart:     3, // u2→a2 turn is kept, includes reasoning
			protectTurns:  1,
			wantKeepStart: 3, // the window is satisfied; a1's turn is history now
		},
		{
			name: "all-reasoning history does not rewind to the oldest turn",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.UserMsg("u2"),
				assistantWithReasoning("a2", "reason-2"),
				types.UserMsg("u3"),
				assistantWithReasoning("a3", "reason-3"),
				types.UserMsg("u4"),
				assistantWithReasoning("a4", "reason-4"),
			},
			keepStart:     7, // only the last turn is kept (one reasoning message)
			protectTurns:  2,
			wantKeepStart: 5, // pull in the third turn only — the window, not all history
		},
		{
			name: "both reasoning turns pulled into the window",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.UserMsg("u2"),
				assistantWithReasoning("a2", "reason-2"),
				types.UserMsg("u3"),
				types.AssistantMsg("a3", nil),
			},
			keepStart:     6, // only a3 is kept, no reasoning
			protectTurns:  2,
			wantKeepStart: 1, // both a1 and a2 are inside the two-turn window
		},
		{
			name: "protectTurns=0 returns input unchanged",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
			},
			keepStart:     2,
			protectTurns:  0,
			wantKeepStart: 2,
		},
		{
			name: "tool loop — absent user message does not rewind to the prompt",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.ToolResultMsg("call-1", "bash", "out-1"),
				assistantWithReasoning("a2", "reason-2"),
				types.ToolResultMsg("call-2", "bash", "out-2"),
				assistantWithReasoning("a3", "reason-3"),
			},
			keepStart:     6, // only the last assistant is kept
			protectTurns:  2,
			wantKeepStart: 4, // a2's own index — not the single user prompt at 1
		},
		{
			name: "protect multiple reasoning turns",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.UserMsg("u2"),
				assistantWithReasoning("a2", "reason-2"),
				types.UserMsg("u3"),
				types.AssistantMsg("a3", nil),
			},
			keepStart:     6, // only a3 is kept, no reasoning
			protectTurns:  2,
			wantKeepStart: 1, // both a1 and a2 have reasoning, must go back to u1
		},
		{
			name: "protectTurns exceeds available reasoning",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.UserMsg("u2"),
				types.AssistantMsg("a2", nil),
			},
			keepStart:     4,
			protectTurns:  5,
			wantKeepStart: 1, // only one reasoning exists, protect it
		},
		{
			name: "partial coverage — one in keepMsgs one in oldMsgs",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
				types.UserMsg("u2"),
				assistantWithReasoning("a2", "reason-2"),
				types.UserMsg("u3"),
				types.AssistantMsg("a3", nil),
			},
			keepStart:     5, // u3→a3 in keepMsgs, no reasoning there
			protectTurns:  2,
			wantKeepStart: 1, // need 2 reasoning turns → pull in a1's and a2's turns
		},
		{
			name: "keepStart at boundary — nothing to protect",
			messages: []types.Message{
				types.SystemMsg("sys"),
				types.UserMsg("u1"),
				assistantWithReasoning("a1", "reason-1"),
			},
			keepStart:     1,
			protectTurns:  1,
			wantKeepStart: 1, // already covers everything
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := agentctx.ProtectReasoningTurns(tt.messages, tt.keepStart, tt.protectTurns)
			if got != tt.wantKeepStart {
				t.Errorf("ProtectReasoningTurns = %d, want %d", got, tt.wantKeepStart)
			}
		})
	}
}

// TestForceCompact_ReportsSummaryAndMethod pins yaah-v378.5: the manual
// :compact command renders what the summarizer produced, so ForceCompact
// must report the summary and the path that produced it. A trim fallback
// (no summary at all) must be visible as such, never as a stale summary
// from a previous pass.
func TestForceCompact_ReportsSummaryAndMethod(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{
		Config: LoopConfig{
			SystemPrompt:  "test prompt",
			ContextWindow: 4000,
			CompactModel:  "test",
		},
		Provider:        &fakeProvider{},
		Registry:        tools.NewRegistry(),
		CompactProvider: summarizerFake(),
	})
	loop.State.Messages = []types.Message{types.SystemMsg("test prompt")}
	for i := 0; i < 20; i++ {
		loop.State.Messages = append(loop.State.Messages,
			types.UserMsg("message "+strings.Repeat("x", 400)),
			types.AssistantMsg("response "+strings.Repeat("y", 400), nil))
	}

	res := loop.ForceCompact(context.Background(), 0.0)

	if res.Method != "single" {
		t.Errorf("Method = %q, want %q", res.Method, "single")
	}
	if !strings.Contains(res.Summary, "SUMMARY of earlier conversation") {
		t.Errorf("Summary = %q, want the produced summary", res.Summary)
	}
	if res.IneffectiveNote != "" {
		t.Errorf("IneffectiveNote = %q; an effective pass carries none", res.IneffectiveNote)
	}
	if len(loop.State.Messages) >= 41 {
		t.Errorf("compaction did not reduce the conversation: %d messages", len(loop.State.Messages))
	}
}

// TestForceCompact_ReportsIneffectiveNote pins yaah-qar8: a manual pass
// whose summarizer failed reports the pass's own note in
// CompactionResult.IneffectiveNote — with an empty summary that note IS
// the honest done-line the :compact command prints.
func TestForceCompact_ReportsIneffectiveNote(t *testing.T) {
	loop := newTestLoopFromSpec(loopSpec{
		Config: LoopConfig{
			SystemPrompt:  "test prompt",
			ContextWindow: 4000,
			CompactModel:  "test",
		},
		Provider:        &fakeProvider{},
		Registry:        tools.NewRegistry(),
		CompactProvider: &fakeProvider{maxFails: 100, failErr: errors.New("summarizer down")},
	})
	loop.State.Messages = []types.Message{types.SystemMsg("test prompt")}
	for i := 0; i < 20; i++ {
		loop.State.Messages = append(loop.State.Messages,
			types.UserMsg("message "+strings.Repeat("x", 400)),
			types.AssistantMsg("response "+strings.Repeat("y", 400), nil))
	}

	res := loop.ForceCompact(context.Background(), 0.0)

	if res.Method != "trim" {
		t.Errorf("Method = %q, want %q", res.Method, "trim")
	}
	if res.Summary != "" {
		t.Errorf("Summary = %q, want empty on the trim fallback", res.Summary)
	}
	if !strings.Contains(res.IneffectiveNote, "old messages trimmed") {
		t.Errorf("IneffectiveNote = %q, want the trim fallback's own note", res.IneffectiveNote)
	}
}

// TestCompactContext_emptyOldFitsTail: the whole conversation fits the
// preserve tail while the message-count trigger forces the pass (token
// estimates stay under target — window 4000, ~270 estimated tokens), so
// this exercises the CompactMaxMessages path that motivated the guard.
// There is nothing to summarize, so the compact provider is not called
// (yaah-l12q: a bare-template request is guaranteed junk output), and no
// summary may install over unchanged history — that grew context (kilo
// review, yaah-pcd2). The pass books as "skipped" and counts toward the
// anti-thrash guard.
func TestCompactContext_emptyOldFitsTail(t *testing.T) {
	p := summaryProvider()
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, types.UserMsg("msg "+strings.Repeat("x", 30)))
	}
	loop := newTestLoopFromSpec(loopSpec{Config: LoopConfig{CompactModel: "test",
		ContextWindow: 4000, CompactMaxMessages: 5},
		State: LoopState{Messages: msgs}, Provider: p})

	before := len(loop.State.Messages)
	beforeContent := make([]string, before)
	for i, m := range loop.State.Messages {
		beforeContent[i] = m.Content
	}

	loop.compactContext(context.Background(), 0.25)

	if got := len(loop.State.Messages); got != before {
		t.Errorf("summary installed over unchanged history: before=%d after=%d", before, got)
	}
	for i, m := range loop.State.Messages {
		if m.Content != beforeContent[i] {
			t.Errorf("message %d changed during an empty-old compaction", i)
			break
		}
	}
	if len(p.requests) != 0 {
		t.Errorf("compact provider call count = %d; want 0 (nothing to summarize — bare-template requests are junk)", len(p.requests))
	}
	if loop.State.LastCompactionMethod != "skipped" {
		t.Errorf("LastCompactionMethod = %q; want %q", loop.State.LastCompactionMethod, "skipped")
	}
	if loop.State.IneffectiveCompactions != 1 {
		t.Errorf("IneffectiveCompactions = %d; want 1 (no-op pass must book)", loop.State.IneffectiveCompactions)
	}
	if loop.State.LastCompactionNote != "nothing to summarize — conversation fits the preserve budget" {
		t.Errorf("LastCompactionNote = %q; want the skipped pass's own note (yaah-qar8)", loop.State.LastCompactionNote)
	}
}

// TestEnsurePruner_PushesPressureBudget pins the wiring yaah-waxn.3 depends
// on, at BOTH seams that can supply the context window:
//
//   - construction: the window is already on the ContextManager when the
//     pruner is built, so NewPruner receives it;
//   - push: a pruner was attached before the window was known — the case
//     SetPressure exists for, because the gate would otherwise stay unarmed
//     and every threshold in pruner.go would be dead code.
//
// The push half is the one a regression actually hits: dropping SetPressure
// leaves the construction half green.
func TestEnsurePruner_PushesPressureBudget(t *testing.T) {
	msgs := []types.Message{types.UserMsg("small prompt")}

	t.Run("window known at construction", func(t *testing.T) {
		cases := []struct {
			name      string
			window    int
			fraction  float64
			wantLimit int
			wantGated bool
		}{
			{"window arms the gate", 200000, 0, 70000, true},
			{"configured fraction is honoured", 100000, 0.2, 20000, true},
			{"negative fraction disables the gate", 200000, -1, 0, false},
			{"no window leaves the gate off", 0, 0, 0, false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cm := &ContextManager{
					ContextWindow:         tc.window,
					PrunePressureFraction: tc.fraction,
				}
				cm.EnsurePruner()
				stats := cm.Pruner.Mark(msgs, "test")
				if stats.PressureLimit != tc.wantLimit {
					t.Fatalf("PressureLimit = %d, want %d (window %d, fraction %v)",
						stats.PressureLimit, tc.wantLimit, tc.window, tc.fraction)
				}
				if stats.BelowPressure != tc.wantGated {
					t.Fatalf("BelowPressure = %v, want %v", stats.BelowPressure, tc.wantGated)
				}
			})
		}
	})

	t.Run("pruner attached before the window is known", func(t *testing.T) {
		cm := &ContextManager{Pruner: pipeline.NewPruner(pipeline.PruneConfig{})}
		cm.EnsurePruner()
		if got := cm.Pruner.Mark(msgs, "test").PressureLimit; got != 0 {
			t.Fatalf("precondition: gate should be off while the window is unknown, got limit %d", got)
		}

		cm.ContextWindow = 200_000
		cm.EnsurePruner()
		stats := cm.Pruner.Mark(msgs, "test")
		if want := 70000; stats.PressureLimit != want || !stats.BelowPressure {
			t.Fatalf("EnsurePruner did not push the window to the attached pruner: limit=%d below=%v, want %d/true",
				stats.PressureLimit, stats.BelowPressure, want)
		}

		// And the configured fraction must ride the same push, not just the
		// window, or a non-default fraction would be silently ignored on this
		// path.
		cm.PrunePressureFraction = 0.2
		cm.EnsurePruner()
		if want := 40000; cm.Pruner.Mark(msgs, "test").PressureLimit != want {
			t.Fatalf("configured fraction not pushed to the attached pruner: limit=%d, want %d",
				cm.Pruner.Mark(msgs, "test").PressureLimit, want)
		}
	})
}
