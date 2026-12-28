// Package types defines the core data structures for yaah's provider
// communication layer: chat messages, tool definitions, and provider
// request/response shapes. These follow the OpenAI Chat Completions
// format, which is the de-facto standard across providers.
package types

import (
	"encoding/json"
	"time"
)

// Message represents a single chat message in the agent's internal
// conversation history. It is NOT the wire format sent to providers — see
// providers/wire.go for the lowering step that handles provider-specific
// serialization (content nullability, reasoning_content presence, etc.).
type Message struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	Refusal          string `json:"refusal,omitempty"`
	ReasoningContent string `json:"reasoning_content,omitempty"`
	// ReasoningSignature is the opaque signature an Anthropic-compatible
	// provider returns with a thinking block. It must be replayed verbatim
	// alongside ReasoningContent or the request is rejected with
	// "the thinking mode must be passed back to the API".
	ReasoningSignature string        `json:"reasoning_signature,omitempty"`
	ToolCalls          []ToolCall    `json:"tool_calls,omitempty"`
	ToolCallID         string        `json:"tool_call_id,omitempty"`
	Name               string        `json:"name,omitempty"`
	CacheControl       *CacheControl `json:"cache_control,omitempty"`
	// Parts are the multimodal members of a user row (image/audio next to
	// the text). They ride persistence like every other field, and the
	// provider lowerings emit them as the message's content; Content stays
	// the transcript/display projection. Text-only sessions never set them.
	Parts []ContentPart `json:"parts,omitempty"`
	// Outcome is the structured result of the tool call this row answers
	// (role "tool" only). It is engine bookkeeping, never provider wire
	// data, so it is excluded from marshalling; the zero value is
	// ToolOutcomeUnknown (a call whose outcome was not recorded).
	Outcome ToolOutcome `json:"-"`
	// Duration is the measured execution time of the tool call this row
	// answers (role "tool" only). Zero means unmeasured — either a row
	// written before durations were persisted or an interval under the
	// persisted resolution — and must render as "no data", never as 0ms.
	Duration time.Duration `json:"-"`
}

// ContentPart is one multimodal member of a user message: the
// provider-agnostic shape the ACP image/audio prompt blocks lower into.
// Type is "text", "image", or "audio". Images carry either base64 Data
// (with MimeType) or a URL reference; audio carries base64 Data with a
// MimeType.
type ContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Data     string `json:"data,omitempty"`
	URL      string `json:"url,omitempty"`
}

// CacheControl marks a message for Anthropic prompt caching.
type CacheControl struct {
	Type string `json:"type"`
}

// ToolCall represents a single tool call requested by the model.
type ToolCall struct {
	ID       string     `json:"id"`
	Index    int        `json:"index,omitempty"`
	Type     string     `json:"type"`
	Function ToolCallFn `json:"function"`
}

// ToolCallFn is the function within a tool call.
type ToolCallFn struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolFn defines the JSON Schema for a tool's parameters.
type ToolFn struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ToolDef wraps a tool function definition.
type ToolDef struct {
	Type     string `json:"type"`
	Function ToolFn `json:"function"`
}

// ChatRequest is the request body sent to /chat/completions.
type ChatRequest struct {
	Model      string    `json:"model"`
	Messages   []Message `json:"messages"`
	Tools      []ToolDef `json:"tools,omitempty"`
	ToolChoice any       `json:"tool_choice,omitempty"`
	// Temperature and TopP are optional sampling controls; nil omits the
	// field so the provider's default applies. Pointers keep an explicit
	// 0 (deterministic sampling) distinct from unset.
	Temperature     *float64        `json:"temperature,omitempty"`
	TopP            *float64        `json:"top_p,omitempty"`
	MaxTokens       int             `json:"max_tokens,omitempty"`
	Stream          bool            `json:"stream"`
	StreamOptions   *StreamOptions  `json:"stream_options,omitempty"`
	ResponseFormat  *ResponseFormat `json:"response_format,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`

	// SuppressReasoning omits the reasoning field from the wire entirely
	// instead of sending it empty. Set by the retry path after a provider
	// rejected the field: an empty value is still a present field, which is
	// exactly what drew the rejection.
	SuppressReasoning bool `json:"-"`
}

// ResponseFormat controls structured output mode.
type ResponseFormat struct {
	Type string `json:"type"`
}

// StreamOptions configures streaming behaviour (e.g. include_usage).
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// ChatResponse is the response from /chat/completions.
type ChatResponse struct {
	ID      string   `json:"id"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage,omitempty"`
}

// Choice is a single completion choice.
type Choice struct {
	Index        int     `json:"index"`
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

// UnknownPromptTokensInclusive marks an aggregate whose historical provider
// shapes do not establish an exact cache-inclusive prompt total.
const UnknownPromptTokensInclusive = -1

// Usage holds token usage statistics from the provider.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	// CachedPromptTokens is the running sum of prompt tokens served
	// from a provider context cache (deepseek's automatic prefix cache,
	// OpenAI-style prompt_tokens_details.cached_tokens). It is folded in
	// from PromptTokensDetails at accumulation time, not on the wire.
	CachedPromptTokens      int                      `json:"cached_prompt_tokens,omitempty"`
	CompletionTokensDetails *CompletionTokensDetails `json:"completion_tokens_details,omitempty"`
	PromptTokensDetails     *PromptTokensDetails     `json:"prompt_tokens_details,omitempty"`
	// PromptIncludesCache records whether PromptTokens already contains the
	// tokens in CachedPromptTokens. OpenAI-compatible providers report the
	// inclusive total; Anthropic-shaped providers report uncached input and
	// cache reads separately. It is an internal shape marker, never sent on
	// the wire, and is set at the provider boundary.
	PromptIncludesCache bool `json:"-"`
	// CacheInclusivePromptTokens is the exact inclusive total for an aggregate.
	// A single PromptIncludesCache bit cannot describe a mixture of provider
	// shapes, so Accumulate maintains this total from each contributor. Zero
	// means no explicit aggregate total; -1 marks restored history whose shape
	// is unknown.
	CacheInclusivePromptTokens int `json:"-"`
}

// CompletionTokensDetails breaks down where completion tokens were spent.
type CompletionTokensDetails struct {
	ReasoningTokens          int `json:"reasoning_tokens"`
	AudioTokens              int `json:"audio_tokens,omitempty"`
	AcceptedPredictionTokens int `json:"accepted_prediction_tokens,omitempty"`
	RejectedPredictionTokens int `json:"rejected_prediction_tokens,omitempty"`
}

// PromptTokensDetails breaks down prompt token usage.
type PromptTokensDetails struct {
	CachedTokens int `json:"cached_tokens"`
	AudioTokens  int `json:"audio_tokens,omitempty"`
}

// CacheTokens reports the prompt tokens served from a provider context
// cache, whichever shape the usage carries: raw provider usage nests
// them in PromptTokensDetails (deepseek's prompt_tokens_details
// .cached_tokens; Anthropic's cache reads mapped at parse time);
// aggregates accumulate them into the top-level CachedPromptTokens.
// The Done event carries both (the top-level field from the aggregate
// copy, the details re-derived for display consumers), so this helper
// PREFERS the top-level field — correct for every shape — and
// accumulators MUST use it rather than reading either field alone:
// reading both would double-count.
func (u Usage) CacheTokens() int {
	if u.CachedPromptTokens > 0 {
		return u.CachedPromptTokens
	}
	if d := u.PromptTokensDetails; d != nil {
		return d.CachedTokens
	}
	return 0
}

// Accumulate folds delta's billable counters into u — the one usage fold
// yaah's accumulators share, from the streaming chunk merger to the loop's
// running totals, the recovery ledger, and the sub-agent context accumulator.
// Cache reads normalize through CacheTokens so the nested-details and
// top-level shapes fold identically without double-counting; an aggregate's
// PromptTokensDetails stays nil for the same reason. CacheInclusivePromptTokens
// sums each contributor's exact occupancy, including across mixed provider
// shapes; unknown restored history stays unknown. PromptIncludesCache remains
// the raw-shape marker and is sticky for compatibility with existing consumers.
// Completion tokens details fold field
// by field: wire usage from OpenAI-compatible reasoning models carries them,
// and the one fold is where they survive into aggregates (the helpers this
// replaced — all but the recovery ledger — used to discard them, which is
// the single deliberate behavior change of the collapse).
func (u *Usage) Accumulate(delta Usage) {
	inclusive := UnknownPromptTokensInclusive
	if u.CacheInclusivePromptTokens >= 0 && delta.CacheInclusivePromptTokens >= 0 {
		inclusive = u.InclusivePromptTokens() + delta.InclusivePromptTokens()
	}
	u.PromptTokens += delta.PromptTokens
	u.CompletionTokens += delta.CompletionTokens
	u.TotalTokens += delta.TotalTokens
	u.CacheInclusivePromptTokens = inclusive
	if delta.PromptIncludesCache {
		u.PromptIncludesCache = true
	}
	if cached := delta.CacheTokens(); cached > 0 {
		u.CachedPromptTokens += cached
	}
	if d := delta.CompletionTokensDetails; d != nil {
		if u.CompletionTokensDetails == nil {
			u.CompletionTokensDetails = &CompletionTokensDetails{}
		}
		u.CompletionTokensDetails.ReasoningTokens += d.ReasoningTokens
		u.CompletionTokensDetails.AudioTokens += d.AudioTokens
		u.CompletionTokensDetails.AcceptedPredictionTokens += d.AcceptedPredictionTokens
		u.CompletionTokensDetails.RejectedPredictionTokens += d.RejectedPredictionTokens
	}
}

// Subtract returns the per-field difference between u and an earlier
// cumulative usage snapshot prev, clamping the counters at zero. It exists
// for live deltas over already-reported cumulative snapshots: a sub-agent
// loop's OnUsage carries a running total after every model call, and the
// difference from the previously reported snapshot is what a parent session
// can attribute mid-run. CompletionTokensDetails differences are reported
// field by field and left nil when neither side carries details or every
// difference is zero; PromptTokensDetails is deliberately not carried, since
// accumulated snapshots fold cache reads into CachedPromptTokens.
// CacheInclusivePromptTokens stays unknown when either snapshot's inclusive
// total is unknown rather than guessing a mixture of provider shapes.
func (u Usage) Subtract(prev Usage) Usage {
	out := Usage{
		PromptTokens:        max(u.PromptTokens-prev.PromptTokens, 0),
		CompletionTokens:    max(u.CompletionTokens-prev.CompletionTokens, 0),
		TotalTokens:         max(u.TotalTokens-prev.TotalTokens, 0),
		CachedPromptTokens:  max(u.CachedPromptTokens-prev.CachedPromptTokens, 0),
		PromptIncludesCache: u.PromptIncludesCache,
	}
	if u.CacheInclusivePromptTokens >= 0 && prev.CacheInclusivePromptTokens >= 0 {
		out.CacheInclusivePromptTokens = max(u.InclusivePromptTokens()-prev.InclusivePromptTokens(), 0)
	} else {
		out.CacheInclusivePromptTokens = UnknownPromptTokensInclusive
	}
	if u.CompletionTokensDetails != nil || prev.CompletionTokensDetails != nil {
		var cur, before CompletionTokensDetails
		if u.CompletionTokensDetails != nil {
			cur = *u.CompletionTokensDetails
		}
		if prev.CompletionTokensDetails != nil {
			before = *prev.CompletionTokensDetails
		}
		diff := CompletionTokensDetails{
			ReasoningTokens:          max(cur.ReasoningTokens-before.ReasoningTokens, 0),
			AudioTokens:              max(cur.AudioTokens-before.AudioTokens, 0),
			AcceptedPredictionTokens: max(cur.AcceptedPredictionTokens-before.AcceptedPredictionTokens, 0),
			RejectedPredictionTokens: max(cur.RejectedPredictionTokens-before.RejectedPredictionTokens, 0),
		}
		if diff != (CompletionTokensDetails{}) {
			out.CompletionTokensDetails = &diff
		}
	}
	return out
}

// ReasoningTokens reports the reasoning-token total whichever shape the
// usage carries: wire usage and aggregates both nest it in
// CompletionTokensDetails (OpenAI-compatible reasoning models report
// completion_tokens_details.reasoning_tokens; the loop keeps the same
// aggregate shape via Accumulate). Callers MUST use it rather than reading
// the field alone so a nil-details shape (a non-reasoning model) reads as
// zero without a nil guard at every site.
func (u Usage) ReasoningTokens() int {
	if d := u.CompletionTokensDetails; d != nil {
		return d.ReasoningTokens
	}
	return 0
}

// AddReasoningTokens folds n reasoning tokens into u's completion details.
// It is the scalar-side fold for restored session totals, keeping reasoning
// in the same details field Accumulate maintains, so no second top-level
// counter can drift against it.
func (u *Usage) AddReasoningTokens(n int) {
	if n <= 0 {
		return
	}
	if u.CompletionTokensDetails == nil {
		u.CompletionTokensDetails = &CompletionTokensDetails{}
	}
	u.CompletionTokensDetails.ReasoningTokens += n
}

// InclusivePromptTokens returns the cache-INCLUSIVE prompt total for
// display and GenAI semantic conventions. An explicit aggregate total takes
// precedence; raw usage falls back to the provider-set PromptIncludesCache
// shape marker. Unknown restored history returns zero.
func (u Usage) InclusivePromptTokens() int {
	if u.CacheInclusivePromptTokens < 0 {
		return 0
	}
	if u.CacheInclusivePromptTokens > 0 {
		return u.CacheInclusivePromptTokens
	}
	if u.PromptIncludesCache {
		return u.PromptTokens
	}
	return u.PromptTokens + u.CacheTokens()
}

// GenAIInputTokens returns the cache-INCLUSIVE prompt token total that
// the GenAI semantic conventions (gen_ai.usage.input_tokens) require.
// See InclusivePromptTokens for the shape rules. The Anthropic parse folds
// cache_creation_input_tokens into PromptTokens (creation tokens are
// processed input); CacheTokens keeps reporting only the cache READ
// portion, so Usage carries no separate creation field.
func (u Usage) GenAIInputTokens() int {
	return u.InclusivePromptTokens()
}

// ToolResultMsg creates a tool result message to append to the conversation.
func ToolResultMsg(callID, name, content string) Message {
	return Message{
		Role:       "tool",
		ToolCallID: callID,
		Name:       name,
		Content:    content,
	}
}

// UserMsg creates a user message.
func UserMsg(content string) Message {
	return Message{Role: "user", Content: content}
}

// UserMsgWithParts creates a user message carrying multimodal parts.
// Parts are the provider truth: when present, the OpenAI-compatible and
// Anthropic lowerings emit them as the message's content and Content is
// the transcript text (the display projection — placeholders where the
// media sits). Parts are only meaningful on user rows; lowerings ignore
// them everywhere else.
func UserMsgWithParts(content string, parts []ContentPart) Message {
	return Message{Role: "user", Content: content, Parts: parts}
}

// SystemMsg creates a system message.
func SystemMsg(content string) Message {
	return Message{Role: "system", Content: content}
}

// AssistantMsg creates an assistant message with optional tool calls.
func AssistantMsg(content string, toolCalls []ToolCall) Message {
	return Message{
		Role:      "assistant",
		Content:   content,
		ToolCalls: toolCalls,
	}
}

// Supervision constants shared by the tool layer (which observes facts)
// and the supervision layer (which classifies them). Keeping both sides
// on one symbol means a rename compiles instead of silently reverting
// the classification to warn-on-every-write.
const (
	// SupervisionKeyFileExisted is the CAPTURE-payload key the write tool sets
	// to report whether its target file existed before the call (bool). It is an
	// observation — the tool can only make it while it runs, after the
	// declaration has already been written (yaah-4nsi) — so the destructive
	// advisory reads it from the capture.
	SupervisionKeyFileExisted = "file_existed"

	// SupervisionKeyShellMayMutate is set by the shell tools when the command
	// they ran may have changed the workspace. It is a conservative admission
	// (a build may only write a cache), but it lets the intent-loop distinguish
	// a shell-driven change from a read-only shell turn (yaah-0sev).
	SupervisionKeyShellMayMutate = "shell_may_mutate"
)

// ToolSchemaRefPrefix is the SchemaRef prefix that classifies a trace fact as a
// tool DECLARATION (the call's intent) or its CAPTURE (the outcome, which adds
// ".applied"). Readers that count or join tool calls read it from here so they
// cannot disagree about what a tool call is: the supervisor snapshot
// (internal/agent/supervision) and the sub-agent usage profile
// (internal/agent/runner) both filter on it.
const ToolSchemaRefPrefix = "yaah.tool."

// ToolSchemaRef is the declaration SchemaRef for a tool name, the shape
// the trace middleware publishes and the supervision rules match on.
func ToolSchemaRef(tool string) string {
	return ToolSchemaRefPrefix + tool + ".v1"
}
