package context

import (
	"testing"

	"github.com/goatherdai/yaah/internal/types"
)

func msg(role, content string, calls ...types.ToolCall) types.Message {
	return types.Message{Role: role, Content: content, ToolCalls: calls}
}

func TestSplitTailKeepsFinalExchangeInOversizedTurn(t *testing.T) {
	call := types.ToolCall{ID: "c1", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}
	long := make([]byte, 4000)
	for i := range long {
		long[i] = 'x'
	}
	messages := []types.Message{
		msg("system", "sys"),
		msg("user", string(long)),
		msg("assistant", "", call),
		msg("tool", string(long)),
		msg("assistant", "", types.ToolCall{ID: "c2", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}),
		msg("tool", string(long)),
	}
	split := SplitTail(messages, 10)
	if split.KeepStart <= 1 || split.KeepStart >= len(messages) {
		t.Fatalf("KeepStart = %d; want an interior split with something to summarize", split.KeepStart)
	}
	if messages[split.KeepStart].Role == "tool" {
		t.Fatalf("split leaves a tool result without its assistant call at %d", split.KeepStart)
	}
}

// TrimToCurrentUserTurn cuts a replayed history back to the current user turn so
// a provider swap onto a thinking-mode endpoint can serve it (yaah-1109).
func TestTrimToCurrentUserTurn(t *testing.T) {
	const notice = "[system] Budget notice: 1 working turn(s) remain before this run is force-ended."
	cases := []struct {
		name string
		in   []types.Message
		// canonical is the loop's own history for the turn: what the trim must
		// cut back to, without the request-only transient notices.
		canonical []types.Message
		// want is the role:content sequence of the expected result; nil means
		// "nothing to trim, the history comes back untouched with ok=false".
		want []string
	}{
		{
			name: "drops foreign turns and keeps the system prompt",
			in: []types.Message{
				msg("system", "sys"),
				msg("user", "first"),
				msg("assistant", "old answer"),
				msg("tool", "old result"),
				msg("user", "second"),
				msg("assistant", "older answer"),
				msg("user", "current"),
			},
			want: []string{"system:sys", "user:current"},
		},
		{
			name: "keeps the tool loop of the current turn intact",
			in: []types.Message{
				msg("system", "sys"),
				msg("user", "first"),
				msg("assistant", "old answer"),
				msg("user", "current"),
				msg("assistant", "", types.ToolCall{ID: "c1", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}),
				msg("tool", "result"),
			},
			want: []string{"system:sys", "user:current", "assistant:", "tool:result"},
		},
		{
			name: "a trailing budget notice is not mistaken for the request",
			in: []types.Message{
				msg("system", "sys"),
				msg("user", "first"),
				msg("assistant", "old answer"),
				msg("user", "current"),
				msg("user", notice),
			},
			canonical: []types.Message{
				msg("system", "sys"),
				msg("user", "first"),
				msg("assistant", "old answer"),
				msg("user", "current"),
			},
			want: []string{"system:sys", "user:current", "user:" + notice},
		},
		{
			// The pre-fix behavior, correct only when the loop appended no
			// transient notice: nothing better to match against.
			name: "without canonical history the final user message is the boundary",
			in: []types.Message{
				msg("system", "sys"),
				msg("user", "first"),
				msg("assistant", "old answer"),
				msg("user", "current"),
				msg("user", notice),
			},
			want: []string{"system:sys", "user:" + notice},
		},
		{
			// A mid-tool-loop turn keeps its own unsigned assistant turns; the
			// boundary is still the user message. Whether such a history is
			// safe to adopt is the caller's call (llm.Call refuses it).
			name: "a mid-tool-loop turn is cut back whole",
			in: []types.Message{
				msg("system", "sys"),
				msg("user", "first"),
				msg("assistant", "old answer"),
				msg("user", "current"),
				msg("assistant", "", types.ToolCall{ID: "c1", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}),
				msg("tool", "result"),
				msg("user", notice),
			},
			canonical: []types.Message{
				msg("system", "sys"),
				msg("user", "first"),
				msg("assistant", "old answer"),
				msg("user", "current"),
				msg("assistant", "", types.ToolCall{ID: "c1", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}),
				msg("tool", "result"),
			},
			want: []string{"system:sys", "user:current", "assistant:", "tool:result", "user:" + notice},
		},
		{
			name: "a single turn is left alone",
			in:   []types.Message{msg("system", "sys"), msg("user", "current")},
		},
		{
			name: "history without a user turn is left alone",
			in:   []types.Message{msg("system", "sys"), msg("assistant", "old answer")},
		},
		{
			name: "empty history is left alone",
			in:   nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := TrimToCurrentUserTurn(tc.in, tc.canonical)
			if tc.want == nil {
				if ok {
					t.Fatalf("ok = true, want false — nothing to trim")
				}
				if len(got) != len(tc.in) {
					t.Fatalf("len = %d, want the untouched %d", len(got), len(tc.in))
				}
				return
			}
			if !ok {
				t.Fatal("ok = false, want true")
			}
			if len(got) != len(tc.want) {
				t.Fatalf("len(trimmed) = %d, want %d (%v)", len(got), len(tc.want), tc.want)
			}
			for i, want := range tc.want {
				if got[i].Role+":"+got[i].Content != want {
					t.Errorf("message %d = %q, want %q", i, got[i].Role+":"+got[i].Content, want)
				}
			}
		})
	}
}

func TestSplitTailNormalBudget(t *testing.T) {
	messages := []types.Message{
		msg("system", "sys"),
		msg("user", "one"),
		msg("assistant", "two"),
		msg("user", "three"),
		msg("assistant", "four"),
	}
	split := SplitTail(messages, 1000)
	if split.KeepStart != 1 {
		t.Fatalf("KeepStart = %d, want 1 (all turns fit)", split.KeepStart)
	}
}

func reasoningAssistant(content string) types.Message {
	return types.Message{Role: "assistant", Content: content, ReasoningContent: "thinking"}
}

func TestProtectReasoningTurnsLimitsWindowToNewestCarriers(t *testing.T) {
	messages := []types.Message{
		msg("system", "sys"),
		msg("user", "task"),
		reasoningAssistant("a-old"), // head carrier
		msg("tool", "r1"),
		reasoningAssistant("a-mid"),
		msg("tool", "r2"),
		reasoningAssistant("a-new"),
		msg("tool", "r3"),
	}

	// Cut past the head carrier: the windowed rule keeps the two newest
	// carriers and releases the head one — the single-turn collapse fix
	// (yaah-6a6c).
	if got := ProtectReasoningTurns(messages, 5, 2); got != 4 {
		t.Errorf("keepStart = %d, want 4 (protect the two newest carriers, release the head one)", got)
	}
	// A cut that already satisfies the window passes through unchanged.
	if got := ProtectReasoningTurns(messages, 4, 2); got != 4 {
		t.Errorf("keepStart = %d, want 4 (unchanged)", got)
	}
	// Fewer carriers than the window: protect them all, rewinding to the
	// oldest carrier's turn start — the user prompt that opened the turn.
	if got := ProtectReasoningTurns(messages, 6, 5); got != 1 {
		t.Errorf("keepStart = %d, want 1 (protect every carrier when fewer than protectTurns exist; the turn start is the opening user prompt)", got)
	}
	// No reasoning at all: no adjustment.
	plain := []types.Message{msg("system", "sys"), msg("user", "u"), msg("tool", "r"), msg("tool", "r2")}
	if got := ProtectReasoningTurns(plain, 2, 2); got != 2 {
		t.Errorf("keepStart = %d, want 2 (no carriers, no protection)", got)
	}
}

func TestSnapCutPastToolResults(t *testing.T) {
	messages := []types.Message{
		msg("system", "sys"),
		reasoningAssistant("caller"), // carries calls for the tool results below
		msg("tool", "r1"),
		msg("tool", "r2"),
		reasoningAssistant("next"),
	}

	call := types.ToolCall{ID: "c1", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}
	multi := []types.Message{
		msg("system", "sys"),
		{Role: "assistant", Content: "caller", ToolCalls: []types.ToolCall{call, call, call}},
		msg("tool", "r1"),
		msg("tool", "r2"),
		msg("tool", "r3"),
		reasoningAssistant("boundary"),
	}
	if got := SnapCutPastToolResults(multi, 2); got != 5 {
		t.Errorf("keepStart = %d, want 5 (cutting between a caller and its tool results orphans them — snap to the next exchange)", got)
	}
	if got := SnapCutPastToolResults(messages, 2); got != 4 {
		t.Errorf("keepStart = %d, want 4 (both tool results skipped to the next assistant)", got)
	}
	if got := SnapCutPastToolResults(messages, 4); got != 4 {
		t.Errorf("keepStart = %d, want 4 (assistant boundaries pass through)", got)
	}
}

// A rolled-over conversation whose active turn is carried by system
// rows (compaction summary + Active task carrier) has no user-role turn for
// Turns to find. SplitTail must still keep a non-empty tail instead of
// returning len(messages) and leaving compaction nothing to preserve.
func TestSplitTailWithoutUserTurnKeepsTail(t *testing.T) {
	long := make([]byte, 4000)
	for i := range long {
		long[i] = 'x'
	}
	messages := []types.Message{
		msg("system", "identity"),
		msg("system", ActiveTaskCarrier("do the task")),
		{Role: "assistant", Content: "call", ToolCalls: []types.ToolCall{{ID: "c1", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}}},
		msg("tool", string(long)),
		{Role: "assistant", Content: "call2", ToolCalls: []types.ToolCall{{ID: "c2", Function: types.ToolCallFn{Name: "read", Arguments: "{}"}}}},
		msg("tool", string(long)),
	}
	split := SplitTail(messages, 10)
	if split.KeepStart >= len(messages) {
		t.Fatalf("KeepStart = %d (len=%d); want a non-empty preserved tail", split.KeepStart, len(messages))
	}
	if messages[split.KeepStart].Role == "tool" {
		t.Fatalf("split leaves a tool result without its assistant call at %d", split.KeepStart)
	}
}
