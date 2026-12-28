package types

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func f64(v float64) *float64 { return &v }

func TestChatRequest_serializesToOpenAIFormat(t *testing.T) {
	req := ChatRequest{
		Model: "gpt-4o-mini",
		Messages: []Message{
			{Role: "system", Content: "You are helpful."},
			{Role: "user", Content: "Hello"},
		},
		Tools: []ToolDef{
			{
				Type: "function",
				Function: ToolFn{
					Name:        "read_file",
					Description: "Read a file",
					Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
				},
			},
		},
		Temperature: f64(0.7),
		TopP:        f64(0),
		Stream:      false,
	}

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Verify key fields are present
	s := string(data)
	for _, want := range []string{
		`"model":"gpt-4o-mini"`,
		`"role":"system"`,
		`"content":"You are helpful."`,
		`"name":"read_file"`,
		`"temperature":0.7`,
		`"top_p":0`,
		`"stream":false`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in output:\n%s", want, s)
		}
	}
}

func TestChatResponse_parsesToolCalls(t *testing.T) {
	body := `{
		"id": "chat-123",
		"object": "chat.completion",
		"model": "gpt-4o-mini",
		"choices": [{
			"index": 0,
			"message": {
				"role": "assistant",
				"content": null,
				"tool_calls": [{
					"id": "call_1",
					"type": "function",
					"function": {
						"name": "read_file",
						"arguments": "{\"path\":\"/tmp/test.txt\"}"
					}
				}]
			},
			"finish_reason": "tool_calls"
		}],
		"usage": {
			"prompt_tokens": 10,
			"completion_tokens": 20,
			"total_tokens": 30
		}
	}`

	var resp ChatResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if len(resp.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(resp.Choices))
	}

	msg := resp.Choices[0].Message
	if msg.Role != "assistant" {
		t.Errorf("role = %q, want assistant", msg.Role)
	}
	if len(msg.ToolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(msg.ToolCalls))
	}
	// Content may be empty string when the response contains tool_calls
	if msg.Content != "" {
		t.Errorf("expected empty content for tool_calls response, got %q", msg.Content)
	}
	if msg.ToolCalls[0].Function.Name != "read_file" {
		t.Errorf("tool name = %q, want read_file", msg.ToolCalls[0].Function.Name)
	}
	if msg.ToolCalls[0].Function.Arguments != `{"path":"/tmp/test.txt"}` {
		t.Errorf("tool args = %q", msg.ToolCalls[0].Function.Arguments)
	}

	if resp.Usage.TotalTokens != 30 {
		t.Errorf("total_tokens = %d, want 30", resp.Usage.TotalTokens)
	}
}

func TestChatResponse_parsesPlainTextResponse(t *testing.T) {
	body := `{
		"id": "chat-456",
		"choices": [{
			"index": 0,
			"message": {
				"role": "assistant",
				"content": "Hello! How can I help?"
			},
			"finish_reason": "stop"
		}]
	}`

	var resp ChatResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	msg := resp.Choices[0].Message
	if msg.Content != "Hello! How can I help?" {
		t.Errorf("content = %q", msg.Content)
	}
	if len(msg.ToolCalls) > 0 {
		t.Errorf("expected no tool calls for plain text response")
	}
}

func TestUsageGenAIInputTokens(t *testing.T) {
	t.Run("openai inclusive wire shape", func(t *testing.T) {
		// OpenAI reports PromptTokens that ALREADY INCLUDE the cached
		// subset in PromptTokensDetails — must not be double-counted.
		u := Usage{
			PromptTokens:        100,
			CompletionTokens:    42,
			TotalTokens:         142,
			PromptTokensDetails: &PromptTokensDetails{CachedTokens: 90},
			PromptIncludesCache: true,
		}
		if got := u.GenAIInputTokens(); got != 100 {
			t.Errorf("GenAIInputTokens() = %d, want 100", got)
		}
		if got := u.CacheTokens(); got != 90 {
			t.Errorf("CacheTokens() = %d, want 90 (cache READ portion only)", got)
		}
	})

	t.Run("anthropic exclusive stream aggregate", func(t *testing.T) {
		// Anthropic reports UNCACHED InputTokens separately from cache
		// reads; addStreamUsage folds the reads into the top-level
		// CachedPromptTokens and leaves PromptTokensDetails nil. The
		// GenAI semconv total must be the cache-inclusive sum.
		u := Usage{
			PromptTokens:       10,
			CompletionTokens:   42,
			TotalTokens:        52,
			CachedPromptTokens: 90,
		}
		if got := u.GenAIInputTokens(); got != 100 {
			t.Errorf("GenAIInputTokens() = %d, want 100", got)
		}
		if got := u.CacheTokens(); got != 90 {
			t.Errorf("CacheTokens() = %d, want 90 (cache READ portion only)", got)
		}
	})

	t.Run("uncached usage", func(t *testing.T) {
		u := Usage{PromptTokens: 42, CompletionTokens: 7, TotalTokens: 49}
		if got := u.GenAIInputTokens(); got != 42 {
			t.Errorf("GenAIInputTokens() = %d, want 42", got)
		}
	})

	t.Run("details without cached tokens", func(t *testing.T) {
		u := Usage{
			PromptTokens:        55,
			PromptTokensDetails: &PromptTokensDetails{CachedTokens: 0},
		}
		if got := u.GenAIInputTokens(); got != 55 {
			t.Errorf("GenAIInputTokens() = %d, want 55", got)
		}
	})

	t.Run("zero usage", func(t *testing.T) {
		if got := (Usage{}).GenAIInputTokens(); got != 0 {
			t.Errorf("GenAIInputTokens() = %d, want 0", got)
		}
	})
}

func TestUsageInclusivePromptTokensShapes(t *testing.T) {
	tests := []struct {
		name string
		u    Usage
		want int
	}{
		{
			name: "openai raw wire",
			u:    Usage{PromptTokens: 100, PromptTokensDetails: &PromptTokensDetails{CachedTokens: 90}, PromptIncludesCache: true},
			want: 100,
		},
		{
			name: "openai stream aggregate",
			u:    Usage{PromptTokens: 100, CachedPromptTokens: 90, PromptIncludesCache: true},
			want: 100,
		},
		{
			name: "anthropic raw wire",
			u:    Usage{PromptTokens: 10, PromptTokensDetails: &PromptTokensDetails{CachedTokens: 90}},
			want: 100,
		},
		{
			name: "anthropic stream aggregate",
			u:    Usage{PromptTokens: 10, CachedPromptTokens: 90},
			want: 100,
		},
		{
			name: "mixed provider aggregate",
			u:    Usage{PromptTokens: 110, CachedPromptTokens: 180, PromptIncludesCache: true, CacheInclusivePromptTokens: 200},
			want: 200,
		},
		{
			name: "unknown restored aggregate",
			u:    Usage{PromptTokens: 110, CachedPromptTokens: 180, CacheInclusivePromptTokens: UnknownPromptTokensInclusive},
			want: 0,
		},
		{
			name: "uncached",
			u:    Usage{PromptTokens: 42},
			want: 42,
		},
		{
			name: "zero",
			u:    Usage{},
			want: 0,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.u.InclusivePromptTokens(); got != tc.want {
				t.Errorf("InclusivePromptTokens() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestUsageReasoningTokens(t *testing.T) {
	t.Run("nil details read as zero", func(t *testing.T) {
		if got := (Usage{CompletionTokens: 5}).ReasoningTokens(); got != 0 {
			t.Errorf("ReasoningTokens = %d; want 0 without details", got)
		}
	})
	t.Run("details field is the total", func(t *testing.T) {
		u := Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 40}}
		if got := u.ReasoningTokens(); got != 40 {
			t.Errorf("ReasoningTokens = %d; want 40", got)
		}
	})
	t.Run("AddReasoningTokens folds into the shared details field", func(t *testing.T) {
		var u Usage
		u.AddReasoningTokens(30)
		u.AddReasoningTokens(12)
		u.AddReasoningTokens(0)
		if got := u.ReasoningTokens(); got != 42 {
			t.Errorf("ReasoningTokens = %d; want 42", got)
		}
		if u.CompletionTokensDetails == nil {
			t.Error("AddReasoningTokens must maintain the aggregate's CompletionTokensDetails")
		}
	})
	t.Run("Accumulate and AddReasoningTokens share one ledger", func(t *testing.T) {
		var u Usage
		u.AddReasoningTokens(5)
		u.Accumulate(Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 7}})
		if got := u.ReasoningTokens(); got != 12 {
			t.Errorf("ReasoningTokens = %d; want 12", got)
		}
	})
}

func TestUsageAccumulate(t *testing.T) {
	tests := []struct {
		name string
		base Usage
		d    Usage
		want Usage
	}{
		{
			name: "nested details cache reads fold to top level",
			d:    Usage{PromptTokens: 10, PromptTokensDetails: &PromptTokensDetails{CachedTokens: 90}},
			want: Usage{PromptTokens: 10, CachedPromptTokens: 90, CacheInclusivePromptTokens: 100},
		},
		{
			name: "top-level cache reads fold",
			d:    Usage{PromptTokens: 10, CachedPromptTokens: 90},
			want: Usage{PromptTokens: 10, CachedPromptTokens: 90, CacheInclusivePromptTokens: 100},
		},
		{
			name: "both shapes set counts once, not twice",
			d:    Usage{PromptTokens: 10, CachedPromptTokens: 90, PromptTokensDetails: &PromptTokensDetails{CachedTokens: 90}},
			want: Usage{PromptTokens: 10, CachedPromptTokens: 90, CacheInclusivePromptTokens: 100},
		},
		{
			name: "prompt includes cache is sticky true",
			d:    Usage{PromptTokens: 10, PromptIncludesCache: true},
			want: Usage{PromptTokens: 10, PromptIncludesCache: true, CacheInclusivePromptTokens: 10},
		},
		{
			name: "prompt includes cache stays false when the delta says so",
			d:    Usage{PromptTokens: 10},
			want: Usage{PromptTokens: 10, CacheInclusivePromptTokens: 10},
		},
		{
			name: "prompt includes cache stays sticky across deltas",
			base: Usage{PromptTokens: 5, PromptIncludesCache: true},
			d:    Usage{CompletionTokens: 5},
			want: Usage{PromptTokens: 5, CompletionTokens: 5, PromptIncludesCache: true, CacheInclusivePromptTokens: 5},
		},
		{
			name: "nil completion details stay nil",
			base: Usage{PromptTokens: 5},
			d:    Usage{CompletionTokens: 5},
			want: Usage{PromptTokens: 5, CompletionTokens: 5, CacheInclusivePromptTokens: 5},
		},
		{
			name: "populated completion details fold field by field",
			base: Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 3}},
			d:    Usage{CompletionTokens: 5, CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 7, AudioTokens: 2, AcceptedPredictionTokens: 1, RejectedPredictionTokens: 4}},
			want: Usage{CompletionTokens: 5, CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 10, AudioTokens: 2, AcceptedPredictionTokens: 1, RejectedPredictionTokens: 4}},
		},
		{
			name: "populated completion details onto nil base",
			d:    Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 7}},
			want: Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 7}},
		},
		{
			name: "mixed provider cache shapes preserve inclusive occupancy",
			base: Usage{PromptTokens: 100, CachedPromptTokens: 90, PromptIncludesCache: true},
			d:    Usage{PromptTokens: 10, CachedPromptTokens: 90},
			want: Usage{PromptTokens: 110, CachedPromptTokens: 180, PromptIncludesCache: true, CacheInclusivePromptTokens: 200},
		},
		{
			name: "unknown restored occupancy stays unknown",
			base: Usage{PromptTokens: 100, CachedPromptTokens: 90, CacheInclusivePromptTokens: UnknownPromptTokensInclusive},
			d:    Usage{PromptTokens: 10, CachedPromptTokens: 90},
			want: Usage{PromptTokens: 110, CachedPromptTokens: 180, CacheInclusivePromptTokens: UnknownPromptTokensInclusive},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.base
			got.Accumulate(tt.d)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Accumulate(%+v) over base %+v = %+v, want %+v", tt.d, tt.base, got, tt.want)
			}
		})
	}
}

func TestUsageSubtract(t *testing.T) {
	t.Run("normal cumulative delta", func(t *testing.T) {
		prev := Usage{PromptTokens: 100, CompletionTokens: 10, TotalTokens: 110, CachedPromptTokens: 90, CacheInclusivePromptTokens: 190, PromptIncludesCache: true}
		cur := Usage{PromptTokens: 120, CompletionTokens: 15, TotalTokens: 135, CachedPromptTokens: 95, CacheInclusivePromptTokens: 215, PromptIncludesCache: true}
		want := Usage{PromptTokens: 20, CompletionTokens: 5, TotalTokens: 25, CachedPromptTokens: 5, CacheInclusivePromptTokens: 25, PromptIncludesCache: true}
		if got := cur.Subtract(prev); !reflect.DeepEqual(got, want) {
			t.Errorf("Subtract = %+v, want %+v", got, want)
		}
	})

	t.Run("completion-only delta keeps inclusive at zero", func(t *testing.T) {
		prev := Usage{PromptTokens: 100, CompletionTokens: 10, TotalTokens: 110, CachedPromptTokens: 90, CacheInclusivePromptTokens: 190}
		cur := prev
		cur.CompletionTokens += 5
		cur.TotalTokens += 5
		got := cur.Subtract(prev)
		if got.PromptTokens != 0 || got.CachedPromptTokens != 0 || got.CacheInclusivePromptTokens != 0 {
			t.Errorf("Subtract = %+v, want zero prompt/cached/inclusive", got)
		}
		if got.CompletionTokens != 5 || got.TotalTokens != 5 {
			t.Errorf("Subtract = %+v, want completion 5 total 5", got)
		}
	})

	t.Run("completion details subtract field by field", func(t *testing.T) {
		prev := Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 10, AudioTokens: 2}}
		cur := Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 25, AudioTokens: 2, AcceptedPredictionTokens: 3, RejectedPredictionTokens: 4}}
		got := cur.Subtract(prev)
		want := &CompletionTokensDetails{ReasoningTokens: 15, AcceptedPredictionTokens: 3, RejectedPredictionTokens: 4}
		if !reflect.DeepEqual(got.CompletionTokensDetails, want) {
			t.Errorf("CompletionTokensDetails = %+v, want %+v", got.CompletionTokensDetails, want)
		}
		if got.PromptTokensDetails != nil {
			t.Errorf("PromptTokensDetails = %+v, want nil (never carried)", got.PromptTokensDetails)
		}
	})

	t.Run("details clamp when the snapshot regresses", func(t *testing.T) {
		prev := Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 10}}
		cur := Usage{CompletionTokensDetails: &CompletionTokensDetails{ReasoningTokens: 4}}
		if d := cur.Subtract(prev).CompletionTokensDetails; d != nil {
			t.Errorf("details = %+v, want nil when every difference clamps to zero", d)
		}
	})

	t.Run("details nil when absent or differences are zero", func(t *testing.T) {
		if d := (Usage{CompletionTokens: 1}).Subtract(Usage{}).CompletionTokensDetails; d != nil {
			t.Errorf("details = %+v, want nil when neither side carries them", d)
		}
		same := &CompletionTokensDetails{ReasoningTokens: 7}
		if d := (Usage{CompletionTokensDetails: same}).Subtract(Usage{CompletionTokensDetails: same}).CompletionTokensDetails; d != nil {
			t.Errorf("details = %+v, want nil when every difference is zero", d)
		}
	})

	t.Run("unknown inclusive propagates either way", func(t *testing.T) {
		known := Usage{PromptTokens: 100, CachedPromptTokens: 90, CacheInclusivePromptTokens: 190}
		unknown := Usage{PromptTokens: 120, CachedPromptTokens: 90, CacheInclusivePromptTokens: UnknownPromptTokensInclusive}
		if got := unknown.Subtract(known); got.CacheInclusivePromptTokens != UnknownPromptTokensInclusive {
			t.Errorf("Subtract unknown-cur inclusive = %d, want %d", got.CacheInclusivePromptTokens, UnknownPromptTokensInclusive)
		}
		if got := known.Subtract(unknown); got.CacheInclusivePromptTokens != UnknownPromptTokensInclusive {
			t.Errorf("Subtract unknown-prev inclusive = %d, want %d", got.CacheInclusivePromptTokens, UnknownPromptTokensInclusive)
		}
	})
}

// TestToolSchemaRef_PrefixClassifiesTheSameFacts pins the one relationship the
// two trace readers depend on (internal/agent/supervision/snapshot.go and
// internal/agent/runner/usage.go): a declaration's SchemaRef is built by
// ToolSchemaRef and therefore carries ToolSchemaRefPrefix, and its capture adds
// ".applied" to the same base — so a prefix filter and a constructor cannot
// drift apart into readers that disagree about what a tool call is (yaah-4nsi).
func TestToolSchemaRef_PrefixClassifiesTheSameFacts(t *testing.T) {
	for _, name := range []string{"ls", "write", "go_test", "bulk_files"} {
		decl := ToolSchemaRef(name)
		if !strings.HasPrefix(decl, ToolSchemaRefPrefix) {
			t.Errorf("ToolSchemaRef(%q) = %q, want prefix %q", name, decl, ToolSchemaRefPrefix)
		}
		if want := ToolSchemaRefPrefix + name + ".v1"; decl != want {
			t.Errorf("ToolSchemaRef(%q) = %q, want %q", name, decl, want)
		}
		if capture := decl + ".applied"; !strings.HasPrefix(capture, ToolSchemaRefPrefix) {
			t.Errorf("capture ref %q does not carry prefix %q", capture, ToolSchemaRefPrefix)
		}
	}
}
