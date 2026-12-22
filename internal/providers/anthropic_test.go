package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/goatherdai/yaah/internal/types"
)

// ── lowering helpers ─────────────────────────────────────────────
// The SDK's content-block params are pointer unions; these helpers keep
// the lowering tests reading like the wire-format assertions they are.

func blockType(u anthropic.ContentBlockParamUnion) string {
	switch {
	case u.OfText != nil:
		return "text"
	case u.OfThinking != nil:
		return "thinking"
	case u.OfToolUse != nil:
		return "tool_use"
	case u.OfToolResult != nil:
		return "tool_result"
	default:
		return ""
	}
}

func blockText(u anthropic.ContentBlockParamUnion) string {
	if u.OfText != nil {
		return u.OfText.Text
	}
	return ""
}

func blockThinking(u anthropic.ContentBlockParamUnion) string {
	if u.OfThinking != nil {
		return u.OfThinking.Thinking
	}
	return ""
}

func blockToolUse(u anthropic.ContentBlockParamUnion) *anthropic.ToolUseBlockParam {
	return u.OfToolUse
}

func blockToolResult(u anthropic.ContentBlockParamUnion) *anthropic.ToolResultBlockParam {
	return u.OfToolResult
}

func textCacheControl(u anthropic.ContentBlockParamUnion) (anthropic.CacheControlEphemeralParam, bool) {
	if u.OfText != nil && u.OfText.CacheControl.Type != "" {
		return u.OfText.CacheControl, true
	}
	return anthropic.CacheControlEphemeralParam{}, false
}

// flattenText joins the text of all text blocks, mirroring how the model
// reads consecutive text blocks in one message: adjacent text runs
// concatenate.
func flattenText(blocks []anthropic.ContentBlockParamUnion) string {
	var sb strings.Builder
	for _, b := range blocks {
		sb.WriteString(blockText(b))
	}
	return sb.String()
}

// translateSSE unmarshals one raw SSE event payload into the SDK union and
// runs it through the translator, mirroring what the SDK decoder hands to
// translateAnthropicEvent in production.
func translateSSE(t *testing.T, data string, st *anthropicStreamState) (*StreamChunk, error) {
	t.Helper()
	var event anthropic.MessageStreamEventUnion
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		t.Fatalf("unmarshal event: %v", err)
	}
	return translateAnthropicEvent(event, st)
}

// ── request lowering ─────────────────────────────────────────────

func TestChatRequestToAnthropic_SystemMessages(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "system", Content: "You are helpful."},
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.System) != 1 {
		t.Fatalf("expected 1 system block, got %d", len(result.System))
	}
	if result.System[0].Text != "You are helpful." {
		t.Errorf("expected system text 'You are helpful.', got %q", result.System[0].Text)
	}
	// System blocks are TextBlockParams — the SDK injects the "text"
	// wire tag at marshal time (default:"text"), so the block kind is
	// asserted by the union type rather than a Type field here.

	if len(result.Messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result.Messages))
	}
	if result.Messages[0].Role != "user" {
		t.Errorf("expected message role 'user', got %q", result.Messages[0].Role)
	}
}

func TestChatRequestToAnthropic_Conversation(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi there!"},
			{Role: "user", Content: "How are you?"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(result.Messages))
	}
	if result.Messages[0].Role != "user" {
		t.Errorf("expected first message role 'user', got %q", result.Messages[0].Role)
	}
	if result.Messages[1].Role != "assistant" {
		t.Errorf("expected second message role 'assistant', got %q", result.Messages[1].Role)
	}
	if result.Messages[2].Role != "user" {
		t.Errorf("expected third message role 'user', got %q", result.Messages[2].Role)
	}
}

// TestChatRequestToAnthropic_MergesConsecutiveUser pins the merge shape for
// consecutive user messages: still one wire message (the Messages API
// requires merged user roles), but a blank-line separator text block sits
// between the two text runs. The separator is load-bearing — adjacent text
// blocks concatenate when the model reads them, so without it "First" and
// "Second" reach the model as the run-on "FirstSecond".
func TestChatRequestToAnthropic_MergesConsecutiveUser(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "First"},
			{Role: "user", Content: "Second"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.Messages) != 1 {
		t.Fatalf("expected 1 merged message, got %d", len(result.Messages))
	}
	content := result.Messages[0].Content
	if len(content) != 3 {
		t.Fatalf("expected 3 content blocks (text, separator, text), got %d", len(content))
	}
	if blockText(content[0]) != "First" || blockText(content[2]) != "Second" {
		t.Errorf("expected 'First' and 'Second' around the separator, got %q and %q",
			blockText(content[0]), blockText(content[2]))
	}
	if blockText(content[1]) != "\n\n" {
		t.Errorf("expected blank-line separator between merged user texts, got %q", blockText(content[1]))
	}
	if got := flattenText(content); got != "First\n\nSecond" {
		t.Errorf("merged text = %q; want %q (must not fuse into a run-on string)", got, "First\n\nSecond")
	}
	if _, ok := textCacheControl(content[1]); ok {
		t.Error("separator block must not carry cache_control")
	}
}

// TestChatRequestToAnthropic_SteerFollowUpNotFused is the regression for
// the steer bug (yaah-vkbu): a mid-run steer user message followed by the
// user's next prompt used to lower into adjacent text blocks with no
// boundary, reaching the model as the run-on "[STEER] yothis is a follow
// up". The messages must still merge into one user turn, but with an
// explicit separator so the model can tell them apart.
func TestChatRequestToAnthropic_SteerFollowUpNotFused(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "[STEER] yo"},
			{Role: "user", Content: "this is a follow up"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.Messages) != 1 {
		t.Fatalf("expected 1 merged user message, got %d", len(result.Messages))
	}
	content := result.Messages[0].Content
	if len(content) != 3 {
		t.Fatalf("expected 3 blocks (steer text, separator, follow-up text), got %d", len(content))
	}
	if blockText(content[0]) != "[STEER] yo" {
		t.Errorf("steer text block = %q; want %q", blockText(content[0]), "[STEER] yo")
	}
	if blockText(content[2]) != "this is a follow up" {
		t.Errorf("follow-up text block = %q; want %q", blockText(content[2]), "this is a follow up")
	}
	if got := flattenText(content); got != "[STEER] yo\n\nthis is a follow up" {
		t.Errorf("lowered text = %q; want %q (steer and follow-up must not fuse into a run-on)",
			got, "[STEER] yo\n\nthis is a follow up")
	}
}

// TestChatRequestToAnthropic_MergeSeparatorCacheControl pins cache_control
// behavior across a merge: the blank-line separator is synthetic lowering
// output and must never carry a breakpoint, while each merged message's
// breakpoint stays on its own text block.
func TestChatRequestToAnthropic_MergeSeparatorCacheControl(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "First", CacheControl: &types.CacheControl{Type: "ephemeral"}},
			{Role: "user", Content: "Second"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.Messages) != 1 || len(result.Messages[0].Content) != 3 {
		t.Fatalf("expected 1 merged message with 3 blocks, got %d messages / %d blocks",
			len(result.Messages), len(result.Messages[0].Content))
	}
	content := result.Messages[0].Content
	if cc, ok := textCacheControl(content[0]); !ok || cc.Type != "ephemeral" {
		t.Error("cache_control must stay on the first merged text block")
	}
	if _, ok := textCacheControl(content[1]); ok {
		t.Error("separator block must not carry cache_control")
	}
	if _, ok := textCacheControl(content[2]); ok {
		t.Error("unmarked follow-up text must not gain cache_control")
	}
}

func TestChatRequestToAnthropic_ToolCalls(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "Get weather"},
			{Role: "assistant", Content: "", ToolCalls: []types.ToolCall{
				{ID: "call_1", Type: "function", Function: types.ToolCallFn{Name: "get_weather", Arguments: `{"city":"NYC"}`}},
			}},
			{Role: "tool", ToolCallID: "call_1", Content: "72F sunny"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.Messages) != 3 {
		t.Fatalf("expected 3 messages (user, assistant, tool_result_user), got %d", len(result.Messages))
	}

	user1 := result.Messages[0]
	if user1.Role != "user" {
		t.Errorf("expected first message role 'user', got %q", user1.Role)
	}

	assistant := result.Messages[1]
	if assistant.Role != "assistant" {
		t.Errorf("expected assistant role, got %q", assistant.Role)
	}
	hasToolUse := false
	for _, block := range assistant.Content {
		if blockType(block) == "tool_use" {
			hasToolUse = true
			toolUse := blockToolUse(block)
			if toolUse.ID != "call_1" {
				t.Errorf("expected tool_use id 'call_1', got %q", toolUse.ID)
			}
			if toolUse.Name != "get_weather" {
				t.Errorf("expected tool_use name 'get_weather', got %q", toolUse.Name)
			}
		}
	}
	if !hasToolUse {
		t.Error("expected tool_use block in assistant message")
	}

	user2 := result.Messages[2]
	if user2.Role != "user" {
		t.Errorf("expected user role for tool result, got %q", user2.Role)
	}
	hasToolResult := false
	for _, block := range user2.Content {
		if blockType(block) == "tool_result" {
			hasToolResult = true
			toolResult := blockToolResult(block)
			if toolResult.ToolUseID != "call_1" {
				t.Errorf("expected tool_result tool_use_id 'call_1', got %q", toolResult.ToolUseID)
			}
		}
	}
	if !hasToolResult {
		t.Error("expected tool_result block in user message")
	}
}

func TestChatRequestToAnthropic_DropsDuplicateToolResult(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "go"},
			{Role: "assistant", Content: "", ToolCalls: []types.ToolCall{
				{ID: "call_1", Type: "function", Function: types.ToolCallFn{Name: "bash", Arguments: `{}`}},
			}},
			{Role: "tool", ToolCallID: "call_1", Content: "first"},
			{Role: "tool", ToolCallID: "call_1", Content: "second"}, // re-execution artifact
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	count := 0
	survivor := ""
	for _, m := range result.Messages {
		for _, block := range m.Content {
			tr := blockToolResult(block)
			if blockType(block) == "tool_result" && tr != nil && tr.ToolUseID == "call_1" {
				count++
				if len(tr.Content) > 0 && tr.Content[0].OfText != nil {
					survivor = tr.Content[0].OfText.Text
				}
			}
		}
	}
	if count != 1 {
		t.Fatalf("tool_result blocks for call_1 = %d; want 1 (duplicate must be dropped)", count)
	}
	if survivor != "first" {
		t.Errorf("surviving tool_result content = %q; want %q (first result wins)", survivor, "first")
	}
	if len(req.Messages) != 4 {
		t.Errorf("req.Messages mutated by lowering: len = %d; want 4", len(req.Messages))
	}
}

func TestChatRequestToAnthropic_Tools(t *testing.T) {
	params := json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`)
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Tools: []types.ToolDef{
			{Type: "function", Function: types.ToolFn{Name: "get_weather", Description: "Get weather", Parameters: params}},
		},
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.Tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result.Tools))
	}
	if result.Tools[0].OfTool == nil {
		t.Fatal("expected a custom tool param")
	}
	if result.Tools[0].OfTool.Name != "get_weather" {
		t.Errorf("expected tool name 'get_weather', got %q", result.Tools[0].OfTool.Name)
	}
	if !result.Tools[0].OfTool.Description.Valid() || result.Tools[0].OfTool.Description.Or("") != "Get weather" {
		t.Errorf("expected tool description 'Get weather', got valid=%v value=%q", result.Tools[0].OfTool.Description.Valid(), result.Tools[0].OfTool.Description.Or(""))
	}
}

func TestChatRequestToAnthropic_ToolSchemaRoundTrip(t *testing.T) {
	// The tool's JSON schema must survive the lowering round-trip —
	// properties, required, and any extra JSON-Schema keys.
	schema := `{"type":"object","properties":{"city":{"type":"string"}},"required":["city"],"additionalProperties":false}`
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Tools: []types.ToolDef{
			{Type: "function", Function: types.ToolFn{Name: "get_weather", Description: "Get weather", Parameters: json.RawMessage(schema)}},
		},
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	var wire struct {
		Tools []struct {
			InputSchema map[string]any `json:"input_schema"`
		} `json:"tools"`
	}
	body, err := json.Marshal(lowerAnthropicRequest(req, "auto"))
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatalf("unmarshal wire: %v", err)
	}
	if len(wire.Tools) != 1 {
		t.Fatalf("expected 1 tool on the wire, got %d", len(wire.Tools))
	}
	is := wire.Tools[0].InputSchema
	if is["type"] != "object" {
		t.Errorf("expected schema type 'object', got %v", is["type"])
	}
	if _, ok := is["properties"].(map[string]any); !ok {
		t.Errorf("expected properties object on the wire, got %T", is["properties"])
	}
	if req, ok := is["required"].([]any); !ok || len(req) != 1 || req[0] != "city" {
		t.Errorf("expected required [city] on the wire, got %v", is["required"])
	}
	if is["additionalProperties"] != false {
		t.Errorf("expected additionalProperties false to survive, got %v", is["additionalProperties"])
	}
}

func TestChatRequestToAnthropic_MaxTokensDefault(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 0,
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if result.MaxTokens != 4096 {
		t.Errorf("expected MaxTokens 4096, got %d", result.MaxTokens)
	}
}

func TestChatRequestToAnthropic_MaxTokensExplicit(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 8000,
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if result.MaxTokens != 8000 {
		t.Errorf("expected MaxTokens 8000, got %d", result.MaxTokens)
	}
}

func TestAnthropicClient_DefaultMaxTokens(t *testing.T) {
	client := NewAnthropicClient("https://api.z.ai/api/anthropic", "sk-test", 30)
	client.DefaultMaxTokens = 16000

	req := types.ChatRequest{
		Model:    "glm-5.3-flash",
		Messages: []types.Message{{Role: "user", Content: "Hello"}},
	}
	if got := client.lower(req).MaxTokens; got != 16000 {
		t.Errorf("provider default: expected MaxTokens 16000, got %d", got)
	}

	// An explicit per-request cap must win over the provider default.
	req.MaxTokens = 32000
	if got := client.lower(req).MaxTokens; got != 32000 {
		t.Errorf("explicit cap: expected MaxTokens 32000, got %d", got)
	}
}

func TestAnthropicClient_EndpointAwareFallbackMaxTokens(t *testing.T) {
	req := types.ChatRequest{
		Model:    "claude-3-haiku",
		Messages: []types.Message{{Role: "user", Content: "Hello"}},
	}

	native := NewAnthropicClient("https://api.anthropic.com", "sk-test", 30)
	if got := native.lower(req).MaxTokens; got != nativeAnthropicMaxTokens {
		t.Errorf("native endpoint: expected %d, got %d", nativeAnthropicMaxTokens, got)
	}

	compatible := NewAnthropicClient("https://api.z.ai/api/anthropic", "sk-test", 30)
	compatibleReq := req
	compatibleReq.Model = "unknown-model"
	if got := compatible.lower(compatibleReq).MaxTokens; got != compatibleAnthropicMaxTokens {
		t.Errorf("compatible endpoint: expected %d, got %d", compatibleAnthropicMaxTokens, got)
	}
	if compatibleAnthropicMaxTokens != 16384 {
		t.Errorf("compatible fallback = %d, want 16384 (room for reasoning tokens)", compatibleAnthropicMaxTokens)
	}
}

func TestAnthropicClient_EffectiveMaxTokens(t *testing.T) {
	client := NewAnthropicClient("https://api.z.ai/api/anthropic", "sk-test", 30)
	client.DefaultMaxTokens = 32000

	if got := client.EffectiveMaxTokens(types.ChatRequest{Model: "m"}); got != 32000 {
		t.Errorf("unset request: EffectiveMaxTokens = %d, want provider default 32000", got)
	}
	if got := client.EffectiveMaxTokens(types.ChatRequest{Model: "m", MaxTokens: 4096}); got != 4096 {
		t.Errorf("explicit cap: EffectiveMaxTokens = %d, want 4096", got)
	}

	client.DefaultMaxTokens = 0
	if got := client.EffectiveMaxTokens(types.ChatRequest{Model: "m"}); got != compatibleAnthropicMaxTokens {
		t.Errorf("fallback: EffectiveMaxTokens = %d, want %d", got, compatibleAnthropicMaxTokens)
	}
	if got := client.EffectiveMaxTokens(types.ChatRequest{Model: "claude-3-haiku"}); got != 4096 {
		t.Errorf("known lower-output model: EffectiveMaxTokens = %d, want 4096", got)
	}
}

func TestAnthropicClient_OutputTokenCeiling(t *testing.T) {
	req := types.ChatRequest{Model: "m"}

	native := NewAnthropicClient("https://api.anthropic.com", "sk-test", 30)
	if got := native.OutputTokenCeiling(req); got != nativeAnthropicMaxTokens {
		t.Errorf("native ceiling = %d, want %d", got, nativeAnthropicMaxTokens)
	}

	compatible := NewAnthropicClient("https://api.z.ai/api/anthropic", "sk-test", 30)
	if got := compatible.OutputTokenCeiling(req); got != 0 {
		t.Errorf("compatible ceiling for unknown model = %d, want 0 (unknown)", got)
	}
	if got := compatible.OutputTokenCeiling(types.ChatRequest{Model: "GLM-5.3"}); got != 32768 {
		t.Errorf("GLM-5.3 ceiling = %d, want 32768", got)
	}
	if got := compatible.OutputTokenCeiling(types.ChatRequest{Model: "claude-3-5-sonnet-20250620"}); got != 8192 {
		t.Errorf("dated Claude ceiling = %d, want 8192", got)
	}
	if got := compatible.OutputTokenCeiling(types.ChatRequest{Model: "claude-3.5-sonnet"}); got != 8192 {
		t.Errorf("dotted Claude ceiling = %d, want 8192", got)
	}
}

func TestChatRequestToAnthropic_CacheControlPassthrough(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "system", Content: "You are helpful.", CacheControl: &types.CacheControl{Type: "ephemeral"}},
			{Role: "user", Content: "Hello", CacheControl: &types.CacheControl{Type: "ephemeral"}},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if result.System[0].CacheControl.Type != "ephemeral" {
		t.Errorf("expected cache_control type 'ephemeral' on system block, got %q", result.System[0].CacheControl.Type)
	}

	cc, ok := textCacheControl(result.Messages[0].Content[0])
	if !ok {
		t.Fatal("expected cache_control on user text block")
	}
	if cc.Type != "ephemeral" {
		t.Errorf("expected cache_control type 'ephemeral', got %q", cc.Type)
	}
}

func TestChatRequestToAnthropic_ReasoningContent(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{
				Role:               "assistant",
				ReasoningContent:   "Let me think about this...",
				ReasoningSignature: "sig-abc123",
				Content:            "The answer is 42.",
			},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	blocks := result.Messages[0].Content
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks (thinking + text), got %d", len(blocks))
	}
	if blockType(blocks[0]) != "thinking" {
		t.Errorf("expected first block type 'thinking', got %q", blockType(blocks[0]))
	}
	// The signature must be replayed verbatim: fabricating an empty one is
	// what produced "the thinking mode must be passed back to the API".
	if got := blocks[0].OfThinking.Signature; got != "sig-abc123" {
		t.Errorf("thinking block signature = %q, want %q", got, "sig-abc123")
	}
	if blockThinking(blocks[0]) != "Let me think about this..." {
		t.Errorf("expected thinking content, got %q", blockThinking(blocks[0]))
	}
	if blockType(blocks[1]) != "text" {
		t.Errorf("expected second block type 'text', got %q", blockType(blocks[1]))
	}
}

// With reasoning_replay=auto, a thinking block without its provider
// signature is replayed as a thinking block with an empty signature:
// Anthropic-compatible endpoints accept it, and dropping the reasoning
// costs the model its chain-of-thought (yaah-v378.6). Replaying it as
// plain TEXT instead taught the model that its reasoning was visible
// output — it echoed the thinking into the answer (yaah-63wu).
func TestChatRequestToAnthropic_ThinkingWithoutSignatureReplaysAsThinking(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "assistant", ReasoningContent: "orphaned thinking", Content: "The answer is 42."},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	blocks := result.Messages[0].Content
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks (thinking + text), got %d", len(blocks))
	}
	if blockType(blocks[0]) != "thinking" {
		t.Fatalf("expected first block type 'thinking', got %q", blockType(blocks[0]))
	}
	if got := blocks[0].OfThinking.Signature; got != "" {
		t.Errorf("unsigned thinking block signature = %q, want empty", got)
	}
	if got := blockThinking(blocks[0]); got != "orphaned thinking" {
		t.Errorf("thinking block text = %q, want %q", got, "orphaned thinking")
	}
	for _, b := range blocks[1:] {
		if strings.Contains(blockText(b), "orphaned thinking") {
			t.Error("reasoning must not be duplicated into visible text under reasoning_replay=auto")
		}
	}
}

// reasoning_replay=auto is endpoint-aware: the native Anthropic API
// validates signatures, so unsigned thinking is omitted there, while
// Anthropic-compatible endpoints get the thinking block back.
func TestAnthropicClient_ReplayModeIsEndpointAware(t *testing.T) {
	cases := []struct {
		name    string
		baseURL string
		replay  string
		want    string
	}{
		{"compatible endpoint uses auto", "https://token-plan-sgp.xiaomimimo.com/anthropic", "", "auto"},
		{"compatible endpoint without scheme", "api.deepseek.com/anthropic", "", "auto"},
		{"native endpoint degrades to omit", "https://api.anthropic.com", "", "omit"},
		{"native endpoint with trailing slash", "https://api.anthropic.com/", "", "omit"},
		{"empty base URL means native", "", "", "omit"},
		{"explicit text wins", "https://api.deepseek.com/anthropic", "text", "text"},
		{"explicit omit wins", "https://api.deepseek.com/anthropic", "omit", "omit"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewAnthropicClient(tc.baseURL, "sk-test", 30)
			c.ReasoningReplay = tc.replay
			if got := c.replayMode(); got != tc.want {
				t.Errorf("replayMode() = %q, want %q", got, tc.want)
			}
		})
	}
}

// The lowered request reflects the endpoint-aware mode: a compatible
// endpoint replays unsigned thinking as a thinking block, while the
// native API drops it and keeps only the visible text.
func TestAnthropicClient_LowerReplaysUnsignedThinkingByEndpoint(t *testing.T) {
	req := types.ChatRequest{
		Model:     "m",
		MaxTokens: 100,
		Messages: []types.Message{
			{Role: "assistant", ReasoningContent: "orphaned thinking", Content: "The answer is 42."},
		},
	}

	compat := NewAnthropicClient("https://api.deepseek.com/anthropic", "sk-test", 30)
	blocks := compat.lower(req).Messages[0].Content
	if len(blocks) != 2 || blockType(blocks[0]) != "thinking" {
		t.Fatalf("compatible endpoint must replay unsigned thinking as thinking, got %v blocks", len(blocks))
	}

	native := NewAnthropicClient("https://api.anthropic.com", "sk-test", 30)
	blocks = native.lower(req).Messages[0].Content
	if len(blocks) != 1 || blockType(blocks[0]) != "text" {
		t.Fatalf("native endpoint must drop unsigned thinking and keep the answer, got %d blocks", len(blocks))
	}
	if strings.Contains(blockText(blocks[0]), "orphaned thinking") {
		t.Error("native endpoint must not fold reasoning into visible text")
	}
}

// reasoning_replay: omit restores the old behavior — unsigned thinking is
// dropped entirely, neither as thinking nor as text.
func TestChatRequestToAnthropic_ThinkingWithoutSignatureIsOmitted(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "assistant", ReasoningContent: "orphaned thinking", Content: "The answer is 42."},
		},
	}

	result := lowerAnthropicRequest(req, "omit")

	for _, b := range result.Messages[0].Content {
		if blockType(b) == "thinking" {
			t.Fatal("a thinking block with no signature must not be emitted under reasoning_replay=omit")
		}
		if strings.Contains(blockText(b), "orphaned thinking") {
			t.Fatal("a thinking block with no signature must not be replayed as text under reasoning_replay=omit")
		}
	}
}

// reasoning_replay: text downgrades even SIGNED reasoning to a text block,
// for endpoints that reject valid thinking replay.
func TestChatRequestToAnthropic_TextStrategyDowngradesSignedThinking(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{
				Role:               "assistant",
				ReasoningContent:   "Let me think about this...",
				ReasoningSignature: "sig-abc123",
				Content:            "The answer is 42.",
			},
		},
	}

	result := lowerAnthropicRequest(req, "text")

	for _, b := range result.Messages[0].Content {
		if blockType(b) == "thinking" {
			t.Fatal("reasoning_replay=text must not emit thinking blocks")
		}
	}
	var sawReasoningAsText bool
	for _, b := range result.Messages[0].Content {
		if strings.Contains(blockText(b), "Let me think about this...") {
			sawReasoningAsText = true
		}
	}
	if !sawReasoningAsText {
		t.Error("reasoning_replay=text must keep the reasoning in context as text")
	}
}

// A signature-validating gateway behind a compatible URL rejects the
// unsigned replay shape with 400. replayFallback recognizes only that
// rejection, drops unsigned thinking, and asks the caller to retry once.
func TestAnthropicClient_ReplayFallbackConditions(t *testing.T) {
	unsigned := []types.Message{{Role: "assistant", ReasoningContent: "cot", Content: "answer"}}
	signed := []types.Message{{Role: "assistant", ReasoningContent: "cot", ReasoningSignature: "sig", Content: "answer"}}
	cases := []struct {
		name   string
		replay string
		msgs   []types.Message
		err    error
		want   bool
	}{
		{"signature 400 with unsigned thinking", "", unsigned, &APIError{StatusCode: 400, Message: "thinking blocks must be signed"}, true},
		{"thinking block 400", "", unsigned, &APIError{StatusCode: 400, Message: "thinking blocks must be passed back to the API"}, true},
		{"thinking budget 400", "", unsigned, &APIError{StatusCode: 400, Message: "thinking.budget_tokens must be less than max_tokens"}, false},
		{"thinking unsupported 400", "", unsigned, &APIError{StatusCode: 400, Message: "thinking is not supported for this model"}, false},
		{"designed-for-thinking 400", "", unsigned, &APIError{StatusCode: 400, Message: "this model is not designed for thinking"}, false},
		{"unsigned-thinking 400", "", unsigned, &APIError{StatusCode: 400, Message: "unsigned thinking is disabled"}, false},
		{"signature-only invalid-request 400", "", unsigned, &APIError{StatusCode: 400, Code: "invalid_request_error", Message: "invalid signature"}, true},
		{"signature-only without error code", "", unsigned, &APIError{StatusCode: 400, Message: "invalid signature"}, true},
		{"signature-only mixed-case code", "", unsigned, &APIError{StatusCode: 400, Code: "Invalid_Request_Error", Message: "invalid signature"}, true},
		{"signature-only auth 400", "", unsigned, &APIError{StatusCode: 400, Code: "authentication_error", Message: "invalid signature"}, false},
		{"unrelated 400", "", unsigned, &APIError{StatusCode: 400, Message: "bad request"}, false},
		{"non-400 status", "", unsigned, &APIError{StatusCode: 500, Message: "thinking broke"}, false},
		{"no unsigned thinking", "", signed, &APIError{StatusCode: 400, Message: "thinking blocks must be signed"}, false},
		{"explicit text mode", "text", unsigned, &APIError{StatusCode: 400, Message: "thinking blocks must be signed"}, false},
		{"native endpoint already omits", "auto", unsigned, &APIError{StatusCode: 400, Message: "signature invalid"}, false},
		{"non-provider error", "", unsigned, errors.New("connection reset"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			baseURL := "https://gateway.example/anthropic"
			if tc.name == "native endpoint already omits" {
				baseURL = "https://api.anthropic.com"
			}
			c := NewAnthropicClient(baseURL, "sk-test", 30)
			c.ReasoningReplay = tc.replay
			req := types.ChatRequest{Messages: tc.msgs}
			mode, got := c.replayFallback(req, tc.err)
			if got != tc.want {
				t.Fatalf("replayFallback() = %v, want %v", got, tc.want)
			}
			if got && mode != "omit" {
				t.Errorf("replayFallback() mode = %q, want omit", mode)
			}
			// The downgrade is only committed once the retry succeeds.
			if tc.want {
				if c.replayMode() != "auto" {
					t.Fatal("replayMode changed before the retry was validated")
				}
				c.acceptReplayFallback()
				if c.replayMode() != "omit" {
					t.Errorf("replayMode() = %q after a validated fallback, want omit", c.replayMode())
				}
			}
		})
	}
}

// The non-streaming path drops the unsigned thinking block and retries once
// when the endpoint rejects it.
func TestAnthropicSend_RetriesWithoutUnsignedThinkingWhenRejected(t *testing.T) {
	var attempts int
	var sentThinking []bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		body, _ := io.ReadAll(r.Body)
		sentThinking = append(sentThinking, strings.Contains(string(body), `"type":"thinking"`))
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(string(body), `"type":"thinking"`) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"thinking blocks must be signed"}}`)
			return
		}
		fmt.Fprint(w, `{"id":"m1","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	t.Cleanup(srv.Close)

	client := NewAnthropicClient(srv.URL, "sk-test", 30)
	resp, err := client.Send(context.Background(), types.ChatRequest{
		Model:     "m",
		MaxTokens: 64,
		Messages: []types.Message{
			{Role: "user", Content: "hi"},
			{Role: "assistant", ReasoningContent: "cot", Content: "answer"},
			{Role: "user", Content: "again"},
		},
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if resp == nil || resp.Choices[0].Message.Content != "ok" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts)
	}
	if !sentThinking[0] || sentThinking[1] {
		t.Errorf("thinking block presence per attempt = %v, want [true false]", sentThinking)
	}
	if client.replayMode() != "omit" {
		t.Errorf("replayMode() = %q after a validated fallback, want omit", client.replayMode())
	}
}

// The streaming path applies the same fallback: the rejection arrives
// before any event, so the retry cannot duplicate output.
func TestAnthropicSendStream_RetriesWithoutUnsignedThinkingWhenRejected(t *testing.T) {
	body := "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"m1","model":"m"}}` + "\n\n" +
		"event: content_block_start\n" +
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		"event: content_block_delta\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n" +
		"event: message_delta\n" +
		`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}` + "\n\n" +
		"event: message_stop\n" +
		`data: {"type":"message_stop"}` + "\n\n"

	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		reqBody, _ := io.ReadAll(r.Body)
		if strings.Contains(string(reqBody), `"type":"thinking"`) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"thinking blocks must be signed"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)

	client := NewAnthropicClient(srv.URL, "sk-test", 30)
	chunks, errs := client.SendStream(context.Background(), types.ChatRequest{
		Model:     "m",
		MaxTokens: 64,
		Messages: []types.Message{
			{Role: "user", Content: "hi"},
			{Role: "assistant", ReasoningContent: "cot", Content: "answer"},
			{Role: "user", Content: "again"},
		},
	})
	content, _, streamErr := drainStream(chunks, errs)
	if streamErr != nil {
		t.Fatalf("SendStream() error = %v", streamErr)
	}
	if content != "ok" {
		t.Errorf("streamed content = %q, want %q", content, "ok")
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts)
	}
	if client.replayMode() != "omit" {
		t.Errorf("replayMode() = %q after a validated fallback, want omit", client.replayMode())
	}
}

func TestChatRequestToAnthropic_TemperaturePassthrough(t *testing.T) {
	req := types.ChatRequest{
		Model:       "claude-3.5-sonnet",
		MaxTokens:   1000,
		Temperature: func() *float64 { v := 0.7; return &v }(),
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if !result.Temperature.Valid() || result.Temperature.Or(0) != 0.7 {
		t.Errorf("expected Temperature 0.7, got valid=%v value=%v", result.Temperature.Valid(), result.Temperature.Or(0))
	}
}

// TestChatRequestToAnthropic_TopPPassthrough pins the top_p lowering
// (parity W1.4) including an explicit 0, which a plain float64 plus
// `!= 0` check would have silently dropped.
func TestChatRequestToAnthropic_TopPPassthrough(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		TopP:      func() *float64 { v := 0.0; return &v }(),
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if !result.TopP.Valid() || result.TopP.Or(1) != 0 {
		t.Errorf("expected TopP 0, got valid=%v value=%v", result.TopP.Valid(), result.TopP.Or(1))
	}
	if result.Temperature.Valid() {
		t.Errorf("Temperature must stay unset when the request does not set it")
	}
}

func TestChatRequestToAnthropic_EmptySystem(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if len(result.System) != 0 {
		t.Errorf("expected 0 system blocks, got %d", len(result.System))
	}
}

func TestAnthropicClientInterface(t *testing.T) {
	client := NewAnthropicClient("https://api.anthropic.com", "sk-test", 30)
	if client == nil {
		t.Fatal("expected non-nil client")
	}
	var _ ModelLister = client
}

// ── ListModels ────────────────────────────────────────────────────
// Tier 1 is the Anthropic Models API at {base}/v1/models; tier 2 is the
// OpenAI-compatible list under the vendor's API root. The fixtures are
// the recorded shapes the configured gateways actually return (yaah-0cks).

// Tier 1 follows has_more across pages and asks for active models only:
// the API's defaults are 20 per page with deprecated included, either of
// which would quietly shrink the picker.
func TestAnthropicListModels_ModelsAPIPaginates(t *testing.T) {
	var hits []string
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.RequestURI())
		gotKey = r.Header.Get("x-api-key")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/models" && r.URL.Query().Get("after_id") == "":
			fmt.Fprint(w, `{"data":[{"type":"model","id":"claude-opus-5-5","display_name":"Claude Opus 5.5","created_at":"2026-01-01T00:00:00Z","lifecycle":"active"},{"type":"model","id":"claude-sonnet-6","display_name":"Claude Sonnet 6","created_at":"2026-01-01T00:00:00Z","lifecycle":"active"}],"first_id":"claude-opus-5-5","last_id":"claude-sonnet-6","has_more":true}`)
		case r.URL.Path == "/v1/models" && r.URL.Query().Get("after_id") == "claude-sonnet-6":
			fmt.Fprint(w, `{"data":[{"type":"model","id":"claude-haiku-6","display_name":"Claude Haiku 6","created_at":"2026-01-01T00:00:00Z","lifecycle":"active"}],"first_id":"claude-haiku-6","last_id":"claude-haiku-6","has_more":false}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	client := NewAnthropicClient(srv.URL, "sk-test", 30)
	got, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	want := []string{"claude-opus-5-5", "claude-sonnet-6", "claude-haiku-6"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListModels() = %v, want %v", got, want)
	}
	if len(hits) != 2 {
		t.Fatalf("requests = %v, want two pages", hits)
	}
	// The SDK encodes array query parameters as lifecycle[]=active; parse
	// rather than substring-match so the bracket encoding is not pinned.
	first, err := url.Parse(hits[0])
	if err != nil {
		t.Fatalf("parse %q: %v", hits[0], err)
	}
	q := first.Query()
	if q.Get("lifecycle[]") != "active" || q.Get("limit") != "1000" {
		t.Errorf("first page query = %q, want lifecycle[]=active and limit=1000", hits[0])
	}
	if gotKey != "sk-test" {
		t.Errorf("x-api-key = %q, want the configured key", gotKey)
	}
}

// ZAI serves the Models API at {base}/v1/models in the older, leaner
// shape — no capabilities, lifecycle, line, or limits. The SDK decodes
// absent fields as zero values, which must be enough to list the IDs.
func TestAnthropicListModels_AcceptsLeanGatewayShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/anthropic/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		fmt.Fprint(w, `{"data":[{"created_at":"2025-07-28T00:00:00Z","display_name":"GLM-4.5","id":"glm-4.5","type":"model"},{"created_at":"2025-07-28T00:00:00Z","display_name":"GLM-4.5-Air","id":"glm-4.5-air","type":"model"}]}`)
	}))
	t.Cleanup(srv.Close)

	client := NewAnthropicClient(srv.URL+"/api/anthropic", "sk-test", 30)
	got, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	want := []string{"glm-4.5", "glm-4.5-air"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListModels() = %v, want %v", got, want)
	}
}

// Gateways that shim /v1/messages without the Models API fall back to the
// OpenAI-compatible list under the API root, one trailing /anthropic
// segment up, authenticated with Bearer.
func TestAnthropicListModels_SiblingFallback(t *testing.T) {
	openAIList := `{"object":"list","data":[{"id":"m-1","object":"model","owned_by":"x"},{"id":"m-2","object":"model","owned_by":"x"}]}`
	wrapped404 := `{"code":500,"msg":"404 NOT_FOUND","success":false}`
	tests := []struct {
		name        string
		tier1Status int               // status for /anthropic/v1/models; 0 means 404
		routes      map[string]string // root-relative path → body; absent → 404
		want        []string
		wantErr     string
	}{
		{name: "deepseek-style root /models", routes: map[string]string{"/models": openAIList}, want: []string{"m-1", "m-2"}},
		{name: "xiaomi-style root /v1/models", routes: map[string]string{"/v1/models": openAIList}, want: []string{"m-1", "m-2"}},
		{name: "401 on the Models API still opens the fallback: same key, same host", tier1Status: http.StatusUnauthorized, routes: map[string]string{"/models": openAIList}, want: []string{"m-1", "m-2"}},
		{name: "wrapped 404 on /models is a miss, not a catalog", routes: map[string]string{"/models": wrapped404, "/v1/models": openAIList}, want: []string{"m-1", "m-2"}},
		{name: "wrapped 404 everywhere fails", routes: map[string]string{"/models": wrapped404}, wantErr: "response listed no models"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var tier2Auth []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/anthropic/v1/models" {
					status := tc.tier1Status
					if status == 0 {
						status = http.StatusNotFound
					}
					w.WriteHeader(status)
					fmt.Fprint(w, `{"type":"error","error":{"type":"error","message":"tier 1 failed"}}`)
					return
				}
				if r.URL.Path == "/models" || r.URL.Path == "/v1/models" {
					tier2Auth = append(tier2Auth, r.Header.Get("Authorization"))
				}
				body, ok := tc.routes[r.URL.Path]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					fmt.Fprint(w, `{"error":{"message":"Not Found","type":"not_found_error"}}`)
					return
				}
				fmt.Fprint(w, body)
			}))
			t.Cleanup(srv.Close)

			client := NewAnthropicClient(srv.URL+"/anthropic", "sk-test", 30)
			got, err := client.ListModels(context.Background())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("ListModels() error = %v, want it to contain %q", err, tc.wantErr)
				}
				if !strings.Contains(err.Error(), "anthropic models api") {
					t.Errorf("error = %q, want the tier 1 failure kept alongside the fallback's", err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("ListModels() error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ListModels() = %v, want %v", got, tc.want)
			}
			if len(tier2Auth) == 0 || tier2Auth[0] != "Bearer sk-test" {
				t.Errorf("sibling requests authenticated with %v, want Bearer sk-test", tier2Auth)
			}
		})
	}
}

// A base without a trailing /anthropic segment — the native API, or a
// gateway mounted elsewhere — never triggers the sibling probe: a 404
// there is the operator's problem to fix, not a cue to replay the key
// against a path nobody configured.
func TestAnthropicListModels_NoSiblingProbeWithoutAnthropicSuffix(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"type":"error","error":{"type":"not_found_error","message":"Not Found"}}`)
	}))
	t.Cleanup(srv.Close)

	client := NewAnthropicClient(srv.URL, "sk-test", 30)
	_, err := client.ListModels(context.Background())
	if err == nil || !strings.Contains(err.Error(), "anthropic models api") {
		t.Fatalf("ListModels() error = %v, want the Models API failure", err)
	}
	if !reflect.DeepEqual(paths, []string{"/v1/models"}) {
		t.Errorf("requested paths = %v, want only /v1/models", paths)
	}
}

// Tier 1 treats a well-formed response listing no models as a miss rather
// than an empty catalog, so the sibling fallback still gets its turn; with
// no sibling to fall back on, the miss is what gets reported.
func TestAnthropicListModels_EmptyModelsAPIIsAMiss(t *testing.T) {
	t.Run("with /anthropic base, tier 2 runs", func(t *testing.T) {
		var paths []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/anthropic/v1/models" {
				fmt.Fprint(w, `{"data":[],"has_more":false}`)
				return
			}
			fmt.Fprint(w, `{"object":"list","data":[{"id":"m-1","object":"model"}]}`)
		}))
		t.Cleanup(srv.Close)

		got, err := NewAnthropicClient(srv.URL+"/anthropic", "sk-test", 30).ListModels(context.Background())
		if err != nil {
			t.Fatalf("ListModels() error = %v", err)
		}
		if !reflect.DeepEqual(got, []string{"m-1"}) {
			t.Errorf("ListModels() = %v, want [m-1]", got)
		}
		if !reflect.DeepEqual(paths, []string{"/anthropic/v1/models", "/models"}) {
			t.Errorf("requested paths = %v, want tier 1 then the sibling /models", paths)
		}
	})

	t.Run("without /anthropic base, the miss is the error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[],"has_more":false}`)
		}))
		t.Cleanup(srv.Close)

		_, err := NewAnthropicClient(srv.URL, "sk-test", 30).ListModels(context.Background())
		if err == nil || !strings.Contains(err.Error(), "no active models listed") {
			t.Fatalf("ListModels() error = %v, want the empty-catalog miss", err)
		}
	})
}

// budgetServer answers 404 from every path except the ones in block, whose
// handlers spend the discovery budget (by calling spend) instead of
// answering, then wait for the client to go away. Spending only once the
// request has arrived keeps the test independent of scheduling latency. And
// because the client then returns without a response, there is no
// response-mediated happens-before; requested waits for every handler to
// return before reporting what arrived.
type budgetServer struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
}

func newBudgetServer(t *testing.T, spend func(), block map[string]bool, notFound string) *budgetServer {
	bs := &budgetServer{}
	bs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bs.mu.Lock()
		bs.paths = append(bs.paths, r.URL.Path)
		bs.mu.Unlock()
		if block[r.URL.Path] {
			spend()
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, notFound)
	}))
	t.Cleanup(bs.Close)
	return bs
}

func (bs *budgetServer) requested() []string {
	bs.Close()
	bs.mu.Lock()
	defer bs.mu.Unlock()
	return append([]string(nil), bs.paths...)
}

// A spent discovery budget stops the ladder: ListModels returns the tier 1
// failure rather than piling the fallback's own context errors on top, and
// no sibling request is made. The same rule holds between the two sibling
// mount points.
func TestAnthropicListModels_SpentBudgetStopsTheLadder(t *testing.T) {
	notFound := `{"type":"error","error":{"type":"not_found_error","message":"Not Found"}}`

	t.Run("budget spent during tier 1", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		srv := newBudgetServer(t, cancel, map[string]bool{"/anthropic/v1/models": true}, notFound)

		_, err := NewAnthropicClient(srv.URL+"/anthropic", "sk-test", 30).ListModels(ctx)
		if err == nil || !strings.Contains(err.Error(), "anthropic models api") {
			t.Fatalf("ListModels() error = %v, want the tier 1 failure", err)
		}
		if strings.Contains(err.Error(), "fallback") {
			t.Errorf("error = %q, want no fallback fragment once the budget is spent", err.Error())
		}
		if got := srv.requested(); !reflect.DeepEqual(got, []string{"/anthropic/v1/models"}) {
			t.Errorf("requested paths = %v, want tier 1 only", got)
		}
	})

	t.Run("budget spent during the first sibling mount point", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		srv := newBudgetServer(t, cancel, map[string]bool{"/models": true}, notFound)

		_, err := NewAnthropicClient(srv.URL+"/anthropic", "sk-test", 30).ListModels(ctx)
		if err == nil || !strings.Contains(err.Error(), srv.URL+"/models:") {
			t.Fatalf("ListModels() error = %v, want the first mount point's failure", err)
		}
		if strings.Contains(err.Error(), srv.URL+"/v1/models:") {
			t.Errorf("error = %q, want no second mount point attempted", err.Error())
		}
		if got := srv.requested(); !reflect.DeepEqual(got, []string{"/anthropic/v1/models", "/models"}) {
			t.Errorf("requested paths = %v, want tier 1 and the first mount point only", got)
		}
	})
}

func TestAnthropicSiblingRoot(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"https://api.deepseek.com/anthropic", "https://api.deepseek.com", true},
		{"https://api.z.ai/api/anthropic/", "https://api.z.ai/api", true},
		{"https://example.com/ANTHROPIC", "https://example.com", true},
		{"https://api.anthropic.com", "", false},
		{"https://example.com/anthropic-compatible", "", false},
		{"https://example.com/anthropic?x=1", "", false},
		{"/anthropic", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, ok := anthropicSiblingRoot(tc.in)
			if got != tc.want || ok != tc.ok {
				t.Errorf("anthropicSiblingRoot(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestChatRequestToAnthropic_PreservesModel(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3-opus",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	if result.Model != "claude-3-opus" {
		t.Errorf("expected model 'claude-3-opus', got %q", result.Model)
	}
}

func TestChatRequestToAnthropic_ToolResultWithoutUser(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "Do something"},
			{Role: "assistant", ToolCalls: []types.ToolCall{
				{ID: "call_1", Type: "function", Function: types.ToolCallFn{Name: "search", Arguments: `{"q":"test"}`}},
			}},
			{Role: "tool", ToolCallID: "call_1", Content: "result"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	lastMsg := result.Messages[len(result.Messages)-1]
	if lastMsg.Role != "user" {
		t.Errorf("expected last message to be user (wrap orphan tool results), got %q", lastMsg.Role)
	}
	hasToolResult := false
	for _, block := range lastMsg.Content {
		if blockType(block) == "tool_result" {
			hasToolResult = true
		}
	}
	if !hasToolResult {
		t.Error("expected tool_result block in orphan tool result message")
	}
}

func TestChatRequestToAnthropic_UserWithToolResults(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "Initial question"},
			{Role: "assistant", ToolCalls: []types.ToolCall{
				{ID: "c1", Type: "function", Function: types.ToolCallFn{Name: "read", Arguments: `{}`}},
			}},
			{Role: "tool", ToolCallID: "c1", Content: "file content"},
			{Role: "user", Content: "Now analyze it"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	secondUser := result.Messages[2]
	if secondUser.Role != "user" {
		t.Fatalf("expected third message role 'user', got %q", secondUser.Role)
	}
	hasToolResult := false
	hasText := false
	for _, block := range secondUser.Content {
		if blockType(block) == "tool_result" {
			hasToolResult = true
		}
		if blockType(block) == "text" && blockText(block) == "Now analyze it" {
			hasText = true
		}
	}
	if !hasToolResult {
		t.Error("expected tool_result block in user message")
	}
	if !hasText {
		t.Error("expected text block in user message")
	}
	// Existing shape pinned: tool_result + user text in one message needs no
	// separator — the tool_result block is already a visible boundary, and
	// synthetic text next to it would change every post-tool turn.
	if len(secondUser.Content) != 2 {
		t.Fatalf("expected exactly 2 blocks (tool_result, text), got %d", len(secondUser.Content))
	}
	if blockType(secondUser.Content[0]) != "tool_result" {
		t.Errorf("expected tool_result as first block, got %q", blockType(secondUser.Content[0]))
	}
}

// TestChatRequestToAnthropic_MergeSeparatorOnlyBetweenTexts pins the
// separator's boundary rules when a merged run carries tool results: the
// tool_result stays first in the user message immediately after its
// tool_use (no separator before it, adjacency preserved), the first text
// after the results gets no separator (the block boundary suffices), and
// only two consecutive user texts inside the merged message are separated.
func TestChatRequestToAnthropic_MergeSeparatorOnlyBetweenTexts(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "user", Content: "run the check"},
			{Role: "assistant", ToolCalls: []types.ToolCall{
				{ID: "call_1", Type: "function", Function: types.ToolCallFn{Name: "bash", Arguments: `{}`}},
			}},
			{Role: "tool", ToolCallID: "call_1", Content: "all green"},
			{Role: "user", Content: "now summarize"},
			{Role: "user", Content: "keep it short"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	// user, assistant(tool_use), user(tool_result + merged texts)
	if len(result.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(result.Messages))
	}
	merged := result.Messages[2]
	if merged.Role != "user" {
		t.Fatalf("expected merged user message after tool_use, got %q", merged.Role)
	}
	content := merged.Content
	if len(content) != 4 {
		t.Fatalf("expected 4 blocks (tool_result, text, separator, text), got %d", len(content))
	}
	if blockType(content[0]) != "tool_result" {
		t.Fatalf("first block must stay the tool_result adjacent to its tool_use, got %s", blockType(content[0]))
	}
	if tr := blockToolResult(content[0]); tr.ToolUseID != "call_1" {
		t.Errorf("tool_result tool_use_id = %q; want call_1", tr.ToolUseID)
	}
	if got := flattenText(content); got != "now summarize\n\nkeep it short" {
		t.Errorf("text after tool_result = %q; want %q (no separator next to tool_result, one between the two user texts)",
			got, "now summarize\n\nkeep it short")
	}
	if blockText(content[1]) == "\n\n" {
		t.Error("spurious separator between tool_result and following text; block boundary suffices")
	}
}

// TestChatRequestToAnthropic_ToolResultBeforeAssistant pins the multi-turn
// shape that produced provider 400 "tool_use ids were found without
// tool_result blocks immediately after": a completed tool turn
// (assistant tool_calls → tool results) followed by the assistant's final
// text and a new user prompt. The tool_result blocks must be flushed as a
// user message directly after the tool_use assistant message — not deferred
// until the next user turn, which would leave the final assistant message
// between the tool_use and its results.
func TestChatRequestToAnthropic_ToolResultBeforeAssistant(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Messages: []types.Message{
			{Role: "system", Content: "You are helpful"},
			{Role: "user", Content: "Get weather"},
			{Role: "assistant", Content: "", ToolCalls: []types.ToolCall{
				{ID: "call_00_abc", Type: "function", Function: types.ToolCallFn{Name: "get_weather", Arguments: `{"city":"NYC"}`}},
			}},
			{Role: "tool", ToolCallID: "call_00_abc", Content: "72F sunny"},
			{Role: "assistant", Content: "It is 72F and sunny in NYC."},
			{Role: "user", Content: "And tomorrow?"},
		},
	}

	result := lowerAnthropicRequest(req, "auto")

	// system is hoisted out: user, assistant(tool_use), user(tool_result),
	// assistant(text), user(text)
	if len(result.Messages) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(result.Messages))
	}
	wantRoles := []string{"user", "assistant", "user", "assistant", "user"}
	for i, want := range wantRoles {
		if string(result.Messages[i].Role) != want {
			t.Errorf("message %d: expected role %q, got %q", i, want, result.Messages[i].Role)
		}
	}

	// The message immediately after the tool_use assistant message must
	// carry the matching tool_result block.
	resultMsg := result.Messages[2]
	hasToolResult := false
	for _, block := range resultMsg.Content {
		if blockType(block) == "tool_result" && blockToolResult(block).ToolUseID == "call_00_abc" {
			hasToolResult = true
		}
	}
	if !hasToolResult {
		t.Error("expected tool_result for call_00_abc immediately after the tool_use assistant message")
	}

	// The final user turn must not be polluted with the earlier result.
	for _, block := range result.Messages[4].Content {
		if blockType(block) == "tool_result" {
			t.Error("final user message must not contain a tool_result block")
		}
	}
}

// ── response raising ─────────────────────────────────────────────

func anthropicTestMessage(content []anthropic.ContentBlockUnion, stopReason string, usage anthropic.Usage) anthropic.Message {
	return anthropic.Message{
		ID:         "msg_test",
		Model:      "claude-3.5-sonnet",
		Content:    content,
		StopReason: anthropic.StopReason(stopReason),
		Usage:      usage,
	}
}

func TestRaiseAnthropicResponse(t *testing.T) {
	resp := anthropicTestMessage([]anthropic.ContentBlockUnion{
		{Type: "text", Text: "Hello "},
		{Type: "text", Text: "world!"},
		{Type: "tool_use", ID: "toolu_1", Name: "get_weather", Input: json.RawMessage(`{"city":"NYC"}`)},
	}, "end_turn", anthropic.Usage{
		InputTokens:          50,
		OutputTokens:         30,
		CacheReadInputTokens: 20,
	})
	resp.ID = "msg_123"

	result := raiseAnthropicResponse(resp)

	if result.ID != "msg_123" {
		t.Errorf("expected ID 'msg_123', got %q", result.ID)
	}
	if result.Model != "claude-3.5-sonnet" {
		t.Errorf("expected Model 'claude-3.5-sonnet', got %q", result.Model)
	}
	if len(result.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(result.Choices))
	}

	choice := result.Choices[0]
	if choice.Message.Content != "Hello world!" {
		t.Errorf("expected content 'Hello world!', got %q", choice.Message.Content)
	}
	if choice.FinishReason != "stop" {
		t.Errorf("expected finish_reason 'stop', got %q", choice.FinishReason)
	}
	if len(choice.Message.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(choice.Message.ToolCalls))
	}
	if choice.Message.ToolCalls[0].Function.Name != "get_weather" {
		t.Errorf("expected tool call name 'get_weather', got %q", choice.Message.ToolCalls[0].Function.Name)
	}

	if result.Usage.PromptTokens != 50 {
		t.Errorf("expected PromptTokens 50, got %d", result.Usage.PromptTokens)
	}
	if result.Usage.PromptTokensDetails.CachedTokens != 20 {
		t.Errorf("expected CachedTokens 20, got %d", result.Usage.PromptTokensDetails.CachedTokens)
	}
}

func TestAnthropicResponseToChat_ToolUseStopReason(t *testing.T) {
	resp := anthropicTestMessage([]anthropic.ContentBlockUnion{
		{Type: "tool_use", ID: "toolu_2", Name: "search", Input: json.RawMessage(`{"query":"test"}`)},
	}, "tool_use", anthropic.Usage{InputTokens: 10, OutputTokens: 5})
	resp.ID = "msg_456"

	result := raiseAnthropicResponse(resp)

	if result.Choices[0].FinishReason != "tool_calls" {
		t.Errorf("expected finish_reason 'tool_calls' for tool_use stop, got %q", result.Choices[0].FinishReason)
	}
}

func TestAnthropicResponseToChat_Thinking(t *testing.T) {
	resp := anthropicTestMessage([]anthropic.ContentBlockUnion{
		{Type: "thinking", Thinking: "Hmm, let me consider..."},
		{Type: "text", Text: "The answer is 42."},
	}, "end_turn", anthropic.Usage{InputTokens: 20, OutputTokens: 15})
	resp.ID = "msg_789"

	result := raiseAnthropicResponse(resp)

	if result.Choices[0].Message.ReasoningContent != "Hmm, let me consider..." {
		t.Errorf("expected reasoning content, got %q", result.Choices[0].Message.ReasoningContent)
	}
	if result.Choices[0].Message.Content != "The answer is 42." {
		t.Errorf("expected text content, got %q", result.Choices[0].Message.Content)
	}
}

func TestAnthropicResponseToChat_MaxTokensStop(t *testing.T) {
	resp := anthropicTestMessage([]anthropic.ContentBlockUnion{
		{Type: "text", Text: "truncated..."},
	}, "max_tokens", anthropic.Usage{InputTokens: 10, OutputTokens: 4096})
	resp.ID = "msg_999"

	result := raiseAnthropicResponse(resp)

	if result.Choices[0].FinishReason != "length" {
		t.Errorf("expected finish_reason 'length' for max_tokens stop, got %q", result.Choices[0].FinishReason)
	}
}

func TestAnthropicResponseToChat_Usage(t *testing.T) {
	resp := anthropicTestMessage([]anthropic.ContentBlockUnion{
		{Type: "text", Text: "ok"},
	}, "end_turn", anthropic.Usage{
		InputTokens:          100,
		OutputTokens:         50,
		CacheReadInputTokens: 75,
	})
	resp.ID = "msg_xyz"

	result := raiseAnthropicResponse(resp)

	if result.Usage.PromptTokens != 100 {
		t.Errorf("expected PromptTokens 100, got %d", result.Usage.PromptTokens)
	}
	if result.Usage.CompletionTokens != 50 {
		t.Errorf("expected CompletionTokens 50, got %d", result.Usage.CompletionTokens)
	}
	if result.Usage.TotalTokens != 150 {
		t.Errorf("expected TotalTokens 150, got %d", result.Usage.TotalTokens)
	}
	if result.Usage.PromptTokensDetails.CachedTokens != 75 {
		t.Errorf("expected CachedTokens 75, got %d", result.Usage.PromptTokensDetails.CachedTokens)
	}
}

// ── finish reason and usage translation (yaah-70ay.4) ─────────────

func TestAnthropicFinishReason(t *testing.T) {
	tests := []struct {
		name string
		wire anthropic.StopReason
		want string
	}{
		{"empty", "", "stop"},
		{"end_turn", anthropic.StopReasonEndTurn, "stop"},
		{"stop_sequence", anthropic.StopReasonStopSequence, "stop"},
		{"tool_use", anthropic.StopReasonToolUse, "tool_calls"},
		{"max_tokens", anthropic.StopReasonMaxTokens, "length"},
		{"unknown", anthropic.StopReason("refusal"), "stop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := anthropicFinishReason(tt.wire); got != tt.want {
				t.Errorf("anthropicFinishReason(%q) = %q, want %q", tt.wire, got, tt.want)
			}
		})
	}
}

func TestAnthropicUsage(t *testing.T) {
	tests := []struct {
		name                          string
		input, creation, output, read int64
		want                          types.Usage
	}{
		{
			name: "all zero",
			want: types.Usage{PromptTokensDetails: &types.PromptTokensDetails{}, PromptIncludesCache: false},
		},
		{
			name:   "input and output only",
			input:  100,
			output: 50,
			want: types.Usage{
				PromptTokens:        100,
				CompletionTokens:    50,
				TotalTokens:         150,
				PromptTokensDetails: &types.PromptTokensDetails{},
				PromptIncludesCache: false,
			},
		},
		{
			name:     "cache creation counts as processed input",
			input:    100,
			creation: 20,
			output:   50,
			want: types.Usage{
				PromptTokens:        120,
				CompletionTokens:    50,
				TotalTokens:         170,
				PromptTokensDetails: &types.PromptTokensDetails{},
				PromptIncludesCache: false,
			},
		},
		{
			name:   "cache read stays a detail",
			input:  100,
			output: 50,
			read:   75,
			want: types.Usage{
				PromptTokens:        100,
				CompletionTokens:    50,
				TotalTokens:         150,
				PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: 75},
				PromptIncludesCache: false,
			},
		},
		{
			name:     "creation and read together",
			input:    100,
			creation: 20,
			output:   50,
			read:     75,
			want: types.Usage{
				PromptTokens:        120,
				CompletionTokens:    50,
				TotalTokens:         170,
				PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: 75},
				PromptIncludesCache: false,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := anthropicUsage(tt.input, tt.creation, tt.output, tt.read)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("anthropicUsage(%d, %d, %d, %d) = %+v, want %+v", tt.input, tt.creation, tt.output, tt.read, got, tt.want)
			}
		})
	}
}

func TestAnthropicPromptUsage(t *testing.T) {
	got := anthropicPromptUsage(100, 20, 75)
	want := types.Usage{
		PromptTokens:        120,
		TotalTokens:         120,
		PromptTokensDetails: &types.PromptTokensDetails{CachedTokens: 75},
		PromptIncludesCache: false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("anthropicPromptUsage(100, 20, 75) = %+v, want %+v", got, want)
	}
	zero := anthropicPromptUsage(0, 0, 0)
	if zero.PromptTokens != 0 || zero.CompletionTokens != 0 || zero.TotalTokens != 0 || zero.PromptTokensDetails.CachedTokens != 0 {
		t.Errorf("anthropicPromptUsage(0, 0, 0) = %+v, want all-zero counters", zero)
	}
}

// TestAnthropicStreamingNonStreamingParity pins yaah-70ay.4: the same wire
// values must translate to the same finish reason and usage whether they
// arrive as a complete Message (non-streaming) or as message_delta events
// (streaming). The stream omits usage while every counter is zero — that
// is the "no usage yet" signal, not a translation difference — so the usage
// cases carry non-zero values.
func TestAnthropicStreamingNonStreamingParity(t *testing.T) {
	reasons := []struct {
		name string
		wire string
		want string
	}{
		{"empty", "", "stop"},
		{"end_turn", "end_turn", "stop"},
		{"stop_sequence", "stop_sequence", "stop"},
		{"tool_use", "tool_use", "tool_calls"},
		{"max_tokens", "max_tokens", "length"},
		{"unknown", "refusal", "stop"},
	}
	for _, tt := range reasons {
		t.Run("stop_reason="+tt.name, func(t *testing.T) {
			stream := fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":{"input_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":0}}`, tt.wire)
			chunk, err := translateSSE(t, stream, &anthropicStreamState{})
			if err != nil {
				t.Fatalf("translate stream event: %v", err)
			}
			if chunk == nil || len(chunk.Choices) == 0 || chunk.Choices[0].FinishReason == nil {
				t.Fatal("stream message_delta produced no finish reason")
			}
			raised := raiseAnthropicResponse(anthropicTestMessage(nil, tt.wire, anthropic.Usage{}))
			if *chunk.Choices[0].FinishReason != raised.Choices[0].FinishReason {
				t.Errorf("finish reasons diverge: streaming %q, non-streaming %q", *chunk.Choices[0].FinishReason, raised.Choices[0].FinishReason)
			}
			if raised.Choices[0].FinishReason != tt.want {
				t.Errorf("both paths said %q, want canonical %q", raised.Choices[0].FinishReason, tt.want)
			}
		})
	}

	usages := []struct {
		name                          string
		input, creation, output, read int64
	}{
		{"input and output", 100, 0, 50, 0},
		{"cache creation", 100, 20, 50, 0},
		{"cache read", 100, 0, 50, 75},
		{"creation and read", 100, 20, 50, 75},
	}
	for _, tt := range usages {
		t.Run("usage="+tt.name, func(t *testing.T) {
			raised := raiseAnthropicResponse(anthropicTestMessage(nil, "end_turn", anthropic.Usage{
				InputTokens:              tt.input,
				CacheCreationInputTokens: tt.creation,
				OutputTokens:             tt.output,
				CacheReadInputTokens:     tt.read,
			}))
			stream := fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":%d}}`,
				tt.input, tt.creation, tt.read, tt.output)
			chunk, err := translateSSE(t, stream, &anthropicStreamState{})
			if err != nil {
				t.Fatalf("translate stream event: %v", err)
			}
			if chunk == nil || chunk.Usage == nil {
				t.Fatal("stream message_delta with non-zero usage produced no usage")
			}
			if !reflect.DeepEqual(raised.Usage, *chunk.Usage) {
				t.Errorf("usages diverge: non-streaming %+v, streaming %+v", raised.Usage, *chunk.Usage)
			}
		})
	}

	// The real Anthropic split: message_start carries the prompt counters and
	// message_delta only the output side. The consumer sums per-chunk usage
	// (llm.addStreamUsage), so the assembled stream must land on the same
	// counters as the non-streaming translation of the whole-message usage.
	t.Run("usage=real stream split sums to whole", func(t *testing.T) {
		const input, creation, output, read = 100, 20, 50, 75
		raised := raiseAnthropicResponse(anthropicTestMessage(nil, "end_turn", anthropic.Usage{
			InputTokens:              input,
			CacheCreationInputTokens: creation,
			OutputTokens:             output,
			CacheReadInputTokens:     read,
		}))
		startData := fmt.Sprintf(`{"type":"message_start","message":{"id":"msg_001","model":"claude-3.5-sonnet","usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":0}}}`, input, creation, read)
		startChunk, err := translateSSE(t, startData, &anthropicStreamState{})
		if err != nil {
			t.Fatalf("translate message_start: %v", err)
		}
		if startChunk == nil || startChunk.Usage == nil {
			t.Fatal("message_start with input usage produced no usage")
		}
		deltaData := fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":%d}}`, output)
		deltaChunk, err := translateSSE(t, deltaData, &anthropicStreamState{})
		if err != nil {
			t.Fatalf("translate message_delta: %v", err)
		}
		if deltaChunk == nil || deltaChunk.Usage == nil {
			t.Fatal("message_delta with output usage produced no usage")
		}
		start, delta := *startChunk.Usage, *deltaChunk.Usage
		if start.PromptTokens+delta.PromptTokens != raised.Usage.PromptTokens {
			t.Errorf("assembled PromptTokens %d, want %d", start.PromptTokens+delta.PromptTokens, raised.Usage.PromptTokens)
		}
		if start.CompletionTokens+delta.CompletionTokens != raised.Usage.CompletionTokens {
			t.Errorf("assembled CompletionTokens %d, want %d", start.CompletionTokens+delta.CompletionTokens, raised.Usage.CompletionTokens)
		}
		if start.TotalTokens+delta.TotalTokens != raised.Usage.TotalTokens {
			t.Errorf("assembled TotalTokens %d, want %d", start.TotalTokens+delta.TotalTokens, raised.Usage.TotalTokens)
		}
	})
}

// ── stream event translation ─────────────────────────────────────

func TestTranslateAnthropicEvent_MessageStart(t *testing.T) {
	data := `{"type":"message_start","message":{"id":"msg_001","model":"claude-3.5-sonnet"}}`

	chunk, err := translateSSE(t, data, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if chunk == nil {
		t.Fatal("expected non-nil chunk")
	}
	if chunk.ID != "msg_001" {
		t.Errorf("expected ID 'msg_001', got %q", chunk.ID)
	}
	if chunk.Model != "claude-3.5-sonnet" {
		t.Errorf("expected Model 'claude-3.5-sonnet', got %q", chunk.Model)
	}
}

func TestTranslateAnthropicEvent_TextStream(t *testing.T) {
	startData := `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`
	deltaData := `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`

	startChunk, err := translateSSE(t, startData, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if startChunk == nil {
		t.Fatal("expected non-nil start chunk")
	}
	if startChunk.Choices[0].Delta.Role != "assistant" {
		t.Errorf("expected role 'assistant' on text block start, got %q", startChunk.Choices[0].Delta.Role)
	}

	deltaChunk, err := translateSSE(t, deltaData, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deltaChunk == nil {
		t.Fatal("expected non-nil delta chunk")
	}
	if deltaChunk.Choices[0].Delta.Content != "Hello" {
		t.Errorf("expected content 'Hello', got %q", deltaChunk.Choices[0].Delta.Content)
	}
}

func TestTranslateAnthropicEvent_ToolUseStream(t *testing.T) {
	startData := `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_abc","name":"get_weather"}}`
	deltaData := `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"city\":\"NYC\"}"}}`

	st := &anthropicStreamState{}

	startChunk, err := translateSSE(t, startData, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if startChunk == nil {
		t.Fatal("expected non-nil tool_use start chunk")
	}
	tcs := startChunk.Choices[0].Delta.ToolCalls
	if len(tcs) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(tcs))
	}
	if tcs[0].ID != "toolu_abc" {
		t.Errorf("expected tool call ID 'toolu_abc', got %q", tcs[0].ID)
	}
	if tcs[0].Function.Name != "get_weather" {
		t.Errorf("expected function name 'get_weather', got %q", tcs[0].Function.Name)
	}

	deltaChunk, err := translateSSE(t, deltaData, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deltaChunk == nil {
		t.Fatal("expected non-nil tool_use delta chunk")
	}
	args := deltaChunk.Choices[0].Delta.ToolCalls[0].Function.Arguments
	if args != `{"city":"NYC"}` {
		t.Errorf("expected streamed args '{\"city\":\"NYC\"}', got %q", args)
	}
}

func TestTranslateAnthropicEvent_ToolUseMultiFragment(t *testing.T) {
	st := &anthropicStreamState{}

	startData := `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_xyz","name":"search"}}`
	translateSSE(t, startData, st)

	frag1 := `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"qu"}}`
	c1, err := translateSSE(t, frag1, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	frag2 := `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"ery\":\"hello\"}"}}`
	c2, err := translateSSE(t, frag2, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// The fragments must flow through unmodified; the consumer
	// (internal/agent/llm stream assembly) accumulates them by index.
	if got := c1.Choices[0].Delta.ToolCalls[0].Function.Arguments; got != `{"qu` {
		t.Errorf("fragment 1: expected %s, got %q", `{"qu`, got)
	}
	if got := c2.Choices[0].Delta.ToolCalls[0].Function.Arguments; got != `ery":"hello"}` {
		t.Errorf("fragment 2: expected %s, got %q", `ery":"hello"}`, got)
	}
}

func TestTranslateAnthropicEvent_MessageDelta(t *testing.T) {
	data := `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":42}}`

	chunk, err := translateSSE(t, data, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if chunk == nil {
		t.Fatal("expected non-nil chunk")
	}
	if chunk.Choices[0].FinishReason == nil {
		t.Fatal("expected non-nil finish_reason")
	}
	if *chunk.Choices[0].FinishReason != "stop" {
		t.Errorf("expected finish_reason 'stop', got %q", *chunk.Choices[0].FinishReason)
	}
	if chunk.Usage.CompletionTokens != 42 {
		t.Errorf("expected CompletionTokens 42, got %d", chunk.Usage.CompletionTokens)
	}
}

func TestTranslateAnthropicEvent_MessageDeltaToolUse(t *testing.T) {
	data := `{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":10}}`

	chunk, err := translateSSE(t, data, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if chunk.Choices[0].FinishReason == nil {
		t.Fatal("expected non-nil finish_reason")
	}
	if *chunk.Choices[0].FinishReason != "tool_calls" {
		t.Errorf("expected finish_reason 'tool_calls', got %q", *chunk.Choices[0].FinishReason)
	}
}

func TestTranslateAnthropicEvent_MessageDeltaMaxTokens(t *testing.T) {
	data := `{"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":4096}}`

	chunk, err := translateSSE(t, data, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if chunk.Choices[0].FinishReason == nil {
		t.Fatal("expected non-nil finish_reason")
	}
	if *chunk.Choices[0].FinishReason != "length" {
		t.Errorf("expected finish_reason 'length' for max_tokens, got %q", *chunk.Choices[0].FinishReason)
	}
}

func TestTranslateAnthropicEvent_MessageStopFallback(t *testing.T) {
	// A proxy that emits message_stop without a preceding message_delta
	// must still yield a finish reason so the assembled response is not
	// discarded as a premature close.
	st := &anthropicStreamState{}
	chunk, err := translateSSE(t, `{"type":"message_stop"}`, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if chunk == nil {
		t.Fatal("expected synthesized finish chunk")
	}
	if chunk.Choices[0].FinishReason == nil || *chunk.Choices[0].FinishReason != "stop" {
		t.Errorf("expected finish_reason 'stop', got %v", chunk.Choices[0].FinishReason)
	}
}

// TestTranslateAnthropicEvent_DeltaWithoutStopReasonThenStop pins that a
// non-conforming proxy that sends message_delta without a stop_reason and
// then message_stop yields exactly one finish chunk — the delta's chunk,
// with no second synthesized chunk from the fallback.
func TestTranslateAnthropicEvent_DeltaWithoutStopReasonThenStop(t *testing.T) {
	st := &anthropicStreamState{}
	deltaChunk, err := translateSSE(t, `{"type":"message_delta","delta":{},"usage":{"output_tokens":1}}`, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deltaChunk == nil || deltaChunk.Choices[0].FinishReason == nil || *deltaChunk.Choices[0].FinishReason != "stop" {
		t.Fatalf("expected finish chunk from the delta, got %+v", deltaChunk)
	}

	stopChunk, err := translateSSE(t, `{"type":"message_stop"}`, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stopChunk != nil {
		t.Errorf("expected no second finish chunk after any message_delta, got %+v", stopChunk)
	}
}

func TestTranslateAnthropicEvent_MessageStopAfterDelta(t *testing.T) {
	// Once a message_delta with stop_reason was seen, message_stop must
	// not emit a second finish chunk.
	st := &anthropicStreamState{}
	translateSSE(t, `{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`, st)
	chunk, err := translateSSE(t, `{"type":"message_stop"}`, st)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if chunk != nil {
		t.Errorf("expected no finish chunk after message_delta, got %+v", chunk)
	}
}

func TestTranslateAnthropicEvent_ThinkingStream(t *testing.T) {
	deltaData := `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me think"}}`

	chunk, err := translateSSE(t, deltaData, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if chunk == nil {
		t.Fatal("expected non-nil chunk")
	}
	if chunk.Choices[0].Delta.ReasoningContent != "Let me think" {
		t.Errorf("expected reasoning content 'Let me think', got %q", chunk.Choices[0].Delta.ReasoningContent)
	}
}

func TestTranslateAnthropicEvent_CachedTokensInUsage(t *testing.T) {
	data := `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":80}}`

	chunk, err := translateSSE(t, data, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if chunk.Usage.PromptTokensDetails == nil {
		t.Fatal("expected non-nil PromptTokensDetails")
	}
	if chunk.Usage.PromptTokensDetails.CachedTokens != 80 {
		t.Errorf("expected CachedTokens 80, got %d", chunk.Usage.PromptTokensDetails.CachedTokens)
	}
}

// ── error conversion ─────────────────────────────────────────────

func TestAnthropicErrorStatus(t *testing.T) {
	cases := map[string]int{
		"invalid_request_error":  400,
		"authentication_error":   401,
		"permission_error":       403,
		"not_found_error":        404,
		"request_too_large":      413,
		"rate_limit_error":       429,
		"overloaded_error":       529,
		"api_error":              500,
		"something_unrecognized": 500,
	}
	for errType, want := range cases {
		if got := anthropicErrorStatus(errType); got != want {
			t.Errorf("anthropicErrorStatus(%q) = %d, want %d", errType, got, want)
		}
	}
}

func TestAnthropicAPIError_MidStreamErrorEvent(t *testing.T) {
	// A mid-stream SSE `error` event surfaces through the SDK carrying the
	// (200) streaming status; the provider error type must map to the HTTP
	// status it would have carried as a non-2xx response, with the
	// provider's message preserved.
	var e anthropic.Error
	if err := e.UnmarshalJSON([]byte(`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)); err != nil {
		t.Fatalf("unmarshal error body: %v", err)
	}
	e.StatusCode = http.StatusOK

	apiErr, ok := anthropicAPIError(&e).(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T", anthropicAPIError(&e))
	}
	if apiErr.StatusCode != 529 {
		t.Errorf("expected status 529 for overloaded_error, got %d", apiErr.StatusCode)
	}
	if apiErr.Code != "overloaded_error" {
		t.Errorf("expected code 'overloaded_error', got %q", apiErr.Code)
	}
	if apiErr.Message != "Overloaded" {
		t.Errorf("expected message 'Overloaded', got %q", apiErr.Message)
	}
}

func TestAnthropicAPIError_Non2xxResponse(t *testing.T) {
	// A non-2xx response keeps the real HTTP status; the provider's error
	// type and message map into the structured APIError fields.
	var e anthropic.Error
	if err := e.UnmarshalJSON([]byte(`{"type":"error","error":{"type":"rate_limit_error","message":"Rate limited"}}`)); err != nil {
		t.Fatalf("unmarshal error body: %v", err)
	}
	e.StatusCode = http.StatusTooManyRequests

	apiErr, ok := anthropicAPIError(&e).(*APIError)
	if !ok {
		t.Fatalf("expected *APIError, got %T", anthropicAPIError(&e))
	}
	if apiErr.StatusCode != http.StatusTooManyRequests {
		t.Errorf("expected status 429, got %d", apiErr.StatusCode)
	}
	if apiErr.Code != "rate_limit_error" {
		t.Errorf("expected code 'rate_limit_error', got %q", apiErr.Code)
	}
	if apiErr.Message != "Rate limited" {
		t.Errorf("expected message 'Rate limited', got %q", apiErr.Message)
	}
}

func TestAnthropicAPIError_PassesThroughUnknownErrors(t *testing.T) {
	sentinel := errors.New("connection reset")
	if got := anthropicAPIError(sentinel); got != sentinel {
		t.Errorf("expected non-SDK errors to pass through unchanged, got %v", got)
	}
}

// ── end-to-end streaming (httptest) ───────────────────────────────

// sseServer serves a canned SSE body for one POST and returns the client.
func sseServer(t *testing.T, body string) (*httptest.Server, *AnthropicClient) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, NewAnthropicClient(srv.URL, "sk-test", 30)
}

func drainStream(chunks <-chan StreamChunk, errs <-chan error) (string, *string, error) {
	var content string
	var finishReason *string
	var streamErr error
	for chunks != nil || errs != nil {
		select {
		case ch, ok := <-chunks:
			if !ok {
				chunks = nil
				continue
			}
			for _, c := range ch.Choices {
				content += c.Delta.Content
				if c.FinishReason != nil {
					fr := *c.FinishReason
					finishReason = &fr
				}
			}
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if err != nil {
				streamErr = err
			}
		}
	}
	return content, finishReason, streamErr
}

// TestAnthropicSendStream_MidStreamErrorSurfaces pins that a provider
// `error` event ends the stream with the real structured APIError instead
// of a bare channel close that callers would misread as a premature close.
func TestAnthropicSendStream_MidStreamErrorSurfaces(t *testing.T) {
	body := "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"m1","model":"GLM-5.3"}}` + "\n\n" +
		"event: content_block_delta\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Thinking"}}` + "\n\n" +
		"event: error\n" +
		`data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n"

	_, client := sseServer(t, body)
	chunks, errs := client.SendStream(context.Background(), types.ChatRequest{
		Model:     "GLM-5.3",
		MaxTokens: 64,
		Messages:  []types.Message{{Role: "user", Content: "hi"}},
	})

	content, finishReason, streamErr := drainStream(chunks, errs)
	if streamErr == nil {
		t.Fatal("expected a mid-stream error, got nil")
	}
	var apiErr *APIError
	if !errors.As(streamErr, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", streamErr, streamErr)
	}
	if apiErr.StatusCode != 529 || apiErr.Code != "overloaded_error" {
		t.Errorf("got status %d code %q, want 529 overloaded_error", apiErr.StatusCode, apiErr.Code)
	}
	if finishReason != nil {
		t.Errorf("expected no finish reason on error, got %q", *finishReason)
	}
	if !strings.Contains(content, "Thinking") {
		t.Errorf("expected partial content before the error, got %q", content)
	}
}

// TestAnthropicSendStream_ProxyOmitsMessageDelta pins the message_stop
// fallback: a proxy that never sends message_delta still yields a finish
// reason so the assembled response is not discarded as a premature close.
func TestAnthropicSendStream_ProxyOmitsMessageDelta(t *testing.T) {
	body := "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"m1","model":"GLM-5.3"}}` + "\n\n" +
		"event: content_block_start\n" +
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		"event: content_block_delta\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"all done"}}` + "\n\n" +
		"event: content_block_stop\n" +
		`data: {"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_stop\n" +
		`data: {"type":"message_stop"}` + "\n\n"

	_, client := sseServer(t, body)
	chunks, errs := client.SendStream(context.Background(), types.ChatRequest{
		Model:     "GLM-5.3",
		MaxTokens: 64,
		Messages:  []types.Message{{Role: "user", Content: "hi"}},
	})

	content, finishReason, streamErr := drainStream(chunks, errs)
	if streamErr != nil {
		t.Fatalf("unexpected error: %v", streamErr)
	}
	if content != "all done" {
		t.Errorf("content = %q, want %q", content, "all done")
	}
	if finishReason == nil || *finishReason != "stop" {
		t.Fatalf("expected synthesized finish reason 'stop', got %v", finishReason)
	}
}

// ── review regression tests ──────────────────────────────────────

// messageServer serves a canned Messages API response for one POST and
// records the request headers.
func messageServer(t *testing.T) (*httptest.Server, *struct {
	Authorization string
	APIKey        string
	Body          map[string]any
}) {
	t.Helper()
	capture := &struct {
		Authorization string
		APIKey        string
		Body          map[string]any
	}{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capture.Authorization = r.Header.Get("Authorization")
		capture.APIKey = r.Header.Get("x-api-key")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &capture.Body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"m1","type":"message","role":"assistant","model":"claude-3.5-sonnet","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}`)
	}))
	t.Cleanup(srv.Close)
	return srv, capture
}

// TestAnthropicSend_IgnoresEnvCredentials pins that a stray
// ANTHROPIC_AUTH_TOKEN (or other SDK default credential source) never
// reaches the endpoint: yaah's configured API key is the only credential
// sent. Without WithoutEnvironmentDefaults the SDK's default chain would
// attach the env bearer token as an Authorization header alongside yaah's
// x-api-key.
func TestAnthropicSend_IgnoresEnvCredentials(t *testing.T) {
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "env-secret-token")
	t.Setenv("ANTHROPIC_API_KEY", "env-secret-api-key")

	srv, capture := messageServer(t)
	client := NewAnthropicClient(srv.URL, "sk-test", 30)

	resp, err := client.Send(context.Background(), types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 64,
		Messages:  []types.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Choices[0].Message.Content != "ok" {
		t.Errorf("expected content 'ok', got %q", resp.Choices[0].Message.Content)
	}
	if capture.Authorization != "" {
		t.Errorf("Authorization header must not be sent (env credentials must be ignored), got %q", capture.Authorization)
	}
	if capture.APIKey != "sk-test" {
		t.Errorf("expected x-api-key 'sk-test', got %q", capture.APIKey)
	}
}

// TestAnthropicSend_NoSDKNonStreamingTimeoutPolicy pins that the SDK's
// non-streaming policy never overrides yaah's timeout configuration.
// Messages.New otherwise caps calls at ten minutes and rejects requests
// whose max_tokens implies a longer call ("streaming is required") —
// breaking timeout=0 (unlimited) and large non-streaming token budgets
// that the previous transport allowed.
func TestAnthropicSend_NoSDKNonStreamingTimeoutPolicy(t *testing.T) {
	srv, _ := messageServer(t)

	// timeout=0 means unlimited; MaxTokens 32768 would make the SDK's
	// calculated policy reject the request client-side before the fix.
	client := NewAnthropicClient(srv.URL, "sk-test", 0)

	resp, err := client.Send(context.Background(), types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 32768,
		Messages:  []types.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("large non-streaming budget with unlimited timeout must not be rejected: %v", err)
	}
	if resp.Choices[0].Message.Content != "ok" {
		t.Errorf("expected content 'ok', got %q", resp.Choices[0].Message.Content)
	}
}

// TestAnthropicToolDescription_OmittedWhenEmpty pins the wire shape for
// descriptionless tools: the description field must be omitted entirely,
// matching the pre-SDK wire — never serialized as an empty string, which
// Anthropic-compatible endpoints may reject.
func TestAnthropicToolDescription_OmittedWhenEmpty(t *testing.T) {
	req := types.ChatRequest{
		Model:     "claude-3.5-sonnet",
		MaxTokens: 1000,
		Tools: []types.ToolDef{
			{Type: "function", Function: types.ToolFn{Name: "get_weather", Parameters: json.RawMessage(`{"type":"object"}`)}},
		},
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	body, err := json.Marshal(lowerAnthropicRequest(req, "auto"))
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	var wire struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatalf("unmarshal wire: %v", err)
	}
	if len(wire.Tools) != 1 {
		t.Fatalf("expected 1 tool on the wire, got %d", len(wire.Tools))
	}
	if _, present := wire.Tools[0]["description"]; present {
		t.Errorf("description must be omitted for descriptionless tools, got %v", wire.Tools[0]["description"])
	}
}

func TestAnthropicStreamUsageExcludesCacheFromPrompt(t *testing.T) {
	chunk, err := translateSSE(t, `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"model":"claude","usage":{"input_tokens":10,"cache_read_input_tokens":90,"output_tokens":0}}}`, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("translateSSE() error: %v", err)
	}
	if chunk == nil || chunk.Usage == nil {
		t.Fatal("message_start did not emit usage")
	}
	if chunk.Usage.PromptIncludesCache {
		t.Fatal("Anthropic usage must not be marked PromptIncludesCache")
	}
	if chunk.Usage.PromptTokens != 10 {
		t.Errorf("PromptTokens = %d, want uncached 10", chunk.Usage.PromptTokens)
	}
	if got := chunk.Usage.InclusivePromptTokens(); got != 100 {
		t.Errorf("InclusivePromptTokens() = %d, want 100", got)
	}
}

func TestAnthropicUsageIncludesCacheCreation(t *testing.T) {
	chunk, err := translateSSE(t, `{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"model":"claude","usage":{"input_tokens":10,"cache_creation_input_tokens":5,"cache_read_input_tokens":90,"output_tokens":0}}}`, &anthropicStreamState{})
	if err != nil {
		t.Fatalf("translateSSE() error: %v", err)
	}
	if chunk == nil || chunk.Usage == nil {
		t.Fatal("message_start did not emit usage")
	}
	if chunk.Usage.PromptTokens != 15 {
		t.Errorf("PromptTokens = %d, want input+creation 15", chunk.Usage.PromptTokens)
	}
	if got := chunk.Usage.InclusivePromptTokens(); got != 105 {
		t.Errorf("InclusivePromptTokens() = %d, want 105", got)
	}
}

// TestAnthropicContentParts pins the Phase 7 multimodal lowering on the
// native path: image parts become base64 image blocks, URL images become
// URL-source blocks, and text members lead the block list.
func TestAnthropicContentParts(t *testing.T) {
	req := types.ChatRequest{
		Model: "claude-sonnet-4-5",
		Messages: []types.Message{
			types.UserMsgWithParts("look:\n[image: image/png]", []types.ContentPart{
				{Type: "text", Text: "look:"},
				{Type: "image", Data: "AAAA", MimeType: "image/png"},
			}),
			types.UserMsgWithParts("[image]", []types.ContentPart{
				{Type: "image", URL: "https://example.com/cat.png"},
			}),
		},
	}
	if err := anthropicPartsError(req.Messages); err != nil {
		t.Fatalf("image parts must pass validation: %v", err)
	}
	result := lowerAnthropicRequest(req, "auto")
	for i, m := range result.Messages {
		if m.Role != anthropic.MessageParamRoleUser {
			continue
		}
		for _, block := range m.Content {
			switch {
			case block.OfImage != nil && block.OfImage.Source.OfBase64 != nil:
				if block.OfImage.Source.OfBase64.Data != "AAAA" {
					t.Errorf("base64 image data = %q", block.OfImage.Source.OfBase64.Data)
				}
			case block.OfImage != nil && block.OfImage.Source.OfURL != nil:
				if block.OfImage.Source.OfURL.URL != "https://example.com/cat.png" {
					t.Errorf("url image = %q", block.OfImage.Source.OfURL.URL)
				}
			}
		}
		_ = i
	}
}

// TestAnthropicPartsError pins the honesty rule: the Messages API has no
// audio input, so a request carrying an audio part fails with a clear
// error instead of a silently-lossy payload.
func TestAnthropicPartsError(t *testing.T) {
	clean := []types.Message{types.UserMsg("hi")}
	if err := anthropicPartsError(clean); err != nil {
		t.Fatalf("text-only request must pass: %v", err)
	}
	withAudio := []types.Message{types.UserMsgWithParts("listen:\n[audio: audio/wav]", []types.ContentPart{
		{Type: "text", Text: "listen:"},
		{Type: "audio", Data: "AAAA", MimeType: "audio/wav"},
	})}
	err := anthropicPartsError(withAudio)
	if err == nil || !strings.Contains(err.Error(), "audio") {
		t.Fatalf("audio request error = %v, want a clear audio rejection", err)
	}
	// The audio row must also survive validation of non-user roles untouched.
	if err := anthropicPartsError([]types.Message{{Role: "assistant", Parts: withAudio[0].Parts}}); err != nil {
		t.Fatalf("parts on non-user rows are ignored: %v", err)
	}
}

// TestAnthropicSend_RejectsSystemOnlyMessages pins the local guard against the
// wire shape that drew DeepSeek's 422 "missing field `messages`": the SDK
// omits an empty Messages slice, so a system-only request must fail locally
// before any HTTP call is made.
func TestAnthropicSend_RejectsSystemOnlyMessages(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		w.WriteHeader(http.StatusUnprocessableEntity)
	}))
	defer srv.Close()
	client := NewAnthropicClient(srv.URL, "sk-test", 30)
	req := types.ChatRequest{
		Model:     "deepseek-v4-pro",
		MaxTokens: 64,
		Messages:  []types.Message{{Role: "system", Content: "only a system prompt"}},
	}

	if _, err := client.Send(context.Background(), req); !errors.Is(err, errAnthropicEmptyMessages) {
		t.Fatalf("Send error = %v, want errAnthropicEmptyMessages", err)
	}
	chunks, errs := client.SendStream(context.Background(), req)
	_, _, streamErr := drainStream(chunks, errs)
	if !errors.Is(streamErr, errAnthropicEmptyMessages) {
		t.Fatalf("SendStream error = %v, want errAnthropicEmptyMessages", streamErr)
	}
	if hit {
		t.Error("provider was contacted despite an empty conversation")
	}
}
