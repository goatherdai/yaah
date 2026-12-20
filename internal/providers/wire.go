package providers

import "fmt"

import "github.com/goatherdai/yaah/internal/types"

// wireToolCall is the provider-facing tool call shape. It omits the Index
// field which is a stream-assembly artifact that must never be serialized
// on outbound requests (providers reject unknown fields or misinterpret it).
type wireToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function types.ToolCallFn `json:"function"`
}

// wireMessage is the provider-facing JSON shape for a single message. It
// differs from types.Message in three ways:
//
//  1. Content is any: a *string for text rows (assistant messages with only
//     tool_calls serialize as "content": null, the OpenAI requirement), or
//     a []wireContentPart array for user rows carrying multimodal parts.
//  2. ReasoningContent is *string: for thinking-mode providers it is always
//     present on assistant messages (even when empty); for non-thinking
//     providers it is omitted entirely.
//  3. ToolCalls use wireToolCall which strips the stream-only Index field.
//
// This is the "lowering" step — the single place that knows how yaah's
// internal conversation representation maps onto the OpenAI Chat wire format.
// Provider quirks belong here, not on types.Message.
type wireMessage struct {
	Role             string              `json:"role"`
	Content          any                 `json:"content"`
	Refusal          string              `json:"refusal,omitempty"`
	ReasoningContent *string             `json:"reasoning_content,omitempty"`
	ToolCalls        []wireToolCall      `json:"tool_calls,omitempty"`
	ToolCallID       string              `json:"tool_call_id,omitempty"`
	Name             string              `json:"name,omitempty"`
	CacheControl     *types.CacheControl `json:"cache_control,omitempty"`
}

// wireContentPart is one member of a user message's multimodal content
// array (the OpenAI Chat content-parts shape).
type wireContentPart struct {
	Type       string          `json:"type"`
	Text       string          `json:"text,omitempty"`
	ImageURL   *wireImageURL   `json:"image_url,omitempty"`
	InputAudio *wireInputAudio `json:"input_audio,omitempty"`
}

// wireImageURL references an image either as a data URI (inline base64)
// or as a remote URL.
type wireImageURL struct {
	URL string `json:"url"`
}

// wireInputAudio is the OpenAI audio input part: raw base64 plus a coarse
// format tag ("wav", "mp3").
type wireInputAudio struct {
	Data   string `json:"data"`
	Format string `json:"format"`
}

// wireRequest is the provider-facing request body. It mirrors
// types.ChatRequest but uses wireMessage for the messages array.
type wireRequest struct {
	Model           string                `json:"model"`
	Messages        []wireMessage         `json:"messages"`
	Tools           []types.ToolDef       `json:"tools,omitempty"`
	ToolChoice      any                   `json:"tool_choice,omitempty"`
	Temperature     *float64              `json:"temperature,omitempty"`
	TopP            *float64              `json:"top_p,omitempty"`
	MaxTokens       int                   `json:"max_tokens,omitempty"`
	Stream          bool                  `json:"stream"`
	StreamOptions   *types.StreamOptions  `json:"stream_options,omitempty"`
	ResponseFormat  *types.ResponseFormat `json:"response_format,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
}

// lowerOptions carries the switches the OpenAI-compatible lowering applies to
// one request. It is a struct rather than a row of positional booleans so that
// call sites state intent and cannot silently transpose two flags.
type lowerOptions struct {
	// ThinkingMode always emits reasoning_content on assistant messages.
	ThinkingMode bool
	// CopilotMode merges system messages into the conversation.
	CopilotMode bool
	// AllowPromotion lets conversation history promote ThinkingMode.
	AllowPromotion bool
	// CacheControl permits Anthropic-style cache_control breakpoints on the
	// outbound messages. cache_control is an Anthropic wire concept, not an
	// OpenAI one: strict compatible endpoints (Mistral, ZAI/GLM) answer 422
	// extra_forbidden when it appears. It is therefore opt-in per provider
	// (config `supports_cache_control`) and never implied by the
	// agents.default.prompt_caching knob, which only decides whether the
	// middleware stamps breakpoints — not whether the wire may carry them.
	CacheControl bool
}

// lowerMessages converts internal messages to wire format.
//
// Thinking mode is resolved from the model registry or config override.
// Additionally, if ANY assistant message in the conversation carries
// reasoning content, thinking mode is forced on for the entire request —
// this catches models not yet in the registry (e.g. new DeepSeek variants)
// and ensures reasoning_content is always present on every assistant message.
// opts.AllowPromotion gates the history-based promotion below. Config is the
// source of truth: when a per-model `thinking:` is declared, an explicit false
// must NOT be overridden just because history happens to carry reasoning.
func lowerMessages(msgs []types.Message, opts lowerOptions) ([]wireMessage, error) {
	msgs = dedupeToolResults(msgs)
	if opts.CopilotMode {
		msgs = mergeSystemMessages(msgs)
	}
	if !opts.ThinkingMode && !opts.AllowPromotion {
		// Explicit `thinking: false`. The else-branch in lowerMessage would
		// still emit any non-empty reasoning from history, so clear it on a
		// copy — config is authoritative, and sending the field to a model
		// that does not declare thinking mode is what draws "not supported".
		out := make([]types.Message, len(msgs))
		copy(out, msgs)
		for i := range out {
			out[i].ReasoningContent = ""
			out[i].ReasoningSignature = ""
		}
		msgs = out
	}
	if !opts.ThinkingMode && opts.AllowPromotion {
		for _, m := range msgs {
			if m.Role == "assistant" && m.ReasoningContent != "" {
				opts.ThinkingMode = true
				break
			}
		}
	}
	out := make([]wireMessage, len(msgs))
	for i, m := range msgs {
		w, err := lowerMessage(m, opts)
		if err != nil {
			return nil, err
		}
		out[i] = w
	}
	return out, nil
}

// dedupeToolResults drops a tool message whose tool_call_id was already
// answered in the current assistant turn. A duplicate result is a persistence
// artifact — a tool re-executed after a crash/resume appends its result at a
// fresh index — and providers reject it on replay ("Messages with role 'tool'
// must be a response to a preceding message with 'tool_calls'"). Dedup lives
// at the wire boundary so it never disturbs the in-memory transcript or the
// persister's index cursor, which must stay equal to len(messages). When a
// duplicate exists the first result wins: duplicates are assumed identical,
// so the order is unobservable to a correct caller.
func dedupeToolResults(msgs []types.Message) []types.Message {
	out := make([]types.Message, 0, len(msgs))
	seen := make(map[string]struct{})
	for _, m := range msgs {
		if m.Role == "assistant" {
			seen = make(map[string]struct{})
		} else if m.Role == "tool" && m.ToolCallID != "" {
			if _, dup := seen[m.ToolCallID]; dup {
				continue
			}
			seen[m.ToolCallID] = struct{}{}
		}
		out = append(out, m)
	}
	return out
}

func mergeSystemMessages(msgs []types.Message) []types.Message {
	var out []types.Message
	sysBuf := ""
	for _, m := range msgs {
		if m.Role == "system" {
			sysBuf += m.Content + "\n\n"
			continue
		}
		if sysBuf != "" {
			if m.Role == "assistant" && len(m.ToolCalls) > 0 {
				out = append(out, types.UserMsg(sysBuf))
			} else if m.Role == "user" && len(m.Parts) > 0 {
				// A parts row lowers from m.Parts alone (lowerMessage
				// never reads m.Content), so the buffered system text
				// must join the parts as a leading text member or the
				// whole system prompt would silently vanish from the
				// provider call.
				m.Parts = append([]types.ContentPart{{Type: "text", Text: sysBuf}}, m.Parts...)
			} else {
				m.Content = sysBuf + m.Content
			}
			sysBuf = ""
		}
		out = append(out, m)
	}
	if sysBuf != "" {
		out = append(out, types.UserMsg(sysBuf))
	}
	return out
}

func lowerMessage(m types.Message, opts lowerOptions) (wireMessage, error) {
	w := wireMessage{
		Role:       m.Role,
		Refusal:    m.Refusal,
		ToolCalls:  lowerToolCalls(m.ToolCalls),
		ToolCallID: m.ToolCallID,
		Name:       m.Name,
	}
	// cache_control only reaches the wire for providers that opted in;
	// every other OpenAI-compatible endpoint would reject the unknown
	// message field outright.
	if opts.CacheControl {
		w.CacheControl = m.CacheControl
	}

	switch m.Role {
	case "assistant":
		// OpenAI spec: content must be null (not "") when the message
		// carries only tool_calls. Providers reject "" in this position.
		if m.Content != "" || len(m.ToolCalls) == 0 {
			c := m.Content
			w.Content = &c
		}

		// Thinking-mode providers require reasoning_content on every
		// assistant message. Always set it (even empty) when active.
		if opts.ThinkingMode {
			rc := m.ReasoningContent
			w.ReasoningContent = &rc
		} else if m.ReasoningContent != "" {
			rc := m.ReasoningContent
			w.ReasoningContent = &rc
		}

	default:
		// A user row with multimodal parts lowers to the content-parts
		// array; Content is the transcript projection and is not sent
		// (the parts carry the real text member). Every other row keeps
		// plain string content.
		if m.Role == "user" && len(m.Parts) > 0 {
			parts, err := lowerContentParts(m.Parts)
			if err != nil {
				return wireMessage{}, err
			}
			w.Content = parts
			return w, nil
		}
		c := m.Content
		w.Content = &c
	}

	return w, nil
}

// lowerContentParts converts provider-agnostic parts into the OpenAI
// Chat content-parts array. Text parts pass through; images lower to
// image_url (data URI for inline base64, or the remote URL); audio
// lowers to input_audio with the coarse format tag OpenAI expects.
func lowerContentParts(parts []types.ContentPart) ([]wireContentPart, error) {
	out := make([]wireContentPart, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case "text":
			out = append(out, wireContentPart{Type: "text", Text: p.Text})
		case "image":
			switch {
			case p.Data != "":
				mime := p.MimeType
				if mime == "" {
					mime = "image/png"
				}
				out = append(out, wireContentPart{Type: "image_url",
					ImageURL: &wireImageURL{URL: "data:" + mime + ";base64," + p.Data}})
			case p.URL != "":
				out = append(out, wireContentPart{Type: "image_url", ImageURL: &wireImageURL{URL: p.URL}})
			default:
				return nil, fmt.Errorf("image content part carries neither data nor url")
			}
		case "audio":
			if p.Data == "" {
				return nil, fmt.Errorf("audio content part carries no data")
			}
			format, err := audioFormat(p.MimeType)
			if err != nil {
				return nil, err
			}
			out = append(out, wireContentPart{Type: "input_audio",
				InputAudio: &wireInputAudio{Data: p.Data, Format: format}})
		default:
			return nil, fmt.Errorf("unsupported content part type %q", p.Type)
		}
	}
	return out, nil
}

// audioFormat maps a MIME type onto the coarse format tag the OpenAI
// input_audio part accepts.
func audioFormat(mimeType string) (string, error) {
	switch mimeType {
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "wav", nil
	case "audio/mpeg", "audio/mp3":
		return "mp3", nil
	default:
		return "", fmt.Errorf("unsupported audio MIME type %q (wav and mp3 are accepted)", mimeType)
	}
}

// lowerToolCalls strips the stream-assembly Index field from tool calls.
func lowerToolCalls(calls []types.ToolCall) []wireToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]wireToolCall, len(calls))
	for i, tc := range calls {
		out[i] = wireToolCall{
			ID:       tc.ID,
			Type:     tc.Type,
			Function: tc.Function,
		}
	}
	return out
}

// lowerRequest converts a types.ChatRequest into the wire-format request body,
// applying message lowering with the client's resolved options.
func lowerRequest(req types.ChatRequest, opts lowerOptions) (wireRequest, error) {
	if req.SuppressReasoning {
		// The provider rejected reasoning_content for this model. Dropping
		// thinkingMode clears the history fields, and AllowPromotion stays
		// off so lowerMessage does not re-add them as "" — an empty value is
		// still a present field, so resending it would repeat the rejection.
		opts.ThinkingMode = false
		opts.AllowPromotion = false
	}
	messages, err := lowerMessages(req.Messages, opts)
	if err != nil {
		return wireRequest{}, err
	}
	return wireRequest{
		Model:           req.Model,
		Messages:        messages,
		Tools:           req.Tools,
		ToolChoice:      req.ToolChoice,
		Temperature:     req.Temperature,
		TopP:            req.TopP,
		MaxTokens:       req.MaxTokens,
		Stream:          req.Stream,
		StreamOptions:   req.StreamOptions,
		ResponseFormat:  req.ResponseFormat,
		ReasoningEffort: req.ReasoningEffort,
	}, nil
}
