package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	agentctx "github.com/goatherdai/yaah/internal/agent/context"
	"github.com/goatherdai/yaah/internal/types"
)

// bigToolResult builds a tool-result message with enough content to exceed
// a given token estimate (tokens * 4 chars).
func bigToolResult(id, name string, tokens int) types.Message {
	return types.ToolResultMsg(id, name, fmt.Sprintf("x-%s-%s", id, repeat("x", tokens*4)))
}

func repeat(s string, n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, 0, len(s)*n)
	for i := 0; i < n; i++ {
		b = append(b, s...)
	}
	return string(b)
}

// turn builds a minimal user/assistant/tool triple for one tool call.
func turn(callID, toolName string, tokens int) []types.Message {
	return []types.Message{
		types.UserMsg("do something"),
		types.AssistantMsg("", []types.ToolCall{{
			ID:       callID,
			Type:     "function",
			Function: types.ToolCallFn{Name: toolName, Arguments: "{}"},
		}}),
		bigToolResult(callID, toolName, tokens),
	}
}

func TestPruner_ProtectWindow(t *testing.T) {
	// ProtectTokens high enough that nothing exceeds it → nothing marked.
	p := NewPruner(PruneConfig{
		ProtectTokens: 1_000_000,
		MinReclaim:    1,
		MinTurns:      1,
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, turn("c1", "read", 1000)...)
	msgs = append(msgs, types.UserMsg("again"))
	msgs = append(msgs, turn("c2", "read", 1000)...)
	msgs = append(msgs, types.UserMsg("end"))

	stats := p.Mark(msgs, "post_tool")
	if stats.Committed {
		t.Fatalf("expected no commit within protect window, got %+v", stats)
	}
	if stats.Marked != 0 {
		t.Errorf("expected 0 marked, got %d", stats.Marked)
	}
	if p.IsPruned("c1") || p.IsPruned("c2") {
		t.Errorf("nothing should be pruned within protect window")
	}
}

func TestPruner_MarksBeyondWindow(t *testing.T) {
	// Protect window large enough to hold exactly one 500-token result, so
	// the most recent is shielded while older ones exceed the window.
	p := NewPruner(PruneConfig{
		ProtectTokens: 600,
		MinReclaim:    10,
		MinTurns:      1,
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	// several turns; older tool results exceed the protect window
	msgs = append(msgs, turn("c1", "read", 500)...)
	msgs = append(msgs, types.UserMsg("u2"))
	msgs = append(msgs, turn("c2", "read", 500)...)
	msgs = append(msgs, types.UserMsg("u3"))
	msgs = append(msgs, turn("c3", "read", 500)...)
	msgs = append(msgs, types.UserMsg("end"))

	stats := p.Mark(msgs, "post_tool")
	if !stats.Committed {
		t.Fatalf("expected commit, got %+v", stats)
	}
	if stats.Marked == 0 {
		t.Fatalf("expected at least one marked beyond window, got %+v", stats)
	}
	// The most recent tool (c3, 500 tokens) fits within the 600-token
	// protect window → not pruned. c1 and c2 push total past the window.
	if p.IsPruned("c3") {
		t.Errorf("most recent tool result should be protected, but was pruned: %+v", stats)
	}
	if !p.IsPruned("c1") {
		t.Errorf("oldest tool result should be pruned: %+v", stats)
	}
}

// TestPruner_MinReclaim: candidates exist but reclaim < MinReclaim → not committed.
func TestPruner_MinReclaim(t *testing.T) {
	p := NewPruner(PruneConfig{
		ProtectTokens: 100,
		MinReclaim:    1_000_000, // impossibly high
		MinTurns:      1,
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, turn("c1", "read", 500)...)
	msgs = append(msgs, types.UserMsg("end"))

	stats := p.Mark(msgs, "post_tool")
	if stats.Candidates == 0 {
		t.Fatalf("expected candidates to exist, got %+v", stats)
	}
	if stats.Committed {
		t.Errorf("should not commit when reclaim < MinReclaim, got %+v", stats)
	}
	if p.IsPruned("c1") {
		t.Errorf("should not prune when not committed")
	}
}

func TestPruner_MinTurns(t *testing.T) {
	// The last MinTurns turn-units (user messages OR assistant messages with
	// tool calls) are never marked. With MinTurns=2 and the new counting,
	// the last iteration's user + assistant(tool_calls) = 2 units are
	// protected. Older iterations' tool results are eligible.
	p := NewPruner(PruneConfig{
		ProtectTokens: 1, // tiny so everything would otherwise be eligible
		MinReclaim:    1,
		MinTurns:      2,
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	// turn 1 (oldest)
	msgs = append(msgs, types.UserMsg("u1"))
	msgs = append(msgs, turn("c1", "read", 5000)[1:]...) // drop the turn()'s leading user
	// turn 2
	msgs = append(msgs, types.UserMsg("u2"))
	msgs = append(msgs, turn("c2", "read", 5000)[1:]...)
	// turn 3 (most recent)
	msgs = append(msgs, types.UserMsg("u3"))
	msgs = append(msgs, turn("c3", "read", 5000)[1:]...)

	stats := p.Mark(msgs, "post_tool")
	// MinTurns=2 protects the last 2 turn-units: user("u3") + assistant(c3).
	// Turns 1 and 2 tool results are eligible → 2 marked.
	if stats.Marked != 2 {
		t.Errorf("expected 2 marked (turns 1 and 2), got %d: %+v", stats.Marked, stats)
	}
	if !p.IsPruned("c1") || !p.IsPruned("c2") {
		t.Errorf("older turns' tool results should be pruned: c1=%v c2=%v", p.IsPruned("c1"), p.IsPruned("c2"))
	}
	if p.IsPruned("c3") {
		t.Errorf("most recent turn's tool result must be protected by MinTurns=2")
	}
}

func TestPruner_ProtectedTools(t *testing.T) {
	p := NewPruner(PruneConfig{
		ProtectTokens:  1,
		MinReclaim:     1,
		MinTurns:       1,
		ProtectedTools: map[string]bool{"skill": true},
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, turn("c1", "skill", 5000)...) // protected
	msgs = append(msgs, turn("c2", "read", 5000)...)  // eligible
	msgs = append(msgs, types.UserMsg("end"))

	stats := p.Mark(msgs, "post_tool")
	if stats.ProtectedSkipped == 0 {
		t.Errorf("expected the skill tool result to be skipped as protected")
	}
	if p.IsPruned("c1") {
		t.Errorf("skill tool result must never be pruned")
	}
	if !p.IsPruned("c2") {
		t.Errorf("read tool result beyond window should be pruned")
	}
}

func TestPruner_AlreadyPrunedSkipped(t *testing.T) {
	p := NewPruner(PruneConfig{
		ProtectTokens: 1,
		MinReclaim:    1,
		MinTurns:      1,
	})
	p.pruned["c_boundary"] = true

	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, turn("c_old", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("u"))
	msgs = append(msgs, turn("c_boundary", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("end"))

	stats := p.Mark(msgs, "post_tool")
	if !p.IsPruned("c_boundary") {
		t.Error("pre-marked boundary should remain pruned")
	}
	if !p.IsPruned("c_old") {
		t.Errorf("walk should continue past already-pruned boundary; c_old should be marked: %+v", stats)
	}
}

func TestPruner_SummaryBoundary(t *testing.T) {
	// A non-index-0 system message (compaction summary) terminates the walk.
	p := NewPruner(PruneConfig{
		ProtectTokens: 1,
		MinReclaim:    1,
		MinTurns:      1,
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("real system prompt")) // index 0 — not a boundary
	msgs = append(msgs, turn("c_old", "read", 5000)...)
	msgs = append(msgs, types.SystemMsg("Previous conversation summary: ...")) // boundary
	msgs = append(msgs, types.UserMsg("after summary"))
	msgs = append(msgs, turn("c_new", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("end"))

	stats := p.Mark(msgs, "post_tool")
	if p.IsPruned("c_old") {
		t.Errorf("tool result before summary boundary must not be pruned: %+v", stats)
	}
}

func TestPruner_Filter_StubsMarkedOnly(t *testing.T) {
	p := NewPruner(PruneConfig{
		ProtectTokens: 1,
		MinReclaim:    1,
		MinTurns:      1,
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, turn("c_old", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("u"))
	msgs = append(msgs, turn("c_new", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("end"))

	p.Mark(msgs, "post_tool")

	out := p.Filter(msgs)
	if len(out) != len(msgs) {
		t.Fatalf("Filter changed message count: %d vs %d", len(out), len(msgs))
	}
	for i, m := range out {
		orig := msgs[i]
		if m.Role != orig.Role {
			t.Errorf("msg[%d] role changed: %q vs %q", i, m.Role, orig.Role)
		}
		if m.Name != orig.Name {
			t.Errorf("msg[%d] name changed: %q vs %q", i, m.Name, orig.Name)
		}
		if m.ToolCallID != orig.ToolCallID {
			t.Errorf("msg[%d] tool_call_id changed: %q vs %q", i, m.ToolCallID, orig.ToolCallID)
		}
		if m.Role == "tool" && p.IsPruned(m.ToolCallID) {
			if m.Content == orig.Content {
				t.Errorf("pruned tool %q content not stubbed", m.ToolCallID)
			}
		}
	}
}

func TestPruner_Filter_FastPath(t *testing.T) {
	p := NewPruner(DefaultPruneConfig())
	msgs := []types.Message{types.SystemMsg("sys"), types.UserMsg("hi")}
	out := p.Filter(msgs)
	// Nothing pruned → must return the same slice header (no allocation).
	if &out[0] != &msgs[0] {
		t.Errorf("fast path should return the input slice unchanged (same backing array)")
	}
}

func TestPruner_Filter_DoesNotMutateInput(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 1, MinReclaim: 1, MinTurns: 1})
	msgs := []types.Message{types.SystemMsg("sys")}
	msgs = append(msgs, turn("c1", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("end"))
	p.Mark(msgs, "post_tool")

	origContent := ""
	for _, m := range msgs {
		if m.ToolCallID == "c1" {
			origContent = m.Content
		}
	}
	_ = p.Filter(msgs)

	for _, m := range msgs {
		if m.ToolCallID == "c1" && m.Content != origContent {
			t.Errorf("Filter mutated the input slice content for c1")
		}
	}
}

func TestPruner_Reset(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 1, MinReclaim: 1, MinTurns: 1})
	msgs := []types.Message{types.SystemMsg("sys")}
	msgs = append(msgs, turn("c1", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("end"))
	stats := p.Mark(msgs, "post_tool")
	if stats.Marked == 0 {
		t.Fatalf("precondition: expected something marked")
	}
	cumBefore := p.Stats().CumMarked

	p.Reset()

	if p.IsPruned("c1") {
		t.Errorf("Reset should clear the pruned set")
	}
	if s := p.Stats(); s.TotalMarked != 0 {
		t.Errorf("TotalMarked after reset should be 0, got %d", s.TotalMarked)
	} else if s.CumMarked != cumBefore {
		t.Errorf("cumulative marked should survive reset: got %d want %d", s.CumMarked, cumBefore)
	}
	// Filter after reset is identity (fast path).
	out := p.Filter(msgs)
	if &out[0] != &msgs[0] {
		t.Errorf("Filter after Reset should be identity")
	}
}

func TestPruner_ConcurrentSafe(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 1, MinReclaim: 1, MinTurns: 1})
	msgs := []types.Message{types.SystemMsg("sys")}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, turn(fmt.Sprintf("c%d", i), "read", 500)...)
		msgs = append(msgs, types.UserMsg("u"))
	}
	msgs = append(msgs, types.UserMsg("end"))

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = p.Mark(msgs, "post_tool")
			_ = p.Filter(msgs)
			_ = p.Stats()
		}()
	}
	wg.Wait()
	// No panic / race under -race is the assertion.
}

// TestPruner_DefaultsPruneRealisticVolume reproduces the production slowdown:
// a realistic session accumulates many moderate tool results (~25k tokens
// across 10 turns). With the shipped defaults the pruner must actually commit
// a prune — if it does not (candidates=0 / reclaimed=0 every call, as seen
// across 407 prune spans in real traces), context grows unbounded. This test
// pins the defaults low enough that realistic volume triggers a prune.
func TestPruner_DefaultsPruneRealisticVolume(t *testing.T) {
	p := NewPruner(DefaultPruneConfig())
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	for i := 0; i < 10; i++ {
		msgs = append(msgs, turn(fmt.Sprintf("c%d", i), "read", 2500)...)
	}
	msgs = append(msgs, types.UserMsg("end"))

	stats := p.Mark(msgs, "post_tool")
	if !stats.Committed {
		t.Fatalf("pruner should commit on realistic tool volume with defaults, got %+v", stats)
	}
	if stats.ReclaimedTokens == 0 {
		t.Fatalf("pruner should reclaim tokens with defaults, got %+v", stats)
	}
	if stats.Marked == 0 {
		t.Fatalf("expected at least one tool result marked, got %+v", stats)
	}
}

// TestPruner_SinglePromptMultiIteration reproduces the TUI/one-shot bug:
// a session with ONE user message followed by many assistant+tool iterations.
// The old MinTurns logic counted only user messages, so the pruner never
// activated (turns never reached 2). The fix counts assistant messages with
// tool calls as turns too.
func TestPruner_SinglePromptMultiIteration(t *testing.T) {
	cfg := DefaultPruneConfig()
	// The protect window is narrowed on purpose. The session below holds
	// ~15k tokens of tool output, which the shipped 20000-token window
	// shields in full — and that shielding is the policy, not a bug. The
	// property THIS test exists for is that one prompt with many tool
	// iterations can prune at all (the old turn counting never fired there),
	// so the window is narrowed to make the property observable instead of
	// deleting or weakening the test.
	cfg.ProtectTokens = 5000
	p := NewPruner(cfg)
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, types.UserMsg("do the task"))
	// Simulate 8 iterations: assistant(tool_calls) + tool_result, no new user msgs
	for i := 0; i < 8; i++ {
		msgs = append(msgs, types.AssistantMsg("", []types.ToolCall{{
			ID:       fmt.Sprintf("c%d", i),
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: "{}"},
		}}))
		msgs = append(msgs, bigToolResult(fmt.Sprintf("c%d", i), "read", 2500))
	}

	stats := p.Mark(msgs, "post_tool")
	if stats.Candidates == 0 {
		t.Fatalf("single-prompt multi-iteration session must produce candidates, got %+v", stats)
	}
	if !stats.Committed {
		t.Fatalf("pruner should commit in single-prompt session, got %+v", stats)
	}
	if stats.ReclaimedTokens == 0 {
		t.Fatalf("pruner should reclaim tokens, got %+v", stats)
	}
}

func TestPruner_DefaultConfig(t *testing.T) {
	p := NewPruner(PruneConfig{}) // all zero → defaults applied
	if p.cfg.ProtectTokens != defaultPruneProtectTokens {
		t.Errorf("ProtectTokens default not applied: %d", p.cfg.ProtectTokens)
	}
	if p.cfg.MinReclaim != defaultPruneMinReclaim {
		t.Errorf("MinReclaim default not applied: %d", p.cfg.MinReclaim)
	}
	if p.cfg.MinTurns != defaultPruneMinTurns {
		t.Errorf("MinTurns default not applied: %d", p.cfg.MinTurns)
	}
	if !p.cfg.ProtectedTools["skill"] {
		t.Errorf("ProtectedTools default should include 'skill'")
	}
	if !p.cfg.ProtectedTools["delegate"] {
		t.Errorf("ProtectedTools default should include 'delegate'")
	}
	// The pressure gate is off without a window, but the fraction default is
	// applied eagerly so a window arriving later (SetPressure / EnsurePruner)
	// finds the shipped policy rather than a zero value.
	if p.cfg.ContextWindow != 0 {
		t.Errorf("ContextWindow default should be 0 (gate disabled), got %d", p.cfg.ContextWindow)
	}
	if p.cfg.PressureFraction != defaultPrunePressureFraction {
		t.Errorf("PressureFraction default not applied: %v", p.cfg.PressureFraction)
	}
}

// TestPruner_ProtectsNewestBatch pins yaah-e3qs acceptance #1: a batch of
// four tool results in the newest turn is never stubbed, even while an older
// result is pruned.
func TestPruner_ProtectsNewestBatch(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 100, MinReclaim: 1, MinTurns: 1})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, turn("c_old", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("current task"))

	calls := make([]types.ToolCall, 4)
	for i := range calls {
		calls[i] = types.ToolCall{
			ID:       fmt.Sprintf("c%d", i),
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: fmt.Sprintf(`{"filePath":"f%d.go"}`, i)},
		}
	}
	msgs = append(msgs, types.AssistantMsg("", calls))
	for i := range calls {
		msgs = append(msgs, bigToolResult(calls[i].ID, "read", 5000))
	}

	stats := p.Mark(msgs, "post_tool")
	if !stats.Committed {
		t.Fatalf("expected older result to commit a prune, got %+v", stats)
	}
	if !p.IsPruned("c_old") {
		t.Errorf("older tool result should be pruned")
	}
	for i := range calls {
		if p.IsPruned(calls[i].ID) {
			t.Errorf("newest batch result %q must not be pruned", calls[i].ID)
		}
	}
}

// TestPruner_ShrinkRetainsExcerptAndIdentity pins yaah-e3qs acceptance #2 and
// #3: the replacement names the tool + primary argument, keeps the first and
// last lines, and reports the original byte count.
func TestPruner_ShrinkRetainsExcerptAndIdentity(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 1, MinReclaim: 1, MinTurns: 1})

	var lines []string
	for i := 0; i < 100; i++ {
		lines = append(lines, fmt.Sprintf("line-%02d: %s", i, repeat("x", 40)))
	}
	content := strings.Join(lines, "\n")

	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("read the file"),
		types.AssistantMsg("", []types.ToolCall{{
			ID:       "c1",
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: `{"filePath":"src/main.go"}`},
		}}),
		types.ToolResultMsg("c1", "read", content),
		types.UserMsg("thanks"),
	}

	if stats := p.Mark(msgs, "post_tool"); !stats.Committed {
		t.Fatalf("expected commit, got %+v", stats)
	}
	out := p.Filter(msgs)
	var got string
	for _, m := range out {
		if m.ToolCallID == "c1" {
			got = m.Content
		}
	}
	if got == content {
		t.Fatal("pruned result was not shrunk")
	}
	for _, want := range []string{
		"pruned",
		"read",
		"src/main.go",
		fmt.Sprintf("%d bytes", len(content)),
		"line-00",
		"line-99",
		"lines omitted",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("shrunk result missing %q:\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "[output pruned") {
		head := got
		if len(head) > 40 {
			head = head[:40]
		}
		t.Errorf("notice should lead the replacement, got %q", head)
	}
}

// TestPruner_SmallResultNotPruned keeps cheap results out of the pruned set:
// stubbing a small result costs more than keeping it and forces a refetch.
func TestPruner_SmallResultNotPruned(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 1, MinReclaim: 1, MinTurns: 1})
	small := repeat("x", pruneMinResultTokens*4-100)

	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("read"),
		types.AssistantMsg("", []types.ToolCall{{
			ID:       "c1",
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: `{"filePath":"small.go"}`},
		}}),
		types.ToolResultMsg("c1", "read", small),
		types.UserMsg("next"),
	}

	stats := p.Mark(msgs, "post_tool")
	if stats.Candidates != 0 || p.IsPruned("c1") {
		t.Errorf("small result should not be a prune candidate, got %+v", stats)
	}
}

// TestPruner_MinReclaimUsesNetExcerptCost pins the accounting fix: a result
// just above the pruning floor can have a large full estimate but save very
// little after its excerpt is substituted. MinReclaim must see the net saving.
func TestPruner_MinReclaimUsesNetExcerptCost(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 1, MinReclaim: 100, MinTurns: 1})
	content := repeat("x", pruneMinResultTokens*4) // exactly at the floor

	msgs := []types.Message{
		types.SystemMsg("sys"),
		types.UserMsg("read"),
		types.AssistantMsg("", []types.ToolCall{{
			ID:       "c1",
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: `{"filePath":"f.go"}`},
		}}),
		types.ToolResultMsg("c1", "read", content),
		types.UserMsg("next"),
	}

	stats := p.Mark(msgs, "post_tool")
	if stats.Committed || p.IsPruned("c1") {
		t.Fatalf("net reclaim below MinReclaim must not commit, got %+v", stats)
	}
	if stats.ReclaimedTokens >= len(content)/4 {
		t.Errorf("ReclaimedTokens should be net of excerpt cost: got %d, full estimate %d",
			stats.ReclaimedTokens, len(content)/4)
	}
}

// TestExcerpt_LineAlignsByteCappedEdges (yaah-was9.13): when the byte caps
// cut the head or tail mid-line, the partial line is dropped — every
// surviving fragment in the stub is a complete original record, and the
// omission count still accounts for all lines.
func TestExcerpt_LineAlignsByteCappedEdges(t *testing.T) {
	originals := make(map[string]bool, 40)
	var sb strings.Builder
	for i := 0; i < 40; i++ {
		line := fmt.Sprintf("id-%02d %s", i, strings.Repeat("x", 90))
		originals[line] = true
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(line)
	}

	got := excerpt(sb.String())

	kept, omitted := 0, 0
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "lines omitted") {
			trimmed := strings.TrimSuffix(strings.TrimPrefix(line, "[... "), " lines omitted ...]")
			n, err := fmt.Sscan(trimmed, &omitted)
			if err != nil || n != 1 {
				t.Fatalf("unparsable omission marker %q", line)
			}
			continue
		}
		if !originals[line] {
			t.Errorf("excerpt line is not a complete original record: %q", line)
		}
		kept++
	}
	if kept+omitted != 40 {
		t.Errorf("kept %d lines + %d omitted = %d, want 40", kept, omitted, kept+omitted)
	}
}

// TestByteExcerpt_LineAlignsCuts (yaah-was9.13): the byte-shaped excerpt
// backs its cuts off to whole lines whenever the content has record
// structure — the mid-line fragments that manufactured phantom bead IDs
// came through this path.
func TestByteExcerpt_LineAlignsCuts(t *testing.T) {
	originals := make(map[string]bool, 10)
	var sb strings.Builder
	for i := 0; i < 10; i++ {
		line := fmt.Sprintf("row-%d %s", i, strings.Repeat("y", 90))
		originals[line] = true
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(line)
	}

	got := byteExcerpt(sb.String())

	sawMarker := false
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "bytes omitted") {
			sawMarker = true
			continue
		}
		if !originals[line] {
			t.Errorf("byteExcerpt line is not a complete original record: %q", line)
		}
	}
	if !sawMarker {
		t.Error("byteExcerpt lost its omission marker")
	}
}

// TestByteExcerpt_SingleLineKeepsRuneCut: a single huge line has no record
// structure to align to; the rune-boundary cut stays and both sides remain
// exact substrings of the original.
// TestExcerpt_SingleLineJSONKeepsWholeElements pins yaah-pnv1: a minified
// list result must stay parseable, with whole records on both sides of the
// omission marker rather than half-cut `"id":...` fragments.
func TestExcerpt_SingleLineJSONKeepsWholeElements(t *testing.T) {
	items := make([]map[string]any, 0, 12)
	for i := 0; i < 12; i++ {
		items = append(items, map[string]any{
			"id":    fmt.Sprintf("yaah-%03d", i),
			"title": "a title long enough to give the element some real weight " + strings.Repeat("x", 90),
		})
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	if len(content) <= pruneInlineMaxBytes {
		t.Fatalf("fixture is only %d bytes", len(content))
	}

	got := excerpt(content)
	if !json.Valid([]byte(got)) {
		t.Fatalf("pruned single-line JSON is not valid JSON: %s", got)
	}
	var parsed []any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("decode pruned JSON: %v", err)
	}
	if len(parsed) >= len(items) || len(parsed) < 3 {
		t.Fatalf("pruned JSON has %d elements, want a small head+tail of %d", len(parsed), len(items))
	}
	rows := make([]map[string]any, 0, len(parsed))
	sawMarker := false
	for _, element := range parsed {
		if marker, ok := element.(string); ok {
			sawMarker = strings.Contains(marker, "elements") && strings.Contains(marker, "omitted")
			continue
		}
		row, ok := element.(map[string]any)
		if !ok {
			t.Fatalf("pruned element is neither a whole object nor the marker: %v", element)
		}
		rows = append(rows, row)
	}
	if !sawMarker {
		t.Errorf("pruned array has no omission marker: %s", got)
	}
	for _, want := range []int{0, len(items) - 1} {
		id := items[want]["id"]
		found := false
		for _, row := range rows {
			if row["id"] == id {
				found = true
			}
		}
		if !found {
			t.Errorf("pruned excerpt dropped element %d (%v)", want, id)
		}
	}
	if got == content {
		t.Error("excerpt did not bound a large single-line JSON result")
	}
}

func TestExcerpt_SingleLineJSONObjectKeepsWholeFields(t *testing.T) {
	obj := make(map[string]any)
	for i := 0; i < 20; i++ {
		obj[fmt.Sprintf("field_%02d", i)] = strings.Repeat("v", 120)
	}
	raw, _ := json.Marshal(obj)
	got := excerpt(string(raw))
	if !json.Valid([]byte(got)) {
		t.Fatalf("pruned object is not valid JSON: %s", got)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("decode pruned object: %v", err)
	}
	sawMarker := false
	for key := range parsed {
		if strings.Contains(key, "omitted") {
			sawMarker = true
		}
	}
	if !sawMarker {
		t.Errorf("pruned object has no omission marker: %v", parsed)
	}
	if len(parsed) >= len(obj) {
		t.Errorf("pruned object has %d fields, want fewer than %d", len(parsed), len(obj))
	}
}

func TestExcerpt_JSONMarkerAvoidsExistingField(t *testing.T) {
	obj := map[string]any{"__omitted__": "a real value"}
	for i := 0; i < 15; i++ {
		obj[fmt.Sprintf("field_%02d", i)] = strings.Repeat("v", 120)
	}
	raw, _ := json.Marshal(obj)
	got := excerpt(string(raw))
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("decode pruned object: %v", err)
	}
	if parsed["__omitted__"] != "a real value" {
		t.Errorf("the real __omitted__ field was overwritten: %v", parsed["__omitted__"])
	}
	sawMarker := false
	for key := range parsed {
		if key != "__omitted__" && strings.Contains(key, "omitted") {
			sawMarker = true
		}
	}
	if !sawMarker {
		t.Errorf("no collision-free marker key: %v", parsed)
	}
}

func TestExcerpt_UnderKneeInlinedWhole(t *testing.T) {
	content := `{"small": "` + strings.Repeat("x", 1000) + `"}`
	if got := excerpt(content); got != content {
		t.Errorf("small result was excerpted: %q", got)
	}
}

func TestExcerpt_NonJSONSingleLineStillByteCut(t *testing.T) {
	content := strings.Repeat("z", 5000)
	got := excerpt(content)
	head, tail, found := strings.Cut(got, "\n[... bytes omitted ...]\n")
	if !found {
		t.Fatalf("non-JSON single line lost its byte marker: %q", got)
	}
	if !strings.HasPrefix(content, head) || !strings.HasSuffix(content, tail) {
		t.Error("byte-cut edges are not exact substrings of the original")
	}
}

func TestByteExcerpt_SingleLineKeepsRuneCut(t *testing.T) {
	content := strings.Repeat("z", 5000)

	got := byteExcerpt(content)

	head, tail, found := strings.Cut(got, "\n[... bytes omitted ...]\n")
	if !found {
		t.Fatalf("missing omission marker in %q", got)
	}
	if !strings.HasPrefix(content, head) {
		t.Error("head is not a prefix of the original")
	}
	if !strings.HasSuffix(content, tail) {
		t.Error("tail is not a suffix of the original")
	}
}

// TestPruner_SpillsFullResultAndNamesIt (yaah-vw1v): a pruned result's full
// text is spilled and the excerpt's notice names it, so the elided middle has a
// first-class read path instead of being unreachable.
func TestPruner_SpillsFullResultAndNamesIt(t *testing.T) {
	spillDir := t.TempDir()
	p := NewPruner(PruneConfig{ProtectTokens: 10, MinReclaim: 1, MinTurns: 1, SpillDir: spillDir})
	msgs := pruneFixture(80)
	content := msgs[2].Content

	if stats := p.Mark(msgs, "post_tool"); !stats.Committed {
		t.Fatalf("prune should have committed: %+v", stats)
	}
	got := filteredContent(p, msgs, "c1")

	if !strings.Contains(got, "full output at ") {
		t.Fatalf("prune notice must name the spill path:\n%s", head(got))
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one spill file, got %v (err %v)", entries, err)
	}
	raw, err := os.ReadFile(filepath.Join(spillDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != content {
		t.Errorf("prune spill must hold the original bytes: got %d, want %d", len(raw), len(content))
	}
	if !strings.Contains(got, filepath.Join(spillDir, entries[0].Name())) {
		t.Errorf("notice must name the actual spill file, got:\n%s", head(got))
	}
}

// TestPruner_NoSpillDirDeclaresNoSpool: with no spill directory the notice says
// the dropped text is not stored, rather than naming a file nobody wrote.
func TestPruner_NoSpillDirDeclaresNoSpool(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 10, MinReclaim: 1, MinTurns: 1})
	msgs := pruneFixture(80)

	if stats := p.Mark(msgs, "post_tool"); !stats.Committed {
		t.Fatalf("prune should have committed: %+v", stats)
	}
	got := filteredContent(p, msgs, "c1")

	if !strings.Contains(got, "not stored") || !strings.Contains(got, "no spill directory") {
		t.Fatalf("notice must declare that nothing holds the elided text:\n%s", head(got))
	}
	if strings.Contains(got, "full output at") {
		t.Fatalf("notice must not name a spill path:\n%s", head(got))
	}
}

// pruneFixture builds user + assistant(call c1) + tool(c1) with 80 lines of
// content, enough to clear the prune floor.
func pruneFixture(lines int) []types.Message {
	body := ""
	for i := 0; i < lines; i++ {
		body += fmt.Sprintf("line-%02d of the tool result\n", i)
	}
	return []types.Message{
		types.UserMsg("do the thing"),
		types.AssistantMsg("", []types.ToolCall{{
			ID:       "c1",
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: `{"filePath":"src/main.go"}`},
		}}),
		types.ToolResultMsg("c1", "read", body),
		// A turn after the batch: the newest completed batch is protected, and
		// the model has consumed this one, so it is eligible for pruning.
		types.UserMsg("what did you find?"),
	}
}

func filteredContent(p *Pruner, msgs []types.Message, id string) string {
	for _, m := range p.Filter(msgs) {
		if m.ToolCallID == id {
			return m.Content
		}
	}
	return ""
}

func head(s string) string {
	if len(s) > 400 {
		return s[:400]
	}
	return s
}

// spillPair returns the canonical spill and its pager sibling from dir, failing
// the test unless exactly one of each exists.
func spillPair(t *testing.T, dir string) (canonical, sibling string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read spill dir: %v", err)
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if strings.HasSuffix(path, ".wrapped") {
			sibling = path
			continue
		}
		canonical = path
	}
	if canonical == "" {
		t.Fatalf("no canonical spill in %s", dir)
	}
	if sibling == "" {
		t.Fatalf("no pager sibling in %s", dir)
	}
	return canonical, sibling
}

// singleLineMsg builds user + assistant(call id) + tool(id) whose result is one
// long, newline-free line — a delegate's JSON envelope is the real-world case.
func singleLineMsg(id, content string) []types.Message {
	return []types.Message{
		types.UserMsg("do the thing"),
		types.AssistantMsg("", []types.ToolCall{{
			ID:       id,
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: `{"filePath":"src/main.go"}`},
		}}),
		types.ToolResultMsg(id, "read", content),
		// A trailing turn: the pruner protects the most recent batch, so a
		// lone trailing tool result would never become a prune candidate.
		types.AssistantMsg("read it", nil),
		types.UserMsg("next step"),
		types.AssistantMsg("", []types.ToolCall{{
			ID:       "c2",
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: `{"filePath":"src/other.go"}`},
		}}),
		types.ToolResultMsg("c2", "read", "small result"),
	}
}

// TestPruner_SingleLineBlobGetsPagerSibling (review round 1): the prune notice
// tells the model to page the spill with offset/limit. For a single-line blob
// that instruction is a dead end unless the `.wrapped` pager copy the loop-cap
// spill writes exists here too — offset/limit against the canonical file would
// return the whole blob as one line.
func TestPruner_SingleLineBlobGetsPagerSibling(t *testing.T) {
	spillDir := t.TempDir()
	p := NewPruner(PruneConfig{ProtectTokens: 10, MinReclaim: 1, MinTurns: 1, SpillDir: spillDir})
	blob := `{"result":"` + strings.Repeat("report line\\n", 4000) + `"}`
	if strings.Contains(blob, "\n") {
		t.Fatal("fixture must be a single line")
	}
	msgs := singleLineMsg("c1", blob)

	if stats := p.Mark(msgs, "post_tool"); !stats.Committed {
		t.Fatalf("prune should have committed: %+v", stats)
	}
	got := filteredContent(p, msgs, "c1")

	canonical, sibling := spillPair(t, spillDir)
	raw, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != blob {
		t.Errorf("canonical spill must hold the raw bytes: got %d, want %d", len(raw), len(blob))
	}
	wrapped, err := os.ReadFile(sibling)
	if err != nil {
		t.Fatalf("pager sibling: %v", err)
	}
	if strings.Count(string(wrapped), "\n") < 2 {
		t.Error("the pager sibling of a single-line blob must be wrapped into lines")
	}
	if joined := strings.ReplaceAll(string(wrapped), "\n", ""); joined != blob {
		t.Error("joining the pager sibling's lines must reconstruct the raw bytes")
	}
	if !strings.Contains(got, sibling) {
		t.Errorf("the notice's paging instruction must name the pager sibling %q:\n%s", sibling, head(got))
	}
	if !strings.Contains(got, "line-wrapped paging copy at") {
		t.Errorf("the notice must say the paging copy is wrapped:\n%s", head(got))
	}
}

// TestPruner_UncommittedMarkWritesNoSpill pins the invariant the two-gate
// design rests on: a prune that never commits leaves no orphan spill behind.
func TestPruner_UncommittedMarkWritesNoSpill(t *testing.T) {
	spillDir := t.TempDir()
	p := NewPruner(PruneConfig{ProtectTokens: 10, MinReclaim: 1 << 30, MinTurns: 1, SpillDir: spillDir})
	msgs := pruneFixture(80)

	stats := p.Mark(msgs, "post_tool")
	if stats.Committed {
		t.Fatalf("no prune can reclaim a gigabyte of tokens: %+v", stats)
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatalf("read spill dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("an uncommitted prune wrote %d spill file(s)", len(entries))
	}
	if got := filteredContent(p, msgs, "c1"); got != msgs[2].Content {
		t.Errorf("an uncommitted prune must not change the result, got %q", head(got))
	}
}

// TestPruner_SpillWriteFailureDeclaresNoSpool: a failed spill write is reported
// as such, and the notice never names a file that does not exist. The two
// no-storage causes stay distinguishable ("the spill write failed" vs "no spill
// directory").
func TestPruner_SpillWriteFailureDeclaresNoSpool(t *testing.T) {
	dir := t.TempDir()
	// A spill "directory" that is actually a regular file: MakeDirAll fails, so
	// the write fails for a reason other than an unset SpillDir.
	notADir := filepath.Join(dir, "spill-file")
	if err := os.WriteFile(notADir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := NewPruner(PruneConfig{ProtectTokens: 10, MinReclaim: 1, MinTurns: 1, SpillDir: notADir})
	msgs := pruneFixture(80)

	if stats := p.Mark(msgs, "post_tool"); !stats.Committed {
		t.Fatalf("prune should have committed: %+v", stats)
	}
	got := filteredContent(p, msgs, "c1")
	if !strings.Contains(got, "the spill write failed") {
		t.Fatalf("a failed spill write must be named:\n%s", head(got))
	}
	if strings.Contains(got, "full output at") {
		t.Fatalf("a failed spill write must not name a spill path:\n%s", head(got))
	}
	if strings.Contains(got, "no spill directory") {
		t.Fatalf("a write failure must not be reported as an unset directory:\n%s", head(got))
	}
}

// TestEstimateRecoveryClauseCoversRealClause pins the costing estimate against
// the real renderer: the estimate must be no shorter than a committed clause
// for a realistic spill path, or MinReclaim could commit a prune whose honest
// notice leaves the turn no smaller.
func TestEstimateRecoveryClauseCoversRealClause(t *testing.T) {
	realPath := filepath.Join(string(filepath.Separator), "home", "someone", ".yaah",
		"truncated", "1795639718490606315-prune.txt")
	for name, clause := range map[string]string{
		"with-pager": agentctx.RecoveryClause(realPath, realPath+".wrapped"),
		"no-pager":   agentctx.RecoveryClause(realPath, ""),
	} {
		if len(estimateRecoveryClause) < len(clause) {
			t.Errorf("%s: estimate is %d bytes, real clause %d — the estimate must stay conservative",
				name, len(estimateRecoveryClause), len(clause))
		}
	}
}

// --- yaah-waxn.3: the pressure gate -----------------------------------------

// pressureFixture builds a conversation whose three tool results total ~6k
// tokens. Under ProtectTokens 10 / MinReclaim 1 a prune WOULD commit on it, so
// a declining test below is measuring the pressure gate rather than an empty
// candidate list. The trailing user message means the newest batch has been
// consumed (and is therefore eligible), so the e3qs floor is not what shields
// it either.
func pressureFixture() []types.Message {
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, types.UserMsg("do the thing"))
	for i, id := range []string{"c1", "c2", "c3"} {
		msgs = append(msgs, types.AssistantMsg("", []types.ToolCall{{
			ID:       id,
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: fmt.Sprintf(`{"filePath":"f%d.go"}`, i)},
		}}))
		msgs = append(msgs, bigToolResult(id, "read", 2000))
	}
	msgs = append(msgs, types.UserMsg("what did you find?"))
	return msgs
}

// TestPruner_PressureGateDeclinesBelowLimit: a payload comfortably inside the
// window must not be pruned at all — no candidates, no excerpt rendering, no
// spill file. Before yaah-waxn.3 this exact shape committed a prune at ~2.6%
// of a 200k window.
func TestPruner_PressureGateDeclinesBelowLimit(t *testing.T) {
	spillDir := t.TempDir()
	p := NewPruner(PruneConfig{
		ProtectTokens: 10,
		MinReclaim:    1,
		MinTurns:      1,
		ContextWindow: 200_000, // pressure limit = 70000 tokens
		SpillDir:      spillDir,
	})
	msgs := pressureFixture()

	stats := p.Mark(msgs, "post_tool")
	if want := 70_000; stats.PressureLimit != want {
		t.Fatalf("PressureLimit = %d, want %d (0.35 x 200000)", stats.PressureLimit, want)
	}
	if stats.PayloadTokens >= stats.PressureLimit {
		t.Fatalf("precondition: payload %d must be below the %d-token limit",
			stats.PayloadTokens, stats.PressureLimit)
	}
	if !stats.BelowPressure {
		t.Errorf("BelowPressure must report that the gate declined: %+v", stats)
	}
	if stats.Committed || stats.Marked != 0 || stats.Candidates != 0 || stats.TotalMarked != 0 {
		t.Fatalf("a pass below the pressure limit must select nothing: %+v", stats)
	}
	if p.IsPruned("c1") {
		t.Error("a pass below the pressure limit must not mark any result")
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatalf("read spill dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("a pass declined by the pressure gate wrote %d spill file(s)", len(entries))
	}
}

// TestPruner_PressureGateCommitsAboveLimit: the same messages, same knobs, a
// window small enough that the payload is above the pressure limit → the prune
// commits. Paired with the decline test this pins the gate's direction rather
// than merely its existence.
func TestPruner_PressureGateCommitsAboveLimit(t *testing.T) {
	p := NewPruner(PruneConfig{
		ProtectTokens: 10,
		MinReclaim:    1,
		MinTurns:      1,
		ContextWindow: 8000, // pressure limit = 2800 tokens
	})
	stats := p.Mark(pressureFixture(), "post_tool")
	if want := 2800; stats.PressureLimit != want {
		t.Fatalf("PressureLimit = %d, want %d (0.35 x 8000)", stats.PressureLimit, want)
	}
	if stats.PayloadTokens <= stats.PressureLimit {
		t.Fatalf("precondition: payload %d must be above the %d-token limit",
			stats.PayloadTokens, stats.PressureLimit)
	}
	if stats.BelowPressure {
		t.Errorf("payload above the limit must not be reported as below pressure: %+v", stats)
	}
	if !stats.Committed {
		t.Fatalf("payload above the pressure limit should prune: %+v", stats)
	}
	if !p.IsPruned("c1") {
		t.Error("a committed prune should mark the oldest result")
	}
}

// TestPruner_PressureGateDisabledWithoutContextWindow pins the compatibility
// contract: a PruneConfig with no window behaves exactly as before the gate
// existed, so callers that cannot know the window keep working.
func TestPruner_PressureGateDisabledWithoutContextWindow(t *testing.T) {
	p := NewPruner(PruneConfig{ProtectTokens: 10, MinReclaim: 1, MinTurns: 1})
	stats := p.Mark(pressureFixture(), "post_tool")
	if stats.PressureLimit != 0 {
		t.Errorf("PressureLimit must be 0 when no window is known, got %d", stats.PressureLimit)
	}
	if stats.BelowPressure {
		t.Errorf("a disabled gate can never report BelowPressure: %+v", stats)
	}
	if stats.PayloadTokens == 0 {
		t.Errorf("the payload estimate is recorded even with the gate off: %+v", stats)
	}
	if !stats.Committed {
		t.Fatalf("legacy behaviour: a disabled gate must not block the prune: %+v", stats)
	}
}

// TestPruner_NegativePressureFractionDisablesGate: a negative fraction is the
// explicit opt-out. The first case is the control — the same window with the
// default fraction does gate — so the second case measures the negative value
// and not the window.
func TestPruner_NegativePressureFractionDisablesGate(t *testing.T) {
	cases := []struct {
		name      string
		fraction  float64
		wantGated bool
	}{
		{"default-fraction-gates", 0, true},
		{"negative-fraction-disables", -1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := NewPruner(PruneConfig{
				ProtectTokens:    10,
				MinReclaim:       1,
				MinTurns:         1,
				ContextWindow:    200_000,
				PressureFraction: tc.fraction,
			})
			stats := p.Mark(pressureFixture(), "post_tool")
			if got := stats.BelowPressure; got != tc.wantGated {
				t.Errorf("BelowPressure = %v, want %v: %+v", got, tc.wantGated, stats)
			}
			if tc.wantGated {
				if stats.PressureLimit != 70_000 {
					t.Errorf("PressureLimit = %d, want 70000", stats.PressureLimit)
				}
				if stats.Committed {
					t.Errorf("the gated case must not prune: %+v", stats)
				}
				return
			}
			if stats.PressureLimit != 0 {
				t.Errorf("a disabled gate must report PressureLimit 0, got %d", stats.PressureLimit)
			}
			if !stats.Committed {
				t.Errorf("with the gate disabled the prune must commit: %+v", stats)
			}
		})
	}
}

// TestPruner_NewestBatchSurvivesAbovePressure re-pins the yaah-e3qs floor
// (G2) while the pressure gate is OPEN: the gate decides whether a pass runs
// at all, it never licenses stubbing a result the model has not answered yet.
func TestPruner_NewestBatchSurvivesAbovePressure(t *testing.T) {
	p := NewPruner(PruneConfig{
		ProtectTokens: 100,
		MinReclaim:    1,
		MinTurns:      1,
		ContextWindow: 8000, // pressure limit = 2800 tokens
	})
	var msgs []types.Message
	msgs = append(msgs, types.SystemMsg("sys"))
	msgs = append(msgs, turn("c_old", "read", 5000)...)
	msgs = append(msgs, types.UserMsg("current task"))

	calls := make([]types.ToolCall, 4)
	for i := range calls {
		calls[i] = types.ToolCall{
			ID:       fmt.Sprintf("c%d", i),
			Type:     "function",
			Function: types.ToolCallFn{Name: "read", Arguments: fmt.Sprintf(`{"filePath":"f%d.go"}`, i)},
		}
	}
	msgs = append(msgs, types.AssistantMsg("", calls))
	for i := range calls {
		msgs = append(msgs, bigToolResult(calls[i].ID, "read", 5000))
	}

	stats := p.Mark(msgs, "post_tool")
	if stats.BelowPressure || stats.PressureLimit == 0 {
		t.Fatalf("this test must run with the gate OPEN: %+v", stats)
	}
	if !stats.Committed {
		t.Fatalf("expected the older result to commit a prune, got %+v", stats)
	}
	if !p.IsPruned("c_old") {
		t.Error("older tool result should be pruned")
	}
	for i := range calls {
		if p.IsPruned(calls[i].ID) {
			t.Errorf("newest batch result %q must not be pruned above the pressure limit", calls[i].ID)
		}
	}
}

// TestPruner_ObservedWaxn3CaseDoesNotPrune is the regression test for the
// filed bug: ONE user prompt, three sequential tool batches of 5878 / 9910 /
// 5360 bytes, a Mark after each (as the loop does at PostTool and PrepareStep),
// shipped defaults plus a realistic 200k window. Pre-fix the third Mark
// committed reclaimed=1413 and stubbed the first two results at a payload of
// ~5.3k tokens — 2.6% of the window.
func TestPruner_ObservedWaxn3CaseDoesNotPrune(t *testing.T) {
	spillDir := t.TempDir()
	cfg := DefaultPruneConfig()
	cfg.ContextWindow = 200_000
	cfg.SpillDir = spillDir
	p := NewPruner(cfg)

	batch := func(id string, size int) []types.Message {
		return []types.Message{
			types.AssistantMsg("", []types.ToolCall{{
				ID:       id,
				Type:     "function",
				Function: types.ToolCallFn{Name: "read", Arguments: `{"filePath":"src/main.go"}`},
			}}),
			types.ToolResultMsg(id, "read", repeat("y", size)),
		}
	}

	msgs := []types.Message{types.SystemMsg("sys"), types.UserMsg("index the repo")}
	lastPayload := 0
	for i, size := range []int{5878, 9910, 5360} {
		msgs = append(msgs, batch(fmt.Sprintf("c%d", i+1), size)...)
		stats := p.Mark(msgs, "post_tool")
		if stats.Committed || stats.Marked != 0 || stats.TotalMarked != 0 {
			t.Fatalf("mark %d pruned at a payload of %d tokens (limit %d): %+v",
				i+1, stats.PayloadTokens, stats.PressureLimit, stats)
		}
		if !stats.BelowPressure {
			t.Fatalf("mark %d must record that the pressure gate declined: %+v", i+1, stats)
		}
		lastPayload = stats.PayloadTokens
	}
	// The reported shape: 5878 + 9910 + 5360 bytes of tool output plus the
	// message floors lands at ~5.3k estimated tokens.
	if lastPayload < 5_000 || lastPayload > 5_600 {
		t.Errorf("final payload = %d tokens, want ~5.3k as reported", lastPayload)
	}

	for _, m := range p.Filter(msgs) {
		if m.Role == "tool" && strings.Contains(m.Content, "output pruned") {
			t.Fatalf("tool result %q was stubbed: %s", m.ToolCallID, head(m.Content))
		}
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		t.Fatalf("read spill dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("the reported case wrote %d spill file(s)", len(entries))
	}
}

// TestPruneDefaultsMatchDocumentedPolicy is the drift guard for the other half
// of yaah-waxn.3: the PruneConfig doc comment used to restate numbers ("protect
// 3k tokens", "> 500 tokens", "the last 2 turns") that the constants had
// already left behind. It now enumerates the constants, and this test fails if
// either side moves alone.
func TestPruneDefaultsMatchDocumentedPolicy(t *testing.T) {
	cfg := DefaultPruneConfig()
	if cfg.ProtectTokens != 20000 {
		t.Errorf("ProtectTokens = %d, the documented policy says 20000", cfg.ProtectTokens)
	}
	if cfg.MinReclaim != 500 {
		t.Errorf("MinReclaim = %d, the documented policy says 500", cfg.MinReclaim)
	}
	if cfg.MinTurns != 2 {
		t.Errorf("MinTurns = %d, the documented policy says 2", cfg.MinTurns)
	}
	if cfg.PressureFraction != 0.35 {
		t.Errorf("PressureFraction = %v, the documented policy says 0.35", cfg.PressureFraction)
	}
	if cfg.ContextWindow != 0 {
		t.Errorf("ContextWindow = %d, DefaultPruneConfig must leave the window unknown so the gate stays opt-in", cfg.ContextWindow)
	}

	src, err := os.ReadFile("pruner.go")
	if err != nil {
		t.Fatalf("read pruner.go: %v", err)
	}
	doc := sourceBetween(t, string(src),
		"// PruneConfig tunes soft-prune behaviour",
		"type PruneConfig struct")
	for _, want := range []string{
		"most recent 20000 tokens of tool output",
		"reclaims more than 500 tokens",
		"the last 2 turns are always kept",
		"reaches 0.35",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("PruneConfig's doc comment no longer states %q, so it has drifted from the constants it documents", want)
		}
	}
}

// sourceBetween returns src[from:to], failing when either anchor is missing so
// an edited anchor surfaces as a test failure rather than silent coverage loss.
func sourceBetween(t *testing.T, src, from, to string) string {
	t.Helper()
	i := strings.Index(src, from)
	if i < 0 {
		t.Fatalf("anchor %q not found", from)
	}
	j := strings.Index(src[i:], to)
	if j < 0 {
		t.Fatalf("anchor %q not found after %q", to, from)
	}
	return src[i : i+j]
}
