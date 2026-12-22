package agent

import (
	"testing"

	"github.com/goatherdai/yaah/internal/types"
)

func TestRepairOrphans_NoOrphans(t *testing.T) {
	messages := []types.Message{
		types.UserMsg("hello"),
		{Role: "assistant", Content: "hi there"},
	}
	result := repairOrphans(messages)
	if len(result) != len(messages) {
		t.Fatalf("expected %d messages, got %d", len(messages), len(result))
	}
}

func TestRepairOrphans_OrphanedResult(t *testing.T) {
	messages := []types.Message{
		types.UserMsg("hello"),
		types.ToolResultMsg("call-1", "echo", "result from echo"),
	}
	result := repairOrphans(messages)
	if len(result) != 1 {
		t.Fatalf("expected 1 message after dropping orphaned result, got %d", len(result))
	}
	if result[0].Role != "user" {
		t.Errorf("expected user message to remain, got role=%s", result[0].Role)
	}
}

func TestRepairOrphans_OrphanedCall(t *testing.T) {
	messages := []types.Message{
		types.UserMsg("run tool"),
		{
			Role: "assistant",
			ToolCalls: []types.ToolCall{
				{ID: "call-1", Type: "function", Function: types.ToolCallFn{Name: "echo", Arguments: `{}`}},
			},
		},
	}
	result := repairOrphans(messages)
	if len(result) != 3 {
		t.Fatalf("expected 3 messages (user + assistant + synthetic error), got %d", len(result))
	}
	last := result[len(result)-1]
	if last.Role != "tool" {
		t.Errorf("expected synthetic tool result, got role=%s", last.Role)
	}
	if last.ToolCallID != "call-1" {
		t.Errorf("expected tool call ID call-1, got %s", last.ToolCallID)
	}
	if last.Content == "" {
		t.Error("expected non-empty error content in synthetic result")
	}
}

// TestRepairOrphans_SyntheticBeforeFollowingMessages verifies that the
// synthesized result for an interrupted call is inserted directly after
// the assistant message that owns the call, not at the end of the
// history. Providers require tool messages to immediately follow the
// tool_calls message; appending at the end would leave a user message
// between them when the session continued after the interruption.
func TestRepairOrphans_SyntheticBeforeFollowingMessages(t *testing.T) {
	messages := []types.Message{
		types.UserMsg("run tool"),
		{
			Role: "assistant",
			ToolCalls: []types.ToolCall{
				{ID: "call-1", Type: "function", Function: types.ToolCallFn{Name: "echo", Arguments: `{}`}},
			},
		},
		types.UserMsg("next prompt after interruption"),
		{Role: "assistant", Content: "continuing"},
	}
	result := repairOrphans(messages)
	if len(result) != 5 {
		t.Fatalf("expected 5 messages (user + assistant + synthetic + user + assistant), got %d", len(result))
	}
	if result[2].Role != "tool" || result[2].ToolCallID != "call-1" {
		t.Errorf("expected synthetic result for call-1 at index 2, got role=%s id=%s", result[2].Role, result[2].ToolCallID)
	}
	if result[3].Role != "user" {
		t.Errorf("expected following user message at index 3, got role=%s", result[3].Role)
	}
}

func TestRepairOrphans_BothOrphaned(t *testing.T) {
	messages := []types.Message{
		types.UserMsg("run tool"),
		{
			Role: "assistant",
			ToolCalls: []types.ToolCall{
				{ID: "good-call", Type: "function", Function: types.ToolCallFn{Name: "echo", Arguments: `{}`}},
				{ID: "orphan-call", Type: "function", Function: types.ToolCallFn{Name: "grep", Arguments: `{}`}},
			},
		},
		types.ToolResultMsg("good-call", "echo", "result"),
		types.ToolResultMsg("bad-result", "ls", "orphaned"),
	}
	result := repairOrphans(messages)

	toolCallIDs := make(map[string]bool)
	for _, m := range result {
		if m.Role == "tool" {
			toolCallIDs[m.ToolCallID] = true
		}
	}
	if toolCallIDs["bad-result"] {
		t.Error("orphaned result (bad-result) should have been removed")
	}
	if !toolCallIDs["good-call"] {
		t.Error("good-call result should remain")
	}
	if !toolCallIDs["orphan-call"] {
		t.Error("orphan-call should have synthetic error result")
	}
}

// TestRepairOrphans_DuplicateAssistantToolCall pins the resume shape that
// produced provider 400 "tool_use ids were found without tool_result blocks
// immediately after": an assistant tool-call row persisted twice around its
// single tool result. The duplicate assistant turn is dropped so only the
// call that owns the result remains.
func TestRepairOrphans_DuplicateAssistantToolCall(t *testing.T) {
	call := types.ToolCall{
		ID:       "L79ybgNZf",
		Type:     "function",
		Function: types.ToolCallFn{Name: "watch", Arguments: `{"action":"arm"}`},
	}
	assistant := types.Message{
		Role:      "assistant",
		Content:   "CI is green on the fix.",
		ToolCalls: []types.ToolCall{call},
	}
	messages := []types.Message{
		types.UserMsg("check CI"),
		assistant,
		types.ToolResultMsg("L79ybgNZf", "watch", "armed"),
		assistant, // byte-identical persistence duplicate
		{Role: "assistant", Content: "Fixed and pushed."},
	}

	result := repairOrphans(messages)
	if len(result) != 4 {
		t.Fatalf("expected 4 messages (duplicate assistant dropped), got %d", len(result))
	}
	wantRoles := []string{"user", "assistant", "tool", "assistant"}
	for i, want := range wantRoles {
		if result[i].Role != want {
			t.Errorf("message %d: role = %q, want %q", i, result[i].Role, want)
		}
	}
	if len(result[1].ToolCalls) != 1 || result[1].ToolCalls[0].ID != "L79ybgNZf" {
		t.Errorf("surviving assistant tool calls = %+v, want [L79ybgNZf]", result[1].ToolCalls)
	}
	if result[2].ToolCallID != "L79ybgNZf" {
		t.Errorf("tool result id = %q, want L79ybgNZf", result[2].ToolCallID)
	}
	if result[3].Content != "Fixed and pushed." {
		t.Errorf("final assistant content = %q, want the next turn's text", result[3].Content)
	}
}

// A later assistant message that reuses an answered call id but carries
// different text keeps its text and drops only the duplicate call.
func TestRepairOrphans_DuplicateCallKeepsDistinctText(t *testing.T) {
	call := types.ToolCall{ID: "call-1", Type: "function", Function: types.ToolCallFn{Name: "echo"}}
	messages := []types.Message{
		{Role: "assistant", Content: "first", ToolCalls: []types.ToolCall{call}},
		types.ToolResultMsg("call-1", "echo", "ok"),
		{Role: "assistant", Content: "second", ToolCalls: []types.ToolCall{call}},
	}

	result := repairOrphans(messages)
	if len(result) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(result))
	}
	last := result[2]
	if last.Content != "second" {
		t.Errorf("content = %q, want %q", last.Content, "second")
	}
	if len(last.ToolCalls) != 0 {
		t.Errorf("duplicate call must be dropped, got %+v", last.ToolCalls)
	}
}

// Two calls sharing an id inside one assistant message keep only the first.
func TestRepairOrphans_DuplicateCallInOneMessage(t *testing.T) {
	call := types.ToolCall{ID: "call-1", Type: "function", Function: types.ToolCallFn{Name: "echo"}}
	messages := []types.Message{
		{Role: "assistant", ToolCalls: []types.ToolCall{call, call}},
		types.ToolResultMsg("call-1", "echo", "ok"),
	}

	result := repairOrphans(messages)
	if len(result) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(result))
	}
	if got := len(result[0].ToolCalls); got != 1 {
		t.Fatalf("assistant tool calls = %d, want 1", got)
	}
}

// A second result for one call is dropped; the first result wins.
func TestRepairOrphans_DuplicateToolResult(t *testing.T) {
	call := types.ToolCall{ID: "call-1", Type: "function", Function: types.ToolCallFn{Name: "echo"}}
	messages := []types.Message{
		{Role: "assistant", ToolCalls: []types.ToolCall{call}},
		types.ToolResultMsg("call-1", "echo", "first"),
		types.ToolResultMsg("call-1", "echo", "second"),
	}

	result := repairOrphans(messages)
	if len(result) != 2 {
		t.Fatalf("expected 2 messages (duplicate result dropped), got %d", len(result))
	}
	if result[1].Content != "first" {
		t.Errorf("surviving result = %q, want %q", result[1].Content, "first")
	}
}

// A result displaced behind a user message is dropped and its call gets a
// synthetic result directly after the assistant message that owns it.
func TestRepairOrphans_DisplacedResultSynthesizedInPlace(t *testing.T) {
	call := types.ToolCall{ID: "call-1", Type: "function", Function: types.ToolCallFn{Name: "echo"}}
	messages := []types.Message{
		{Role: "assistant", ToolCalls: []types.ToolCall{call}},
		types.UserMsg("interjection"),
		types.ToolResultMsg("call-1", "echo", "late"),
	}

	result := repairOrphans(messages)
	if len(result) != 3 {
		t.Fatalf("expected 3 messages (assistant, synthetic result, user), got %d", len(result))
	}
	if result[1].Role != "tool" || result[1].ToolCallID != "call-1" {
		t.Errorf("expected synthetic result for call-1 at index 1, got role=%s id=%s", result[1].Role, result[1].ToolCallID)
	}
	if result[2].Role != "user" {
		t.Errorf("expected user message at index 2, got role=%s", result[2].Role)
	}
}
