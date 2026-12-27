package acp

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/agent"
	"github.com/goatherdai/yaah/internal/control"
	"github.com/goatherdai/yaah/internal/promptqueue"
	"github.com/goatherdai/yaah/internal/todo"
	"github.com/goatherdai/yaah/internal/types"
)

// captureUpdate builds a sender capturing the raw update envelopes.
func captureUpdate(out *[]any) updateSender {
	return func(_ string, u any) {
		*out = append(*out, u)
	}
}

// decodeUpdate unmarshals a captured update for field checks.
func decodeUpdate(t *testing.T, u any) map[string]any {
	t.Helper()
	data, _ := json.Marshal(u)
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("update not valid JSON: %v", err)
	}
	return m
}

// TestView_sessionInfoUpdate pins the title-transition translation: a
// TitleSetEvent becomes one session_info_update with the title and an
// RFC3339 UTC updatedAt, and no other kinds are emitted.
func TestView_sessionInfoUpdate(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("sess_x", captureUpdate(&got), &agent.TitleSetEvent{
		Title:     "fix the flaky test",
		UpdatedAt: 1761060000,
	})

	if len(got) != 1 {
		t.Fatalf("updates = %d, want 1", len(got))
	}
	m := decodeUpdate(t, got[0])
	if m["sessionUpdate"] != UpdateSessionInfo {
		t.Fatalf("update variant = %v, want %v", m["sessionUpdate"], UpdateSessionInfo)
	}
	if m["title"] != "fix the flaky test" {
		t.Fatalf("title = %v", m["title"])
	}
	// RFC3339 UTC (the session/list conversion applied to a Unix-seconds
	// event timestamp); computed programmatically, never by hand.
	if want := time.Unix(1761060000, 0).UTC().Format(time.RFC3339); m["updatedAt"] != want {
		t.Fatalf("updatedAt = %v, want %v", m["updatedAt"], want)
	}
}

// TestView_queuedMessageEcho pins the live ingest echo: only addressable
// entries produce updates, in delivery order and without the model-facing
// steer prefix. The id alone decides — a user may type text that looks like
// an internal marker, and it still has to echo or their queued row would
// never settle.
func TestView_queuedMessageEcho(t *testing.T) {
	t.Run("delivery order metadata and unprefixed text", func(t *testing.T) {
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), &agent.SteerIngestedEvent{
			Count: 4,
			Entries: []promptqueue.Entry{
				{ID: "q1", Text: "first"},
				{Text: "channel-sourced"},
				{ID: "q2", Text: "[STEER] typed by the user"},
				{ID: "q3", Text: "second"},
			},
		})
		v.SendTo("s", captureUpdate(&got), &agent.FollowUpIngestedEvent{
			Count:   1,
			Entries: []promptqueue.Entry{{ID: "q4", Text: "later"}},
		})
		if len(got) != 4 {
			t.Fatalf("updates = %d, want 4 (only the id-less entry is skipped)", len(got))
		}
		for i, want := range []struct {
			id   string
			kind string
			text string
		}{{"q1", "steer", "first"}, {"q2", "steer", "[STEER] typed by the user"}, {"q3", "steer", "second"}, {"q4", "followup", "later"}} {
			m := decodeUpdate(t, got[i])
			if m["sessionUpdate"] != UpdateUserMessageChunk {
				t.Errorf("update %d variant = %v", i, m["sessionUpdate"])
			}
			content, ok := m["content"].(map[string]any)
			if !ok {
				t.Fatalf("update %d content = %v, want object", i, m["content"])
			}
			body, _ := content["text"].(string)
			// Equality to the typed text also proves no "[STEER] " prefix was added.
			if body != want.text {
				t.Errorf("update %d content = %v, want text as typed %q", i, content, want.text)
			}
			meta, _ := m["_meta"].(map[string]any)
			yaahMeta, _ := meta["yaah"].(map[string]any)
			queued, _ := yaahMeta["queued"].(map[string]any)
			if queued["id"] != want.id || queued["kind"] != want.kind {
				t.Errorf("update %d queued metadata = %v, want %q/%q", i, queued, want.id, want.kind)
			}
		}
	})

	t.Run("legacy count-only events emit nothing", func(t *testing.T) {
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), &agent.SteerIngestedEvent{Count: 2})
		v.SendTo("s", captureUpdate(&got), &agent.FollowUpIngestedEvent{Count: 1})
		if len(got) != 0 {
			t.Fatalf("count-only events emitted %+v, want no updates", got)
		}
	})
}

// TestView_messageChunks checks the agent_message_chunk and
// agent_thought_chunk shapes.
func TestView_messageChunks(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("sess_x", captureUpdate(&got), &agent.TokenDeltaEvent{Text: "hello"})
	v.SendTo("sess_x", captureUpdate(&got), &agent.ThinkingEvent{Text: "hmm"})

	m := decodeUpdate(t, got[0])
	if m["sessionUpdate"] != UpdateAgentMessageChunk {
		t.Errorf("first update variant = %v", m["sessionUpdate"])
	}
	content := m["content"].(map[string]any)
	if content["type"] != "text" || content["text"] != "hello" {
		t.Errorf("content = %v", content)
	}
	m = decodeUpdate(t, got[1])
	if m["sessionUpdate"] != UpdateAgentThoughtChunk {
		t.Errorf("second update variant = %v", m["sessionUpdate"])
	}
}

// TestView_toolCallCorrelation checks tool_call then tool_call_update
// share a toolCallId, carry required title/kind, and use only valid
// status enums.
func TestView_toolCallCorrelation(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("sess_x", captureUpdate(&got), &agent.ToolStartEvent{ID: 7, Name: "bash", Args: `{"command":"ls"}`})
	v.SendTo("sess_x", captureUpdate(&got), &agent.ToolEndEvent{ID: 7, Name: "bash", Args: `{"command":"ls"}`, Result: "ok\n"})

	first := decodeUpdate(t, got[0])
	if first["sessionUpdate"] != UpdateToolCall {
		t.Fatalf("first = %v, want tool_call", first["sessionUpdate"])
	}
	if v1, ok := first["toolCallId"].(string); !ok || v1 == "" {
		t.Fatalf("toolCallId = %v, want non-empty string", first["toolCallId"])
	}
	if first["status"] != StatusInProgress {
		t.Errorf("initial status = %v, want in_progress", first["status"])
	}
	if title, _ := first["title"].(string); title == "" {
		t.Errorf("tool_call.title missing (required by ACP): %v", first)
	}
	if kind, _ := first["kind"].(string); kind == "" {
		t.Errorf("tool_call.kind missing: %v", first)
	}

	second := decodeUpdate(t, got[1])
	if second["sessionUpdate"] != UpdateToolCallUpdate {
		t.Fatalf("second = %v, want tool_call_update", second["sessionUpdate"])
	}
	if second["toolCallId"] != first["toolCallId"] {
		t.Errorf("toolCallId mismatch: %v vs %v", second["toolCallId"], first["toolCallId"])
	}
	if second["status"] != StatusCompleted {
		t.Errorf("final status = %v, want completed", second["status"])
	}
	contents, _ := second["content"].([]any)
	if len(contents) != 1 {
		t.Fatalf("content blocks = %v", second["content"])
	}
	block := contents[0].(map[string]any)
	if block["type"] != "content" {
		t.Errorf("block type = %v, want content", block["type"])
	}
}

// TestView_toolCallTitleAndRawInput checks that a tool_call start
// carries the full args as rawInput (from RawArgs, falling back to Args,
// and omitted when the args are not valid JSON) plus a derived per-tool
// title that never contains raw JSON.
func TestView_toolCallTitleAndRawInput(t *testing.T) {
	t.Run("rawInput from RawArgs and derived read title", func(t *testing.T) {
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), &agent.ToolStartEvent{
			ID: 1, Name: "read",
			Args:    `{"filePath":"/a/b.go","offset":12}`,
			RawArgs: `{"filePath":"/a/b.go","offset":12,"limit":5}`,
		})
		m := decodeUpdate(t, got[0])
		if m["title"] != "read /a/b.go (from line 12) (lines 12–16)" {
			t.Errorf("title = %v, want derived read label", m["title"])
		}
		raw, ok := m["rawInput"].(map[string]any)
		if !ok {
			t.Fatalf("rawInput = %v, want the full args object", m["rawInput"])
		}
		if raw["filePath"] != "/a/b.go" || raw["offset"] != float64(12) || raw["limit"] != float64(5) {
			t.Errorf("rawInput = %v, want the unabbreviated RawArgs", raw)
		}
	})
	t.Run("rawInput falls back to Args", func(t *testing.T) {
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), &agent.ToolStartEvent{ID: 2, Name: "bash", Args: `{"command":"ls"}`})
		m := decodeUpdate(t, got[0])
		if m["title"] != "bash ls" {
			t.Errorf("title = %v, want %q", m["title"], "bash ls")
		}
		raw, ok := m["rawInput"].(map[string]any)
		if !ok || raw["command"] != "ls" {
			t.Errorf("rawInput = %v, want the Args object", m["rawInput"])
		}
	})
	t.Run("invalid JSON leaves rawInput unset and title is the bare name", func(t *testing.T) {
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), &agent.ToolStartEvent{ID: 3, Name: "read", Args: `not json`, RawArgs: `also not json`})
		m := decodeUpdate(t, got[0])
		if _, present := m["rawInput"]; present {
			t.Errorf("rawInput = %v, want unset for invalid JSON", m["rawInput"])
		}
		if m["title"] != "read" {
			t.Errorf("title = %v, want bare tool name", m["title"])
		}
	})
	t.Run("title never contains raw JSON", func(t *testing.T) {
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), &agent.ToolStartEvent{
			ID: 4, Name: "edit", RawArgs: `{"filePath":"/a/b.go","oldString":"x","newString":"y"}`,
		})
		m := decodeUpdate(t, got[0])
		title, _ := m["title"].(string)
		if title != "edit /a/b.go" {
			t.Errorf("title = %q, want %q", title, "edit /a/b.go")
		}
		if strings.ContainsAny(title, "{}") {
			t.Errorf("title = %q contains raw JSON braces", title)
		}
	})
}

// TestView_toolCallFailed checks the failed status path.
func TestView_toolCallFailed(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("sess_x", captureUpdate(&got), &agent.ToolEndEvent{ID: 3, Name: "bash", Error: "boom"})

	m := decodeUpdate(t, got[0])
	if m["status"] != StatusFailed {
		t.Errorf("status = %v, want failed", m["status"])
	}
}

// TestView_toolCallCancelled checks the cancelled path: a call the engine
// cancelled before it ran is neither failed nor completed, so the update
// carries the extension status and keeps the engine's explanation in the
// content instead of presenting Error as a failure (yaah-77f1.3).
func TestView_toolCallCancelled(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("sess_x", captureUpdate(&got), &agent.ToolEndEvent{
		ID:      4,
		Name:    "bash",
		Args:    `{"command":"ls"}`,
		Result:  "cancelled: context canceled",
		Error:   "context canceled",
		Outcome: types.ToolOutcomeCancelled,
	})

	m := decodeUpdate(t, got[0])
	if m["status"] != StatusCancelled {
		t.Errorf("status = %v, want %v (neither failed nor completed)", m["status"], StatusCancelled)
	}
	contents, _ := m["content"].([]any)
	if len(contents) != 1 {
		t.Fatalf("content blocks = %v", m["content"])
	}
	block := contents[0].(map[string]any)
	inner, _ := block["content"].(map[string]any)
	if inner["text"] != "cancelled: context canceled" {
		t.Errorf("content text = %v, want the engine's explanation", inner["text"])
	}
}

// TestView_doneUsageUpdate checks the end-of-turn usage translation:
// the occupancy comes from LastPromptTokensInclusive (falling back to
// the char/4 estimate), the window is the size, and the _meta bag
// carries the engine's tally, finish reason, and response model.
func TestView_doneUsageUpdate(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("sess_x", captureUpdate(&got), &agent.DoneEvent{
		ContextTokens:             120,
		ContextWindow:             1000,
		LastPromptTokensInclusive: 800,
		FinishReason:              "end_of_turn",
		ResponseModel:             "anthropic/claude-x",
		Usage:                     types.Usage{PromptTokens: 800, TotalTokens: 830},
	})
	if len(got) != 1 {
		t.Fatalf("updates = %d, want 1", len(got))
	}
	m := decodeUpdate(t, got[0])
	if m["sessionUpdate"] != UpdateUsageUpdate {
		t.Fatalf("variant = %v, want usage_update", m["sessionUpdate"])
	}
	if m["used"] != float64(800) || m["size"] != float64(1000) {
		t.Fatalf("occupancy = %v/%v, want 800/1000", m["used"], m["size"])
	}
	meta, ok := m["_meta"].(map[string]any)
	if !ok {
		t.Fatalf("_meta = %v, want object", m["_meta"])
	}
	if meta["promptTokens"] != float64(800) || meta["totalTokens"] != float64(830) {
		t.Fatalf("token tally = %v", meta)
	}
	if meta["finishReason"] != "end_of_turn" || meta["responseModel"] != "anthropic/claude-x" {
		t.Fatalf("finish/model = %v", meta)
	}
	if _, present := meta["completionTokens"]; present {
		t.Fatalf("zero counts must be omitted: %v", meta)
	}
}

// TestView_diffContentForEditTools checks that file-modifying calls
// carry diff content blocks and jump-to-file locations: write gets an
// oldText-less diff for its new file, edit derives one diff per
// replacement (single or edits[]), and non-edit tools are untouched.
func TestView_diffContentForEditTools(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("s", captureUpdate(&got), &agent.ToolStartEvent{
		ID: 1, Name: "edit", RawArgs: `{"filePath":"/repo/a.go","oldString":"x","newString":"y"}`,
	})
	v.SendTo("s", captureUpdate(&got), &agent.ToolEndEvent{
		ID: 1, Name: "edit", RawArgs: `{"filePath":"/repo/a.go","oldString":"x","newString":"y"}`, Result: "ok",
	})
	v.SendTo("s", captureUpdate(&got), &agent.ToolEndEvent{
		ID: 2, Name: "write", RawArgs: `{"filePath":"/repo/b.txt","content":"hi"}`, Result: "ok",
	})
	v.SendTo("s", captureUpdate(&got), &agent.ToolEndEvent{
		ID: 3, Name: "edit", RawArgs: `{"filePath":"/repo/c.go","edits":[{"oldString":"a","newString":"b"},{"oldString":"c","newString":"d"}]}`, Result: "ok",
	})
	v.SendTo("s", captureUpdate(&got), &agent.ToolEndEvent{
		ID: 4, Name: "bash", RawArgs: `{"command":"ls"}`, Result: "ok",
	})

	// tool_call start: locations only.
	start := decodeUpdate(t, got[0])
	locs, _ := start["locations"].([]any)
	if len(locs) != 1 || locs[0].(map[string]any)["path"] != "/repo/a.go" {
		t.Fatalf("start locations = %v", start["locations"])
	}
	// Edit completion: diff first, then the result content.
	end := decodeUpdate(t, got[1])
	blocks, _ := end["content"].([]any)
	if len(blocks) != 2 || blocks[0].(map[string]any)["type"] != "diff" {
		t.Fatalf("edit blocks = %v", end["content"])
	}
	// The schema's diff variant is flattened: path/oldText/newText sit
	// next to the type discriminator, never under a nested "diff" key.
	df := blocks[0].(map[string]any)
	if df["path"] != "/repo/a.go" || df["newText"] != "y" {
		t.Fatalf("diff = %v", df)
	}
	if _, nested := df["diff"]; nested {
		t.Fatalf("diff payload must be flat, not nested: %v", df)
	}
	if df["oldText"] != "x" {
		t.Fatalf("oldText = %v, want x", df["oldText"])
	}
	// Write completion: no oldText (new file), full newText.
	write := decodeUpdate(t, got[2])
	wblocks, _ := write["content"].([]any)
	if len(wblocks) != 2 || wblocks[0].(map[string]any)["type"] != "diff" {
		t.Fatalf("write blocks = %v", write["content"])
	}
	wdiff := wblocks[0].(map[string]any)
	if _, present := wdiff["oldText"]; present {
		t.Fatalf("write diff must omit oldText (new file): %v", wdiff)
	}
	if wdiff["newText"] != "hi" {
		t.Fatalf("write newText = %v", wdiff["newText"])
	}
	// Multi-edit: one diff per replacement.
	multi := decodeUpdate(t, got[3])
	mblocks, _ := multi["content"].([]any)
	if len(mblocks) != 3 {
		t.Fatalf("multi-edit blocks = %v", multi["content"])
	}
	for i, b := range mblocks[:2] {
		if b.(map[string]any)["type"] != "diff" {
			t.Fatalf("multi-edit block %d = %v", i, b)
		}
	}
	// Non-edit tools carry no diff and no locations.
	other := decodeUpdate(t, got[4])
	if other["locations"] != nil {
		t.Fatalf("bash locations = %v, want none", other["locations"])
	}
	for _, b := range other["content"].([]any) {
		if b.(map[string]any)["type"] != "content" {
			t.Fatalf("bash block type = %v, want content", b.(map[string]any)["type"])
		}
	}
}

// TestView_diffEmptyNewText stays on the wire checks that a diff whose
// new content is empty (a deleted block) still transmits required
// newText, per the schema's required string.
func TestView_diffEmptyNewTextStillOnWire(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("s", captureUpdate(&got), &agent.ToolEndEvent{
		ID: 1, Name: "edit", RawArgs: `{"filePath":"/repo/a.go","oldString":"gone\n","newString":""}`, Result: "ok",
	})
	m := decodeUpdate(t, got[0])
	blocks, _ := m["content"].([]any)
	if len(blocks) != 2 || blocks[0].(map[string]any)["type"] != "diff" {
		t.Fatalf("blocks = %v", m["content"])
	}
	df := blocks[0].(map[string]any)
	raw, err := json.Marshal(df)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"newText":""`) {
		t.Fatalf("empty newText dropped (must transmit required field): %s", raw)
	}
}

// TestView_diffInvalidArgsTolerated checks that unparsable raw args
// degrade to the plain content block without a diff.
func TestView_diffInvalidArgsTolerated(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("s", captureUpdate(&got), &agent.ToolEndEvent{ID: 1, Name: "edit", RawArgs: "not json", Result: "ok"})
	m := decodeUpdate(t, got[0])
	blocks, _ := m["content"].([]any)
	if len(blocks) != 1 || blocks[0].(map[string]any)["type"] != "content" {
		t.Fatalf("blocks = %v", m["content"])
	}
}

// TestView_remainingEventsRender covers structured sub-agent/escalation rows
// and the text fallback for compaction.
func TestView_remainingEventsRender(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentStartEvent{SubAgentID: "sa-1", Role: "dev", Prompt: "p"})
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentEndEvent{SubAgentID: "sa-1", Role: "dev", Result: "done"})
	v.SendTo("s", captureUpdate(&got), &agent.EscalationEvent{Severity: "info", SubAgentRole: "dev", Summary: "s", Detail: "detail", Suggestion: "suggest"})
	v.SendTo("s", captureUpdate(&got), &agent.CompactionStartedEvent{BeforeTokens: 1, TargetTokens: 2})
	v.SendTo("s", captureUpdate(&got), &agent.CompactionDoneEvent{BeforeTokens: 1, AfterTokens: 2, Method: "single", SavingsPct: 0.5})
	v.SendTo("s", captureUpdate(&got), &agent.FlushEvent{Content: "x"})
	if len(got) != 6 {
		t.Fatalf("updates = %d, want 6", len(got))
	}
	wantVariants := []string{UpdateToolCall, UpdateToolCallUpdate, UpdateToolCall, UpdateAgentMessageChunk, UpdateAgentMessageChunk, UpdateAgentMessageChunk}
	for i, u := range got {
		m := decodeUpdate(t, u)
		if m["sessionUpdate"] != wantVariants[i] {
			t.Errorf("update %d variant = %v, want %s", i, m["sessionUpdate"], wantVariants[i])
		}
	}
	start := decodeUpdate(t, got[0])
	end := decodeUpdate(t, got[1])
	if start["toolCallId"] != end["toolCallId"] || start["toolCallId"] != "subagent:sa-1" {
		t.Fatalf("sub-agent ids = %v/%v", start["toolCallId"], end["toolCallId"])
	}
	if body := updateText(t, got[1]); !strings.Contains(body, "done") {
		t.Fatalf("sub-agent result = %q", body)
	}
	if body := updateText(t, got[2]); !strings.Contains(body, "detail") || !strings.Contains(body, "suggest") {
		t.Fatalf("escalation detail = %q", body)
	}
}

func updateText(t *testing.T, u any) string {
	t.Helper()
	m := decodeUpdate(t, u)
	blocks, _ := m["content"].([]any)
	var out strings.Builder
	for _, raw := range blocks {
		block, _ := raw.(map[string]any)
		if inner, ok := block["content"].(map[string]any); ok {
			if text, ok := inner["text"].(string); ok {
				out.WriteString(text)
			}
		}
	}
	if out.Len() == 0 {
		if c, ok := m["content"].(map[string]any); ok {
			if text, ok := c["text"].(string); ok {
				return text
			}
		}
	}
	return out.String()
}

// TestView_compactionStructured checks the capability-gated path: with
// EnableCompaction, the start event becomes an in_progress
// compaction_update (readable line in summary, details in _meta), and
// the done event emits a compaction_summary_chunk (the completed line
// appended to the card) followed by a completed compaction_update
// patching status in place — same compactionId, reused from the start
// event. A second, independent view (fresh prompt turn) continues the
// id sequence, since the allocator is session-lifetime.
func TestView_compactionStructured(t *testing.T) {
	seq := 0
	next := func() string { seq++; return "cmp-" + strconv.Itoa(seq) }
	emitted := func(t *testing.T, ids ...any) []map[string]any {
		t.Helper()
		out := make([]map[string]any, 0, len(ids))
		for _, u := range ids {
			out = append(out, decodeUpdate(t, u))
		}
		return out
	}
	var got []any
	v := NewView()
	v.EnableCompaction(next)
	v.SendTo("s", captureUpdate(&got), &agent.CompactionStartedEvent{BeforeTokens: 10, TargetTokens: 4, Reason: "threshold"})
	v.SendTo("s", captureUpdate(&got), &agent.CompactionDoneEvent{BeforeTokens: 10, AfterTokens: 4, SavingsPct: 0.6, Method: "single", ElapsedSeconds: 1.5, IneffectiveNote: "hot", OldMsgCount: 9, KeepMsgCount: 3, Budget: 2})
	if len(got) != 3 {
		t.Fatalf("updates = %d, want 3 (start, chunk, done)", len(got))
	}
	m := emitted(t, got...)
	start, chunk, done := m[0], m[1], m[2]
	if start["sessionUpdate"] != UpdateCompaction || start["compactionId"] != "cmp-1" {
		t.Fatalf("start = %v", start)
	}
	if start["status"] != CompactionInProgress {
		t.Fatalf("start status = %v", start["status"])
	}
	blocks, _ := start["summary"].([]any)
	if len(blocks) != 1 || blocks[0].(map[string]any)["text"] != "Compacting…" {
		t.Fatalf("start summary = %v", start["summary"])
	}
	meta, _ := start["_meta"].(map[string]any)
	if meta == nil || meta["reason"] != "threshold" || meta["beforeTokens"] != float64(10) {
		t.Fatalf("start _meta = %v", start["_meta"])
	}
	if block, _ := start["_meta"].(map[string]any)["text"]; block != nil {
		t.Fatalf("readable line must be in summary, not _meta.text: %v", start["_meta"])
	}
	if chunk["sessionUpdate"] != UpdateCompactionSummaryChunk || chunk["compactionId"] != "cmp-1" {
		t.Fatalf("chunk = %v", chunk)
	}
	if done["sessionUpdate"] != UpdateCompaction || done["compactionId"] != "cmp-1" || done["status"] != CompactionCompleted {
		t.Fatalf("done = %v", done)
	}
	if done["summary"] != nil {
		t.Fatalf("done must not carry a summary (chunk path owns the summary): %v", done["summary"])
	}
	dmeta := done["_meta"].(map[string]any)
	if dmeta["note"] != "hot" || dmeta["savings"] != float64(0.6) {
		t.Fatalf("done _meta = %v", done["_meta"])
	}
	// Cross-turn: a fresh view (production builds one per prompt turn)
	// continues the session's id namespace rather than restarting at
	// cmp-1, which would patch the previous turn's card.
	var turn2 []any
	v2 := NewView()
	v2.EnableCompaction(next)
	v2.SendTo("s", captureUpdate(&turn2), &agent.CompactionStartedEvent{BeforeTokens: 1, TargetTokens: 1})
	if id := decodeUpdate(t, turn2[0])["compactionId"]; id != "cmp-2" {
		t.Fatalf("second view started at %v, want cmp-2 (no cross-turn collision)", id)
	}
	// A done event with no recorded start allocates its own id.
	var solo []any
	vs := NewView()
	vs.EnableCompaction(next)
	vs.SendTo("s", captureUpdate(&solo), &agent.CompactionDoneEvent{BeforeTokens: 1, AfterTokens: 0})
	if id := decodeUpdate(t, solo[0])["compactionId"]; id != "cmp-3" {
		t.Fatalf("orphan done id = %v, want cmp-3", id)
	}
}

// TestView_compactionSummaryStreamsRealSummary pins yaah-eb3l: a pass that
// produced a summary streams that text in the ID-addressed summary chunk —
// per the ACP spec the chunk's content block IS the compaction's summary —
// and nothing else: no stats line rides along (yaah-28md). The structured
// tally rides _meta on the completed upsert, which carries no summary of
// its own.
func TestView_compactionSummaryStreamsRealSummary(t *testing.T) {
	seq := 0
	next := func() string { seq++; return "cmp-" + strconv.Itoa(seq) }
	summary := "## Earlier discussion\n\nWhat happened."
	ev := &agent.CompactionDoneEvent{
		BeforeTokens: 1000, AfterTokens: 400, SavingsPct: 0.6, Method: "single",
		ElapsedSeconds: 1.5, OldMsgCount: 3, KeepMsgCount: 10, Budget: 2000,
		Summary: summary,
	}

	var got []any
	v := NewView()
	v.EnableCompaction(next)
	v.SendTo("s", captureUpdate(&got), &agent.CompactionStartedEvent{BeforeTokens: 1000, TargetTokens: 400, Reason: "threshold"})
	v.SendTo("s", captureUpdate(&got), ev)
	if len(got) != 3 {
		t.Fatalf("updates = %d, want 3 (start, chunk, done)", len(got))
	}

	chunk := decodeUpdate(t, got[1])
	if chunk["sessionUpdate"] != UpdateCompactionSummaryChunk || chunk["compactionId"] != "cmp-1" {
		t.Fatalf("chunk = %v", chunk)
	}
	body := updateText(t, got[1])
	if body != summary {
		t.Fatalf("chunk body = %q, want exactly the real summary %q", body, summary)
	}
	for _, bogus := range []string{"%", "→", "1.5s", "compacted"} {
		if strings.Contains(body, bogus) {
			t.Fatalf("chunk body carries bogus stats %q: %q", bogus, body)
		}
	}

	done := decodeUpdate(t, got[2])
	if done["sessionUpdate"] != UpdateCompaction || done["compactionId"] != "cmp-1" || done["status"] != CompactionCompleted {
		t.Fatalf("done = %v", done)
	}
	if done["summary"] != nil {
		t.Fatalf("done must not repeat the summary (the chunk owns it): %v", done["summary"])
	}
	meta, _ := done["_meta"].(map[string]any)
	if meta == nil || meta["method"] != "single" || meta["oldMsgCount"] != float64(3) {
		t.Fatalf("done _meta = %v", done["_meta"])
	}
}

// TestView_compactionSummaryFallsBackToHonestNote pins the no-summary side
// of the chunk contract: the heuristic trim fallback and a pass that dropped
// nothing carry no summary, so the chunk carries the honest failure note —
// never a stats line (yaah-28md) — and the card still closes completed (the
// start event already opened it).
func TestView_compactionSummaryFallsBackToHonestNote(t *testing.T) {
	cases := []struct {
		name string
		ev   *agent.CompactionDoneEvent
		want string
	}{
		{
			name: "trim fallback",
			ev: &agent.CompactionDoneEvent{
				BeforeTokens: 1000, AfterTokens: 600, SavingsPct: 0.4, Method: "trim",
				ElapsedSeconds: 0.2, OldMsgCount: 4, KeepMsgCount: 6,
				IneffectiveNote: "summarization failed (bad template); old messages trimmed",
			},
			want: "summarization failed (bad template); old messages trimmed",
		},
		{
			name: "nothing dropped",
			ev: &agent.CompactionDoneEvent{
				BeforeTokens: 1000, AfterTokens: 1000, Method: "trim",
				IneffectiveNote: "summarization failed (bad template); trim dropped nothing",
			},
			want: "summarization failed (bad template); trim dropped nothing",
		},
		{
			name: "no note either",
			ev: &agent.CompactionDoneEvent{
				BeforeTokens: 1000, AfterTokens: 600, Method: "trim", OldMsgCount: 4,
			},
			want: control.NoSummaryText,
		},
		{
			// yaah-2q0c: a skipped pass with no note carries the shared honest
			// done-line like every other surface, not the no-summary note —
			// "no summary produced" described a state no producer reaches.
			name: "skipped pass claims nothing",
			ev: &agent.CompactionDoneEvent{
				BeforeTokens: 1000, AfterTokens: 1000, Method: "skipped",
			},
			want: "context unchanged",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seq := 0
			next := func() string { seq++; return "cmp-" + strconv.Itoa(seq) }
			var got []any
			v := NewView()
			v.EnableCompaction(next)
			v.SendTo("s", captureUpdate(&got), &agent.CompactionStartedEvent{BeforeTokens: tc.ev.BeforeTokens, TargetTokens: tc.ev.BeforeTokens})
			v.SendTo("s", captureUpdate(&got), tc.ev)
			if len(got) != 3 {
				t.Fatalf("updates = %d, want 3 (start, chunk, done)", len(got))
			}
			if body := updateText(t, got[1]); body != tc.want {
				t.Fatalf("chunk body = %q, want the honest body %q", body, tc.want)
			}
			done := decodeUpdate(t, got[2])
			if done["status"] != CompactionCompleted {
				t.Fatalf("card must still close completed: %v", done)
			}
		})
	}
}

// TestView_compactionLineMatchesSharedLadder pins yaah-2q0c: the ACP
// surfaces speak the shared event ladder (agent.CompactionDoneEvent.
// HonestDoneLine) rather than a local re-spelling — the bracketed
// fallback line and the chunk's no-summary body are exactly what the
// event itself computes, and a summary-plus-note chunk keeps both.
func TestView_compactionLineMatchesSharedLadder(t *testing.T) {
	events := []*agent.CompactionDoneEvent{
		{Method: "skipped", BeforeTokens: 10, AfterTokens: 10},
		{Method: "skipped", IneffectiveNote: "nothing to summarize"},
		{Method: "trim", OldMsgCount: 4, IneffectiveNote: "summarization failed (timeout); old messages trimmed"},
		{Method: "trim", OldMsgCount: 4},
		{Method: "single", OldMsgCount: 3, Summary: "## Earlier discussion"},
		{Method: "single", OldMsgCount: 3, Summary: "body", IneffectiveNote: "provider cooling down"},
		// A stray summary on a pass that compacted nothing must not
		// surface: the skipped-pass guard rules OldMsgCount zero the
		// winner in both bodies (yaah-k1og).
		{Method: "single", OldMsgCount: 0, Summary: "stale"},
		{OldMsgCount: 3},
	}
	for _, ev := range events {
		fallback := "[" + ev.HonestDoneLine() + "]"
		if ev.Summary != "" && ev.OldMsgCount != 0 {
			fallback += "\n\n" + ev.Summary
			if ev.IneffectiveNote != "" {
				// The rider note rides after the summary on the
				// capability-less fallback too (yaah-2q0c).
				fallback += "\n\n" + ev.IneffectiveNote
			}
		}
		if got := compactionFallbackBody(ev); got != fallback {
			t.Errorf("event %+v: fallback body = %q, want the shared ladder line %q", ev, got, fallback)
		}
		if ev.OldMsgCount == 0 {
			// The skipped-pass guard: the honest line only, never a stray
			// summary a confused producer attached (yaah-k1og).
			if got := compactionCardBody(ev); got != ev.HonestDoneLine() {
				t.Errorf("event %+v: chunk body = %q, want the honest line %q", ev, got, ev.HonestDoneLine())
			}
			continue
		}
		if ev.Summary != "" {
			// The summary-verbatim chunk (plus its rider note) is pinned by
			// TestView_compactionSummaryStreamsRealSummary and the table in
			// TestView_compactionSummaryFallsBackToHonestNote.
			want := ev.Summary
			if ev.IneffectiveNote != "" {
				want += "\n\n" + ev.IneffectiveNote
			}
			if got := compactionCardBody(ev); got != want {
				t.Errorf("event %+v: chunk body = %q, want the summary with its rider note %q", ev, got, want)
			}
			continue
		}
		want := ev.HonestDoneLine()
		if ev.IneffectiveNote == "" {
			want = control.NoSummaryText
		}
		if got := compactionCardBody(ev); got != want {
			t.Errorf("event %+v: no-summary chunk body = %q, want %q", ev, got, want)
		}
	}
}

// TestView_compactionFallback pins the capability-gated fallback: a client
// without session.compaction gets plain agent_message_chunk text — one
// honest bracketed completion line, then the compacted context as ordinary
// output when the pass produced one. No card, no stats (yaah-28md).
func TestView_compactionFallback(t *testing.T) {
	t.Run("effective pass streams the summary", func(t *testing.T) {
		ev := &agent.CompactionDoneEvent{
			BeforeTokens: 10, AfterTokens: 4, SavingsPct: 0.6, Method: "single",
			ElapsedSeconds: 1.5, OldMsgCount: 3, Summary: "## Earlier discussion",
		}
		var got []any
		v := NewView() // no EnableCompaction: the client did not advertise the cap
		v.SendTo("s", captureUpdate(&got), ev)
		if len(got) != 1 {
			t.Fatalf("updates = %d, want 1", len(got))
		}
		m := decodeUpdate(t, got[0])
		if m["sessionUpdate"] != UpdateAgentMessageChunk {
			t.Fatalf("fallback variant = %v, want %s", m["sessionUpdate"], UpdateAgentMessageChunk)
		}
		if m["compactionId"] != nil {
			t.Fatalf("fallback must not be ID-addressed: %v", m)
		}
		if body, want := updateText(t, got[0]), "[context compacted (single)]\n\n## Earlier discussion"; body != want {
			t.Fatalf("fallback body = %q, want %q", body, want)
		}
	})
	t.Run("trim fallback carries the note", func(t *testing.T) {
		ev := &agent.CompactionDoneEvent{
			BeforeTokens: 10, AfterTokens: 4, Method: "trim", OldMsgCount: 3,
			IneffectiveNote: "summarization failed (timeout); old messages trimmed",
		}
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), ev)
		if body, want := updateText(t, got[0]), "[summarization failed (timeout); old messages trimmed]"; body != want {
			t.Fatalf("fallback body = %q, want %q", body, want)
		}
	})
	t.Run("skipped pass claims nothing", func(t *testing.T) {
		ev := &agent.CompactionDoneEvent{BeforeTokens: 10, AfterTokens: 10, Method: "skipped"}
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), ev)
		if body, want := updateText(t, got[0]), "[context unchanged]"; body != want {
			t.Fatalf("fallback body = %q, want %q", body, want)
		}
	})
	t.Run("skipped pass drops a stray summary", func(t *testing.T) {
		// The fallback tail carries the same skipped-pass guard as the
		// card body: no summary after "context unchanged" (yaah-k1og).
		ev := &agent.CompactionDoneEvent{Method: "single", OldMsgCount: 0, Summary: "stale"}
		var got []any
		v := NewView()
		v.SendTo("s", captureUpdate(&got), ev)
		if body, want := updateText(t, got[0]), "[context unchanged]"; body != want {
			t.Fatalf("fallback body = %q, want %q", body, want)
		}
	})
}

// TestView_planShape checks the todo→plan mapping, including status
// clamping for todo statuses outside the ACP enum.
func TestView_planShape(t *testing.T) {
	entries := planEntries([]todo.Item{
		{ID: "1", Content: "first", Status: "in_progress", Priority: "high"},
		{ID: "2", Content: "second", Status: "cancelled"},
	})
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].Content != "first" || entries[0].Status != PlanInProgress || entries[0].Priority != PriorityHigh {
		t.Errorf("entry 0 = %+v", entries[0])
	}
	if entries[1].Status != PlanPending {
		t.Errorf("cancelled todo should clamp to pending, got %+v", entries[1])
	}
}

// TestClientCaps_compactionGate checks the session.compaction
// capability decode through InitializeParams: the spec's object
// spelling ({}), the boolean spelling, and garbage all behave like the
// other flexCap fields; absent means unsupported.
func TestClientCaps_compactionGate(t *testing.T) {
	for name, payload := range map[string]struct {
		val string
		ok  bool
	}{
		"object":        {`{"session":{"compaction":{}}}`, true},
		"boolean":       {`{"session":{"compaction":true}}`, true},
		"absent":        {`{"session":{}}`, false},
		"garbage":       {`{"session":{"compaction":42}}`, false},
		"noSessionCaps": {`{}`, false},
	} {
		var p InitializeParams
		if err := json.Unmarshal([]byte(`{"protocolVersion":1,"clientCapabilities":`+payload.val+`}`), &p); err != nil {
			t.Fatalf("%s: decode failed: %v", name, err)
		}
		if got := capsSupportsCompaction(p.ClientCapabilities); got != payload.ok {
			t.Errorf("%s: capsSupportsCompaction = %v, want %v", name, got, payload.ok)
		}
	}
}

// TestView_subAgentWorldSuffix pins the per-dispatch world suffix on the
// sub-agent chunks, including the inline degradation reason.
func TestView_subAgentWorldSuffix(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentStartEvent{Role: "dev", Prompt: "p", World: "worktree"})
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentEndEvent{
		Role: "dev", World: "worktree", WorldDegraded: true, WorldReason: "no image",
	})
	if len(got) != 2 {
		t.Fatalf("updates = %d, want 2", len(got))
	}
	start, end := updateText(t, got[0]), updateText(t, got[1])
	if !strings.Contains(start, "worktree") {
		t.Fatalf("start body = %q", start)
	}
	if !strings.Contains(end, "worktree (degraded: no image)") {
		t.Fatalf("end body = %q", end)
	}
}

func TestView_escalationIDsUseSessionAllocatorAndSeverityStatus(t *testing.T) {
	var seq int64
	next := func() string {
		seq++
		return "escalation-" + strconv.FormatInt(seq, 10)
	}
	first := NewView()
	first.EnableEscalations(next)
	second := NewView()
	second.EnableEscalations(next)
	var got []any
	first.SendTo("s", captureUpdate(&got), &agent.EscalationEvent{Severity: "info", SubAgentRole: "dev", Summary: "note"})
	second.SendTo("s", captureUpdate(&got), &agent.EscalationEvent{Severity: "critical", SubAgentRole: "dev", Summary: "stop"})
	a := decodeUpdate(t, got[0])
	b := decodeUpdate(t, got[1])
	if a["toolCallId"] == b["toolCallId"] {
		t.Fatalf("escalation ids collided across turns: %v", a["toolCallId"])
	}
	if a["status"] != StatusCompleted {
		t.Errorf("info status = %v, want completed", a["status"])
	}
	if b["status"] != StatusFailed {
		t.Errorf("critical status = %v, want failed", b["status"])
	}
}

func TestView_fallbackSubAgentIDsDoNotCollide(t *testing.T) {
	var got []any
	v := NewView()
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentStartEvent{Role: "dev", Prompt: "same"})
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentStartEvent{Role: "dev", Prompt: "same"})
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentEndEvent{Role: "dev", Prompt: "same"})
	v.SendTo("s", captureUpdate(&got), &agent.SubAgentEndEvent{Role: "dev", Prompt: "same"})
	if len(got) != 4 {
		t.Fatalf("updates = %d", len(got))
	}
	ids := make(map[string]bool)
	for _, u := range got {
		m := decodeUpdate(t, u)
		id, _ := m["toolCallId"].(string)
		if id == "" || id == "subagent:" {
			t.Fatalf("bad id %q", id)
		}
		ids[id] = true
	}
	if len(ids) != 2 {
		t.Fatalf("fallback ids = %v, want two distinct start/end pairs", ids)
	}
}

// TestView_toolCallIDCarriesTheSessionKey pins that a tool_call and its
// matching update are correlated by the event's session-unique Key, not by the
// run-scoped ID: two prompts of one session reuse the same ordinal, and keying
// on it made a later prompt's update address an earlier prompt's call
// (yaah-77f1).
func TestView_toolCallIDCarriesTheSessionKey(t *testing.T) {
	var got []any
	v := NewView()
	send := captureUpdate(&got)

	// Both prompts' first call: the same ordinal, a different key.
	v.SendTo("s", send, &agent.ToolStartEvent{Key: "turn-a.1", ID: 1, Name: "bash", Args: `{"command":"ls"}`})
	v.SendTo("s", send, &agent.ToolEndEvent{Key: "turn-a.1", ID: 1, Name: "bash", Args: `{"command":"ls"}`, Result: "a\n"})
	v.SendTo("s", send, &agent.ToolStartEvent{Key: "turn-b.1", ID: 1, Name: "bash", Args: `{"command":"pwd"}`})
	v.SendTo("s", send, &agent.ToolEndEvent{Key: "turn-b.1", ID: 1, Name: "bash", Args: `{"command":"pwd"}`, Result: "b\n"})

	if len(got) != 4 {
		t.Fatalf("updates = %d, want 4", len(got))
	}
	ids := make([]string, 0, len(got))
	for _, u := range got {
		m := decodeUpdate(t, u)
		id, _ := m["toolCallId"].(string)
		ids = append(ids, id)
	}
	// Within a prompt the call and its update share one id...
	if ids[0] != ids[1] || ids[2] != ids[3] {
		t.Fatalf("ids = %v, want each call/update pair to share its id", ids)
	}
	// ...and across prompts the reused ordinal cannot make them collide.
	if ids[0] == ids[2] {
		t.Fatalf("both prompts' first call = %q; the run ordinal leaked into the id", ids[0])
	}
	if ids[0] != "turn-a.1" || ids[2] != "turn-b.1" {
		t.Fatalf("ids = %v, want the events' session keys", ids)
	}
}

// TestView_toolCallIDKeyBeatsARepeatedProviderCallID pins the ordering the
// second review round asked for: a provider call id repeats across prompts
// because providers regenerate "call_1" per response, so the session key must
// win over it — not merely over the run-scoped ordinal. A provider id is still
// used when an event carries no key at all (yaah-77f1).
func TestView_toolCallIDKeyBeatsARepeatedProviderCallID(t *testing.T) {
	var got []any
	v := NewView()
	send := captureUpdate(&got)

	v.SendTo("s", send, &agent.ToolStartEvent{Key: "turn-a.1", ID: 1, CallID: "call_1", Name: "bash"})
	v.SendTo("s", send, &agent.ToolStartEvent{Key: "turn-b.1", ID: 1, CallID: "call_1", Name: "bash"})
	v.SendTo("s", send, &agent.ToolStartEvent{ID: 3, CallID: "call_7", Name: "bash"})

	if len(got) != 3 {
		t.Fatalf("updates = %d, want 3", len(got))
	}
	ids := make([]string, 0, 3)
	for _, u := range got {
		m := decodeUpdate(t, u)
		id, _ := m["toolCallId"].(string)
		ids = append(ids, id)
	}
	if ids[0] == ids[1] {
		t.Fatalf("two prompts sharing provider call id call_1 gave one toolCallId %q", ids[0])
	}
	if ids[0] != "turn-a.1" || ids[1] != "turn-b.1" {
		t.Fatalf("ids = %v, want each event's session key", ids)
	}
	if ids[2] != "call_7" {
		t.Fatalf("id for an event with no key = %q, want the provider call id", ids[2])
	}
}

// TestView_announcedCallKeepsItsProviderID pins the permission path's
// correlation: the approval middleware creates the client row under the
// provider call id before the dispatch emits ToolStartEvent (and before any
// Key exists), and ACP cannot rename a row. The execution pair must therefore
// reuse the announced id — rendering it under Key instead leaves the pending
// row dangling and opens a duplicate (yaah-77f1 review 4).
func TestView_announcedCallKeepsItsProviderID(t *testing.T) {
	var got []any
	v := NewView()
	send := captureUpdate(&got)

	// The permission request announced the row as call_1.
	v.Announce("call_1")

	v.SendTo("s", send, &agent.ToolStartEvent{Key: "turn-a.1", ID: 1, CallID: "call_1", Name: "bash"})
	v.SendTo("s", send, &agent.ToolEndEvent{Key: "turn-a.1", ID: 1, CallID: "call_1", Name: "bash", Result: "ok\n"})

	// An unannounced call in the same turn still correlates on its key.
	v.SendTo("s", send, &agent.ToolStartEvent{Key: "turn-a.2", ID: 2, CallID: "call_2", Name: "bash"})

	if len(got) != 3 {
		t.Fatalf("updates = %d, want 3", len(got))
	}
	first := decodeUpdate(t, got[0])
	second := decodeUpdate(t, got[1])
	third := decodeUpdate(t, got[2])

	if id, _ := first["toolCallId"].(string); id != "call_1" {
		t.Fatalf("announced start rendered under %q, want the announced call_1", id)
	}
	// The start must convert the announced row, not create a second one.
	if kind, _ := first["sessionUpdate"].(string); kind != UpdateToolCallUpdate {
		t.Fatalf("announced start sessionUpdate = %q, want %q (it must update the announced row)", kind, UpdateToolCallUpdate)
	}
	if id, _ := second["toolCallId"].(string); id != "call_1" {
		t.Fatalf("announced end rendered under %q, want the announced call_1", id)
	}
	if id, _ := third["toolCallId"].(string); id != "turn-a.2" {
		t.Fatalf("unannounced start rendered under %q, want its session key", id)
	}
}
